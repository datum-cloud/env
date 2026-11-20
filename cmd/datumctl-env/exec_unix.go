//go:build !windows

package main

import "syscall"

// execChild replaces this process with the child, so the child gets the
// process's PID, signals and exit status directly.
func execChild(path string, argv, env []string) error {
	return syscall.Exec(path, argv, env)
}
