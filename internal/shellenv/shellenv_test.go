package shellenv

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The test binary doubles as the dumper: run with SHELLENV_TEST_DUMP=1 it
// dumps its environment and exits. The variable is in both dumps, so it is
// never reported as set by the file.
func TestMain(m *testing.M) {
	if os.Getenv("SHELLENV_TEST_DUMP") == "1" {
		if err := Dump(os.Stdout, os.Environ()); err != nil {
			os.Exit(2)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func opts(t *testing.T) Options {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("--shell is not supported on Windows")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not on PATH")
	}
	env := append(MinimalEnv(os.Environ()), "SHELLENV_TEST_DUMP=1")
	return Options{Bash: bash, Dumper: []string{os.Args[0]}, Env: env, Timeout: 10 * time.Second}
}

func writeFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "app.env")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRunReturnsWhatTheFileSets(t *testing.T) {
	path := writeFile(t, `# a comment
export A="x y"
B='lit $HOME'
C="$(printf 'line1\nline2')"
D=$A-suffix
echo "printed output is dropped"
cd /
`)
	got, err := Run(context.Background(), opts(t), path)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := map[string]string{"A": "x y", "B": "lit $HOME", "C": "line1\nline2", "D": "x y-suffix"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Run = %q, want %q", got, want)
	}
}

func TestRunLeavesOutUnchangedAndUnset(t *testing.T) {
	o := opts(t)
	o.Env = append(o.Env, "KEEP=same", "GONE=x")
	path := writeFile(t, "KEEP=same\nunset GONE\nNEW=1\n")
	got, err := Run(context.Background(), o, path)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := map[string]string{"NEW": "1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Run = %q, want %q", got, want)
	}
}

// A pasted secret line fails as a command. The error names the line and the
// exit status, and holds none of the shell's stderr, which quotes the line.
func TestRunFailureHidesLineText(t *testing.T) {
	const secret = "MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC"
	cases := map[string]struct {
		body string
		line int
	}{
		"pasted key line":  {"PORT=1\n" + secret + "+/abc=\nAFTER=2\n", 2},
		"unclosed quote":   {"PORT=1\nKEY=\"" + secret + "\n", 0},
		"failing command":  {"PORT=1\nfalse\n" + "X=" + secret + "\n", 0},
		"bad substitution": {"A=1\nB=${" + secret + "\n", 2},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := Run(context.Background(), opts(t), writeFile(t, tc.body))
			if err == nil {
				t.Fatalf("Run = %q, want an error", got)
			}
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("error %T %v, want *Error", err, err)
			}
			if e.Status == 0 {
				t.Errorf("status = 0, want non-zero")
			}
			if tc.line != 0 && e.Line != tc.line {
				t.Errorf("line = %d, want %d", e.Line, tc.line)
			}
			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "MIIE") {
				t.Fatalf("error contains line text: %v", err)
			}
		})
	}
}

// The dump pipes are closed while the file runs, so the file cannot add
// variables to the result by writing to them.
func TestRunFileCannotWriteDumps(t *testing.T) {
	for _, fd := range []string{"3", "4"} {
		_, err := Run(context.Background(), opts(t), writeFile(t, "printf 'INJECTED=1\\0' >&"+fd+"\n"))
		if err == nil {
			t.Fatalf("writing to fd %s succeeded", fd)
		}
	}
}

func TestRunTimeout(t *testing.T) {
	o := opts(t)
	o.Timeout = 300 * time.Millisecond
	_, err := Run(context.Background(), o, writeFile(t, "sleep 5\n"))
	var e *Error
	if !errors.As(err, &e) || !e.TimedOut {
		t.Fatalf("err = %v, want a timeout", err)
	}
}

func TestRunNeedsARegularFile(t *testing.T) {
	if _, err := Run(context.Background(), opts(t), t.TempDir()); err == nil {
		t.Fatal("Run on a directory succeeded")
	}
	if _, err := Run(context.Background(), opts(t), filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("Run on a missing file succeeded")
	}
}

func TestMinimalEnv(t *testing.T) {
	got := MinimalEnv([]string{"PATH=/bin", "HOME=/h", "SECRET=x", "DATUM_SESSION=s", "LANG=C", "BROKEN"})
	want := []string{"PATH=/bin", "HOME=/h", "LANG=C"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("MinimalEnv = %q, want %q", got, want)
	}
}
