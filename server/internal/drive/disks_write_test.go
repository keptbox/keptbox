package drive_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// Disks of their own (ADR 0044): written to, with their own trash, refused while away, a limit each.

// setupRoots is setup with a folder where disks may be chosen, holding one disk with a file on it.
func setupRoots(t *testing.T) (*env, string) { t.Helper(); return setupRootsData(t, "") }

// setupRootsData is setupRoots with the data folder at data inside the disk, as on a server whose one big
// disk holds KeptBox's data and an archive beside it; "" is a folder of its own.
func setupRootsData(t *testing.T, data string) (*env, string) {
	t.Helper()
	return setupRootsFast(t, data, "")
}

// setupRootsFast is setupRootsData with the database in a fast folder at fast inside the disk; "" is none.
func setupRootsFast(t *testing.T, data, fast string) (*env, string) {
	t.Helper()
	ctx := context.Background()
	roots := t.TempDir()
	disk := filepath.Join(roots, "e")
	if err := os.MkdirAll(filepath.Join(disk, "Films"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(disk, "Films", "old.mkv"), []byte("a film put there by Windows"), 0o640); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DataDir: t.TempDir(), DiskRoots: []string{roots}}
	if data != "" {
		cfg.DataDir = filepath.Join(disk, data)
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if fast != "" {
		if err := os.MkdirAll(filepath.Join(disk, fast), 0o750); err != nil {
			t.Fatal(err)
		}
		inFastFolder(t, &cfg, filepath.Join(disk, fast))
	}
	fastApart(t, &cfg)
	database := dbtest.Open(t, cfg.DBPath())
	if _, err := migrate.Run(ctx, database, migrate.Embedded(), cfg.BackupDir()); err != nil {
		t.Fatal(err)
	}
	d := drive.New(database, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	u, err := auth.New(database).Setup(ctx, auth.NewUser{Username: "alice", Email: "alice@example.com", Password: "correct horse battery"},
		func(tx *sql.Tx, u auth.User) error { _, err := d.CreateRoot(ctx, tx, u.ID, u.Username); return err })
	if err != nil {
		t.Fatal(err)
	}
	root, err := d.Root(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	return &env{t: t, cfg: cfg, db: database, d: d, user: u, root: root, ctx: ctx}, disk
}

func (e *env) attach(spec drive.DiskSpec) drive.ManagedDisk {
	e.t.Helper()
	m, err := e.d.AttachDisk(e.ctx, e.user.ID, spec)
	if err != nil {
		e.t.Fatal(err)
	}
	e.d.WaitDisks()
	return m
}

func i64(n int64) *int64 { return &n }

// A disk alice writes to, shared layout, her alone.
func writableDisk(t *testing.T) (*env, string, drive.Node) {
	t.Helper()
	e, disk := setupRoots(t)
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
	return e, disk, e.child(e.root.ID, "Big")
}

func TestUploadsToADiskWaitOnItAndCountForTheirSender(t *testing.T) {
	e, disk, top := writableDisk(t)
	films := e.child(top.ID, "Films")
	u, err := e.d.CreateUpload(e.ctx, e.user.ID, films.ID, "new.mkv", 5, "")
	if err != nil {
		t.Fatal(err)
	}
	// It waits on the disk itself, so that the last step is a rename there and never a copy.
	if _, err := os.Stat(filepath.Join(disk, ".keptbox", "uploads", u.ID)); err != nil {
		t.Fatalf("not waiting on the disk: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.cfg.StateDir(), "uploads", u.ID)); err == nil {
		t.Fatal("waiting in the data folder")
	}
	if _, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader("hello")); err != nil || n == nil {
		t.Fatalf("%v %v", n, err)
	}
	if got := readFile(t, filepath.Join(disk, "Films", "new.mkv")); got != "hello" {
		t.Fatalf("on the disk: %q", got)
	}
	var by string
	if err := e.db.QueryRow(`SELECT added_by FROM nodes WHERE name = 'new.mkv'`).Scan(&by); err != nil || by != e.user.ID {
		t.Fatalf("added by %q %v", by, err)
	}
	// What Windows put there counts for nobody; KeptBox's own folder is never listed.
	e.scan()
	var none int
	e.db.QueryRow(`SELECT count(*) FROM nodes WHERE name = 'old.mkv' AND added_by IS NOT NULL`).Scan(&none)
	if none != 0 {
		t.Fatal("a file put there outside KeptBox counts for someone")
	}
	if slices.Contains(e.namesIn(top.ID), ".keptbox") {
		t.Fatal("KeptBox's own folder is listed")
	}
	// Files on a disk are not hashed in the background: a big disk would be read whole.
	var unhashed int
	e.db.QueryRow(`SELECT count(*) FROM nodes WHERE name = 'old.mkv' AND content_hash IS NULL AND unhashed = 1`).Scan(&unhashed)
	if unhashed != 1 {
		t.Fatal("the disk's own file was hashed, or not marked")
	}
}

func TestTheTrashOfADiskIsOnTheDisk(t *testing.T) {
	e, disk, top := writableDisk(t)
	films := e.child(top.ID, "Films")
	old := e.child(films.ID, "old.mkv")
	if err := e.d.Trash(e.ctx, e.user.ID, old.ID, old.Rev); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(disk, ".keptbox", "trash", old.ID)); got != "a film put there by Windows" {
		t.Fatalf("not in the disk's trash: %q", got)
	}
	if _, err := os.Stat(filepath.Join(e.cfg.StateDir(), "trash", old.ID)); err == nil {
		t.Fatal("copied to the data folder's trash")
	}
	// Back to its folder, then a folder to the trash, its parent gone, back to the disk's top.
	if _, err := e.d.Restore(e.ctx, e.user.ID, old.ID); err != nil {
		t.Fatal(err)
	}
	if !e.exists(filepath.Join(disk, "Films", "old.mkv")) {
		t.Fatal("not restored")
	}
	films = e.child(top.ID, "Films")
	if err := e.d.Trash(e.ctx, e.user.ID, films.ID, films.Rev); err != nil {
		t.Fatal(err)
	}
	if !e.exists(filepath.Join(disk, ".keptbox", "trash", films.ID, "old.mkv")) {
		t.Fatal("the folder is not in the disk's trash")
	}
	if err := e.purge(films.ID); err != nil {
		t.Fatal(err)
	}
	if e.exists(filepath.Join(disk, ".keptbox", "trash", films.ID)) {
		t.Fatal("emptying left it on the disk")
	}
}

func (e *env) exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func TestAReplacedFileOnADiskGoesToItsTrash(t *testing.T) {
	e, disk, top := writableDisk(t)
	films := e.child(top.ID, "Films")
	e.upload(films, "old.mkv", "new content", "replace")
	if got := readFile(t, filepath.Join(disk, "Films", "old.mkv")); got != "new content" {
		t.Fatalf("not replaced: %q", got)
	}
	var id string
	if err := e.db.QueryRow(`SELECT id FROM nodes WHERE name = 'old.mkv' AND trashed_at IS NOT NULL`).Scan(&id); err != nil {
		t.Fatalf("the old one is not in the trash: %v", err)
	}
	if got := readFile(t, filepath.Join(disk, ".keptbox", "trash", id)); got != "a film put there by Windows" {
		t.Fatalf("the old one: %q", got)
	}
	var versions int
	e.db.QueryRow(`SELECT count(*) FROM node_versions`).Scan(&versions)
	if versions != 0 {
		t.Fatal("a version was kept of a disk's file")
	}
	// It comes back under a free name beside the new one.
	if _, err := e.d.Restore(e.ctx, e.user.ID, id); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(disk, "Films", "old (2).mkv")); got != "a film put there by Windows" {
		t.Fatalf("restored: %q", got)
	}
}

func TestADiskThatIsAwayRefusesChanges(t *testing.T) {
	e, disk, top := writableDisk(t)
	films := e.child(top.ID, "Films")
	old := e.child(films.ID, "old.mkv")
	// Unplugged: the mount point stays, empty.
	if err := os.Rename(disk, disk+"-away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(disk, 0o750); err != nil {
		t.Fatal(err)
	}
	_, err := e.d.CreateUpload(e.ctx, e.user.ID, films.ID, "x.txt", 1, "")
	mustErr(t, err, drive.ErrDiskAway)
	mustErr(t, e.d.Trash(e.ctx, e.user.ID, old.ID, old.Rev), drive.ErrDiskAway)
	_, err = e.d.Mkdir(e.ctx, e.user.ID, top.ID, "New", false)
	mustErr(t, err, drive.ErrDiskAway)
	if e.child(films.ID, "old.mkv").ID != old.ID {
		t.Fatal("the database changed")
	}
	// Nothing is made on the empty mount point: KeptBox's own folder there would be written on the
	// system disk, and would make the disk look as if it were there.
	if entries, _ := os.ReadDir(disk); len(entries) != 0 {
		t.Fatalf("made on the mount point: %v", entries)
	}
	// A .keptbox left on the mount point from before does not make it look there either.
	if err := os.MkdirAll(filepath.Join(disk, ".keptbox", "trash"), 0o750); err != nil {
		t.Fatal(err)
	}
	_, err = e.d.Mkdir(e.ctx, e.user.ID, top.ID, "New", false)
	mustErr(t, err, drive.ErrDiskAway)
}

func TestTheDiskItselfIsNotRenamedMovedOrDeleted(t *testing.T) {
	e, _, top := writableDisk(t)
	mine := e.mkdir(e.root, "Mine")
	mustErr(t, e.d.Trash(e.ctx, e.user.ID, top.ID, top.Rev), drive.ErrDiskItself)
	_, err := e.d.Update(e.ctx, e.user.ID, top.ID, top.Rev, drive.Change{Name: ptr("Other")})
	mustErr(t, err, drive.ErrDiskItself)
	_, err = e.d.Update(e.ctx, e.user.ID, top.ID, top.Rev, drive.Change{ParentID: ptr(mine.ID)})
	mustErr(t, err, drive.ErrDiskItself)
	// Inside it, everything is as anywhere.
	n := e.mkdir(top, "Holiday")
	if _, err := e.d.Update(e.ctx, e.user.ID, n.ID, n.Rev, drive.Change{Name: ptr("Holidays")}); err != nil {
		t.Fatal(err)
	}
}

func TestALimitOnADisk(t *testing.T) {
	e, disk := setupRoots(t)
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, Limit: i64(10),
		People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
	top := e.child(e.root.ID, "Big")
	e.upload(top, "a.txt", "12345", "")
	_, err := e.d.CreateUpload(e.ctx, e.user.ID, top.ID, "b.txt", 6, "")
	mustErr(t, err, drive.ErrDiskLimit)
	// The person's own limit is above the disk's.
	disks, err := e.d.ManagedDisks(e.ctx)
	if err != nil || len(disks) != 1 {
		t.Fatal(disks, err)
	}
	if disks[0].People[0].Used != 5 {
		t.Fatalf("used %d", disks[0].People[0].Used)
	}
	if _, err := e.d.ChangeDisk(e.ctx, disks[0].ID, drive.DiskSpec{Limit: i64(10),
		People: []drive.DiskPerson{{UserID: e.user.ID, Write: true, Limit: i64(100)}}}); err != nil {
		t.Fatal(err)
	}
	e.d.WaitDisks()
	e.upload(top, "b.txt", "123456", "")
	// KeptBox's own quota does not count a disk.
	if _, err := e.db.Exec(`UPDATE users SET quota_bytes = 1`); err != nil {
		t.Fatal(err)
	}
	e.upload(top, "c.txt", "123", "")
}

func TestAReadOnlyDiskIsStillNeverWritten(t *testing.T) {
	e, disk := setupRoots(t)
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID}}})
	top := e.child(e.root.ID, "Big")
	before := tree(t, disk)
	_, err := e.d.CreateUpload(e.ctx, e.user.ID, top.ID, "x.txt", 1, "")
	mustErr(t, err, drive.ErrReadOnlyDisk)
	_, err = e.d.Mkdir(e.ctx, e.user.ID, top.ID, "New", false)
	mustErr(t, err, drive.ErrReadOnlyDisk)
	films := e.child(top.ID, "Films")
	mustErr(t, e.d.Trash(e.ctx, e.user.ID, films.ID, films.Rev), drive.ErrReadOnlyDisk)
	if after := tree(t, disk); after != before {
		t.Fatalf("changed:\n%s", after)
	}
}

func TestAFolderEach(t *testing.T) {
	e, disk := setupRoots(t)
	bob := addUser(t, e, "bob")
	e.attach(drive.DiskSpec{Name: "Room", Path: disk, Layout: drive.LayoutEach, People: []drive.DiskPerson{
		{UserID: e.user.ID, Write: true}, {UserID: bob.ID, Write: true}}})
	mine := e.child(e.root.ID, "Room")
	e.upload(mine, "alice.txt", "hers", "")
	if got := readFile(t, filepath.Join(disk, "KeptBox", "alice", "alice.txt")); got != "hers" {
		t.Fatalf("%q", got)
	}
	// Bob sees his own folder only: neither hers nor what was on the disk before.
	bobRoot, err := e.d.Root(e.ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	items, err := e.d.List(e.ctx, bob.ID, bobRoot.ID)
	if err != nil {
		t.Fatal(err)
	}
	var his drive.Node
	for _, n := range items {
		if n.Name == "Room" {
			his = n
		}
	}
	if his.ID == "" || his.ID == mine.ID {
		t.Fatalf("bob's folder: %+v", his)
	}
	inside, err := e.d.List(e.ctx, bob.ID, his.ID)
	if err != nil || len(inside) != 0 {
		t.Fatalf("bob sees %v %v", inside, err)
	}
	// Taking bob away leaves his folder on the disk.
	disks, _ := e.d.ManagedDisks(e.ctx)
	if _, err := e.d.ChangeDisk(e.ctx, disks[0].ID, drive.DiskSpec{People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}}); err != nil {
		t.Fatal(err)
	}
	e.d.WaitDisks()
	if !e.exists(filepath.Join(disk, "KeptBox", "bob")) {
		t.Fatal("bob's folder went")
	}
	if list, _ := e.d.Disks(e.ctx, bob.ID); len(list) != 0 {
		t.Fatalf("bob still reaches it: %v", list)
	}
}

func TestASharedDiskIsReachedAsAMember(t *testing.T) {
	e, disk := setupRoots(t)
	bob := addUser(t, e, "bob")
	carol := addUser(t, e, "carol")
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{
		{UserID: e.user.ID}, {UserID: bob.ID}, {UserID: carol.ID, Write: true}}})
	top := e.child(e.root.ID, "Big")
	_, _, rights, ok, err := e.d.SharedScopeRole(e.ctx, bob.ID, top.ID)
	if err != nil || !ok || rights.Add || rights.Delete || rights.Change {
		t.Fatalf("bob reads only: %v %v %v", rights, ok, err)
	}
	_, _, rights, ok, _ = e.d.SharedScopeRole(e.ctx, carol.ID, top.ID)
	if !ok || !rights.Add || !rights.Delete || !rights.Change {
		t.Fatalf("carol writes: %v", rights)
	}
	// Alice, whose files it is in, writes since someone does.
	if list, _ := e.d.Disks(e.ctx, e.user.ID); len(list) != 1 || !list[0].Write {
		t.Fatalf("alice: %+v", list)
	}
	list, err := e.d.Disks(e.ctx, bob.ID)
	if err != nil || len(list) != 1 || list[0].Owner != "alice" || list[0].Write || list[0].NodeID != top.ID {
		t.Fatalf("bob's disks: %+v %v", list, err)
	}
	// It is a disk to them, not a folder shared with them.
	if shared, _ := e.d.SharedFolders(e.ctx, bob.ID); len(shared) != 0 {
		t.Fatalf("listed as shared: %v", shared)
	}
	// Taken away from bob, and then from everyone: the disk is left as it was.
	disks, _ := e.d.ManagedDisks(e.ctx)
	if _, err := e.d.ChangeDisk(e.ctx, disks[0].ID, drive.DiskSpec{People: []drive.DiskPerson{{UserID: e.user.ID}, {UserID: carol.ID, Write: true}}}); err != nil {
		t.Fatal(err)
	}
	e.d.WaitDisks()
	if _, _, ok, _ := e.d.SharedScope(e.ctx, bob.ID, top.ID); ok {
		t.Fatal("bob still a member")
	}
	before := tree(t, disk)
	if err := e.d.RemoveDisk(e.ctx, disks[0].ID); err != nil {
		t.Fatal(err)
	}
	e.d.WaitDisks()
	if _, _, ok, _ := e.d.SharedScope(e.ctx, carol.ID, top.ID); ok {
		t.Fatal("carol still a member")
	}
	if after := tree(t, disk); after != before {
		t.Fatal("removing the disk changed it")
	}
	if list, _ := e.d.Disks(e.ctx, e.user.ID); len(list) != 0 {
		t.Fatalf("still there: %v", list)
	}
}

func TestANewDiskStaysOutOfPhotos(t *testing.T) {
	e, disk := setupRoots(t)
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID}}})
	left, err := e.d.TypeExclusions(e.ctx, e.user.ID, drive.CategoryMedia)
	if err != nil || len(left) != 1 || left[0].Name != "Big" {
		t.Fatalf("%v %v", left, err)
	}
	// The apps see it, and the person can show it again: their own choice, not only the administrator's.
	if list, _ := e.d.Disks(e.ctx, e.user.ID); len(list) != 1 || list[0].Photos {
		t.Fatalf("said to show: %+v", list)
	}
	if _, err := e.d.SetTypeExclusions(e.ctx, e.user.ID, drive.CategoryMedia, nil); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.d.Disks(e.ctx, e.user.ID); !list[0].Photos {
		t.Fatalf("still said hidden: %+v", list)
	}
	other := filepath.Join(filepath.Dir(disk), "f")
	os.MkdirAll(other, 0o750)
	os.WriteFile(filepath.Join(other, "p.jpg"), []byte("x"), 0o640)
	e.attach(drive.DiskSpec{Name: "Pictures", Path: other, Layout: drive.LayoutShared, InPhotos: true, People: []drive.DiskPerson{{UserID: e.user.ID}}})
	if left, _ := e.d.TypeExclusions(e.ctx, e.user.ID, drive.CategoryMedia); len(left) != 0 {
		t.Fatalf("the one chosen to show is left out: %v", left)
	}
}

func TestADiskAndABackupPlaceAreNotOneInsideTheOther(t *testing.T) {
	// The check is the API's (it knows the backup places); here: a disk cannot hold the data folder.
	e, _ := setupRoots(t)
	_, err := e.d.AttachDisk(e.ctx, e.user.ID, drive.DiskSpec{Name: "Data", Path: e.cfg.DataDir, Layout: drive.LayoutShared})
	if !errors.Is(err, drive.ErrPlaceNotAllowed) && !errors.Is(err, drive.ErrPlaceDataFolder) {
		t.Fatalf("%v", err)
	}
}

func TestMovingAcrossDisksCopiesComparesThenTrashes(t *testing.T) {
	e, disk, top := writableDisk(t)
	films := e.child(top.ID, "Films")
	old := e.child(films.ID, "old.mkv")
	mine := e.mkdir(e.root, "Mine")
	// A file from the disk to KeptBox's own: there, and the original in the disk's trash.
	moved, err := e.d.Update(e.ctx, e.user.ID, old.ID, old.Rev, drive.Change{ParentID: ptr(mine.ID)})
	if err != nil {
		t.Fatal(err)
	}
	if moved.ParentID == nil || *moved.ParentID != mine.ID || readFile(t, e.disk("Mine", "old.mkv")) != "a film put there by Windows" {
		t.Fatalf("not moved: %+v", moved)
	}
	if !e.exists(filepath.Join(disk, ".keptbox", "trash", old.ID)) || e.exists(filepath.Join(disk, "Films", "old.mkv")) {
		t.Fatal("the original is not in the disk's trash")
	}
	// A folder from KeptBox's own to the disk: its files there, counted for the one who moved them.
	inner := e.mkdir(mine, "Trip")
	e.upload(inner, "a.jpg", "photo", "")
	trip := e.child(mine.ID, "Trip")
	if _, err := e.d.Update(e.ctx, e.user.ID, trip.ID, trip.Rev, drive.Change{ParentID: ptr(top.ID)}); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(disk, "Trip", "a.jpg")) != "photo" {
		t.Fatal("the folder is not on the disk")
	}
	if e.exists(e.disk("Mine", "Trip")) || !e.exists(filepath.Join(e.cfg.StateDir(), "trash", trip.ID, "a.jpg")) {
		t.Fatal("the original folder is not in KeptBox's trash")
	}
	var by string
	e.db.QueryRow(`SELECT added_by FROM nodes WHERE name = 'a.jpg' AND trashed_at IS NULL AND parent_id IN (SELECT id FROM nodes WHERE name = 'Trip' AND trashed_at IS NULL)`).Scan(&by)
	if by != e.user.ID {
		t.Fatalf("added by %q", by)
	}
}

func TestACopyThatDiffersRemovesNothing(t *testing.T) {
	e, disk, top := writableDisk(t)
	mine := e.mkdir(e.root, "Mine")
	f := e.upload(mine, "note.txt", "original", "")
	// What the original is known to hold no longer matches what is read: a disk that misreads.
	if _, err := e.db.Exec(`UPDATE nodes SET content_hash = 'deadbeef' WHERE id = ?`, f.ID); err != nil {
		t.Fatal(err)
	}
	_, err := e.d.Update(e.ctx, e.user.ID, f.ID, f.Rev, drive.Change{ParentID: ptr(top.ID)})
	mustErr(t, err, drive.ErrCopyDiffers)
	if readFile(t, e.disk("Mine", "note.txt")) != "original" || e.exists(filepath.Join(disk, "note.txt")) {
		t.Fatal("the original moved, or a copy stayed")
	}
}

func TestMovingOntoADiskKeepsToItsRules(t *testing.T) {
	e, disk := setupRoots(t)
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, Limit: i64(4),
		People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
	top := e.child(e.root.ID, "Big")
	mine := e.mkdir(e.root, "Mine")
	f := e.upload(mine, "big.txt", "too big", "")
	_, err := e.d.Update(e.ctx, e.user.ID, f.ID, f.Rev, drive.Change{ParentID: ptr(top.ID)})
	mustErr(t, err, drive.ErrDiskLimit)
	// Away: refused, the original where it was.
	os.Rename(disk, disk+"-away")
	os.Mkdir(disk, 0o750)
	small := e.upload(mine, "s.txt", "ok", "")
	_, err = e.d.Update(e.ctx, e.user.ID, small.ID, small.Rev, drive.Change{ParentID: ptr(top.ID)})
	mustErr(t, err, drive.ErrDiskAway)
	if readFile(t, e.disk("Mine", "s.txt")) != "ok" {
		t.Fatal("the original went")
	}
	if entries, _ := os.ReadDir(disk); len(entries) != 0 {
		t.Fatalf("made on the mount point: %v", entries)
	}
}

func TestAFolderHalfCopiedIsTakenBack(t *testing.T) {
	e, _, top := writableDisk(t)
	mine := e.mkdir(e.root, "Mine")
	trip := e.mkdir(mine, "Trip")
	e.upload(trip, "a.txt", "fine", "")
	b := e.upload(trip, "b.txt", "misread", "")
	if _, err := e.db.Exec(`UPDATE nodes SET content_hash = 'deadbeef' WHERE id = ?`, b.ID); err != nil {
		t.Fatal(err)
	}
	trip = e.child(mine.ID, "Trip")
	_, err := e.d.Update(e.ctx, e.user.ID, trip.ID, trip.Rev, drive.Change{ParentID: ptr(top.ID)})
	mustErr(t, err, drive.ErrCopyDiffers)
	if slices.Contains(e.namesIn(top.ID), "Trip") {
		t.Fatal("the half copy stayed on the disk")
	}
	if readFile(t, e.disk("Mine", "Trip", "b.txt")) != "misread" {
		t.Fatal("the original changed")
	}
}

func TestEachDiskHasItsOwnSummary(t *testing.T) {
	e, _, top := writableDisk(t)
	bob := addUser(t, e, "bob")
	stranger := addUser(t, e, "carol")
	disks, _ := e.d.ManagedDisks(e.ctx)
	if _, err := e.d.ChangeDisk(e.ctx, disks[0].ID, drive.DiskSpec{People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}, {UserID: bob.ID}}}); err != nil {
		t.Fatal(err)
	}
	e.d.WaitDisks()
	e.upload(top, "song.mp3", "music!", "")
	gone := e.upload(top, "gone.txt", "12345678", "")
	if err := e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}
	mine := e.mkdir(e.root, "Mine")
	e.upload(mine, "here.txt", "abc", "")
	bytesOf := func(r drive.Report) (all int64) {
		for _, c := range r.Categories {
			all += c.Bytes
		}
		return
	}
	main, err := e.d.Summary(e.ctx, e.user.ID)
	if err != nil || bytesOf(main) != 3 || main.TrashBytes != 0 {
		t.Fatalf("KeptBox's own: %d in files, %d in the trash, %v", bytesOf(main), main.TrashBytes, err)
	}
	// The disk: the film Windows put there, the song; the deleted file in its trash.
	r, _, _, err := e.d.DiskSummary(e.ctx, e.user.ID, top.ID)
	if err != nil || bytesOf(r) != int64(len("a film put there by Windows")+len("music!")) || r.TrashBytes != 8 {
		t.Fatalf("the disk: %d, trash %d, %v", bytesOf(r), r.TrashBytes, err)
	}
	if _, _, _, err := e.d.DiskSummary(e.ctx, bob.ID, top.ID); err != nil {
		t.Fatalf("bob reads it: %v", err)
	}
	_, _, _, err = e.d.DiskSummary(e.ctx, stranger.ID, top.ID)
	mustErr(t, err, drive.ErrNotFound)
	_, _, _, err = e.d.DiskSummary(e.ctx, e.user.ID, mine.ID)
	mustErr(t, err, drive.ErrNotFound)
}

func TestACopyOnADiskDoesNotFreeThePhone(t *testing.T) {
	e, disk, top := writableDisk(t)
	body := strings.Repeat("p", 3000)
	e.upload(top, "photo.jpg", body, "")
	sum := sha256.Sum256([]byte(body))
	want := []drive.Content{{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body))}}
	got, err := e.d.HaveContents(e.ctx, e.user.ID, want, false)
	if err != nil || len(got) != 0 {
		t.Fatalf("a disk's copy counted as safe: %v %v", got, err)
	}
	// Nothing is deleted on the word of a backup, which only asks whether to send it once more.
	if got, err := e.d.BackedUp(e.ctx, e.user.ID, want); err != nil || len(got) != 1 {
		t.Fatalf("a backup would send it again: %v %v", got, err)
	}
	// Unplugged, it is no copy, though its sum is known: the photo is sent.
	if err := os.Rename(disk, disk+"-away"); err != nil {
		t.Fatal(err)
	}
	if got, err := e.d.BackedUp(e.ctx, e.user.ID, want); err != nil || len(got) != 0 {
		t.Fatalf("counted as backed up on a disk that is away: %v %v", got, err)
	}
	if err := os.Rename(disk+"-away", disk); err != nil {
		t.Fatal(err)
	}
	if got, err := e.d.BackedUp(e.ctx, e.user.ID, want); err != nil || len(got) != 1 {
		t.Fatalf("back again: %v %v", got, err)
	}
	// The same on KeptBox's own disk is safe.
	e.upload(e.root, "photo.jpg", body, "")
	if got, err := e.d.HaveContents(e.ctx, e.user.ID, want, false); err != nil || len(got) != 1 {
		t.Fatalf("KeptBox's copy: %v %v", got, err)
	}
}

// K1776: a disk taken away is forgotten, all of it, and counts nowhere; its files stay on it. The scan's
// guard against a disk that is not mounted kept it all before: most of the person's files were on it.
func TestADiskTakenAwayIsForgottenAndCountsNowhere(t *testing.T) {
	e, disk := setupRoots(t)
	for i := 0; i < 120; i++ {
		dir := filepath.Join(disk, "Photos", fmt.Sprintf("%02d", i%7))
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("p%03d.jpg", i)), []byte("a photo"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	mine := e.upload(e.root, "mine.txt", "mine", "")
	count := func() int {
		var n int
		if err := e.db.QueryRow(`SELECT count(*) FROM nodes WHERE owner_id = ?`, e.user.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
	if count() < before+120 {
		t.Fatalf("not listed: %d", count())
	}
	files := tree(t, disk)
	disks, _ := e.d.ManagedDisks(e.ctx)
	if err := e.d.RemoveDisk(e.ctx, disks[0].ID); err != nil {
		t.Fatal(err)
	}
	e.d.WaitDisks()
	if got := count(); got != before {
		t.Fatalf("%d rows of the person's, %d before the disk", got, before)
	}
	if _, err := e.d.Get(e.ctx, e.user.ID, mine.ID); err != nil {
		t.Fatal("their own file went with it")
	}
	if after := tree(t, disk); after != files {
		t.Fatal("the disk's files were touched")
	}
	// Scanned again, nothing of it comes back.
	if _, err := e.d.ScanUser(e.ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if got := count(); got != before {
		t.Fatalf("back after a scan: %d", got)
	}
}

// K1777: while a disk is listed the first time, how many it has found is said, to the person and to the
// administrator.
func TestADiskBeingListedSaysHowFar(t *testing.T) {
	e, disk := setupRoots(t)
	for i := 0; i < 30; i++ {
		if err := os.WriteFile(filepath.Join(disk, "Films", fmt.Sprintf("f%02d.mkv", i)), []byte("x"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	real, err := filepath.EvalSymlinks(disk)
	if err != nil {
		t.Fatal(err)
	}
	found := e.d.CountIndexing(real) // as the attach's own scan does, kept past its end here
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID}}})
	if got := found(); got != 32 { // Films, old.mkv and 30 more; the disk's own folder is the person's
		t.Fatalf("found %d", got)
	}
	list, _ := e.d.Disks(e.ctx, e.user.ID)
	if len(list) != 1 || list[0].Indexing == nil || *list[0].Indexing != 32 {
		t.Fatalf("the person's: %+v", list)
	}
	disks, _ := e.d.ManagedDisks(e.ctx)
	if disks[0].Indexing == nil || *disks[0].Indexing != 32 {
		t.Fatalf("the administrator's: %+v", disks[0])
	}
	// Listed and done, nothing is said.
	e2, disk2 := setupRoots(t)
	e2.attach(drive.DiskSpec{Name: "Big", Path: disk2, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e2.user.ID}}})
	if list, _ := e2.d.Disks(e2.ctx, e2.user.ID); len(list) != 1 || list[0].Indexing != nil {
		t.Fatalf("said after it was done: %+v", list)
	}
}

// A new disk is among the files, for all its people, as soon as it is attached: the look through the whole account, which
// can take minutes, comes after (the owner, 2026-12-24).
func TestANewDiskShowsBeforeTheAccountIsLookedThrough(t *testing.T) {
	e, disk := setupRoots(t)
	bob := addUser(t, e, "bob")
	looking := make(chan struct{})
	e.d.SetBeforeApply(func() { <-looking })
	m, err := e.d.AttachDisk(e.ctx, e.user.ID, drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}, {UserID: bob.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	top := e.child(e.root.ID, "Big")
	if n := e.rows(`SELECT count(*) FROM shared_folders WHERE node_id = ? AND user_id = ?`, top.ID, bob.ID); n != 1 {
		t.Error("the other one does not reach it yet")
	}
	if n := e.rows(`SELECT count(*) FROM type_exclusions WHERE folder_id = ? AND user_id = ?`, top.ID, e.user.ID); n != 2 {
		t.Errorf("its photos would show for now: %d", n)
	}
	if n := e.rows(`SELECT count(*) FROM nodes WHERE parent_id = ?`, top.ID); n != 0 {
		t.Errorf("listed already: %d", n)
	}
	close(looking)
	e.d.WaitDisks()
	e.child(e.child(top.ID, "Films").ID, "old.mkv")

	// One each: everyone's own folder.
	e.d.SetBeforeApply(nil)
	if err := e.d.RemoveDisk(e.ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	e.d.WaitDisks()
	again := make(chan struct{})
	e.d.SetBeforeApply(func() { <-again })
	defer func() { close(again); e.d.WaitDisks() }()
	if _, err := e.d.AttachDisk(e.ctx, e.user.ID, drive.DiskSpec{Name: "Mine", Path: disk, Layout: drive.LayoutEach, InPhotos: true, People: []drive.DiskPerson{{UserID: e.user.ID}, {UserID: bob.ID}}}); err != nil {
		t.Fatal(err)
	}
	if n := e.rows(`SELECT count(*) FROM nodes WHERE name = 'Mine'`); n != 2 {
		t.Errorf("%d of the two folders are there", n)
	}
}

// A folder moved out of the files to become a disk is the same folder still: its links and stars go with it. So it waits
// for the look through the account, which knows it.
func TestAFolderThatBecomesADiskStaysItself(t *testing.T) {
	e, disk := setupRoots(t)
	mine := filepath.Join(e.cfg.FilesDir(), "alice", "Archive")
	if err := os.MkdirAll(mine, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mine, "a.txt"), []byte("a"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.ScanUser(e.ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	was := e.child(e.root.ID, "Archive")
	file := e.child(was.ID, "a.txt")
	to := filepath.Join(filepath.Dir(disk), "archive")
	if err := os.Rename(mine, to); err != nil {
		t.Fatal(err)
	}
	e.attach(drive.DiskSpec{Name: "Old things", Path: to, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
	if now := e.child(e.root.ID, "Old things"); now.ID != was.ID {
		t.Error("the folder is another one now")
	}
	if now := e.child(was.ID, "a.txt"); now.ID != file.ID {
		t.Error("the file is another one now")
	}
}

// Taken away while its first listing goes on: the listing stops, and nothing of it is left behind.
func TestADiskTakenAwayWhileListedLeavesNothing(t *testing.T) {
	e, disk := setupRoots(t)
	for i := 0; i < 3000; i++ {
		dir := filepath.Join(disk, "Photos", fmt.Sprintf("%03d", i%300))
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("p%04d.jpg", i)), []byte("a photo"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	var before int
	e.db.QueryRow(`SELECT count(*) FROM nodes WHERE owner_id = ?`, e.user.ID).Scan(&before)
	e.d.SetBeforeInsert(func() { time.Sleep(150 * time.Millisecond) }) // a slow disk: the listing is under way when it goes
	m, err := e.d.AttachDisk(e.ctx, e.user.ID, drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200; i++ { // until its listing is under way
		var n int
		e.db.QueryRow(`SELECT count(*) FROM nodes WHERE owner_id = ?`, e.user.ID).Scan(&n)
		if n > before+10 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := e.d.RemoveDisk(e.ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	e.d.WaitDisks()
	var after int
	e.db.QueryRow(`SELECT count(*) FROM nodes WHERE owner_id = ?`, e.user.ID).Scan(&after)
	if after != before {
		t.Fatalf("%d rows left of the disk", after-before)
	}
}

// The disk KeptBox's data is on can be attached whole (the owner, 2026-12-12: "it is my archive disk, I
// want to see what is on it"). The folder on it that holds the data is passed over: never listed, and
// nothing can be made, renamed or moved in its place. A disk inside the data folder, and a backup place
// that holds it, are refused as before.
func TestTheDisksDataFolderIsLeftOutWhenTheWholeDiskIsAttached(t *testing.T) {
	e, disk := setupRootsData(t, filepath.Join("keptbox", "data"))
	data := e.cfg.DataDir
	// Something of KeptBox's own there, whatever the database is (on PostgreSQL there is no db.sqlite).
	secret := filepath.Join(data, "secret-of-keptbox.txt")
	if err := os.WriteFile(secret, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.CheckPlace(disk); !errors.Is(err, drive.ErrPlaceDataFolder) {
		t.Fatalf("as a backup place: %v", err)
	}
	if _, err := e.d.AttachDisk(e.ctx, e.user.ID, drive.DiskSpec{Name: "Inside", Path: filepath.Join(data, "files"), Layout: drive.LayoutShared}); !errors.Is(err, drive.ErrPlaceDataFolder) {
		t.Fatalf("a disk in the data folder: %v", err)
	}
	if here := e.d.LookAtDiskPlace(disk); !here.Choose || here.Hides != "keptbox" {
		t.Fatalf("the disk with the data, to attach: %+v", here)
	}
	e.attach(drive.DiskSpec{Name: "Archive", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
	top := e.child(e.root.ID, "Archive")
	if _, err := e.d.ScanUser(e.ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	listed, err := e.d.List(e.ctx, e.user.ID, top.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].Name != "Films" {
		t.Fatalf("the archive, without KeptBox's own folder: %v", listed)
	}
	if found, _ := e.d.Search(e.ctx, e.user.ID, "secret-of-keptbox", 10); len(found) != 0 {
		t.Fatalf("found in the data: %v", found)
	}
	// Nothing takes its name: not a new folder, not a rename, not an upload.
	if _, err := e.d.Mkdir(e.ctx, e.user.ID, top.ID, "keptbox", false); err == nil {
		t.Fatal("a folder made in its place")
	}
	if _, err := e.d.Mkdir(e.ctx, e.user.ID, top.ID, "KEPTBOX", true); err == nil {
		t.Fatal("a folder made in its place, by another case")
	}
	films := e.child(top.ID, "Films")
	name := "keptbox"
	if _, err := e.d.Update(e.ctx, e.user.ID, films.ID, films.Rev, drive.Change{Name: &name}); err == nil {
		t.Fatal("renamed into its place")
	}
	if u, err := e.d.CreateUpload(e.ctx, e.user.ID, top.ID, "keptbox", 5, ""); err == nil {
		if _, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader("hello")); err == nil && n != nil {
			t.Fatal("uploaded into its place")
		}
	}
	if _, err := e.d.ScanUser(e.ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if listed, _ := e.d.List(e.ctx, e.user.ID, top.ID); len(listed) != 1 {
		t.Fatalf("after all that: %v", listed)
	}
	if b, err := os.ReadFile(secret); err != nil || string(b) != "kept" {
		t.Fatalf("KeptBox's own file: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(disk, "Films", "old.mkv")); err != nil {
		t.Fatalf("Films was moved: %v", err)
	}
}
