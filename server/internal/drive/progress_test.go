package drive_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// A move to another disk says how far it is: every file and byte once, and nothing left at its end.
func TestAMoveAcrossDisksSaysHowFarItIs(t *testing.T) {
	e, disk, top := writableDisk(t)
	mine := e.mkdir(e.root, "Mine")
	trip := e.mkdir(mine, "Trip")
	e.upload(trip, "a.jpg", strings.Repeat("a", 5000), "")
	e.upload(trip, "b.jpg", strings.Repeat("b", 3000), "")
	note := e.upload(mine, "note.txt", "12345", "")
	trip = e.child(mine.ID, "Trip")
	p := &drive.Progress{}
	var seen []drive.ProgressNow
	e.d.SetBeforeCopyList(func() { seen = append(seen, p.Now()) })
	moved, refused, err := e.d.MoveMany(drive.WithProgress(e.ctx, p), e.user.ID, []drive.TrashItem{{ID: note.ID, Rev: note.Rev}, {ID: trip.ID, Rev: trip.Rev}}, top.ID)
	if err != nil || len(refused) > 0 || len(moved) != 2 {
		t.Fatal(moved, refused, err)
	}
	// On another disk it is a new item: which of those asked for it was is said, or nobody could tell.
	if moved[0].ID == note.ID || moved[0].Was != note.ID || moved[1].Was != trip.ID {
		t.Fatalf("was: %q %q", moved[0].Was, moved[1].Was)
	}
	if len(seen) != 1 || seen[0].Files != 3 || seen[0].Bytes != 8005 || seen[0].DoneFiles != 1 || seen[0].DoneBytes != 5 || seen[0].Name != "note.txt" {
		t.Fatalf("on the way: %+v", seen)
	}
	if n := p.Now(); n.Files != 3 || n.DoneFiles != 3 || n.Bytes != 8005 || n.DoneBytes != 8005 {
		t.Fatalf("at the end: %+v", n)
	}
	if readFile(t, filepath.Join(disk, "Trip", "b.jpg")) != strings.Repeat("b", 3000) {
		t.Fatal("not there")
	}
}

// Stopped in the middle: what has moved stays moved and is said, what was under way and what had not begun are
// where they were, whole, and no half copy is left among the files.
func TestAMoveStoppedInTheMiddle(t *testing.T) {
	e, disk, top := writableDisk(t)
	mine := e.mkdir(e.root, "Mine")
	first := e.upload(mine, "first.txt", "first", "")
	trip := e.mkdir(mine, "Trip")
	e.upload(trip, "a.jpg", "aaa", "")
	last := e.upload(mine, "last.txt", "last", "")
	trip = e.child(mine.ID, "Trip")
	ctx, stop := context.WithCancel(e.ctx)
	defer stop()
	e.d.SetBeforeCopyList(stop)
	items := []drive.TrashItem{{ID: first.ID, Rev: first.Rev}, {ID: trip.ID, Rev: trip.Rev}, {ID: last.ID, Rev: last.Rev}}
	moved, refused, err := e.d.MoveMany(ctx, e.user.ID, items, top.ID)
	if !errors.Is(err, context.Canceled) || len(refused) != 0 {
		t.Fatal(refused, err)
	}
	if len(moved) != 1 || moved[0].Name != "first.txt" || readFile(t, filepath.Join(disk, "first.txt")) != "first" {
		t.Fatalf("moved: %+v", moved)
	}
	if readFile(t, e.disk("Mine", "Trip", "a.jpg")) != "aaa" || readFile(t, e.disk("Mine", "last.txt")) != "last" {
		t.Fatal("the rest is not where it was")
	}
	if e.exists(filepath.Join(disk, "Trip")) || e.exists(filepath.Join(disk, "last.txt")) {
		t.Fatal("a half copy is left")
	}
	for _, n := range e.trashed() {
		if n.Name == "Trip" {
			t.Fatal("a half copy takes room in the trash")
		}
	}
	for _, n := range []drive.Node{trip, last} {
		if now, err := e.d.Get(e.ctx, e.user.ID, n.ID); err != nil || now.TrashedAt != nil || *now.ParentID != mine.ID {
			t.Fatalf("%s: %+v %v", n.Name, now, err)
		}
	}
}
