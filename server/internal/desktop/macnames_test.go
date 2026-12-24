package desktop_test

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/unicode/norm"
)

// macOS and its programs write a letter such as ğ as g and a mark after it; the server holds each letter as one. On a disk that takes both
// for the same name the file is that name, and is kept like any other. On one that does not, two files could be meant: it stays as it was.
func TestNamesAsMacsWriteThem(t *testing.T) {
	w := newWorld(t)
	apart := norm.NFD.String("Düğün fotoğrafları")
	whole := norm.NFC.String(apart)
	if apart == whole {
		t.Fatal("no difference to try")
	}
	put := func(rel, content string) {
		t.Helper()
		p := filepath.Join(w.local, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("sade.txt", "1")
	put(apart+"/"+norm.NFD.String("çiğdem şu.txt"), "2")
	if _, err := os.Stat(filepath.Join(w.local, whole)); err != nil {
		w.e.Sync(w.ctx)
		if got := w.there(); len(got) != 1 {
			t.Fatalf("on this disk they are two names: %v", got)
		}
		return
	}
	rep := w.sync()
	if len(rep.Problems) != 0 || rep.Skipped != 0 {
		t.Fatalf("%+v", rep)
	}
	file := whole + "/" + norm.NFC.String("çiğdem şu.txt")
	if got := w.there(); got[file] != "2" {
		t.Fatalf("on the server: %q", got)
	}
	w.quiet()

	// Changed here, then there: the one file, not a second one.
	put(apart+"/"+norm.NFD.String("çiğdem şu.txt"), "2, longer")
	w.sync()
	if got := w.there(); got[file] != "2, longer" {
		t.Fatalf("on the server: %q", got)
	}
	w.upload(w.at(whole), norm.NFC.String("çiğdem şu.txt"), "2, from there, longer still")
	w.sync()
	if b, _ := os.ReadFile(filepath.Join(w.local, apart, norm.NFD.String("çiğdem şu.txt"))); string(b) != "2, from there, longer still" {
		t.Fatalf("here: %q", b)
	}
	if all, _ := os.ReadDir(filepath.Join(w.local, apart)); len(all) != 1 {
		t.Fatalf("%v", all)
	}
	w.quiet()

	// Renamed here, to a name written the same way, and deleted: the server follows.
	if err := os.Rename(filepath.Join(w.local, apart), filepath.Join(w.local, norm.NFD.String("Güz"))); err != nil {
		t.Fatal(err)
	}
	w.sync()
	if got := w.there(); got["Güz/"+norm.NFC.String("çiğdem şu.txt")] == "" || got[file] != "" {
		t.Fatalf("on the server: %q", got)
	}
	if err := os.RemoveAll(filepath.Join(w.local, "Güz")); err != nil {
		t.Fatal(err)
	}
	w.approve()
	w.sync()
	if got := w.there(); len(got) != 1 {
		t.Fatalf("on the server: %q", got)
	}
}
