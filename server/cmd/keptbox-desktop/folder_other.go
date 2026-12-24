//go:build !darwin

package main

import (
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
)

// chooseLocal lets the person choose a folder of this computer.
func chooseLocal(w fyne.Window, chosen func(folder string)) {
	d := dialog.NewFolderOpen(func(l fyne.ListableURI, err error) {
		if err == nil && l != nil {
			chosen(filepath.FromSlash(l.Path())) // Fyne writes C:/ where Windows has C:\
		}
	}, w)
	d.Resize(fyne.NewSize(760, 540))
	d.Show()
}
