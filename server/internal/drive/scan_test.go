package drive_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func (e *env) scan() drive.ScanResult {
	e.t.Helper()
	res, err := e.d.ScanUser(e.ctx, e.user.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.d.HashPending(e.ctx); err != nil {
		e.t.Fatal(err)
	}
	return res
}

func (e *env) write(rel, content string) {
	e.t.Helper()
	p := e.disk(rel)
	os.MkdirAll(filepath.Dir(p), 0o750)
	if err := os.WriteFile(p, []byte(content), 0o640); err != nil {
		e.t.Fatal(err)
	}
}

// find resolves a slash-separated path from the root through the API.
func (e *env) find(rel string) (drive.Node, bool) {
	e.t.Helper()
	cur := e.root
	for _, part := range filepath.SplitList(filepath.FromSlash(rel)) {
		_ = part
	}
	for _, part := range splitPath(rel) {
		list, err := e.d.List(e.ctx, e.user.ID, cur.ID)
		if err != nil {
			return drive.Node{}, false
		}
		found := false
		for _, n := range list {
			if n.Name == part {
				cur, found = n, true
				break
			}
		}
		if !found {
			return drive.Node{}, false
		}
	}
	return cur, true
}

func splitPath(rel string) []string {
	var parts []string
	for _, p := range filepath.SplitList(rel) {
		parts = append(parts, p)
	}
	parts = nil
	start := 0
	for i := 0; i <= len(rel); i++ {
		if i == len(rel) || rel[i] == '/' {
			if i > start {
				parts = append(parts, rel[start:i])
			}
			start = i + 1
		}
	}
	return parts
}

func (e *env) mustFind(rel string) drive.Node {
	e.t.Helper()
	n, ok := e.find(rel)
	if !ok {
		e.t.Fatalf("%s not indexed", rel)
	}
	return n
}

func (e *env) journalLen() int {
	var n int
	e.db.QueryRow(`SELECT count(*) FROM change_log WHERE owner_id = ?`, e.user.ID).Scan(&n)
	return n
}

func TestScanIsQuietForKeptBoxsOwnChanges(t *testing.T) {
	e := setup(t)
	dir := e.mkdir(e.root, "Docs")
	e.upload(dir, "a.txt", "aaa", "")
	f := e.upload(e.root, "b.txt", "bbb", "")
	name := "c.txt"
	e.d.Update(e.ctx, e.user.ID, f.ID, f.Rev, drive.Change{Name: &name})
	before := e.journalLen()

	res := e.scan()
	if res.Changed() || e.journalLen() != before {
		t.Fatalf("scan changed things it should not have: %+v", res)
	}
}

func TestScanPicksUpFilesAddedOnDisk(t *testing.T) {
	e := setup(t)
	e.write("Holiday/day1/beach.jpg", "jpeg bytes")
	e.write("Holiday/notes.txt", "sunny")
	e.write("top.md", "# hi")

	res := e.scan()
	if res.Added != 5 { // Holiday, day1, beach.jpg, notes.txt, top.md
		t.Fatalf("added = %d, want 5 (%+v)", res.Added, res)
	}
	n := e.mustFind("Holiday/day1/beach.jpg")
	if n.Size != int64(len("jpeg bytes")) || n.ContentHash == nil || *n.ContentHash != blake("jpeg bytes") {
		t.Fatalf("bad node %+v", n)
	}
	if n.Mime == nil || *n.Mime != "image/jpeg" {
		t.Fatalf("mime = %v", n.Mime)
	}
	// The indexed file can be downloaded like any other.
	f, _, err := e.d.Open(e.ctx, e.user.ID, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()

	if res := e.scan(); res.Changed() {
		t.Fatalf("second scan should be a no-op: %+v", res)
	}
}

func TestScanPicksUpEditsAndRehashes(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "draft.txt", "first", "")
	time.Sleep(5 * time.Millisecond) // make sure the mtime moves
	e.write("draft.txt", "second, longer")

	res := e.scan()
	if res.Updated != 1 {
		t.Fatalf("updated = %d", res.Updated)
	}
	n, _ := e.d.Get(e.ctx, e.user.ID, f.ID)
	if n.Rev != f.Rev+1 || *n.ContentHash != blake("second, longer") || n.Size != int64(len("second, longer")) {
		t.Fatalf("node not updated: %+v", n)
	}
}

func TestScanFollowsMovesByInode(t *testing.T) {
	e := setup(t)
	docs := e.mkdir(e.root, "Docs")
	f := e.upload(docs, "report.pdf", "pdf", "")
	sub := e.mkdir(docs, "Old")
	inner := e.upload(sub, "inner.txt", "in", "")

	// mv Docs/report.pdf Archive/report-2026.pdf ; mv Docs Papers
	os.MkdirAll(e.disk("Archive"), 0o750)
	if err := os.Rename(e.disk("Docs", "report.pdf"), e.disk("Archive", "report-2026.pdf")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(e.disk("Docs"), e.disk("Papers")); err != nil {
		t.Fatal(err)
	}

	res := e.scan()
	if res.Moved != 2 || res.Removed != 0 {
		t.Fatalf("want 2 moves and no removals: %+v", res)
	}
	moved := e.mustFind("Archive/report-2026.pdf")
	if moved.ID != f.ID {
		t.Fatal("moved file got a new identity")
	}
	papers := e.mustFind("Papers")
	if papers.ID != docs.ID {
		t.Fatal("renamed folder got a new identity")
	}
	if got := e.mustFind("Papers/Old/inner.txt"); got.ID != inner.ID {
		t.Fatal("content of renamed folder got new identities")
	}
}

func TestScanCaseOnlyRename(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "readme.md", "x", "")
	os.Rename(e.disk("readme.md"), e.disk("README.md"))
	res := e.scan()
	if res.Moved != 1 {
		t.Fatalf("%+v", res)
	}
	if n := e.mustFind("README.md"); n.ID != f.ID {
		t.Fatal("case-only rename changed identity")
	}
}

func TestScanRemovesDeletedFiles(t *testing.T) {
	e := setup(t)
	for i := 0; i < 5; i++ {
		e.upload(e.root, fmt.Sprintf("keep-%d.txt", i), "k", "")
	}
	gone := e.upload(e.root, "gone.txt", "bye", "")
	os.Remove(e.disk("gone.txt"))

	res := e.scan()
	if res.Removed != 1 {
		t.Fatalf("%+v", res)
	}
	if _, err := e.d.Get(e.ctx, e.user.ID, gone.ID); !errors.Is(err, drive.ErrNotFound) {
		t.Fatal("deleted file still listed")
	}
	all, _, _, _ := e.d.Changes(e.ctx, e.user.ID, 0, 1000)
	if last := all[len(all)-1]; last.Op != "purge" || last.NodeID != gone.ID {
		t.Fatalf("journal should end with the purge: %+v", last)
	}
}

func TestScanWithholdsMassRemoval(t *testing.T) {
	e := setup(t)
	for i := 0; i < 80; i++ {
		e.write(fmt.Sprintf("photos/img-%03d.jpg", i), "x")
	}
	e.write("other.txt", "y")
	e.scan()
	// The photos folder vanishes, e.g. a sync tool wiped it.
	os.RemoveAll(e.disk("photos"))

	res := e.scan()
	if res.Removed != 0 || res.Withheld == 0 {
		t.Fatalf("mass removal should be withheld: %+v", res)
	}
	if _, ok := e.find("photos/img-000.jpg"); !ok {
		t.Fatal("files were forgotten despite the guard")
	}
}

func TestScanDoesNothingWhenStorageIsMissing(t *testing.T) {
	e := setup(t)
	e.upload(e.root, "a.txt", "a", "")
	e.upload(e.root, "b.txt", "b", "")
	// The disk is unmounted: the user's folder is gone.
	os.Rename(e.disk(), e.disk()+"-unmounted")
	defer os.Rename(e.disk()+"-unmounted", e.disk())

	_, err := e.d.ScanUser(e.ctx, e.user.ID)
	if !errors.Is(err, drive.ErrStorageUnavailable) {
		t.Fatalf("got %v", err)
	}
	if list, _ := e.d.List(e.ctx, e.user.ID, e.root.ID); len(list) != 2 {
		t.Fatal("files were forgotten")
	}
}

func TestScanNeverWipesEverything(t *testing.T) {
	e := setup(t)
	e.upload(e.root, "a.txt", "a", "")
	e.upload(e.root, "b.txt", "b", "")
	// Folder present but empty, as with a mount point whose disk is absent.
	os.Remove(e.disk("a.txt"))
	os.Remove(e.disk("b.txt"))
	res := e.scan()
	if res.Removed != 0 || res.Withheld != 2 {
		t.Fatalf("%+v", res)
	}
}

func TestScanSkipsSymlinksBadNamesAndClutter(t *testing.T) {
	e := setup(t)
	secret := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(secret, []byte("server secret"), 0o600)
	os.Symlink(secret, e.disk("link.txt"))
	os.Symlink("/", e.disk("escape"))
	e.write("bad:name.txt", "x")
	e.write("Report.txt", "1")
	e.write("report.TXT", "2")
	e.write(".DS_Store", "junk")
	e.write("._photo.jpg", "junk")
	e.write("ok.txt", "fine")

	res := e.scan()
	list, _ := e.d.List(e.ctx, e.user.ID, e.root.ID)
	var got []string
	for _, n := range list {
		got = append(got, n.Name)
	}
	if len(list) != 2 { // ok.txt plus one of the case twins
		t.Fatalf("indexed %v", got)
	}
	if len(res.Skipped) != 4 { // two symlinks, bad name, case twin
		t.Fatalf("skipped: %v", res.Skipped)
	}
}

func TestOpenRefusesSymlinkSwappedIn(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "photo.jpg", "img", "")
	secret := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(secret, []byte("server secret"), 0o600)
	os.Remove(e.disk("photo.jpg"))
	os.Symlink(secret, e.disk("photo.jpg"))
	if _, _, err := e.d.Open(e.ctx, e.user.ID, f.ID); !errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("symlink was followed: %v", err)
	}
}

func TestReplaceUploadOfScannedFileKeepsVersion(t *testing.T) {
	e := setup(t)
	e.write("plan.txt", "from disk")
	res, _ := e.d.ScanUser(e.ctx, e.user.ID) // indexed, not hashed yet
	if res.Added != 1 {
		t.Fatal(res)
	}
	n := e.upload(e.root, "plan.txt", "uploaded", "replace")
	if readFile(t, e.disk("plan.txt")) != "uploaded" || n.Rev != 2 {
		t.Fatalf("%+v", n)
	}
	blob := filepath.Join(e.cfg.StateDir(), "versions", blake("from disk")[:2], blake("from disk"))
	if readFile(t, blob) != "from disk" {
		t.Fatal("old content not kept")
	}
}

func TestAdoptsNodesWithoutRecordedDiskState(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "old.txt", "legacy", "")
	// As after upgrading from a version that did not record disk state.
	e.db.Exec(`UPDATE nodes SET disk_ino = NULL, disk_mtime = NULL`)
	before := e.journalLen()
	if res := e.scan(); res.Changed() || e.journalLen() != before {
		t.Fatalf("adopting should be silent: %+v", res)
	}
	var ino *int64
	e.db.QueryRow(`SELECT disk_ino FROM nodes WHERE id = ?`, f.ID).Scan(&ino)
	if ino == nil {
		t.Fatal("disk state not recorded")
	}
}

// The data folder copied to another disk (cp -a, rsync -a): every file has a new inode, but the same size and
// time. That is the same file, taken in quietly: no new revision, no change for the apps to fetch, no hash or
// previews made again. An edit of the same size keeps being one (its time moves).
func TestScanTakesInAFileCopiedToAnotherDiskQuietly(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "photo.jpg", "the same bytes", "")
	path := e.disk("photo.jpg")
	old, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	var ino0 int64
	e.db.QueryRow(`SELECT disk_ino FROM nodes WHERE id = ?`, f.ID).Scan(&ino0)
	// As the copy does: a new file beside it (so a new inode), its time set to the old one's, put in its place.
	tmp := path + ".copy"
	if err := os.WriteFile(tmp, []byte("the same bytes"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(tmp, old.ModTime(), old.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	before := e.journalLen()
	if res := e.scan(); res.Changed() || e.journalLen() != before {
		t.Fatalf("a copied file is not a changed one: %+v", res)
	}
	if n, _ := e.d.Get(e.ctx, e.user.ID, f.ID); n.Rev != f.Rev || n.ContentHash == nil || *n.ContentHash != blake("the same bytes") {
		t.Fatalf("the file was taken as new: %+v", n)
	}
	var ino int64
	e.db.QueryRow(`SELECT disk_ino FROM nodes WHERE id = ?`, f.ID).Scan(&ino)
	if ino == ino0 {
		t.Fatal("the new inode was not recorded")
	}

	// The same size, another time: an edit.
	if err := os.WriteFile(path, []byte("other bytes, 14"[:14]), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, old.ModTime().Add(time.Second), old.ModTime().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if res := e.scan(); res.Updated != 1 {
		t.Fatalf("an edit of the same size was missed: %+v", res)
	}
}

func TestEventsAreSignalledAfterCommit(t *testing.T) {
	e := setup(t)
	ch, stop := e.d.Events().Subscribe(e.user.ID)
	defer stop()
	e.mkdir(e.root, "X")
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("no change signal")
	}
	other, stop2 := e.d.Events().Subscribe("someone-else")
	defer stop2()
	e.mkdir(e.root, "Y")
	select {
	case <-other:
		t.Fatal("other users must not be signalled")
	case <-time.After(50 * time.Millisecond):
	}
}

// What a scan finds is signalled too, the apps' lists hearing of it (K1777: the listing's own statements).
func TestScanSignalsWhatItAdds(t *testing.T) {
	e := setup(t)
	ch, stop := e.d.Events().Subscribe(e.user.ID)
	defer stop()
	if err := os.WriteFile(e.disk("from-outside.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.ScanUser(e.ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("no change signal")
	}
}

func TestWatcherPicksUpChangesQuickly(t *testing.T) {
	e := setup(t)
	s := e.d.NewScanner(0, true)
	s.Debounce = 50 * time.Millisecond
	ctx, cancel := context.WithCancel(e.ctx)
	defer cancel()
	go s.Run(ctx)
	time.Sleep(100 * time.Millisecond) // initial scan and watches

	e.write("dropped/in/by-hand.txt", "hello")
	deadline := time.After(5 * time.Second)
	for {
		if n, ok := e.find("dropped/in/by-hand.txt"); ok && n.ContentHash != nil {
			return
		}
		select {
		case <-deadline:
			t.Fatal("file added on disk was not picked up within 5 seconds")
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// While something is written all the time (a phone's long backup), there is never a quiet moment: what somebody put on the
// disk was then not seen before the end of it, also not by the periodic scan.
func TestWatcherDoesNotWaitForQuietForever(t *testing.T) {
	e := setup(t)
	s := e.d.NewScanner(0, true)
	s.Debounce, s.MostWait = 300*time.Millisecond, 600*time.Millisecond
	ctx, cancel := context.WithCancel(e.ctx)
	defer cancel()
	go s.Run(ctx)
	time.Sleep(100 * time.Millisecond)
	e.write("by-hand.txt", "hello")
	for start := time.Now(); time.Since(start) < 5*time.Second; time.Sleep(50 * time.Millisecond) {
		e.write("busy.txt", time.Now().String())
		if _, ok := e.find("by-hand.txt"); ok {
			return
		}
	}
	t.Fatal("a file added on disk was not picked up while another was being written")
}

// A photo put on the disk itself has its picture made at once, as an uploaded one (ADR 0052): it waited for
// the next look, up to ten minutes.
func TestPhotosFoundOnDiskArePreparedAtOnce(t *testing.T) {
	e := setup(t)
	s := e.d.NewScanner(0, true)
	s.Debounce = 50 * time.Millisecond
	ctx, cancel := context.WithCancel(e.ctx)
	defer cancel()
	go s.Run(ctx)
	time.Sleep(100 * time.Millisecond)
	e.write("camera/IMG_20260102_030405.jpg", "not read here")
	select {
	case <-e.d.PreparingWakes():
	case <-time.After(5 * time.Second):
		t.Fatal("nothing woke the job")
	}
}

func TestScanMoveIntoDeepNewFolder(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "thesis.pdf", "pdf", "")
	os.MkdirAll(e.disk("2026", "school", "final"), 0o750)
	os.Rename(e.disk("thesis.pdf"), e.disk("2026", "school", "final", "thesis.pdf"))
	res := e.scan()
	if res.Moved != 1 || res.Removed != 0 || res.Added != 3 {
		t.Fatalf("%+v", res)
	}
	if n := e.mustFind("2026/school/final/thesis.pdf"); n.ID != f.ID {
		t.Fatal("identity lost when moving into a new folder tree")
	}
}

func TestScanFileReplacedByFolder(t *testing.T) {
	e := setup(t)
	e.upload(e.root, "thing", "was a file", "")
	os.Remove(e.disk("thing"))
	os.MkdirAll(e.disk("thing"), 0o750)
	e.write("thing/inside.txt", "now a folder")
	e.upload(e.root, "x1", "a", "")
	e.upload(e.root, "x2", "b", "")
	e.upload(e.root, "x3", "c", "")
	res := e.scan()
	n := e.mustFind("thing")
	if n.Kind != "dir" || res.Removed != 1 {
		t.Fatalf("%+v %+v", n, res)
	}
	e.mustFind("thing/inside.txt")
}
