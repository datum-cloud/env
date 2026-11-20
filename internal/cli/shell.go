package cli

import (
	"context"
	"errors"
	"os"
	"os/exec"

	"go.datum.net/env/internal/shellenv"
)

// DumpArg is the hidden first argument that makes the binary dump its
// environment for ShellEnv and exit. main handles it before anything else.
const DumpArg = "__env-dump"

// ShellEnv runs path in bash, using this binary as the dumper, and returns
// the variables the file sets.
func ShellEnv(ctx context.Context, path string) (map[string]string, error) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		return nil, errors.New("--shell needs bash on PATH")
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return shellenv.Run(ctx, shellenv.Options{
		Bash:   bash,
		Dumper: []string{self, DumpArg},
		Env:    shellenv.MinimalEnv(os.Environ()),
	}, path)
}
