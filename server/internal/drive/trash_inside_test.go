package drive_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func names(ns []drive.Node) []string {
	var out []string
	for _, n := range ns {
		out = append(out, n.Name)
	}
	return out
}

// K815: what is inside a folder in the trash is seen, found and brought back one by one, to its place.
func TestBringBackFromInsideATrashedFolder(t *testing.T) {
	e := setup(t)
	trip := e.mkdir(e.root, "Trip")
	day := e.mkdir(trip, "Day one")
	sea := e.upload(day, "sea.jpg", "SEA", "fail")
	sun := e.upload(day, "sun.jpg", "SUN", "fail")
	note := e.upload(trip, "note.txt", "NOTE", "fail")
	trip, _ = e.d.Get(e.ctx, e.user.ID, trip.ID)
	if err := e.d.Trash(e.ctx, e.user.ID, trip.ID, trip.Rev); err != nil {
		t.Fatal(err)
	}
	// Seen and found inside.
	in, err := e.d.ListInTrash(e.ctx, e.user.ID, day.ID)
	if err != nil || !slices.Equal(names(in), []string{"sea.jpg", "sun.jpg"}) {
		t.Fatalf("inside: %v %v", names(in), err)
	}
	found, err := e.d.SearchTrash(e.ctx, e.user.ID, "SUN", 50)
	if err != nil || !slices.Equal(names(found), []string{"sun.jpg"}) {
		t.Fatalf("found: %v %v", names(found), err)
	}
	// One back: Trip and Day one made again where they were, the file in them, the rest still in the trash.
	back, err := e.d.Restore(e.ctx, e.user.ID, sea.ID)
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, e.disk("Trip", "Day one", "sea.jpg")) != "SEA" || back.Name != "sea.jpg" {
		t.Fatalf("back: %+v", back)
	}
	if got, _ := e.d.ListTrash(e.ctx, e.user.ID); len(got) != 1 || got[0].ID != trip.ID {
		t.Fatalf("the trashed folder stays in the trash: %v", names(got))
	}
	if in, _ := e.d.ListInTrash(e.ctx, e.user.ID, day.ID); !slices.Equal(names(in), []string{"sun.jpg"}) {
		t.Fatalf("left inside: %v", names(in))
	}
	if readFile(t, filepath.Join(e.cfg.StateDir(), "trash", trip.ID, "Day one", "sun.jpg")) != "SUN" {
		t.Fatal("the rest must stay on disk in the trash")
	}
	// A second meets the first in the same made-again folders, not in new ones.
	if _, err := e.d.Restore(e.ctx, e.user.ID, sun.ID); err != nil {
		t.Fatal(err)
	}
	if readFile(t, e.disk("Trip", "Day one", "sun.jpg")) != "SUN" {
		t.Fatal("the second went elsewhere")
	}
	live, _ := e.d.List(e.ctx, e.user.ID, e.root.ID)
	if !slices.Equal(names(live), []string{"Trip"}) {
		t.Fatalf("My files: %v", names(live))
	}
	// A file where a folder must be made: the folder takes the next free name.
	madeTrip, _ := e.d.List(e.ctx, e.user.ID, e.root.ID)
	tripNow := madeTrip[0]
	if err := e.d.Trash(e.ctx, e.user.ID, tripNow.ID, tripNow.Rev); err != nil { // the made-again Trip, out of the way
		t.Fatal(err)
	}
	e.upload(e.root, "Trip", "a file named Trip", "fail")
	noteBack, err := e.d.Restore(e.ctx, e.user.ID, note.ID)
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, e.disk("Trip (2)", "note.txt")) != "NOTE" {
		t.Fatal("note.txt is not in Trip (2)")
	}
	// Live, or not in the trash at all: not this way.
	if _, err := e.d.Restore(e.ctx, e.user.ID, noteBack.ID); !errors.Is(err, drive.ErrNotInTrash) {
		t.Fatalf("a live file: %v", err)
	}
	if _, err := e.d.ListInTrash(e.ctx, e.user.ID, e.root.ID); !errors.Is(err, drive.ErrNotInTrash) {
		t.Fatalf("a live folder listed as trash: %v", err)
	}
}

// Where the trashed folder was is gone too: what comes back goes to My files, its folder with it.
func TestBringBackWhenItsPlaceIsGone(t *testing.T) {
	e := setup(t)
	outer := e.mkdir(e.root, "Outer")
	inner := e.mkdir(outer, "Inner")
	f := e.upload(inner, "f.txt", "F", "fail")
	inner, _ = e.d.Get(e.ctx, e.user.ID, inner.ID)
	if err := e.d.Trash(e.ctx, e.user.ID, inner.ID, inner.Rev); err != nil {
		t.Fatal(err)
	}
	outer, _ = e.d.Get(e.ctx, e.user.ID, outer.ID)
	if err := e.d.Trash(e.ctx, e.user.ID, outer.ID, outer.Rev); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.Restore(e.ctx, e.user.ID, f.ID); err != nil {
		t.Fatal(err)
	}
	if readFile(t, e.disk("Inner", "f.txt")) != "F" {
		t.Fatal("not in My files/Inner")
	}
}

// Nothing changes if the file cannot be moved on disk: no folders made, the database as it was.
func TestBringBackChangesNothingWhenTheDiskRefuses(t *testing.T) {
	e := setup(t)
	box := e.mkdir(e.root, "Box")
	inside := e.mkdir(box, "Inside")
	f := e.upload(inside, "gone.txt", "G", "fail")
	box, _ = e.d.Get(e.ctx, e.user.ID, box.ID)
	if err := e.d.Trash(e.ctx, e.user.ID, box.ID, box.Rev); err != nil {
		t.Fatal(err)
	}
	// Taken from the disk behind KeptBox's back: the move has nothing to move.
	if err := os.Remove(filepath.Join(e.cfg.StateDir(), "trash", box.ID, "Inside", "gone.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.Restore(e.ctx, e.user.ID, f.ID); err == nil {
		t.Fatal("brought back a file that is not on disk")
	}
	if live, _ := e.d.List(e.ctx, e.user.ID, e.root.ID); len(live) != 0 {
		t.Fatalf("folders made for nothing: %v", names(live))
	}
	if _, err := os.Stat(e.disk("Box")); !os.IsNotExist(err) {
		t.Fatal("a folder left on disk")
	}
	if in, _ := e.d.ListInTrash(e.ctx, e.user.ID, inside.ID); !slices.Equal(names(in), []string{"gone.txt"}) {
		t.Fatalf("the database moved it anyway: %v", names(in))
	}
}

// Someone else's trash is not mine to look into, search or bring back from.
func TestSomeoneElsesTrashStaysTheirs(t *testing.T) {
	e := setup(t)
	box := e.mkdir(e.root, "Box")
	f := e.upload(box, "mine.txt", "M", "fail")
	box, _ = e.d.Get(e.ctx, e.user.ID, box.ID)
	if err := e.d.Trash(e.ctx, e.user.ID, box.ID, box.Rev); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.ListInTrash(e.ctx, "someone-else", box.ID); !errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("listed: %v", err)
	}
	if _, err := e.d.Restore(e.ctx, "someone-else", f.ID); !errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("brought back: %v", err)
	}
	if got, _ := e.d.SearchTrash(e.ctx, "someone-else", "mine", 50); len(got) != 0 {
		t.Fatalf("found: %v", names(got))
	}
}

// K902: a listing never waits long for folder sizes: out of time, a folder says SizeLater, and the sizes
// are there a moment later from FolderSizes.
func TestFolderSizesWithinABudget(t *testing.T) {
	e := setup(t)
	box := e.mkdir(e.root, "Box")
	e.upload(box, "a.txt", "12345", "fail")
	list, _ := e.d.List(e.ctx, e.user.ID, e.root.ID)
	late, err := e.d.WithFolderSizesIn(e.ctx, e.user.ID, slices.Clone(list), time.Nanosecond)
	e.d.WaitSizes() // the work it left to the background lands in the cache
	if err != nil || late[0].Size != drive.SizeLater {
		t.Fatalf("out of time: %+v %v", late[0], err)
	}
	sizes, err := e.d.FolderSizes(e.ctx, e.user.ID, []string{box.ID})
	if err != nil || sizes[box.ID] != 5 {
		t.Fatalf("later: %v %v", sizes, err)
	}
	inTime, err := e.d.WithFolderSizesIn(e.ctx, e.user.ID, slices.Clone(list), time.Second)
	if err != nil || inTime[0].Size != 5 {
		t.Fatalf("in time: %+v %v", inTime[0], err)
	}
}

// The size a folder had before the last change is said meanwhile, marked as old: not a list of folders
// without sizes at every visit while files come in all day.
func TestFolderSizesOfBeforeWhileTheyAreWorkedOut(t *testing.T) {
	e := setup(t)
	box := e.mkdir(e.root, "Box")
	e.upload(box, "a.txt", "12345", "fail")
	list, _ := e.d.List(e.ctx, e.user.ID, e.root.ID)
	if now, err := e.d.WithFolderSizesIn(e.ctx, e.user.ID, slices.Clone(list), time.Minute); err != nil || now[0].Size != 5 || now[0].SizeOld {
		t.Fatalf("in time: %+v %v", now[0], err)
	}
	e.upload(box, "b.txt", "123", "fail")
	fresh := e.mkdir(e.root, "Fresh")
	list, _ = e.d.List(e.ctx, e.user.ID, e.root.ID)
	late, err := e.d.WithFolderSizesIn(e.ctx, e.user.ID, slices.Clone(list), time.Nanosecond)
	e.d.WaitSizes()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range late {
		if n.ID == box.ID && (n.Size != 5 || !n.SizeOld) {
			t.Errorf("a size known before: %+v", n)
		}
		if n.ID == fresh.ID && (n.Size != drive.SizeLater || n.SizeOld) {
			t.Errorf("never worked out: %+v", n)
		}
	}
	if now, err := e.d.WithFolderSizesIn(e.ctx, e.user.ID, slices.Clone(list), time.Minute); err != nil || now[0].Size != 8 || now[0].SizeOld {
		t.Fatalf("worked out again: %+v %v", now[0], err)
	}
}
