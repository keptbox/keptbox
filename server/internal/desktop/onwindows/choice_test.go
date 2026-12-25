//go:build windows

package onwindows

import (
	"os"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// hide marks it hidden, as its properties in the Explorer do.
func (w *world) hide(rel string) {
	w.Helper()
	p, err := windows.UTF16PtrFromString(w.abs(rel))
	if err == nil {
		err = windows.SetFileAttributes(p, windows.FILE_ATTRIBUTE_HIDDEN)
	}
	if err != nil {
		w.Fatal(err)
	}
}

// A file or folder hidden by its attribute is left aside like one hidden by a dot, on both sides.
func TestWhatWindowsHidesStaysWhereItIs(t *testing.T) {
	w := begin(t)
	w.write("known.txt", "k")
	w.write("plain.txt", "p")
	w.clean()
	w.write("secret.txt", "s")
	w.write("Vault/in.txt", "i")
	for _, rel := range []string{"known.txt", "secret.txt", "Vault"} {
		w.hide(rel)
	}
	w.e.Choose(desktop.Choice{NoHidden: true})
	w.clean()
	if w.node("secret.txt").ID != "" || w.node("Vault").ID != "" {
		t.Fatal("a hidden file went up")
	}
	// The one that went before it was hidden stays there, whatever happens to it here.
	if err := os.Remove(w.abs("known.txt")); err != nil {
		t.Fatal(err)
	}
	w.clean()
	w.there("known.txt", "k")
	w.e.Choose(desktop.Choice{})
	w.clean()
	w.there("secret.txt", "s")
	w.there("Vault/in.txt", "i")
	w.here("known.txt", "k")
}

// Endings are the same in capitals, as Windows' own programs write them.
func TestOnlyMusicOnWindows(t *testing.T) {
	w := begin(t)
	w.write("Album/ONE.MP3", "1")
	w.write("Album/Folder.JPG", "f")
	w.write("Papers/tax.pdf", "t")
	w.e.Choose(desktop.Choice{Mode: desktop.Only, Kinds: []string{desktop.Music}})
	w.clean()
	w.there("Album/ONE.MP3", "1")
	if w.node("Album/Folder.JPG").ID != "" || w.node("Papers").ID != "" {
		t.Fatal("more than music went up")
	}
	if err := os.RemoveAll(w.abs("Papers")); err != nil {
		t.Fatal(err)
	}
	w.clean()
}
