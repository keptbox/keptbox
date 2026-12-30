package drive_test

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/share"
)

// The locked folder (ADR 0064): out of every list, search, link and album, out of reach by ID, and never deleted by
// anything that cleans up by itself.

func (e *env) lockedAt(id string) string { return filepath.Join(e.cfg.StateDir(), "locked", id) }

func (e *env) lock(ids ...string) {
	e.t.Helper()
	went, refused, err := e.d.LockMany(e.ctx, e.user.ID, ids)
	if err != nil || len(refused) != 0 || len(went) != len(ids) {
		e.t.Fatalf("locking: %v went, %v refused, %v", went, refused, err)
	}
}

func (e *env) lockRefused(id string, want error) {
	e.t.Helper()
	went, refused, err := e.d.LockMany(e.ctx, e.user.ID, []string{id})
	if err != nil || len(went) != 0 || len(refused) != 1 {
		e.t.Fatalf("%v went, %v refused, %v", went, refused, err)
	}
	mustErr(e.t, refused[0].Err, want)
}

func (e *env) unlock(id string) drive.Node {
	e.t.Helper()
	back, refused, err := e.d.UnlockMany(e.ctx, e.user.ID, []string{id})
	if err != nil || len(refused) != 0 || len(back) != 1 {
		e.t.Fatalf("taking out: %v, %v refused, %v", back, refused, err)
	}
	return back[0]
}

func (e *env) usage() int64 {
	e.t.Helper()
	n, err := e.d.Usage(e.ctx, e.user.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) locked() (out []string) {
	e.t.Helper()
	list, total, err := e.d.Locked(e.ctx, e.user.ID, 0, 1000)
	if err != nil || total != len(list) {
		e.t.Fatalf("%d of %d, %v", len(list), total, err)
	}
	for _, n := range list {
		out = append(out, n.Name)
	}
	return out
}

func (e *env) readLocked(id string) string {
	e.t.Helper()
	f, _, err := e.d.OpenLocked(e.ctx, e.user.ID, id)
	if err != nil {
		e.t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}

func TestLockingMovesTheFileOutOfItsFolder(t *testing.T) {
	e := setup(t)
	photos := e.mkdir(e.root, "Photos")
	f := e.upload(photos, "secretword.jpg", "picture", "")
	e.lock(f.ID)
	if e.exists(e.disk("Photos", "secretword.jpg")) {
		t.Error("it is still in its folder")
	}
	if got := readFile(t, e.lockedAt(f.ID)); got != "picture" {
		t.Errorf("locked content %q", got)
	}
	if got := e.locked(); len(got) != 1 || got[0] != "secretword.jpg" {
		t.Errorf("locked: %v", got)
	}
	if got := e.readLocked(f.ID); got != "picture" {
		t.Errorf("read back %q", got)
	}
}

func TestALockedFileIsInNoListAndNotReachable(t *testing.T) {
	e := setup(t)
	photos := e.mkdir(e.root, "Photos")
	f := e.upload(photos, "secretword.jpg", "picture", "")
	twin := e.upload(e.root, "twin.jpg", "picture", "") // the same content: a duplicate until one is locked
	if err := e.d.SetFavorite(e.ctx, e.user.ID, f.ID, true); err != nil {
		t.Fatal(err)
	}
	e.lock(f.ID)
	ctx, d, me := e.ctx, e.d, e.user.ID

	says := func(what string, v any, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "secretword") || strings.Contains(string(b), f.ID) {
			t.Errorf("%s shows it: %s", what, b)
		}
	}
	list, err := d.List(ctx, me, photos.ID)
	says("the folder", list, err)
	list, err = d.List(ctx, me, e.root.ID)
	says("My files", list, err)
	list, err = d.Search(ctx, me, "secretword", 50)
	says("the search", list, err)
	list, err = d.ListTrash(ctx, me)
	says("the trash", list, err)
	list, err = d.Browse(ctx, me, drive.BrowseQuery{Sort: "size", Limit: 50})
	says("the largest files", list, err)
	list, err = d.Browse(ctx, me, drive.BrowseQuery{Category: drive.CategoryMedia, Sort: "date", Limit: 50})
	says("Photos", list, err)
	list, err = d.Favorites(ctx, me, 50)
	says("the favorites", list, err)
	act, err := d.Activity(ctx, me, 0, 100)
	says("the history", act, err)
	dup, err := d.Duplicates(ctx, me, 10)
	says("the duplicates", dup, err)
	rep, err := d.Report(ctx, me, 10)
	says("the storage report", rep, err)
	changes, _, _, err := d.Changes(ctx, me, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(changes)
	if strings.Contains(string(b), "secretword") {
		t.Errorf("the journal names it: %s", b)
	}
	if last := changes[len(changes)-1]; last.NodeID != f.ID || last.Op != "purge" || last.Node != nil {
		t.Errorf("the devices do not hear that it is gone: %+v", last)
	}

	// By its ID nothing reaches it, neither as a live file nor as one in the trash.
	_, err = d.Get(ctx, me, f.ID)
	mustErr(t, err, drive.ErrNotFound)
	_, _, err = d.Open(ctx, me, f.ID)
	mustErr(t, err, drive.ErrNotFound)
	_, _, err = d.OpenTrashed(ctx, me, f.ID)
	mustErr(t, err, drive.ErrNotFound)
	_, err = d.Trashed(ctx, me, f.ID)
	mustErr(t, err, drive.ErrNotFound)
	_, err = d.Restore(ctx, me, f.ID)
	mustErr(t, err, drive.ErrNotFound)
	mustErr(t, d.Purge(ctx, me, f.ID), drive.ErrNotFound)
	mustErr(t, d.Trash(ctx, me, f.ID, f.Rev), drive.ErrNotFound)
	_, err = d.Path(ctx, me, f.ID)
	mustErr(t, err, drive.ErrNotFound)
	_, err = d.Versions(ctx, me, f.ID)
	mustErr(t, err, drive.ErrNotFound)
	name := "other.jpg"
	_, err = d.Update(ctx, me, f.ID, f.Rev, drive.Change{Name: &name})
	mustErr(t, err, drive.ErrNotFound)
	_, err = d.GetWithin(ctx, me, e.root.ID, f.ID)
	mustErr(t, err, drive.ErrNotFound)
	if got := e.readLocked(f.ID); got != "picture" {
		t.Errorf("after all that: %q", got)
	}
	if got := e.read(twin.ID); got != "picture" {
		t.Errorf("the other copy: %q", got)
	}
}

func TestOnlyTheOwnerReachesTheLockedFolder(t *testing.T) {
	e := setup(t)
	bob := addUser(t, e, "bob")
	f := e.upload(e.root, "a.jpg", "picture", "")
	if _, refused, err := e.d.LockMany(e.ctx, bob.ID, []string{f.ID}); err != nil || len(refused) != 1 {
		t.Fatalf("someone else locked it: %v, %v", refused, err)
	}
	e.lock(f.ID)
	if list, total, err := e.d.Locked(e.ctx, bob.ID, 0, 10); err != nil || total != 0 || len(list) != 0 {
		t.Errorf("someone else sees %v, %d, %v", list, total, err)
	}
	_, _, err := e.d.OpenLocked(e.ctx, bob.ID, f.ID)
	mustErr(t, err, drive.ErrNotFound)
	_, err = e.d.LockedNode(e.ctx, bob.ID, f.ID)
	mustErr(t, err, drive.ErrNotFound)
	if back, _, _ := e.d.UnlockMany(e.ctx, bob.ID, []string{f.ID}); len(back) != 0 {
		t.Error("someone else took it out")
	}
	if gone, _, _ := e.d.PurgeLocked(e.ctx, bob.ID, []string{f.ID}); len(gone) != 0 {
		t.Error("someone else deleted it")
	}
	if got := e.readLocked(f.ID); got != "picture" {
		t.Errorf("%q", got)
	}
}

// What works on the locked folder works on nothing else: not a live file, not one in the trash.
func TestTheLockedFolderReachesOnlyWhatIsInIt(t *testing.T) {
	e := setup(t)
	live, gone := e.upload(e.root, "live.jpg", "live", ""), e.upload(e.root, "gone.jpg", "gone", "")
	e.trash(gone)
	for _, id := range []string{live.ID, gone.ID, e.root.ID, "nothing"} {
		_, _, err := e.d.OpenLocked(e.ctx, e.user.ID, id)
		mustErr(t, err, drive.ErrNotFound)
		_, err = e.d.LockedNode(e.ctx, e.user.ID, id)
		mustErr(t, err, drive.ErrNotFound)
	}
	if back, refused, err := e.d.UnlockMany(e.ctx, e.user.ID, []string{live.ID, gone.ID}); err != nil || len(back) != 0 || len(refused) != 2 {
		t.Errorf("%v %v %v", back, refused, err)
	}
	if went, refused, err := e.d.PurgeLocked(e.ctx, e.user.ID, []string{live.ID, gone.ID}); err != nil || len(went) != 0 || len(refused) != 2 {
		t.Errorf("%v %v %v", went, refused, err)
	}
	e.settle()
	if e.read(live.ID) != "live" || !e.exists(e.inTrash(gone.ID)) {
		t.Error("something else was touched")
	}
}

func TestWhatCannotBeLocked(t *testing.T) {
	e := setup(t)
	e.vault()
	dir := e.mkdir(e.root, "Photos")
	e.lockRefused(dir.ID, drive.ErrIsDir)
	e.lockRefused(e.root.ID, drive.ErrIsDir)
	f := e.upload(e.root, "a.jpg", "a", "")
	e.trash(f)
	e.lockRefused(f.ID, drive.ErrNotFound)
	g := e.upload(e.root, "b.jpg", "b", "")
	e.lock(g.ID)
	e.lockRefused(g.ID, drive.ErrNotFound) // it is in there already

	vault := e.mkdir(e.root, drive.VaultFolder)
	sealed := e.upload(vault, "x.bin", "sealed", "")
	if err := e.d.SetVaultItem(e.ctx, e.user.ID, sealed.ID, "meta", 0); err != nil {
		t.Fatal(err)
	}
	e.lockRefused(sealed.ID, drive.ErrLockVault)
	if e.read(sealed.ID) != "sealed" {
		t.Error("the vault's file moved")
	}
}

func TestTakingOutOfTheLockedFolder(t *testing.T) {
	e := setup(t)
	photos := e.mkdir(e.root, "Photos")
	f := e.upload(photos, "a.jpg", "first", "")
	e.lock(f.ID)
	other := e.upload(photos, "a.jpg", "second", "") // the name is free again meanwhile
	back := e.unlock(f.ID)
	if back.ParentID == nil || *back.ParentID != photos.ID || back.Name == "a.jpg" || back.TrashedAt != nil {
		t.Errorf("%+v", back)
	}
	if e.read(f.ID) != "first" || e.read(other.ID) != "second" || readFile(t, e.disk("Photos", back.Name)) != "first" {
		t.Error("the contents are not what they were")
	}
	if e.exists(e.lockedAt(f.ID)) || len(e.locked()) != 0 {
		t.Error("it is still in the locked folder")
	}
	// The scanner finds nothing new or gone.
	if res := e.scan(); res.Added != 0 || res.Removed != 0 {
		t.Errorf("%+v", res)
	}
	act, err := e.d.Activity(e.ctx, e.user.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range act {
		if a.Op == "purge" {
			t.Errorf("the history says it was deleted for good: %+v", a)
		}
	}
}

func TestTakingOutWhenItsFolderIsGone(t *testing.T) {
	for _, purge := range []bool{false, true} {
		e := setup(t)
		photos := e.mkdir(e.root, "Photos")
		f := e.upload(photos, "a.jpg", "first", "")
		e.lock(f.ID)
		e.trash(photos)
		if purge {
			if err := e.purge(photos.ID); err != nil { // the folder takes nothing locked with it
				t.Fatal(err)
			}
		}
		if got := e.readLocked(f.ID); got != "first" {
			t.Fatalf("%q", got)
		}
		back := e.unlock(f.ID)
		if *back.ParentID != e.root.ID || readFile(t, e.disk("a.jpg")) != "first" {
			t.Errorf("%+v", back)
		}
	}
}

func TestNothingThatCleansUpTouchesTheLockedFolder(t *testing.T) {
	e := setup(t)
	photos := e.mkdir(e.root, "Photos")
	f := e.upload(photos, "a.jpg", "first", "")
	e.upload(photos, "a.jpg", "second", "replace")
	e.lock(f.ID)
	e.trash(photos)
	if _, err := e.d.EmptyTrash(e.ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.PurgeOldTrash(e.ctx, 0); err != nil {
		t.Fatal(err)
	}
	e.housekeeping()
	e.housekeeping()
	if got := e.readLocked(f.ID); got != "second" {
		t.Errorf("%q", got)
	}
	e.unlock(f.ID)
	if got := e.versionsOf(f.ID); len(got) != 1 || got[0] != "first" {
		t.Errorf("its older version: %q", got)
	}
}

// Not even that something was deleted, once the row that said what it was is gone.
func TestTheHistoryNeverSaysThatSomethingWasLocked(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "a.jpg", "a", "")
	e.lock(f.ID)
	u, err := e.d.CreateLockedUpload(e.ctx, e.user.ID, "", "b.jpg", 0)
	if err != nil {
		t.Fatal(err)
	}
	_, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if went, _, err := e.d.PurgeLocked(e.ctx, e.user.ID, []string{f.ID, n.ID}); err != nil || len(went) != 2 {
		t.Fatal(went, err)
	}
	e.settle()
	act, err := e.d.Activity(e.ctx, e.user.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range act {
		if a.Op == "purge" {
			t.Errorf("the history has it: %+v", a)
		}
	}
	changes, _, _, err := e.d.Changes(e.ctx, e.user.ID, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	told := 0
	for _, c := range changes {
		if c.NodeID == f.ID && c.Op == "purge" {
			told++
		}
	}
	if told == 0 {
		t.Error("the other devices do not hear that it is gone")
	}
}

// A phone keeps a photo out of its backup on this answer: the row alone is no file.
func TestAFileThatIsGoneFromTheDiskIsNotHeld(t *testing.T) {
	e := setup(t)
	a, b, c := e.upload(e.root, "a.jpg", "first", ""), e.upload(e.root, "b.jpg", "second", ""), e.upload(e.root, "c.jpg", "third", "")
	e.lock(a.ID, b.ID, c.ID)
	if err := os.Remove(e.lockedAt(a.ID)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.lockedAt(b.ID), []byte("cut"), 0o600); err != nil {
		t.Fatal(err)
	}
	held, err := e.d.LockedHeld(e.ctx, e.user.ID, []string{a.ID, b.ID, c.ID})
	if err != nil || len(held) != 1 || held[0] != c.ID {
		t.Errorf("%v %v", held, err)
	}
}

func TestDeletingInTheLockedFolder(t *testing.T) {
	e := setup(t)
	f, g := e.upload(e.root, "a.jpg", "a", ""), e.upload(e.root, "b.jpg", "b", "")
	e.lock(f.ID, g.ID)
	went, refused, err := e.d.PurgeLocked(e.ctx, e.user.ID, []string{f.ID})
	if err != nil || len(went) != 1 || len(refused) != 0 {
		t.Fatalf("%v %v %v", went, refused, err)
	}
	if got := e.locked(); len(got) != 1 || got[0] != "b.jpg" {
		t.Errorf("listed: %v", got)
	}
	act, err := e.d.Activity(e.ctx, e.user.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(act); strings.Contains(string(b), "a.jpg") {
		t.Errorf("the history names it: %s", b)
	}
	if n := e.usage(); n != 1 { // what is being deleted no longer counts
		t.Errorf("%d bytes used", n)
	}
	e.settle()
	if e.exists(e.lockedAt(f.ID)) || e.rows(`SELECT count(*) FROM nodes WHERE id = ?`, f.ID) != 0 || e.rows(`SELECT count(*) FROM deletions`) != 0 {
		t.Error("it is not gone")
	}
	if got := e.readLocked(g.ID); got != "b" {
		t.Errorf("the other: %q", got)
	}
}

func TestDeletingAnAccountTakesItsLockedFolder(t *testing.T) {
	e := setup(t)
	bob := addUser(t, e, "bob")
	root, err := e.d.Root(e.ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	theirs, mine := e.uploadAs(bob, root, "a.jpg", "bob's"), e.upload(e.root, "a.jpg", "mine", "")
	if _, refused, err := e.d.LockMany(e.ctx, bob.ID, []string{theirs.ID}); err != nil || len(refused) != 0 {
		t.Fatal(refused, err)
	}
	e.lock(mine.ID)
	if err := e.d.DeleteAccount(e.ctx, bob.ID, "bob"); err != nil {
		t.Fatal(err)
	}
	e.settle()
	if e.exists(e.lockedAt(theirs.ID)) {
		t.Error("the deleted account's locked file is still on the disk")
	}
	if got := e.readLocked(mine.ID); got != "mine" {
		t.Errorf("%q", got)
	}
}

// Links, albums: what showed it to others is gone, and does not come back with it.
func TestLockingEndsWhatShowedIt(t *testing.T) {
	e := setup(t)
	a, b, c := e.upload(e.root, "a.jpg", "a", ""), e.upload(e.root, "b.jpg", "b", ""), e.upload(e.root, "c.jpg", "c", "")
	links, err := share.New(e.ctx, e.db)
	if err != nil {
		t.Fatal(err)
	}
	one, err := links.Create(e.ctx, e.user.ID, a.ID, false, share.Options{AllowDownload: true})
	if err != nil {
		t.Fatal(err)
	}
	several, err := links.Create(e.ctx, e.user.ID, a.ID, false, share.Options{AllowDownload: true, Items: []string{a.ID, b.ID, c.ID}})
	if err != nil {
		t.Fatal(err)
	}
	album, err := e.d.CreateAlbum(e.ctx, e.user.ID, "Trip", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.d.AddToAlbum(e.ctx, e.user.ID, album.ID, []string{a.ID, b.ID}); err != nil {
		t.Fatal(err)
	}
	e.lock(a.ID)
	e.unlock(a.ID)
	if n := e.rows(`SELECT count(*) FROM share_links WHERE id = ?`, one.ID); n != 0 {
		t.Error("its link is still there")
	}
	if n := e.rows(`SELECT count(*) FROM share_links WHERE id = ? AND node_id = ?`, several.ID, b.ID); n != 1 {
		t.Error("the link to several is gone, or still leads to it")
	}
	if n := e.rows(`SELECT count(*) FROM share_link_items WHERE node_id = ?`, a.ID); n != 0 {
		t.Error("the link to several still has it")
	}
	if n := e.rows(`SELECT count(*) FROM share_link_items WHERE link_id = ?`, several.ID); n != 2 {
		t.Errorf("%d left in the link to several", n)
	}
	if n := e.rows(`SELECT count(*) FROM album_items WHERE node_id = ?`, a.ID); n != 0 {
		t.Error("it is still in the album")
	}
	if n := e.rows(`SELECT count(*) FROM album_items WHERE node_id = ?`, b.ID); n != 1 {
		t.Error("the other left the album")
	}
}

// The server stops after the file was moved and before the database says so.
func TestAServerThatStopsWhileLockingLosesNothing(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "a.jpg", "picture", "")
	e.dies(func() error { _, _, err := e.d.LockMany(e.ctx, e.user.ID, []string{f.ID}); return err })
	if e.exists(e.disk("a.jpg")) {
		t.Fatal("the test did not stop where it should")
	}
	if res := e.housekeeping(); res.Removed != 0 {
		t.Errorf("%+v", res)
	}
	if got := e.read(f.ID); got != "picture" {
		t.Errorf("%q", got)
	}
}

func TestAServerThatStopsWhileTakingOutLosesNothing(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "a.jpg", "picture", "")
	e.lock(f.ID)
	e.dies(func() error { _, _, err := e.d.UnlockMany(e.ctx, e.user.ID, []string{f.ID}); return err })
	if got := e.locked(); len(got) != 1 {
		t.Fatalf("%v", got)
	}
	if got := readFile(t, e.disk("a.jpg")); got != "picture" {
		t.Errorf("%q", got)
	}
	// It cannot be said to be taken out when there is nothing to take out: nothing is made up.
	back, refused, err := e.d.UnlockMany(e.ctx, e.user.ID, []string{f.ID})
	if err != nil || len(back) != 0 || len(refused) != 1 {
		t.Errorf("%v %v %v", back, refused, err)
	}
}

// A commit that fails while the server goes on puts the file back at once.
func TestLockingThatFailsPutsTheFileBack(t *testing.T) {
	e := setup(t)
	f, g := e.upload(e.root, "a.jpg", "a", ""), e.upload(e.root, "b.jpg", "b", "")
	// Something is in the way of the second: it is refused, and the first goes all the same.
	if err := os.MkdirAll(e.lockedAt(g.ID), 0o750); err != nil {
		t.Fatal(err)
	}
	went, refused, err := e.d.LockMany(e.ctx, e.user.ID, []string{f.ID, g.ID})
	if err != nil || len(went) != 1 || len(refused) != 1 || refused[0].ID != g.ID {
		t.Fatalf("%v %v %v", went, refused, err)
	}
	if e.read(g.ID) != "b" || e.readLocked(f.ID) != "a" {
		t.Error("the contents are not where they should be")
	}
}

func TestAnUploadStraightIntoTheLockedFolder(t *testing.T) {
	e := setup(t)
	photos := e.mkdir(e.root, "Photos")
	e.upload(photos, "secretword.jpg", "other", "") // the same name: nothing to do with it
	u, err := e.d.CreateLockedUpload(e.ctx, e.user.ID, photos.ID, "secretword.jpg", 7)
	if err != nil {
		t.Fatal(err)
	}
	if u, err = e.d.SetUploadDate(e.ctx, u, 1_700_000_000_000); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader("pic")); err != nil {
		t.Fatal(err)
	}
	_, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 3, strings.NewReader("ture")) // resumed: it is still locked
	if err != nil || n == nil {
		t.Fatal(n, err)
	}
	if n.Name != "secretword.jpg" || n.Mtime != 1_700_000_000_000 || e.readLocked(n.ID) != "picture" {
		t.Errorf("%+v", n)
	}
	_, err = e.d.Get(e.ctx, e.user.ID, n.ID)
	mustErr(t, err, drive.ErrNotFound)
	changes, _, _, err := e.d.Changes(e.ctx, e.user.ID, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range changes {
		if c.NodeID == n.ID && c.Node != nil {
			t.Errorf("the journal shows it: %+v", c)
		}
	}
	act, _ := e.d.Activity(e.ctx, e.user.ID, 0, 100)
	for _, a := range act {
		if a.Node != nil && a.Node.ID == n.ID {
			t.Errorf("the history shows it: %+v", a)
		}
	}
	if back := e.unlock(n.ID); *back.ParentID != photos.ID {
		t.Errorf("%+v", back)
	}
	// With no folder said it goes back to My files.
	if u, err = e.d.CreateLockedUpload(e.ctx, e.user.ID, "", "b.jpg", 0); err != nil {
		t.Fatal(err)
	}
	if _, n, err = e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader("")); err != nil || n == nil {
		t.Fatal(n, err)
	}
	if back := e.unlock(n.ID); *back.ParentID != e.root.ID {
		t.Errorf("%+v", back)
	}
}

func TestTheLockedFolderCountsTowardsTheStorage(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "a.jpg", "12345", "")
	before := e.usage()
	e.lock(f.ID)
	if got := e.usage(); got != before {
		t.Errorf("%d used, %d before", got, before)
	}
	for what, get := range map[string]func() (drive.Report, error){
		"report":  func() (drive.Report, error) { return e.d.Report(e.ctx, e.user.ID, 5) },
		"summary": func() (drive.Report, error) { return e.d.Summary(e.ctx, e.user.ID) },
	} {
		r, err := get()
		if err != nil {
			t.Fatal(err)
		}
		if r.LockedBytes != 5 || r.TrashBytes != 0 {
			t.Errorf("%s: locked %d, trash %d", what, r.LockedBytes, r.TrashBytes)
		}
	}
	e.quota(6)
	_, err := e.d.CreateLockedUpload(e.ctx, e.user.ID, "", "b.jpg", 2)
	mustErr(t, err, drive.ErrQuotaExceeded)
}

func TestTheBackupHasTheLockedFolder(t *testing.T) {
	e := setup(t)
	photos := e.mkdir(e.root, "Photos")
	a, b := e.upload(photos, "a.jpg", "one", ""), e.upload(e.root, "a.jpg", "two", "")
	e.mkdir(e.root, drive.LockedBackupFolder) // a folder of that name of their own is not mixed with it
	e.lock(a.ID, b.ID)
	src := e.d.BackupSource(e.user.ID, []string{photos.ID}) // chosen folders or not
	entries, err := src.Entries(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	held, seen := map[string]bool{}, map[string]bool{}
	for _, en := range entries {
		if seen[strings.ToLower(en.Path)] {
			t.Errorf("%s twice", en.Path)
		}
		seen[strings.ToLower(en.Path)] = true
		if en.Dir || !strings.HasPrefix(en.Path, drive.LockedBackupFolder) {
			continue
		}
		f, err := src.Open(e.ctx, en)
		if err != nil {
			t.Fatal(err)
		}
		c, _ := io.ReadAll(f)
		f.Close()
		held[string(c)] = true
	}
	if !held["one"] || !held["two"] {
		t.Errorf("held %v in %+v", held, entries)
	}
}

func TestLockedFilesAreListedNewestFirstAPartAtATime(t *testing.T) {
	e := setup(t)
	var ids []string
	for i, name := range []string{"old.jpg", "new.jpg", "mid.jpg"} {
		u, err := e.d.CreateLockedUpload(e.ctx, e.user.ID, "", name, 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.d.SetUploadDate(e.ctx, u, []int64{1000, 3000, 2000}[i]); err != nil {
			t.Fatal(err)
		}
		_, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader("x"))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, n.ID)
	}
	if got := strings.Join(e.locked(), " "); got != "new.jpg mid.jpg old.jpg" {
		t.Errorf("%s", got)
	}
	part, total, err := e.d.Locked(e.ctx, e.user.ID, 1, 1)
	if err != nil || total != 3 || len(part) != 1 || part[0].ID != ids[2] {
		t.Errorf("%v of %d, %v", part, total, err)
	}
}
