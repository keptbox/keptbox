package desktop_test

import (
	"database/sql"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// diskWorld is a world whose synced folder is on a disk attached to the server.
func diskWorld(t *testing.T) (*world, string) {
	t.Helper()
	roots = t.TempDir()
	t.Cleanup(func() { roots = "" })
	disk := filepath.Join(roots, "e")
	if err := os.MkdirAll(filepath.Join(disk, "Films"), 0o750); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(disk, "Films", "old.mkv"), []byte("a film"), 0o640)
	w := newWorld(t)
	if _, err := w.d.AttachDisk(w.ctx, w.user.ID, drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared,
		People: []drive.DiskPerson{{UserID: w.user.ID, Write: true}}}); err != nil {
		t.Fatal(err)
	}
	w.d.WaitDisks()
	list, err := w.d.Disks(w.ctx, w.user.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	if w.synced, err = w.d.Mkdir(w.ctx, w.user.ID, list[0].NodeID, "Laptop", false); err != nil {
		t.Fatal(err)
	}
	w.e = nil
	w.engine()
	return w, disk
}

func unplug(t *testing.T, disk string) (back func()) {
	t.Helper()
	if err := os.Rename(disk, disk+"-away"); err != nil {
		t.Fatal(err)
	}
	os.Mkdir(disk, 0o750)
	return func() { os.Remove(disk); os.Rename(disk+"-away", disk) }
}

func TestAFolderOnAnAttachedDisk(t *testing.T) {
	w, disk := diskWorld(t)
	w.write("a.txt", "one")
	w.write("sub/b.txt", "two")
	w.write("gone.txt", "three")
	w.sync()
	if b, err := os.ReadFile(filepath.Join(disk, "Laptop", "sub", "b.txt")); err != nil || string(b) != "two" {
		t.Fatalf("not on the disk: %q %v", b, err)
	}
	back := unplug(t, disk)
	w.write("a.txt", "one, changed")
	w.write("new.txt", "made meanwhile")
	os.Remove(filepath.Join(w.local, "gone.txt"))
	// Said once for the folder, not for each file in it; nothing is touched on either side.
	for range 2 {
		rep, err := w.e.Sync(w.ctx)
		if !errors.Is(err, desktop.ErrDiskAway) || len(rep.Problems) != 0 {
			t.Fatalf("away: %v %v", err, rep.Problems)
		}
	}
	if left, _ := os.ReadDir(disk); len(left) != 0 {
		t.Fatalf("made on the empty mount point: %v", left)
	}
	back()
	w.sync()
	want := map[string]string{"a.txt": "one, changed", "new.txt": "made meanwhile", "sub": "/", "sub/b.txt": "two"}
	if here, there := w.here(), w.there(); !maps.Equal(there, want) || here["sub/b.txt"] != "two" || here["a.txt"] != want["a.txt"] || here["gone.txt"] != "" {
		t.Fatalf("here %v there %v", here, there)
	}
}

// roots is where the next world's server may attach disks.
var roots string

func diskRoots() []string {
	if roots == "" {
		return nil
	}
	return []string{roots}
}

func TestAFolderOnADiskOfAnothers(t *testing.T) {
	w, _ := diskWorld(t)
	b, err := auth.New(w.db).CreateUser(w.ctx, auth.NewUser{Username: "bob", Email: "bob@example.com", Password: "correct horse battery"}, false,
		func(tx *sql.Tx, u auth.User) error { _, err := w.d.CreateRoot(w.ctx, tx, u.ID, u.Username); return err })
	if err != nil {
		t.Fatal(err)
	}
	bob := b.ID
	list, _ := w.d.ManagedDisks(w.ctx)
	if _, err := w.d.ChangeDisk(w.ctx, list[0].ID, drive.DiskSpec{People: []drive.DiskPerson{{UserID: w.user.ID, Write: true}, {UserID: bob, Write: true}}}); err != nil {
		t.Fatal(err)
	}
	w.d.WaitDisks()
	r, err := desktop.SignIn(w.ctx, w.url, "bob", "correct horse battery", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	w.r, w.e = r, nil
	w.engine()
	t.Cleanup(desktop.SetForeignFor(0))
	w.write("mine.txt", "from bob's computer")
	w.sync()
	w.upload(w.synced, "alice.txt", "from alice")
	w.sync()
	if got := w.here(); got["alice.txt"] != "from alice" || got["mine.txt"] != "from bob's computer" {
		t.Fatalf("here: %v", got)
	}
	if got := w.there(); len(got) != 2 {
		t.Fatalf("there: %v", got)
	}
	// While a listing holds, what this computer sent itself is not taken for deleted there.
	desktop.SetForeignFor(time.Hour)
	w.write("second.txt", "sent just now")
	for range 3 {
		w.sync()
	}
	if got := w.here(); got["second.txt"] != "sent just now" || w.there()["second.txt"] != "sent just now" {
		t.Fatalf("here: %v", got)
	}
}

// The window asks which disks there are, and a folder is made on the one chosen.
func TestChoosingAFolderOnADisk(t *testing.T) {
	w, disk := diskWorld(t)
	list, err := w.r.Disks(w.ctx)
	if err != nil || len(list) != 1 || list[0].Name != "Big" || !list[0].Online || !list[0].Write || list[0].Room() <= 0 {
		t.Fatalf("%+v %v", list, err)
	}
	if room, err := w.r.Room(w.ctx); err != nil || room <= 0 {
		t.Fatalf("room in My files: %d %v", room, err)
	}
	c, err := desktop.Open(filepath.Join(t.TempDir(), "KeptBox", "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	w.write("x.txt", "on the big one")
	n, err := c.Remote().Mkdir(w.ctx, list[0].NodeID, "This computer")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Choose(w.local, n.ID, "Big / This computer"); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	if b, err := os.ReadFile(filepath.Join(disk, "This computer", "x.txt")); err != nil || string(b) != "on the big one" {
		t.Fatalf("%q %v", b, err)
	}
	// The disk itself is above that folder: kept too, it leaves it out.
	all := t.TempDir()
	if err := c.Choose(all, list[0].NodeID, "Big"); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	if out := c.Settings().LeftOut[list[0].NodeID]; len(out) != 1 || out[0] != (desktop.Out{ID: n.ID, Path: "This computer"}) {
		t.Fatalf("left out: %v", out)
	}
	if has, err := os.ReadDir(all); err != nil || slices.ContainsFunc(has, func(d os.DirEntry) bool { return d.Name() == "This computer" }) {
		t.Fatalf("here twice: %v %v", has, err)
	}
	unplug(t, disk)
	c.Pass(w.ctx)
	if st := c.Status(); st.State != desktop.Trouble || st.Err != desktop.ErrDiskAway.Error() || len(st.Failures) != 0 {
		t.Fatalf("%v %q %v", st.State, st.Err, st.Failures)
	}
}

// Someone keeps all of My files, and the disk with it: a disk that goes away takes nothing from the computer.
func TestAllOfMyFilesWithADisk(t *testing.T) {
	w, disk := diskWorld(t)
	root, err := w.r.Root(w.ctx)
	if err != nil {
		t.Fatal(err)
	}
	c, err := desktop.Open(filepath.Join(t.TempDir(), "KeptBox", "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Choose(w.local, root, "My files"); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	film := filepath.Join(w.local, "Big", "Films", "old.mkv")
	if b, err := os.ReadFile(film); err != nil || string(b) != "a film" {
		t.Fatalf("%q %v %v", b, err, c.Status().Err)
	}
	back := unplug(t, disk)
	os.WriteFile(filepath.Join(w.local, "note.txt"), []byte("in My files"), 0o600)
	os.WriteFile(filepath.Join(w.local, "Big", "later.txt"), []byte("for the disk"), 0o600)
	for range 3 {
		c.Pass(w.ctx)
	}
	if b, err := os.ReadFile(film); err != nil || string(b) != "a film" {
		t.Fatalf("taken from the computer: %q %v", b, err)
	}
	if left, _ := os.ReadDir(disk); len(left) != 0 {
		t.Fatalf("made on the empty mount point: %v", left)
	}
	back()
	c.Pass(w.ctx)
	if b, err := os.ReadFile(filepath.Join(disk, "later.txt")); err != nil || string(b) != "for the disk" {
		t.Fatalf("not sent when it was back: %q %v", b, err)
	}
}
