//go:build !windows

package desktop

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestRenameOnADiskWithoutOneStep(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(at(name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	holds := func(name, want string) {
		t.Helper()
		if got, err := os.ReadFile(at(name)); err != nil || string(got) != want {
			t.Fatalf("%s: %q, %v, want %q", name, got, err, want)
		}
	}
	write("a", "mine")
	if err := renameReserved(at("a"), at("b")); err != nil {
		t.Fatal(err)
	}
	holds("b", "mine")
	if _, err := os.Lstat(at("a")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	write("c", "theirs")
	if err := renameReserved(at("b"), at("c")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("over a file: %v", err)
	}
	holds("b", "mine")
	holds("c", "theirs")

	// Another program at the very moment between looking and renaming.
	t.Cleanup(func() { nameTaken = func() {} })
	nameTaken = func() {
		if f, err := os.OpenFile(at("d"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
			f.Close()
			t.Error("the name could be taken twice")
		}
		write("d", "theirs too")
	}
	if err := renameReserved(at("b"), at("d")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("over one made meanwhile: %v", err)
	}
	holds("b", "mine")
	holds("d", "theirs too")
	nameTaken = func() {}

	// Folders go too, and never over another.
	for _, name := range []string{"one", "two"} {
		if err := os.Mkdir(at(name), 0o700); err != nil {
			t.Fatal(err)
		}
		write(name+"/in", name)
	}
	if err := renameReserved(at("one"), at("two")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("over a folder: %v", err)
	}
	if err := renameReserved(at("one"), at("three")); err != nil {
		t.Fatal(err)
	}
	holds("three/in", "one")
	holds("two/in", "two")

	// What cannot be moved leaves no empty file behind.
	if err := renameReserved(at("missing"), at("e")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err := os.Lstat(at("e")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("an empty file was left")
	}

	// The rename the program uses, whichever way this disk lets it.
	reserved := false
	nameTaken = func() { reserved = true }
	if err := renameNew(at("b"), at("c")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("over a file: %v", err)
	}
	if err := renameNew(at("b"), at("f")); err != nil {
		t.Fatal(err)
	}
	holds("f", "mine")
	holds("c", "theirs")
	t.Logf("this disk needed the name taken first: %v", reserved)
}
