//go:build unix

package desktop_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// K1805: a rename on either side is followed, the file keeping who it is: no upload again, nothing in a
// trash, its versions kept.

func inodeOf(t *testing.T, p string) uint64 {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Sys().(*syscall.Stat_t).Ino
}

func TestARenameHereMovesTheFileThere(t *testing.T) {
	w := newWorld(t)
	w.write("draft.txt", "words")
	w.write("Box/a.txt", "a")
	w.write("Box/Inner/b.txt", "b")
	w.write("Other/.keep", "")
	w.sync()
	draft := findChild(w, w.synced.ID, "draft.txt")
	box := findChild(w, w.synced.ID, "Box")
	os.Rename(filepath.Join(w.local, "draft.txt"), filepath.Join(w.local, "final.txt"))
	os.Rename(filepath.Join(w.local, "Box"), filepath.Join(w.local, "Other", "Crate"))
	rep := w.sync()
	if rep.Moved != 2 || rep.Uploaded != 0 || rep.TrashedThere != 0 || !hasEvent(rep, desktop.Event{What: desktop.Renamed, Path: "draft.txt", To: "final.txt"}) {
		t.Fatalf("%+v", rep)
	}
	w.same()
	if n := findChild(w, w.synced.ID, "final.txt"); n.ID != draft.ID {
		t.Fatal("the file is a new one, not the same")
	}
	other := findChild(w, w.synced.ID, "Other")
	if n := findChild(w, other.ID, "Crate"); n.ID != box.ID {
		t.Fatal("the folder is a new one, not the same")
	}
	if trash, _ := w.d.ListTrash(w.ctx, w.user.ID); len(trash) != 0 {
		t.Fatalf("in the trash: %d", len(trash))
	}
	// Renamed and changed: moved, then its change sent, the same file with an older version.
	os.Rename(filepath.Join(w.local, "final.txt"), filepath.Join(w.local, "final v2.txt"))
	w.write("final v2.txt", "more words")
	rep = w.sync()
	if rep.Moved != 1 || rep.Uploaded != 1 {
		t.Fatalf("%+v", rep)
	}
	w.same()
	if n := findChild(w, w.synced.ID, "final v2.txt"); n.ID != draft.ID {
		t.Fatal("not the same file")
	} else if vs, _ := w.d.Versions(w.ctx, w.user.ID, n.ID); len(vs) != 1 {
		t.Fatalf("versions: %d", len(vs))
	}
}

func TestARenameThereMovesTheFileHere(t *testing.T) {
	w := newWorld(t)
	w.write("photo.jpg", "a photo")
	w.write("Trip/day1.jpg", "day one")
	w.sync()
	before, beforeTrip := inodeOf(t, filepath.Join(w.local, "photo.jpg")), inodeOf(t, filepath.Join(w.local, "Trip"))
	p := findChild(w, w.synced.ID, "photo.jpg")
	name := "beach.jpg"
	if _, err := w.d.Update(w.ctx, w.user.ID, p.ID, p.Rev, drive.Change{Name: &name}); err != nil {
		t.Fatal(err)
	}
	albums, _ := w.d.Mkdir(w.ctx, w.user.ID, w.synced.ID, "Albums", false)
	trip := findChild(w, w.synced.ID, "Trip")
	if _, err := w.d.Update(w.ctx, w.user.ID, trip.ID, trip.Rev, drive.Change{ParentID: &albums.ID}); err != nil {
		t.Fatal(err)
	}
	rep := w.sync()
	if rep.Moved != 2 || rep.Downloaded != 0 || rep.TrashedHere != 0 || !hasEvent(rep, desktop.Event{What: desktop.Renamed, Path: "photo.jpg", To: "beach.jpg"}) ||
		!hasEvent(rep, desktop.Event{What: desktop.Renamed, Path: "Trip", To: "Albums/Trip", Dir: true}) {
		t.Fatalf("%+v", rep)
	}
	w.same()
	if inodeOf(t, filepath.Join(w.local, "beach.jpg")) != before || inodeOf(t, filepath.Join(w.local, "Albums", "Trip")) != beforeTrip {
		t.Fatal("brought again rather than moved")
	}
}

// A rename here while the file changed there: no move against a change; both kept by the pass.
func TestARenameAgainstAChangeKeepsBoth(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "one")
	w.sync()
	os.Rename(filepath.Join(w.local, "a.txt"), filepath.Join(w.local, "b.txt"))
	w.upload(w.synced, "a.txt", "changed there")
	w.sync()
	w.same()
	h := w.here()
	if h["a.txt"] != "changed there" || h["b.txt"] != "one" {
		t.Fatalf("%v", h)
	}
}

// Renamed there and changed there: moved here, then its change brought.
func TestARenameAndAChangeThereBothCome(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "one")
	w.sync()
	a := findChild(w, w.synced.ID, "a.txt")
	name := "b.txt"
	n, err := w.d.Update(w.ctx, w.user.ID, a.ID, a.Rev, drive.Change{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	_ = n
	w.upload(w.synced, "b.txt", "two")
	rep := w.sync()
	if rep.Moved != 1 || rep.Downloaded != 1 {
		t.Fatalf("%+v", rep)
	}
	w.same()
	if h := w.here(); h["b.txt"] != "two" {
		t.Fatalf("%v", h)
	}
}

// Renamed there while changed here: it follows the rename, and the change goes there.
func TestARenameThereFollowsAChangeHere(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "one")
	w.sync()
	a := findChild(w, w.synced.ID, "a.txt")
	name := "b.txt"
	if _, err := w.d.Update(w.ctx, w.user.ID, a.ID, a.Rev, drive.Change{Name: &name}); err != nil {
		t.Fatal(err)
	}
	w.write("a.txt", "two, here")
	rep := w.sync()
	if rep.Moved != 1 || rep.Uploaded != 1 || rep.Conflicts != 0 {
		t.Fatalf("%+v", rep)
	}
	w.same()
	if n := findChild(w, w.synced.ID, "b.txt"); n.ID != a.ID {
		t.Fatal("not the same file")
	}
}
