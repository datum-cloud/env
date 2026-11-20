package cli

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
)

// RunChild starts path with argv and env as a child process attached to this
// process's stdin, stdout and stderr, waits, and returns the child's exit
// status. `run` uses it where the process cannot be replaced, which is
// Windows. While the child runs this process ignores interrupts, so Ctrl-C
// reaches the child and the child decides how to exit.
func RunChild(path string, argv, env []string) (int, error) {
	cmd := &exec.Cmd{
		Path:   path,
		Args:   argv,
		Env:    env,
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	defer signal.Stop(sig)

	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), nil
	}
	if err != nil {
		return 0, err
	}
	return 0, nil
}
