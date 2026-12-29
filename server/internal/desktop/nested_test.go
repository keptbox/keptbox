package desktop_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// nestWorld is a computer signed in, with a Desktop and Documents of its own that hold a file each.
func nestWorld(t *testing.T) (*world, *desktop.Client, []desktop.OwnFolder) {
	t.Helper()
	w := newWorld(t)
	home := t.TempDir()
	var own []desktop.OwnFolder
	for _, k := range []string{"Desktop", "Documents"} {
		p := filepath.Join(home, k)
		os.Mkdir(p, 0o755)
		os.WriteFile(filepath.Join(p, k+".txt"), []byte("mine: "+k), 0o644)
		own = append(own, desktop.OwnFolder{Kind: k, Local: p})
	}
	c, err := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	return w, c, own
}

func (w *world) passes(c *desktop.Client, n int) {
	w.t.Helper()
	for range n {
		c.Pass(w.ctx)
	}
	for _, f := range c.Status().Folders {
		if f.Err != "" || f.Review != nil {
			w.t.Fatalf("%s: %q %+v", f.Pair.Local, f.Err, f.Review)
		}
	}
	if s := c.Status(); s.Err != "" || len(s.Failures) > 0 {
		w.t.Fatalf("%q %+v", s.Err, s.Failures)
	}
}

// nothingOfIt is that only this file is here: no more of the backup than the empty folder it is in.
func (w *world) nothingOfIt(file string) {
	w.t.Helper()
	has := w.here()
	delete(has, "box backup")
	w.expect(has, file)
}

func outPaths(c *desktop.Client, id string) (all []string) {
	for _, o := range c.Settings().LeftOut[id] {
		all = append(all, o.Path)
	}
	slices.Sort(all)
	return all
}

const backedUp = "box backup box backup/Desktop box backup/Desktop/Desktop.txt box backup/Documents box backup/Documents/Documents.txt"

// Issue 9: all of "My files" is kept the same, and "Back up this computer" was refused, with no other place to choose. The backup goes
// into it, and is left out of what comes here: nothing is on the computer twice.
func TestAComputersBackupGoesIntoAFolderKeptTheSame(t *testing.T) {
	for _, way := range []string{desktop.Up, desktop.Both} {
		w, c, own := nestWorld(t)
		w.upload(w.synced, "a.txt", "a")
		if err := c.Choose(w.local, w.synced.ID, "My files"); err != nil {
			t.Fatal(err)
		}
		w.passes(c, 1)
		if err := c.KeepOwn(w.ctx, own, w.synced.ID, "My files", "box backup", way, desktop.Choice{}); err != nil {
			t.Fatalf("%s: %v", way, err)
		}
		if got := outPaths(c, w.synced.ID); !slices.Equal(got, []string{"box backup"}) {
			t.Fatalf("%s: left out %v", way, got)
		}
		w.passes(c, 3)
		w.expect(w.there(), "a.txt "+backedUp)
		w.expect(w.here(), "a.txt")
		// Taken in again, all of it would be here twice.
		var apart *desktop.KeptApartError
		if err := c.SetLeftOut(w.synced.ID, nil); !errors.As(err, &apart) || apart.Name != "Desktop" || len(c.Settings().LeftOut[w.synced.ID]) != 1 {
			t.Fatalf("%s: %v %v", way, err, c.Settings().LeftOut)
		}
		// What is not kept by itself any more stays left out: nothing comes unasked.
		for _, p := range c.Settings().Folders[1:] {
			if err := c.Forget(p.RemoteID); err != nil {
				t.Fatal(err)
			}
		}
		w.passes(c, 2)
		w.expect(w.here(), "a.txt")
		if err := c.SetLeftOut(w.synced.ID, nil); err != nil {
			t.Fatal(err)
		}
		w.passes(c, 1)
		w.expect(w.here(), "a.txt "+backedUp)
	}
}

// The other way about: the computer is backed up first, and then all of "My files" is kept the same.
func TestAFolderKeptTheSameHoldsABackup(t *testing.T) {
	w, c, own := nestWorld(t)
	w.upload(w.synced, "a.txt", "a")
	if err := c.KeepOwn(w.ctx, own, w.synced.ID, "My files", "box backup", desktop.Up, desktop.Choice{}); err != nil {
		t.Fatal(err)
	}
	w.passes(c, 1)
	if err := c.Choose(w.local, w.synced.ID, "My files"); err != nil {
		t.Fatal(err)
	}
	if got := outPaths(c, w.synced.ID); !slices.Equal(got, []string{"box backup/Desktop", "box backup/Documents"}) {
		t.Fatalf("left out %v", got)
	}
	w.passes(c, 3)
	w.expect(w.there(), "a.txt "+backedUp)
	w.nothingOfIt("a.txt")
}

// What is here already is never taken from the computer unasked: it says so, and makes nothing on the server.
func TestABackupTakesNothingFromHere(t *testing.T) {
	w, c, own := nestWorld(t)
	top := w.mkdir(w.synced, "box backup")
	w.upload(w.mkdir(top, "Desktop"), "old.txt", "from before")
	if err := c.Choose(w.local, w.synced.ID, "My files"); err != nil {
		t.Fatal(err)
	}
	w.passes(c, 1)
	var also *desktop.AlsoHereError
	err := c.KeepOwn(w.ctx, own, w.synced.ID, "My files", "box backup", desktop.Up, desktop.Choice{})
	if !errors.As(err, &also) || also.Name != "box backup" || filepath.Base(also.Local) != filepath.Base(w.local) {
		t.Fatal(err)
	}
	if len(c.Settings().Folders) != 1 || len(c.Settings().LeftOut) != 0 {
		t.Fatalf("%+v", c.Settings())
	}
	w.passes(c, 1)
	w.expect(w.here(), "box backup box backup/Desktop box backup/Desktop/old.txt")
	w.expect(w.there(), "box backup box backup/Desktop box backup/Desktop/old.txt")
	// Left out by the person, it goes on.
	if err := c.SetLeftOut(w.synced.ID, []desktop.Out{{ID: top.ID, Path: "box backup"}}); err != nil {
		t.Fatal(err)
	}
	w.passes(c, 1)
	if err := c.KeepOwn(w.ctx, own, w.synced.ID, "My files", "box backup", desktop.Up, desktop.Choice{}); err != nil {
		t.Fatal(err)
	}
	w.passes(c, 2)
	w.expect(w.here(), "")
	w.expect(w.there(), strings.Replace(backedUp, " box backup/Documents", " box backup/Desktop/old.txt box backup/Documents", 1))
}

// A folder here under that name, not on the server yet, is not hidden from the pass either.
func TestAFolderOfThatNameHereIsNotPassedOver(t *testing.T) {
	w, c, own := nestWorld(t)
	if err := c.Choose(w.local, w.synced.ID, "My files"); err != nil {
		t.Fatal(err)
	}
	w.write("box backup/new.txt", "just made")
	var also *desktop.AlsoHereError
	if err := c.KeepOwn(w.ctx, own, w.synced.ID, "My files", "box backup", desktop.Up, desktop.Choice{}); !errors.As(err, &also) {
		t.Fatal(err)
	}
	if got := w.there(); len(got) != 0 {
		t.Fatalf("made on the server, and then refused: %v", got)
	}
}

// With files on demand all of it is shown, the backup too, and nothing of it is downloaded. Turned off, it does not come here either.
func TestABackupInAFolderOnDemand(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("files on demand are on Linux")
	}
	w, c, own := nestWorld(t)
	w.upload(w.synced, "a.txt", "a")
	if err := c.ChooseMode(w.local, w.synced.ID, "My files", true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.SetOnDemand(w.synced.ID, false) })
	if err := c.KeepOwn(w.ctx, own, w.synced.ID, "My files", "box backup", desktop.Up, desktop.Choice{}); err != nil {
		t.Fatal(err)
	}
	if len(c.Settings().LeftOut) != 0 {
		t.Fatalf("%v", c.Settings().LeftOut)
	}
	w.passes(c, 3)
	w.expect(w.there(), "a.txt "+backedUp)
	if err := c.SetOnDemand(w.synced.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := outPaths(c, w.synced.ID); !slices.Equal(got, []string{"box backup/Desktop", "box backup/Documents"}) {
		t.Fatalf("left out %v", got)
	}
	w.passes(c, 3)
	w.expect(w.there(), "a.txt "+backedUp)
	w.nothingOfIt("a.txt")
	for _, f := range own {
		if _, err := os.Stat(filepath.Join(f.Local, f.Kind+".txt")); err != nil {
			t.Fatal(err)
		}
	}
}

// A backup of a big folder into "My files" holds the computer's backup too. Made to go both ways, it leaves it out, but takes no file that
// is here.
func TestABackupInABackupThatGoesBothWaysLater(t *testing.T) {
	w, c, own := nestWorld(t)
	w.write("a.txt", "a")
	if err := c.Keep(desktop.Pair{Local: w.local, RemoteID: w.synced.ID, RemotePath: "My files", Way: desktop.Up}, nil, desktop.Choice{}); err != nil {
		t.Fatal(err)
	}
	if err := c.KeepOwn(w.ctx, own, w.synced.ID, "My files", "box backup", desktop.Up, desktop.Choice{}); err != nil {
		t.Fatal(err)
	}
	w.passes(c, 2)
	w.write("box backup/Desktop/own.txt", "a file of the person's under the same name")
	var also *desktop.AlsoHereError
	if err := c.SetWay(w.synced.ID, desktop.Both); !errors.As(err, &also) || c.Settings().Folders[0].Way != desktop.Up {
		t.Fatal(err)
	}
	os.RemoveAll(filepath.Join(w.local, "box backup"))
	if err := c.SetWay(w.synced.ID, desktop.Both); err != nil {
		t.Fatal(err)
	}
	if got := outPaths(c, w.synced.ID); !slices.Equal(got, []string{"box backup/Desktop", "box backup/Documents"}) {
		t.Fatalf("left out %v", got)
	}
	w.passes(c, 2)
	w.expect(w.there(), "a.txt "+backedUp)
}

// The same folder of the server's twice is refused as ever, and one in the other here too.
func TestOneFolderIsNotKeptTwice(t *testing.T) {
	w, c, _ := nestWorld(t)
	in := w.mkdir(w.synced, "In")
	if err := c.Choose(w.local, w.synced.ID, "My files"); err != nil {
		t.Fatal(err)
	}
	if err := c.Choose(t.TempDir(), w.synced.ID, "My files"); !errors.Is(err, desktop.ErrOverlapThere) {
		t.Fatal(err)
	}
	sub := filepath.Join(w.local, "sub")
	os.Mkdir(sub, 0o755)
	if err := c.Choose(sub, in.ID, "In"); !errors.Is(err, desktop.ErrOverlapHere) {
		t.Fatal(err)
	}
}
