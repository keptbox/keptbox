package main

import (
	"os"

	"fyne.io/fyne/v2"

	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/winfs"
)

// openHere opens a file or folder with what Windows opens such with. By its path: as an address, one with letters
// outside English is not found.
func openHere(_ fyne.App, local string) error { return winfs.OpenWith(local) }

var endRunning = desktop.EndRunning

// fatal says why the program cannot start, in a small window: it has no console to write to.
func fatal(err error) {
	winfs.Say("KeptBox", err.Error())
	os.Exit(1)
}
