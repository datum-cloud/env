// Package shellenv runs a file in bash and returns the environment variables
// the file sets, the way bash itself would see them. The file is code: it runs
// with the caller's permissions, so only run files the caller trusts.
//
// Nothing the shell writes to stderr is ever returned, because bash quotes the
// offending text of a bad line, and a bad line is often a pasted secret. A
// failure reports the line number and exit status only.
package shellenv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Options configures one Run.
type Options struct {
	// Bash is the path to bash.
	Bash string
	// Dumper is an argv that writes its own environment to stdout as
	// NUL-terminated KEY=VALUE entries (see Dump).
	Dumper []string
	// Env is the environment bash starts with. See MinimalEnv.
	Env []string
	// Timeout bounds the whole run; zero means one minute.
	Timeout time.Duration
}

// managed are variables bash maintains itself. A change to them is the
// shell's doing, not the file's, so they are never returned.
var managed = map[string]bool{"_": true, "PWD": true, "OLDPWD": true, "SHLVL": true}

// script dumps the environment to fd 3, closes it, sources the file with fd 4
// closed (so the file cannot write into either dump), then replaces itself
// with a second dump to fd 4. set -e stops at the file's first failing
// command; set -a exports every assignment. $1 is the file; the dumper argv
// follows it.
const script = `set -ae
"${@:2}" >&3 4>&-
exec 3>&-
. "$1" 4>&-
exec "${@:2}" >&4`

// Error is a failed run. It never holds the shell's stderr.
type Error struct {
	// Line is the line of the file bash reported, or 0 when it named none.
	Line int
	// Status is bash's exit status, or -1 when it did not exit normally.
	Status int
	// TimedOut is set when the run hit Options.Timeout.
	TimedOut bool
	// Timeout is the limit that was hit.
	Timeout time.Duration
}

func (e *Error) Error() string {
	switch {
	case e.TimedOut:
		return fmt.Sprintf("the file did not finish within %s", e.Timeout)
	case e.Line > 0:
		return fmt.Sprintf("the file stopped at line %d (exit status %d); source it in your own shell to see why", e.Line, e.Status)
	default:
		return fmt.Sprintf("the shell exited with status %d; source the file in your own shell to see why", e.Status)
	}
}

// lineRe finds the line number in a bash diagnostic such as
// "/path/app.env: line 2: ...: command not found".
var lineRe = regexp.MustCompile(`: line ([0-9]+): `)

// Run sources path in bash and returns every variable whose value after the
// file differs from its value before, leaving out the variables bash manages
// itself. A variable the file unsets, or sets to the value it already had, is
// not returned.
func Run(ctx context.Context, opts Options, path string) (map[string]string, error) {
	if runtime.GOOS == "windows" {
		return nil, errors.New("not supported on Windows, which cannot pass extra file descriptors to a child process")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	if len(opts.Dumper) == 0 {
		return nil, errors.New("shellenv: no dumper")
	}
	timeout := opts.Timeout
	if timeout == 0 {
		timeout = time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	beforeR, beforeW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer func() { _ = beforeR.Close() }()
	afterR, afterW, err := os.Pipe()
	if err != nil {
		_ = beforeW.Close()
		return nil, err
	}
	defer func() { _ = afterR.Close() }()

	args := append([]string{"--noprofile", "--norc", "-c", script, "bash", abs}, opts.Dumper...)
	cmd := exec.CommandContext(ctx, opts.Bash, args...)
	cmd.Env = opts.Env
	cmd.Dir = filepath.Dir(abs)
	cmd.Stdin = nil  // /dev/null: the file cannot wait on input
	cmd.Stdout = nil // /dev/null: whatever the file prints is dropped
	var stderr bytes.Buffer
	cmd.Stderr = &limitWriter{w: &stderr, n: 64 << 10}
	cmd.ExtraFiles = []*os.File{beforeW, afterW} // fds 3 and 4
	cmd.WaitDelay = 2 * time.Second

	if err := cmd.Start(); err != nil {
		_ = beforeW.Close()
		_ = afterW.Close()
		return nil, err
	}
	// The child holds its own copies of the write ends. Closing ours lets the
	// readers see EOF once the child's copies close.
	_ = beforeW.Close()
	_ = afterW.Close()

	before, after := make(chan []byte, 1), make(chan []byte, 1)
	go func() { b, _ := io.ReadAll(beforeR); before <- b }()
	go func() { b, _ := io.ReadAll(afterR); after <- b }()
	waitErr := cmd.Wait()
	b, a := <-before, <-after

	if ctx.Err() == context.DeadlineExceeded {
		return nil, &Error{TimedOut: true, Timeout: timeout, Status: -1}
	}
	if waitErr != nil {
		e := &Error{Status: -1}
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			e.Status = ee.ExitCode()
		}
		if m := lineRe.FindSubmatch(stderr.Bytes()); m != nil {
			e.Line, _ = strconv.Atoi(string(m[1]))
		}
		return nil, e
	}
	if len(a) == 0 {
		return nil, errors.New("the shell returned no environment")
	}

	start, end := parse(b), parse(a)
	out := make(map[string]string)
	for k, v := range end {
		if managed[k] {
			continue
		}
		if old, ok := start[k]; ok && old == v {
			continue
		}
		out[k] = v
	}
	return out, nil
}

// MinimalEnv returns the variables bash starts with: PATH, HOME, USER,
// LOGNAME, LANG and TMPDIR from environ, when set. Starting small means an
// assignment in the file shows up as a change even when the caller's shell
// already had that variable.
func MinimalEnv(environ []string) []string {
	keep := map[string]bool{"PATH": true, "HOME": true, "USER": true, "LOGNAME": true, "LANG": true, "TMPDIR": true}
	var out []string
	for _, kv := range environ {
		if k, _, ok := strings.Cut(kv, "="); ok && keep[k] {
			out = append(out, kv)
		}
	}
	return out
}

// Dump writes environ as NUL-terminated KEY=VALUE entries, which keeps
// values with newlines intact. It is what the dumper runs.
func Dump(w io.Writer, environ []string) error {
	for _, kv := range environ {
		if _, err := io.WriteString(w, kv+"\x00"); err != nil {
			return err
		}
	}
	return nil
}

func parse(b []byte) map[string]string {
	out := make(map[string]string)
	for _, kv := range strings.Split(string(b), "\x00") {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			out[k] = v
		}
	}
	return out
}

// limitWriter keeps the first n bytes and drops the rest, so a file that
// floods stderr cannot exhaust memory.
type limitWriter struct {
	w io.Writer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := len(p)
		if k > l.n {
			k = l.n
		}
		_, _ = l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}
