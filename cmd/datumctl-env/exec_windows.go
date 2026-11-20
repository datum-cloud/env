//go:build windows

package main

import (
	"os"

	"go.datum.net/env/internal/cli"
)

// execChild runs the child as a subprocess, since Windows cannot replace a
// process, and exits with the child's status. It returns only if the child
// could not be started.
func execChild(path string, argv, env []string) error {
	code, err := cli.RunChild(path, argv, env)
	if err != nil {
		return err
	}
	os.Exit(code)
	return nil
}
