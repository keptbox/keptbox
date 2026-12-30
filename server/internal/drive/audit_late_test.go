package drive_test

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// K1787 (audit A9): a disk's access taken away, or made reading only, holds at once, not after the next scan.
func TestADisksAccessGoesAtOnce(t *testing.T) {
	e, disk := setupRoots(t)
	bob := addUser(t, e, "bob")
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared,
		People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}, {UserID: bob.ID, Write: true}}})
	top := e.child(e.root.ID, "Big")
	disks, _ := e.d.ManagedDisks(e.ctx)
	// Reading only now: no waiting for a scan.
	if _, err := e.d.ChangeDisk(e.ctx, disks[0].ID, drive.DiskSpec{People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}, {UserID: bob.ID}}}); err != nil {
		t.Fatal(err)
	}
	if _, _, rights, ok, _ := e.d.SharedScopeRole(e.ctx, bob.ID, top.ID); !ok || rights.Add || rights.Change || rights.Delete {
		t.Fatalf("still writes: %v %+v", ok, rights)
	}
	// Taken away: at once.
	if _, err := e.d.ChangeDisk(e.ctx, disks[0].ID, drive.DiskSpec{People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}}); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := e.d.SharedScope(e.ctx, bob.ID, top.ID); ok {
		t.Fatal("still a member before the scan")
	}
	e.d.WaitDisks()
}

// K1791 (audit A12): the text of a file deleted for good while it was read never reaches the index.
func TestAFileGoneMeanwhileLeavesNoTextBehind(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "secret.txt", "the words of a file deleted for good", "")
	count := func() int {
		var n int
		if err := e.db.QueryRow(`SELECT count(*) FROM content_fts`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	gone := f
	gone.ID = "no-such-node-any-more"
	if err := e.d.StoreText(e.ctx, gone, "the words of a file deleted for good"); err != nil {
		t.Fatal(err)
	}
	if got := count(); got != before {
		t.Fatalf("%d texts in the index for no file", got-before)
	}
	// Deleted for good a moment ago: its row waits for the files to go, and takes no text either.
	if _, err := e.db.Exec(`UPDATE nodes SET trashed_at = 0 WHERE id = ?`, f.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.d.StoreText(e.ctx, f, "the words of a file deleted for good"); err != nil {
		t.Fatal(err)
	}
	if got := count(); got != before {
		t.Fatalf("%d texts in the index for a file that is going", got-before)
	}
}

// K1790 (audit A15): a zip whose list of contents is too long is refused before it is read into memory,
// for unpacking and for reading an office document's words.
func TestAZipsListIsReadWithinABound(t *testing.T) {
	e := setup(t)
	var files []zipFile
	for i := 0; i < 3000; i++ {
		files = append(files, zipFile{name: fmt.Sprintf("a-long-enough-name-for-each-entry-%04d.txt", i), body: "x"})
	}
	body := makeZip(t, files...)
	z := e.upload(e.root, "many.zip", body, "")
	defer drive.SetMaxZipDirBytes(4 << 10)() // 3000 entries take some 260 KiB of list, past the bound and its 128 KiB for the end record's search
	if _, err := e.d.Extract(e.ctx, e.user.ID, z.ID, ""); !errors.Is(err, drive.ErrZipTooMany) {
		t.Fatalf("unpacked: %v", err)
	}
	if got, err := drive.DocumentText(bytes.NewReader([]byte(body)), int64(len(body)), "a-long-enough-name-for-each-entry-0001.txt"); err != nil || got != "" {
		t.Fatalf("read: %q %v", got, err)
	}
	if got := e.namesIn(e.root.ID); len(got) != 1 {
		t.Fatalf("something was unpacked: %v", got)
	}
}
