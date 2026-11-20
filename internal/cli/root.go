// Package cli wires the datumctl env commands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"

	"github.com/spf13/cobra"
	"go.datum.net/datumctl/plugin"

	"go.datum.net/env/internal/store"
)

// goos is runtime.GOOS, a variable so tests can act as another platform.
var goos = runtime.GOOS

// windowsOS is runtime.GOOS on Windows.
const windowsOS = "windows"

// Exit codes.
const (
	ExitUsage   = 100
	ExitFailure = 111
)

// ExitError carries the process exit code for an error. main prints
// "error: " + Error() to stderr and exits with Code.
type ExitError struct {
	Code int
	Msg  string
}

func (e *ExitError) Error() string { return e.Msg }

// Usage returns an ExitError with ExitUsage.
func Usage(format string, a ...any) error {
	return &ExitError{Code: ExitUsage, Msg: fmt.Sprintf(format, a...)}
}

// Failure returns an ExitError with ExitFailure.
func Failure(format string, a ...any) error {
	return &ExitError{Code: ExitFailure, Msg: fmt.Sprintf(format, a...)}
}

// Code returns the exit code for err: 0 for nil, the ExitError code when err
// is one, otherwise ExitFailure.
func Code(err error) int {
	if err == nil {
		return 0
	}
	var ee *ExitError
	if errors.As(err, &ee) {
		return ee.Code
	}
	return ExitFailure
}

// Deps is everything the commands touch outside the process. Tests replace
// all of it.
type Deps struct {
	// Store opens the store for a project. project is never empty.
	Store  func(ctx context.Context, project string) (store.Store, error)
	Prompt Prompter
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// Environ returns the current process environment (os.Environ).
	Environ func() []string
	// LookPath resolves the child program (exec.LookPath).
	LookPath func(file string) (string, error)
	// Exec replaces the process (syscall.Exec). It returns only on failure.
	Exec func(path string, argv []string, env []string) error
	// ShellEnv runs a file in bash and returns the variables it sets
	// (ShellEnv in shell.go). Its errors never hold the shell's output.
	ShellEnv func(ctx context.Context, path string) (map[string]string, error)
}

// NewRoot returns the `env` root command. `datumctl env NAME -- CHILD...` runs
// an app; the subcommands manage it.
func NewRoot(d *Deps) *cobra.Command {
	root := plugin.NewRootCmd("env", "Run programs with config and secrets from Datum Cloud, and manage them")
	root.Use = "env NAME -- CHILD [ARG...]"
	root.Args = cobra.ArbitraryArgs
	root.SilenceUsage = true
	root.SilenceErrors = true
	root.SetIn(d.Stdin)
	root.SetOut(d.Stdout)
	root.SetErr(d.Stderr)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return Usage("%v", err)
	})
	root.RunE = func(cmd *cobra.Command, args []string) error {
		return runApp(cmd, d, args)
	}
	root.AddCommand(
		newRunCmd(d),
		newListCmd(d),
		newSetCmd(d),
		newUnsetCmd(d),
		newImportCmd(d),
		newConvertCmd(d),
	)
	return root
}

// openStore resolves --project and opens the store.
func openStore(cmd *cobra.Command, d *Deps) (store.Store, error) {
	project, _ := cmd.Root().PersistentFlags().GetString("project")
	if project == "" {
		return nil, Usage("no project set; pass --project or select one with 'datumctl ctx use'")
	}
	s, err := d.Store(cmd.Context(), project)
	if err != nil {
		return nil, Failure("opening project %s: %v", project, err)
	}
	return s, nil
}
