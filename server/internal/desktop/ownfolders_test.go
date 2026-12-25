package desktop_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

func TestWhichOwnFoldersCanBeKept(t *testing.T) {
	home := t.TempDir()
	dir := func(p ...string) string {
		d := filepath.Join(append([]string{home}, p...)...)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	desk, docs, pics := dir("Desktop"), dir("OneDrive", "Documents"), dir("Pictures")
	all := []desktop.OwnFolder{{Kind: "Desktop", Local: desk}, {Kind: "Documents", Local: docs}, {Kind: "Pictures", Local: pics}}
	env := map[string]string{"OneDrive": filepath.Join(home, "OneDrive")}

	got := desktop.OwnAmong(all, home, env, []desktop.Pair{{Local: dir("Pictures", "2026")}})
	want := []desktop.OwnFolder{{Kind: "Desktop", Local: desk}, {Kind: "Documents", Local: docs, By: "OneDrive"}, {Kind: "Pictures", Local: pics, Kept: true}}
	if !slices.Equal(got, want) {
		t.Fatalf("%+v", got)
	}
	// Turned off (the home folder itself, or what holds it), not there, or the same folder twice.
	got = desktop.OwnAmong([]desktop.OwnFolder{{Kind: "Desktop", Local: home}, {Kind: "Documents", Local: filepath.Dir(home)}, {Kind: "Pictures", Local: filepath.Join(home, "none")}}, home, nil, nil)
	if len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	if got = desktop.OwnAmong([]desktop.OwnFolder{{Kind: "Desktop", Local: desk}, {Kind: "Documents", Local: desk}}, home, nil, nil); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
}

// The folders go to the server and stay where they are; set up again, the computer gets back what is there.
func TestOwnFoldersAreKeptUnderTheComputersName(t *testing.T) {
	w := newWorld(t)
	home := t.TempDir()
	var own []desktop.OwnFolder
	for _, k := range []string{"Desktop", "Documents"} {
		p := filepath.Join(home, k)
		os.Mkdir(p, 0o755)
		os.WriteFile(filepath.Join(p, k+".txt"), []byte(k), 0o644)
		own = append(own, desktop.OwnFolder{Kind: k, Local: p})
	}
	c, err := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	if there, err := c.OwnThere(w.ctx, own, w.root.ID, "box backup"); err != nil || len(there) != 0 {
		t.Fatalf("%v %v", there, err)
	}
	if err := c.KeepOwn(w.ctx, own, w.root.ID, "My files", "box backup", desktop.Both, desktop.Choice{NoHidden: true}); err != nil {
		t.Fatal(err)
	}
	if there, err := c.OwnThere(w.ctx, own, w.root.ID, "box backup"); err != nil || len(there) != 0 {
		t.Fatalf("empty folders are nothing to ask about: %v %v", there, err)
	}
	var paths []string
	for _, p := range c.Settings().Folders {
		paths = append(paths, p.RemotePath)
		if !c.Settings().Files[p.RemoteID].NoHidden {
			t.Fatal("what was chosen of the files is not kept")
		}
		e, err := desktop.NewEngine(desktop.Folder{Local: p.Local, RemoteID: p.RemoteID, State: filepath.Join(t.TempDir(), "s.json"), Device: "box"}, w.r)
		if err != nil {
			t.Fatal(err)
		}
		if rep, err := e.Sync(w.ctx); err != nil || rep.Uploaded != 1 {
			t.Fatalf("%+v %v", rep, err)
		}
	}
	if !slices.Equal(paths, []string{"My files / box backup / Desktop", "My files / box backup / Documents"}) {
		t.Fatal(paths)
	}
	if there, err := c.OwnThere(w.ctx, own, w.root.ID, "box backup"); err != nil || !slices.Equal(there, []string{"Desktop", "Documents"}) {
		t.Fatalf("%v %v", there, err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "Desktop", "Desktop.txt")); string(b) != "Desktop" {
		t.Fatal("the file is not where it was")
	}
}

// A library of Photos on a Mac: neither sent nor taken away, on both sides, also when it was kept before.
func TestAMacsLibrariesAreLeftAlone(t *testing.T) {
	w := newWorld(t)
	defer desktop.AsOnAMac(false)()
	lib := filepath.Join(w.local, "Photos Library.photoslibrary")
	os.MkdirAll(lib, 0o755)
	os.WriteFile(filepath.Join(lib, "db"), []byte("one"), 0o644)
	w.sync()
	was := w.there()
	desktop.AsOnAMac(true)
	os.WriteFile(filepath.Join(lib, "db"), []byte("two, longer"), 0o644)
	os.WriteFile(filepath.Join(w.local, "a.txt"), []byte("a"), 0o644)
	w.sync()
	w.sync()
	if b, _ := os.ReadFile(filepath.Join(lib, "db")); string(b) != "two, longer" {
		t.Fatalf("the library here: %q", b)
	}
	if now := w.there(); len(now) != len(was)+1 {
		t.Fatalf("on the server: %v, before %v", now, was)
	}
}
