package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"go.datum.net/datumctl/plugin"

	"go.datum.net/env/internal/cli"
	"go.datum.net/env/internal/shellenv"
)

var version = "v0.0.0-dev"

func main() {
	// import --shell runs this binary inside bash to read back the
	// environment the file built.
	if len(os.Args) == 2 && os.Args[1] == cli.DumpArg {
		if err := shellenv.Dump(os.Stdout, os.Environ()); err != nil {
			os.Exit(cli.ExitFailure)
		}
		os.Exit(0)
	}

	plugin.ServeManifest(plugin.Manifest{
		Name:          "env",
		Version:       version,
		Description:   "Run programs with config and secrets from Datum Cloud, and manage them",
		APIVersion:    1,
		MinAPIVersion: 1,
	})

	d := &cli.Deps{
		Store:    cli.KubeStore,
		Prompt:   &cli.TermPrompter{In: os.Stdin, ErrOut: os.Stderr},
		Stdin:    os.Stdin,
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
		Environ:  os.Environ,
		LookPath: exec.LookPath,
		Exec:     syscall.Exec,
		ShellEnv: cli.ShellEnv,
	}
	err := cli.NewRoot(d).ExecuteContext(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
	}
	os.Exit(cli.Code(err))
}
