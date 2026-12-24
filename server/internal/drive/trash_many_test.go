package drive_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// K1770: many to the trash in one go; what may not go is said and stops nothing else.
func TestTrashManyMovesAllAndSaysWhatDidNot(t *testing.T) {
	e := setup(t)
	photos := e.mkdir(e.root, "Photos")
	var items []drive.TrashItem
	for i := 0; i < 600; i++ { // more than one part
		n := e.upload(photos, fmt.Sprintf("p%03d.jpg", i), "x", "")
		items = append(items, drive.TrashItem{ID: n.ID, Rev: n.Rev})
	}
	stale := e.upload(e.root, "stale.txt", "s", "")
	trip := e.mkdir(e.root, "Trip")
	inside := e.upload(trip, "in.txt", "i", "")
	trip = e.child(e.root.ID, "Trip")
	items = append(items,
		drive.TrashItem{ID: stale.ID, Rev: stale.Rev + 5},
		drive.TrashItem{ID: e.root.ID, Rev: e.root.Rev},
		drive.TrashItem{ID: "nothing-of-that-id", Rev: 1},
		drive.TrashItem{ID: trip.ID, Rev: trip.Rev},
		drive.TrashItem{ID: inside.ID, Rev: inside.Rev}, // went with its folder just before
	)
	trashed, refused, err := e.d.TrashMany(e.ctx, e.user.ID, items)
	if err != nil {
		t.Fatal(err)
	}
	if len(trashed) != 602 {
		t.Fatalf("%d went", len(trashed))
	}
	why := map[string]error{}
	for _, r := range refused {
		why[r.ID] = r.Err
	}
	if len(refused) != 3 || !errors.Is(why[stale.ID], drive.ErrStale) || !errors.Is(why[e.root.ID], drive.ErrRoot) || !errors.Is(why["nothing-of-that-id"], drive.ErrNotFound) {
		t.Fatalf("refused: %v", refused)
	}
	// On disk too: in the trash folder, gone from where they were; the refused untouched.
	if left, _ := os.ReadDir(e.disk("Photos")); len(left) != 0 {
		t.Fatalf("%d left in Photos", len(left))
	}
	if !e.exists(filepath.Join(e.cfg.StateDir(), "trash", items[599].ID)) || !e.exists(filepath.Join(e.cfg.StateDir(), "trash", trip.ID, "in.txt")) {
		t.Fatal("not in the trash folder")
	}
	if readFile(t, e.disk("stale.txt")) != "s" {
		t.Fatal("the refused one moved")
	}
	// And they come back one by one as any trashed item.
	if _, err := e.d.Restore(e.ctx, e.user.ID, items[0].ID); err != nil {
		t.Fatal(err)
	}
	if readFile(t, e.disk("Photos", "p000.jpg")) != "x" {
		t.Fatal("not restored")
	}
}

func TestTrashManyOnADiskKeepsToItsRules(t *testing.T) {
	e, disk, top := writableDisk(t)
	a := e.upload(top, "a.txt", "a", "")
	films := e.child(top.ID, "Films")
	trashed, refused, err := e.d.TrashMany(e.ctx, e.user.ID, []drive.TrashItem{{ID: a.ID, Rev: a.Rev}, {ID: top.ID, Rev: top.Rev}, {ID: films.ID, Rev: films.Rev}})
	if err != nil {
		t.Fatal(err)
	}
	if len(trashed) != 2 || len(refused) != 1 || !errors.Is(refused[0].Err, drive.ErrDiskItself) {
		t.Fatalf("%v %v", trashed, refused)
	}
	if !e.exists(filepath.Join(disk, ".keptbox", "trash", a.ID)) || !e.exists(filepath.Join(disk, ".keptbox", "trash", films.ID, "old.mkv")) {
		t.Fatal("not in the disk's own trash")
	}
}

func TestTrashManyNeverWritesAReadOnlyDisk(t *testing.T) {
	e, disk := setupRoots(t)
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID}}})
	top := e.child(e.root.ID, "Big")
	films := e.child(top.ID, "Films")
	before := tree(t, disk)
	trashed, refused, err := e.d.TrashMany(e.ctx, e.user.ID, []drive.TrashItem{{ID: films.ID, Rev: films.Rev}})
	if err != nil || len(trashed) != 0 || len(refused) != 1 || !errors.Is(refused[0].Err, drive.ErrReadOnlyDisk) {
		t.Fatalf("%v %v %v", trashed, refused, err)
	}
	if after := tree(t, disk); after != before {
		t.Fatalf("changed:\n%s", after)
	}
}

// What another program made on the disk as another user cannot be moved. That is said of it alone: the rest
// chosen with it goes, and what stays is as it was, in the list and on the disk.
func TestTrashManyGoesOnPastWhatTheDiskDoesNotAllow(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may move everything")
	}
	e := setup(t)
	before := e.upload(e.root, "before.txt", "b", "")
	theirs := e.mkdir(e.root, "Theirs")
	song := e.upload(theirs, "song.mp3", "s", "")
	after := e.upload(e.root, "after.txt", "a", "")
	theirs = e.child(e.root.ID, "Theirs")
	// A folder moves to another only if it may be written itself: so does one of another user refuse.
	if err := os.Chmod(e.disk("Theirs"), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(e.disk("Theirs"), 0o755) })
	trashed, refused, err := e.d.TrashMany(e.ctx, e.user.ID, []drive.TrashItem{{ID: before.ID, Rev: before.Rev}, {ID: theirs.ID, Rev: theirs.Rev}, {ID: after.ID, Rev: after.Rev}})
	if err != nil {
		t.Fatal(err)
	}
	if len(trashed) != 2 || trashed[0] != before.ID || trashed[1] != after.ID {
		t.Fatalf("went: %v", trashed)
	}
	if len(refused) != 1 || refused[0].ID != theirs.ID || !errors.Is(drive.StorageError(refused[0].Err), drive.ErrDiskPermission) {
		t.Fatalf("refused: %v", refused)
	}
	if now := e.child(e.root.ID, "Theirs"); now.Rev != theirs.Rev || now.TrashedAt != nil {
		t.Fatalf("changed in the list: %+v", now)
	}
	if e.child(theirs.ID, "song.mp3").ID != song.ID || readFile(t, e.disk("Theirs", "song.mp3")) != "s" {
		t.Fatal("changed on the disk")
	}
}
