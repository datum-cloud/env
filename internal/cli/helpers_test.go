package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"go.datum.net/env/internal/store"
)

// execCall records what Exec was asked to run.
type execCall struct {
	Path string
	Argv []string
	Env  []string
}

// testEnv is a CLI wired to a fake store and a scripted prompter, with the
// project set to "p".
type testEnv struct {
	t       *testing.T
	Fake    *store.Fake
	Prompt  *Scripted
	Stdin   *strings.Reader
	Stdout  *bytes.Buffer
	Stderr  *bytes.Buffer
	Environ []string
	Execs   []execCall
	// LookPath and Exec, when set, replace the fakes, for tests that start
	// a real child.
	LookPath func(file string) (string, error)
	Exec     func(path string, argv []string, env []string) error
	// ShellEnv stands in for running a file in bash (import --shell).
	ShellEnv func(ctx context.Context, path string) (map[string]string, error)
	// Project is the project the store was opened with.
	Project string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	t.Setenv("DATUM_PROJECT", "p")
	return &testEnv{
		t:      t,
		Fake:   store.NewFake(),
		Prompt: &Scripted{},
		Stdin:  strings.NewReader(""),
		Stdout: &bytes.Buffer{},
		Stderr: &bytes.Buffer{},
	}
}

// run executes `datumctl env ARGS...` and returns the command's error.
func (e *testEnv) run(args ...string) error {
	e.t.Helper()
	d := &Deps{
		Store: func(_ context.Context, project string) (store.Store, error) {
			e.Project = project
			return e.Fake, nil
		},
		Prompt:  e.Prompt,
		Stdin:   e.Stdin,
		Stdout:  e.Stdout,
		Stderr:  e.Stderr,
		Environ: func() []string { return e.Environ },
		LookPath: func(file string) (string, error) {
			return "/usr/bin/" + file, nil
		},
		Exec: func(path string, argv []string, env []string) error {
			e.Execs = append(e.Execs, execCall{Path: path, Argv: argv, Env: env})
			return nil
		},
		ShellEnv: e.ShellEnv,
	}
	if e.LookPath != nil {
		d.LookPath = e.LookPath
	}
	if e.Exec != nil {
		d.Exec = e.Exec
	}
	root := NewRoot(d)
	root.SetArgs(args)
	return root.ExecuteContext(context.Background())
}

// output is stdout and stderr together.
func (e *testEnv) output() string { return e.Stdout.String() + e.Stderr.String() }

// assertNoValue fails if marker appears in the output or in err.
func (e *testEnv) assertNoValue(err error, marker string) {
	e.t.Helper()
	if strings.Contains(e.output(), marker) {
		e.t.Errorf("output contains value %q:\n%s", marker, e.output())
	}
	if err != nil && strings.Contains(err.Error(), marker) {
		e.t.Errorf("error contains value %q: %v", marker, err)
	}
}

// assertCode fails unless Code(err) == want.
func assertCode(t *testing.T, err error, want int) {
	t.Helper()
	if got := Code(err); got != want {
		t.Fatalf("exit code = %d, want %d (err: %v)", got, want, err)
	}
}

// asPlatform makes the CLI act as if it runs on goos for the rest of the test.
// The --shell tests use it to run their fake shell on every host, Windows
// included, where the real --shell is refused.
func asPlatform(t *testing.T, platform string) {
	t.Helper()
	old := goos
	goos = platform
	t.Cleanup(func() { goos = old })
}
