package desktop_test

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// aSidebar is a file manager's list of places, which the person changes too.
type aSidebar struct {
	has    []string
	puts   int
	broken bool
	again  bool
}

func (b *aSidebar) sidebar() desktop.Sidebar {
	return desktop.Sidebar{
		Put: func(f string) error {
			if b.broken {
				return errors.New("no list")
			}
			b.puts++
			if !slices.Contains(b.has, f) {
				b.has = append(b.has, f)
			}
			return nil
		},
		Take: func(f string) error {
			if b.broken {
				return errors.New("no list")
			}
			b.has = slices.DeleteFunc(b.has, func(h string) bool { return h == f })
			return nil
		},
		Again: b.again,
	}
}

func signedInWithAFolder(t *testing.T) (*world, *desktop.Client, string) {
	w := newWorld(t)
	path := filepath.Join(t.TempDir(), "desktop.json")
	c, _ := desktop.Open(path)
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Choose(w.local, w.synced.ID, "Laptop"); err != nil {
		t.Fatal(err)
	}
	return w, c, path
}

func TestTheSidebarHoldsTheKeptFolders(t *testing.T) {
	w, c, path := signedInWithAFolder(t)
	mine := c.Settings().Folders[0].Local
	b := &aSidebar{has: []string{"/the person's own"}}
	keep := func() {
		t.Helper()
		if err := c.KeepSidebar(b.sidebar()); err != nil {
			t.Fatal(err)
		}
	}
	is := func(when string, want ...string) {
		t.Helper()
		if !slices.Equal(b.has, append([]string{"/the person's own"}, want...)) {
			t.Fatalf("%s: %v", when, b.has)
		}
	}
	keep()
	is("before it was asked for")
	if err := c.SetInSidebar(true); err != nil {
		t.Fatal(err)
	}
	keep()
	is("turned on", mine)
	b.has = b.has[:1] // the person took it out of the list themselves: it stays out, after a new start too
	c, _ = desktop.Open(path)
	keep()
	is("taken out by hand")
	c.SetInSidebar(false)
	keep()
	c.SetInSidebar(true)
	keep()
	is("turned off and on again", mine)
	if err := c.Forget(w.synced.ID); err != nil {
		t.Fatal(err)
	}
	keep()
	is("no longer kept")
}

// What could not be put there, or taken away, is tried again.
func TestTheSidebarIsTriedAgain(t *testing.T) {
	_, c, _ := signedInWithAFolder(t)
	b := &aSidebar{broken: true}
	c.SetInSidebar(true)
	if err := c.KeepSidebar(b.sidebar()); err == nil {
		t.Fatal("no word that it failed")
	}
	b.broken = false
	if err := c.KeepSidebar(b.sidebar()); err != nil || len(b.has) != 1 {
		t.Fatalf("%v %v", err, b.has)
	}
	c.KeepSidebar(b.sidebar())
	if b.puts != 1 {
		t.Fatalf("put %d times", b.puts)
	}
	b.again = true // Windows: what an entry says may be another in a new version
	c.KeepSidebar(b.sidebar())
	if b.puts != 2 || len(b.has) != 1 {
		t.Fatalf("not put again: %d %v", b.puts, b.has)
	}
	b.broken = true
	c.SetInSidebar(false)
	if err := c.KeepSidebar(b.sidebar()); err == nil {
		t.Fatal("no word that it stayed")
	}
	b.broken = false
	if err := c.KeepSidebar(b.sidebar()); err != nil || len(b.has) != 0 {
		t.Fatalf("still there: %v %v", err, b.has)
	}
}

// What a person chose for this computer outlives signing out; the folders do not.
func TestSigningOutEmptiesTheSidebar(t *testing.T) {
	_, c, _ := signedInWithAFolder(t)
	b := &aSidebar{}
	c.SetInSidebar(true)
	c.KeepSidebar(b.sidebar())
	if err := c.SignOut(); err != nil {
		t.Fatal(err)
	}
	c.KeepSidebar(b.sidebar())
	if len(b.has) != 0 || !c.Settings().InSidebar {
		t.Fatalf("%v, wanted: %v", b.has, c.Settings().InSidebar)
	}
}

// Once there is a folder to keep, KeptBox starts with the computer without being asked. Once: somebody who turns it off is not overruled.
func TestItStartsWithTheComputerByItself(t *testing.T) {
	w := newWorld(t)
	path := filepath.Join(t.TempDir(), "desktop.json")
	c, _ := desktop.Open(path)
	on, sets := false, 0
	set := func() error { on = true; sets++; return nil }
	start := func() {
		t.Helper()
		if err := c.StartByItself(set); err != nil {
			t.Fatal(err)
		}
	}
	start()
	c.SignIn(w.ctx, w.url, "alice", "correct horse battery", "")
	start()
	if on {
		t.Fatal("on with nothing to keep")
	}
	c.Choose(w.local, w.synced.ID, "Laptop")
	if err := c.StartByItself(func() error { return errors.New("read-only") }); err == nil {
		t.Fatal("no word that it failed")
	}
	start()
	if !on {
		t.Fatal("not on with a folder to keep")
	}
	on = false // by the person
	start()
	c, _ = desktop.Open(path)
	start()
	c.SignOut()
	c.SignIn(w.ctx, w.url, "alice", "correct horse battery", "")
	c.Choose(w.local, w.synced.ID, "Laptop")
	start()
	if on || sets != 1 {
		t.Fatalf("on again after it was turned off (%d)", sets)
	}
}

// Somebody who chose before there was a folder has chosen.
func TestAChoiceBeforeTheFirstFolderStands(t *testing.T) {
	_, c, _ := signedInWithAFolder(t)
	if err := c.StartChosen(); err != nil {
		t.Fatal(err)
	}
	if err := c.StartByItself(func() error { t.Error("turned on"); return nil }); err != nil {
		t.Fatal(err)
	}
}
