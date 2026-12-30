//go:build unix

package main

import (
	"os"
	"syscall"
)

// startAgain replaces this process with a new run of itself: same pid, so a service manager or a
// container does not see the server stop.
func startAgain() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	os.Setenv(startedAgain, "1")
	return syscall.Exec(exe, os.Args, os.Environ())
}
