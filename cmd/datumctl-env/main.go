package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"go.datum.net/datumctl/plugin"

	"go.datum.net/env/internal/cli"
)

var version = "v0.0.0-dev"

func main() {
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
	}
	err := cli.NewRoot(d).ExecuteContext(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
	}
	os.Exit(cli.Code(err))
}
