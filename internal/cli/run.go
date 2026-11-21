package cli

import (
	"github.com/spf13/cobra"

	"go.datum.net/env/internal/envset"
	"go.datum.net/env/internal/naming"
)

// runApp runs `env NAME -- CHILD [ARG...]` (also `env run NAME -- ...`).
func runApp(cmd *cobra.Command, d *Deps, args []string) error {
	dash := cmd.ArgsLenAtDash()
	if len(args) == 0 && dash == -1 {
		return cmd.Help()
	}
	if dash == -1 {
		return Usage("missing '--' before the program to run; usage: datumctl env NAME -- CHILD [ARG...]")
	}
	if dash != 1 {
		return Usage("expected exactly one app name before '--'")
	}
	if len(args) <= dash {
		return Usage("no program given after '--'")
	}
	name := args[0]
	if err := naming.Valid(name); err != nil {
		return Usage("%v", err)
	}
	child := args[dash]
	childArgs := args[dash+1:]

	s, err := openStore(cmd, d)
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	sources, err := s.List(ctx, name)
	if err != nil {
		return Failure("listing app %s: %v", name, err)
	}
	if len(sources) == 0 {
		return noAppError(cmd, name)
	}
	vars, err := envset.Assemble(sources)
	if err != nil {
		return Failure("%v; nothing was run", err)
	}
	// Variable names are case-insensitive on Windows, so an app key must
	// replace an inherited one that differs only in case.
	env := envset.Merge(d.Environ(), vars, goos == windowsOS)
	path, err := d.LookPath(child)
	if err != nil {
		return Failure(`program "%s" not found`, child)
	}
	if err := d.Exec(path, append([]string{child}, childArgs...), env); err != nil {
		return Failure("running %s: %v", child, err)
	}
	return nil
}

// noAppError is the failure for an app with no labelled objects. It names
// the --project flag value.
func noAppError(cmd *cobra.Command, name string) error {
	project, _ := cmd.Root().PersistentFlags().GetString("project")
	return Failure(`no app named "%s" in project %s`, name, project)
}

// newRunCmd returns `run NAME -- CHILD [ARG...]`, the same as the bare form.
func newRunCmd(d *Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "run NAME -- CHILD [ARG...]",
		Short: "Run a program with an app's environment (same as 'datumctl env NAME -- ...')",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runApp(cmd, d, args)
		},
	}
}
