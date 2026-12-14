package drive_test

import (
	"os"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// K1792: what is gone from the disk while its storage is there (the rows left of a disk taken away by an
// older version) can be deleted: its rows go to the trash, and from there for good. A storage that is not
// mounted is never taken for it.
func TestWhatIsGoneFromTheDiskCanBeDeleted(t *testing.T) {
	e := setup(t)
	left := e.mkdir(e.root, "hdd8tb")
	films := e.mkdir(left, "Films")
	for _, name := range []string{"a.mkv", "b.mkv", "c.mkv"} {
		e.upload(films, name, "a film", "")
	}
	one := e.upload(e.root, "one.txt", "one", "")
	keep := e.upload(e.root, "keep.txt", "keep", "")
	if err := os.RemoveAll(e.disk("hdd8tb")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(e.disk("one.txt")); err != nil {
		t.Fatal(err)
	}
	left = e.child(e.root.ID, "hdd8tb")
	if err := e.d.Trash(e.ctx, e.user.ID, left.ID, left.Rev); err != nil {
		t.Fatalf("a folder gone from the disk: %v", err)
	}
	if _, _, err := e.d.TrashMany(e.ctx, e.user.ID, []drive.TrashItem{{ID: one.ID, Rev: one.Rev}}); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.d.ListTrash(e.ctx, e.user.ID); len(list) != 2 {
		t.Fatalf("in the trash: %d", len(list))
	}
	// Back, and away again: its rows alone.
	if _, err := e.d.Restore(e.ctx, e.user.ID, one.ID); err != nil {
		t.Fatalf("back: %v", err)
	}
	one, _ = e.d.Get(e.ctx, e.user.ID, one.ID)
	if err := e.d.Trash(e.ctx, e.user.ID, one.ID, one.Rev); err != nil {
		t.Fatal(err)
	}
	if n, err := e.d.EmptyTrash(e.ctx, e.user.ID); err != nil || n != 2 {
		t.Fatalf("%d %v", n, err)
	}
	e.settle()
	var rows int
	e.db.QueryRow(`SELECT count(*) FROM nodes WHERE owner_id = ?`, e.user.ID).Scan(&rows)
	if rows != 2 { // the root and keep.txt
		t.Fatalf("%d rows left", rows)
	}
	if e.read(keep.ID) != "keep" {
		t.Fatal("what was there was touched")
	}
}

func TestAStorageNotMountedIsNotTakenForGone(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "a.txt", "a", "")
	// The person's folder is gone: the storage is not mounted, nothing is to be deleted for it.
	if err := os.Rename(e.disk(), e.disk()+".away"); err != nil {
		t.Fatal(err)
	}
	defer os.Rename(e.disk()+".away", e.disk())
	if err := e.d.Trash(e.ctx, e.user.ID, f.ID, f.Rev); err == nil {
		t.Fatal("trashed with the storage away")
	}
	if _, err := e.d.Get(e.ctx, e.user.ID, f.ID); err != nil {
		t.Fatal("its row went")
	}
}
