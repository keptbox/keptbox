//go:build !windows && !darwin

package main

import (
	"log"

	"fyne.io/fyne/v2"
)

// endRunning: only the installer for Windows needs it.
var endRunning func() error

// fatal says why the program cannot start, and ends it.
func fatal(err error) { log.Fatal(err) }

// openHere opens a file or folder of this computer with what the system opens such with.
func openHere(a fyne.App, local string) error {
	a.OpenURL(storageURL(local))
	return nil
}
