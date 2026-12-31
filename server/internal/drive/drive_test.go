package drive_test

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zeebo/blake3"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/migrate"
	"github.com/keptbox/keptbox/server/internal/share"
)

type env struct {
	t    *testing.T
	cfg  config.Config
	db   *sql.DB
	d    *drive.Drive
	user auth.User
	root drive.Node
	ctx  context.Context
}

func setup(t *testing.T) *env {
	t.Helper()
	return setupWith(t, nil)
}

func setupWith(t *testing.T, disks []config.Disk) *env {
	t.Helper()
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir(), Disks: disks}
	filesApart(t, cfg)
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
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
	return &env{t: t, cfg: cfg, db: database, d: d, user: u, root: root, ctx: ctx}
}

// fastApart puts the database into a fast folder of its own when KEPT_TEST_FAST is set (KEPT_FAST_DIR, ADR 0139).
func fastApart(t *testing.T, cfg *config.Config) {
	t.Helper()
	if os.Getenv("KEPT_TEST_FAST") != "" && cfg.FastDir == "" {
		inFastFolder(t, cfg, t.TempDir())
	}
}

func inFastFolder(t *testing.T, cfg *config.Config, dir string) {
	t.Helper()
	err := cfg.BeginFast(dir)
	if err == nil {
		err = cfg.SwitchFast(dir)
	}
	if err == nil {
		*cfg, err = cfg.WithFast(dir)
	}
	if err == nil {
		err = cfg.EnsureDirs()
	}
	if err != nil || cfg.FastDir != dir {
		t.Fatalf("a fast folder at %s: %v", dir, err)
	}
}

// filesApart puts the accounts' folders on another file system, in a folder of the one KEPT_TEST_FILES names, as with files/ on a NAS and the rest
// beside the server: what goes from one to the other is then copied, and no rename.
func filesApart(t *testing.T, cfg config.Config) {
	t.Helper()
	other := os.Getenv("KEPT_TEST_FILES")
	if other == "" {
		return
	}
	dir, err := os.MkdirTemp(other, "kept-files-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := os.Symlink(dir, cfg.FilesDir()); err != nil {
		t.Fatal(err)
	}
}

// purge deletes an item in the trash for good and answers once its rows and files are gone.
func (e *env) purge(id string) error {
	if err := e.d.Purge(e.ctx, e.user.ID, id); err != nil {
		return err
	}
	return e.d.FinishDeleting(e.ctx)
}

// settle has the server do what it does in the background after a deletion for good.
func (e *env) settle() {
	e.t.Helper()
	if err := e.d.FinishDeleting(e.ctx); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) disk(parts ...string) string {
	return filepath.Join(append([]string{e.cfg.FilesDir(), "alice"}, parts...)...)
}

func (e *env) mkdir(parent drive.Node, name string) drive.Node {
	e.t.Helper()
	n, err := e.d.Mkdir(e.ctx, e.user.ID, parent.ID, name, false)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) upload(parent drive.Node, name, content, onConflict string) drive.Node {
	e.t.Helper()
	u, err := e.d.CreateUpload(e.ctx, e.user.ID, parent.ID, name, int64(len(content)), onConflict)
	if err != nil {
		e.t.Fatal(err)
	}
	_, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader(content))
	if err != nil {
		e.t.Fatal(err)
	}
	if n == nil {
		e.t.Fatal("upload did not complete")
	}
	return *n
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func blake(s string) string {
	h := blake3.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func mustErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got error %v, want %v", err, want)
	}
}

func TestMkdirAndList(t *testing.T) {
	e := setup(t)
	docs := e.mkdir(e.root, "Docs")
	e.mkdir(e.root, "Archive")
	e.upload(e.root, "readme.txt", "hi", "")

	if st, err := os.Stat(e.disk("Docs")); err != nil || !st.IsDir() {
		t.Fatalf("folder not on disk: %v", err)
	}
	_, err := e.d.Mkdir(e.ctx, e.user.ID, e.root.ID, "docs", false)
	mustErr(t, err, drive.ErrConflict)

	again, err := e.d.Mkdir(e.ctx, e.user.ID, e.root.ID, "DOCS", true)
	if err != nil || again.ID != docs.ID {
		t.Fatalf("existOK should return the existing folder, got %v %v", again.ID, err)
	}

	list, err := e.d.List(e.ctx, e.user.ID, e.root.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range list {
		got = append(got, n.Name)
	}
	if strings.Join(got, ",") != "Archive,Docs,readme.txt" {
		t.Fatalf("list order: %v", got)
	}
}

func TestRenameAndMove(t *testing.T) {
	e := setup(t)
	a := e.mkdir(e.root, "A")
	b := e.mkdir(e.root, "B")
	f := e.upload(a, "draft.txt", "text", "")

	name := "final.txt"
	f, err := e.d.Update(e.ctx, e.user.ID, f.ID, f.Rev, drive.Change{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, e.disk("A", "final.txt")) != "text" {
		t.Fatal("rename not applied on disk")
	}

	_, err = e.d.Update(e.ctx, e.user.ID, f.ID, f.Rev-1, drive.Change{ParentID: &b.ID})
	mustErr(t, err, drive.ErrStale)

	f, err = e.d.Update(e.ctx, e.user.ID, f.ID, f.Rev, drive.Change{ParentID: &b.ID})
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, e.disk("B", "final.txt")) != "text" {
		t.Fatal("move not applied on disk")
	}
	if _, err := os.Stat(e.disk("A", "final.txt")); !os.IsNotExist(err) {
		t.Fatal("old path still exists")
	}

	// Folders cannot move into themselves.
	sub := e.mkdir(a, "sub")
	_, err = e.d.Update(e.ctx, e.user.ID, a.ID, a.Rev, drive.Change{ParentID: &sub.ID})
	mustErr(t, err, drive.ErrCycle)

	// Case-only rename is allowed.
	upper := "FINAL.txt"
	if _, err := e.d.Update(e.ctx, e.user.ID, f.ID, f.Rev, drive.Change{Name: &upper}); err != nil {
		t.Fatalf("case-only rename: %v", err)
	}
}

func TestRenameRefusesToOverwriteUntrackedFile(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "a.txt", "mine", "")
	if err := os.WriteFile(e.disk("b.txt"), []byte("not tracked"), 0o640); err != nil {
		t.Fatal(err)
	}
	name := "b.txt"
	_, err := e.d.Update(e.ctx, e.user.ID, f.ID, f.Rev, drive.Change{Name: &name})
	mustErr(t, err, drive.ErrDiskConflict)

	if readFile(t, e.disk("b.txt")) != "not tracked" || readFile(t, e.disk("a.txt")) != "mine" {
		t.Fatal("files on disk were changed")
	}
	cur, _ := e.d.Get(e.ctx, e.user.ID, f.ID)
	if cur.Name != "a.txt" || cur.Rev != f.Rev {
		t.Fatalf("database changed despite failure: %+v", cur)
	}
}

func TestTrashRestorePurge(t *testing.T) {
	e := setup(t)
	dir := e.mkdir(e.root, "Photos")
	pic := e.upload(dir, "cat.jpg", "meow", "")

	if err := e.d.Trash(e.ctx, e.user.ID, dir.ID, dir.Rev); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(e.disk("Photos")); !os.IsNotExist(err) {
		t.Fatal("trashed folder still in files/")
	}
	if readFile(t, filepath.Join(e.cfg.StateDir(), "trash", dir.ID, "cat.jpg")) != "meow" {
		t.Fatal("content not in trash")
	}
	if _, err := e.d.Get(e.ctx, e.user.ID, pic.ID); !errors.Is(err, drive.ErrNotFound) {
		t.Fatal("child of a trashed folder must not be reachable")
	}
	trash, _ := e.d.ListTrash(e.ctx, e.user.ID)
	if len(trash) != 1 || trash[0].ID != dir.ID {
		t.Fatalf("trash: %+v", trash)
	}

	// A new "Photos" takes the name; restoring must not clobber it.
	e.mkdir(e.root, "Photos")
	restored, err := e.d.Restore(e.ctx, e.user.ID, dir.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Name != "Photos (2)" || readFile(t, e.disk("Photos (2)", "cat.jpg")) != "meow" {
		t.Fatalf("restore: %+v", restored)
	}

	if err := e.d.Trash(e.ctx, e.user.ID, restored.ID, restored.Rev); err != nil {
		t.Fatal(err)
	}
	if err := e.purge(restored.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.cfg.StateDir(), "trash", dir.ID)); !os.IsNotExist(err) {
		t.Fatal("purged content still on disk")
	}
	var n int
	e.db.QueryRow(`SELECT count(*) FROM nodes WHERE id IN (?, ?)`, dir.ID, pic.ID).Scan(&n)
	if n != 0 {
		t.Fatal("purged rows remain")
	}
}

func TestPurgeKeepsSeparatelyTrashedChildren(t *testing.T) {
	e := setup(t)
	dir := e.mkdir(e.root, "Work")
	doc := e.upload(dir, "plan.md", "# plan", "")
	if err := e.d.Trash(e.ctx, e.user.ID, doc.ID, doc.Rev); err != nil {
		t.Fatal(err)
	}
	dir, _ = e.d.Get(e.ctx, e.user.ID, dir.ID)
	if err := e.d.Trash(e.ctx, e.user.ID, dir.ID, dir.Rev); err != nil {
		t.Fatal(err)
	}
	if err := e.purge(dir.ID); err != nil {
		t.Fatal(err)
	}
	r, err := e.d.Restore(e.ctx, e.user.ID, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if *r.ParentID != e.root.ID || readFile(t, e.disk("plan.md")) != "# plan" {
		t.Fatalf("child should restore to root: %+v", r)
	}
}

func TestUploadResumes(t *testing.T) {
	e := setup(t)
	content := "0123456789abcdefghij"
	u, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "data.bin", int64(len(content)), "")
	if err != nil {
		t.Fatal(err)
	}
	// The connection drops after 7 bytes.
	_, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, io.MultiReader(strings.NewReader(content[:7]), errReader{}))
	if err == nil || n != nil {
		t.Fatalf("expected an interrupted write, got node=%v err=%v", n, err)
	}
	got, _ := e.d.GetUpload(e.ctx, e.user.ID, u.ID)
	if got.Received != 7 {
		t.Fatalf("received = %d, want 7", got.Received)
	}

	_, _, err = e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 3, strings.NewReader(content[3:]))
	mustErr(t, err, drive.ErrOffsetMismatch)

	_, n, err = e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 7, strings.NewReader(content[7:]))
	if err != nil || n == nil {
		t.Fatalf("finish: %v", err)
	}
	if *n.ContentHash != blake(content) || n.Size != int64(len(content)) {
		t.Fatalf("bad node %+v", n)
	}
	if readFile(t, e.disk("data.bin")) != content {
		t.Fatal("content mismatch on disk")
	}
	if _, err := e.d.GetUpload(e.ctx, e.user.ID, u.ID); !errors.Is(err, drive.ErrNotFound) {
		t.Fatal("upload session should be gone")
	}
}

func TestUploadResumesAfterRestart(t *testing.T) {
	e := setup(t)
	content := strings.Repeat("kept", 1000)
	u, _ := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "big.txt", int64(len(content)), "")
	e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader(content[:1500]))

	// A fresh Drive has lost the in-memory hash state.
	d2 := drive.New(e.db, e.cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	_, n, err := d2.WriteUpload(e.ctx, e.user.ID, u.ID, 1500, strings.NewReader(content[1500:]))
	if err != nil || n == nil {
		t.Fatal(err)
	}
	if *n.ContentHash != blake(content) {
		t.Fatal("hash wrong after restart")
	}
}

func TestEmptyUpload(t *testing.T) {
	e := setup(t)
	n := e.upload(e.root, "empty.txt", "", "")
	if n.Size != 0 || readFile(t, e.disk("empty.txt")) != "" {
		t.Fatalf("%+v", n)
	}
}

func TestUploadConflicts(t *testing.T) {
	e := setup(t)
	first := e.upload(e.root, "report.pdf", "v1", "")

	renamed := e.upload(e.root, "Report.pdf", "other", "rename")
	if renamed.Name != "Report (2).pdf" {
		t.Fatalf("rename: got %q", renamed.Name)
	}

	_, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "report.pdf", 2, "fail")
	mustErr(t, err, drive.ErrConflict)

	v2 := e.upload(e.root, "report.pdf", "v2", "replace")
	if v2.ID != first.ID || v2.Rev != first.Rev+1 {
		t.Fatalf("replace should keep the node: %+v", v2)
	}
	if readFile(t, e.disk("report.pdf")) != "v2" {
		t.Fatal("new content not on disk")
	}
	var rev int64
	var sum string
	if err := e.db.QueryRow(`SELECT rev, content_hash FROM node_versions WHERE node_id = ?`, first.ID).Scan(&rev, &sum); err != nil {
		t.Fatal(err)
	}
	if rev != first.Rev || sum != blake("v1") {
		t.Fatalf("version row: rev=%d", rev)
	}
	if readFile(t, filepath.Join(e.cfg.StateDir(), "versions", sum[:2], sum)) != "v1" {
		t.Fatal("old content not kept")
	}

	same := e.upload(e.root, "report.pdf", "v2", "replace")
	if same.Rev != v2.Rev {
		t.Fatal("identical content must not create a new revision")
	}
}

func TestUploadAvoidsUntrackedFileOnDisk(t *testing.T) {
	e := setup(t)
	os.WriteFile(e.disk("notes.txt"), []byte("put here by hand"), 0o640)
	n := e.upload(e.root, "notes.txt", "uploaded", "")
	if n.Name != "notes (2).txt" || readFile(t, e.disk("notes.txt")) != "put here by hand" {
		t.Fatalf("untracked file was touched or name not changed: %q", n.Name)
	}
}

func TestChangesJournal(t *testing.T) {
	e := setup(t)
	dir := e.mkdir(e.root, "D")
	f := e.upload(dir, "f.txt", "x", "")
	name := "g.txt"
	f, _ = e.d.Update(e.ctx, e.user.ID, f.ID, f.Rev, drive.Change{Name: &name})
	e.d.Trash(e.ctx, e.user.ID, f.ID, f.Rev)

	all, cursor, more, err := e.d.Changes(e.ctx, e.user.ID, 0, 100)
	if err != nil || more {
		t.Fatal(err)
	}
	var ops []string
	for _, c := range all {
		ops = append(ops, c.Op)
	}
	if strings.Join(ops, ",") != "create,create,create,move,trash" { // root, D, f.txt, rename, trash
		t.Fatalf("ops: %v", ops)
	}

	page, next, more, _ := e.d.Changes(e.ctx, e.user.ID, 0, 2)
	if len(page) != 2 || !more || next != page[1].Seq {
		t.Fatalf("pagination: %d %v %d", len(page), more, next)
	}
	rest, _, _, _ := e.d.Changes(e.ctx, e.user.ID, cursor, 10)
	if len(rest) != 0 {
		t.Fatal("nothing should follow the latest cursor")
	}
}

func TestOtherUsersCannotSeeNodes(t *testing.T) {
	e := setup(t)
	dir := e.mkdir(e.root, "Private")
	_, err := e.d.Get(e.ctx, "someone-else", dir.ID)
	mustErr(t, err, drive.ErrNotFound)
	_, err = e.d.List(e.ctx, "someone-else", dir.ID)
	mustErr(t, err, drive.ErrNotFound)
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

func TestConcurrentUploadsWithSameName(t *testing.T) {
	e := setup(t)
	const n = 12
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			content := strings.Repeat("x", i+1)
			u, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "same.txt", int64(len(content)), "rename")
			if err != nil {
				errs <- err
				return
			}
			if _, _, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader(content)); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	list, _ := e.d.List(e.ctx, e.user.ID, e.root.ID)
	seen := map[string]bool{}
	for _, it := range list {
		if seen[it.Name] {
			t.Fatalf("duplicate name %q", it.Name)
		}
		seen[it.Name] = true
		if readFile(t, e.disk(it.Name)) != strings.Repeat("x", int(it.Size)) {
			t.Fatalf("%s: content does not match its size", it.Name)
		}
	}
	if len(list) != n {
		t.Fatalf("got %d files, want %d", len(list), n)
	}
}

func TestUploadsKeepDiskSpaceFree(t *testing.T) {
	e := setup(t)
	free := int64(drive.DiskReserve + 1000)
	e.d.SetStatfs(func(string) (int64, int64, bool) { return free, 10 * free, true })

	if _, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "fits.bin", 600, ""); err != nil {
		t.Fatalf("fits: %v", err)
	}
	// 600 are already promised to the first upload; 600 more would eat into the reserve.
	_, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "toomuch.bin", 600, "")
	mustErr(t, err, drive.ErrDiskFull)

	if err := e.d.Full(); err != nil {
		t.Errorf("there is room beside the reserve: %v", err)
	}
	free = drive.DiskReserve - 1
	mustErr(t, e.d.Full(), drive.ErrDiskFull)

	// Unknown free space (e.g. unsupported platform) does not block uploads.
	e.d.SetStatfs(func(string) (int64, int64, bool) { return 0, 0, false })
	if _, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "unknown.bin", 600, ""); err != nil {
		t.Fatal(err)
	}
}

// SpaceLeft is what a WebDAV PUT of unknown size may still write: the
// tightest of the quota and the disk (minus the reserve), with what running
// uploads still have to send already taken off.
func TestSpaceLeft(t *testing.T) {
	e := setup(t)
	e.d.SetStatfs(func(string) (int64, int64, bool) { return 0, 0, false })
	if _, _, ok, err := e.d.SpaceLeft(e.ctx, e.user.ID); err != nil || ok {
		t.Fatalf("no quota, unknown disk: ok=%v err=%v", ok, err)
	}

	free := int64(drive.DiskReserve + 1000)
	e.d.SetStatfs(func(string) (int64, int64, bool) { return free, 10 * free, true })
	left, full, ok, err := e.d.SpaceLeft(e.ctx, e.user.ID)
	if err != nil || !ok || left != 1000 || full != drive.ErrDiskFull {
		t.Fatalf("disk: %d %v %v %v", left, full, ok, err)
	}
	if _, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "running.bin", 300, ""); err != nil {
		t.Fatal(err)
	}
	if left, _, _, _ = e.d.SpaceLeft(e.ctx, e.user.ID); left != 700 {
		t.Fatalf("with a running upload: %d", left)
	}

	// A quota tighter than the disk: 500 - 100 stored - 300 promised.
	e.upload(e.root, "stored.txt", strings.Repeat("x", 100), "")
	if _, err := e.db.Exec(`UPDATE users SET quota_bytes = 500 WHERE id = ?`, e.user.ID); err != nil {
		t.Fatal(err)
	}
	left, full, ok, err = e.d.SpaceLeft(e.ctx, e.user.ID)
	if err != nil || !ok || left != 100 || full != drive.ErrQuotaExceeded {
		t.Fatalf("quota: %d %v %v %v", left, full, ok, err)
	}
	// Already over: nothing, not a negative number.
	if _, err := e.db.Exec(`UPDATE users SET quota_bytes = 50 WHERE id = ?`, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if left, _, _, _ = e.d.SpaceLeft(e.ctx, e.user.ID); left != 0 {
		t.Fatalf("over quota: %d", left)
	}
}

// Uploads started through a link that stopped working (revoked, expired,
// owner disabled) reserve nothing, cannot be continued, and are cleaned up.
func TestUploadsOfADeadLinkAreReleased(t *testing.T) {
	for _, kill := range []struct{ name, sql string }{
		{"revoked", `UPDATE share_links SET revoked_at = 1`},
		{"expired", `UPDATE share_links SET expires_at = 1`},
		{"owner disabled", `UPDATE users SET disabled_at = 1`},
	} {
		t.Run(kill.name, func(t *testing.T) {
			e := setup(t)
			free := int64(drive.DiskReserve + 1000)
			e.d.SetStatfs(func(string) (int64, int64, bool) { return free, 10 * free, true })
			sh, err := share.New(e.ctx, e.db)
			if err != nil {
				t.Fatal(err)
			}
			inbox := e.mkdir(e.root, "Inbox")
			l, err := sh.Create(e.ctx, e.user.ID, inbox.ID, true, share.Options{AllowUpload: true})
			if err != nil {
				t.Fatal(err)
			}
			u, err := e.d.CreateUploadVia(e.ctx, e.user.ID, inbox.ID, "held.bin", 1000, "rename", l.ID)
			if err != nil {
				t.Fatal(err)
			}
			if left, _, _, _ := e.d.SpaceLeft(e.ctx, e.user.ID); left != 0 {
				t.Fatalf("while the link works: %d left", left)
			}
			if _, err := e.db.Exec(kill.sql); err != nil {
				t.Fatal(err)
			}
			if left, _, _, _ := e.d.SpaceLeft(e.ctx, e.user.ID); left != 1000 {
				t.Fatalf("after the link stopped: %d left, want 1000", left)
			}
			_, err = e.d.GetUpload(e.ctx, e.user.ID, u.ID)
			mustErr(t, err, drive.ErrNotFound)
			if err := e.d.CleanupUploads(e.ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(e.cfg.StateDir(), "uploads", u.ID)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("partial file still there: %v", err)
			}
			// The owner's own uploads are not affected by any of this.
			if _, err := e.db.Exec(`UPDATE users SET disabled_at = NULL`); err != nil {
				t.Fatal(err)
			}
			mine, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "mine.bin", 10, "")
			if err != nil {
				t.Fatal(err)
			}
			if err := e.d.CleanupUploads(e.ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := e.d.GetUpload(e.ctx, e.user.ID, mine.ID); err != nil {
				t.Fatalf("own upload after cleanup: %v", err)
			}
		})
	}
}

// Search with filters (the owner, 2026-12-12): a kind or folders, endings, larger than, changed lately, the hidden
// left out when asked. With a filter the name may be left empty: all files over a size, say. The trash and the
// vault stay out, and another's files.
func TestSearchFilters(t *testing.T) {
	e := setup(t)
	pics := e.mkdir(e.root, "Pictures")
	jpg := e.upload(pics, "beach.jpg", strings.Repeat("p", 3000), "")
	notes := e.upload(pics, "beach-notes.txt", "x", "")
	e.upload(e.root, "Beach report.PDF", strings.Repeat("d", 5000), "")
	e.upload(e.root, "beach.mp4", strings.Repeat("v", 9000), "")
	e.mkdir(e.root, "Beach trips")
	dot := e.mkdir(e.root, ".config")
	conf := e.upload(dot, "beach.conf", "x", "")
	e.upload(e.root, ".beach-secret", "x", "")
	old := e.upload(e.root, "beach-old.jpg", strings.Repeat("o", 4000), "")
	e.db.Exec(`UPDATE nodes SET mtime = ? WHERE id = ?`, time.Now().AddDate(0, 0, -40).UnixMilli(), old.ID)
	gone := e.upload(e.root, "beach-gone.jpg", strings.Repeat("g", 4000), "")
	gone, _ = e.d.Get(e.ctx, e.user.ID, gone.ID)
	e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev)

	found := func(q drive.SearchQuery) string {
		t.Helper()
		res, err := e.d.SearchWith(e.ctx, e.user.ID, q, 50)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, n := range res {
			out = append(out, n.Name)
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	cases := []struct {
		q    drive.SearchQuery
		want string
	}{
		{drive.SearchQuery{Q: "beach"}, ".beach-secret,Beach report.PDF,Beach trips,beach-notes.txt,beach-old.jpg,beach.conf,beach.jpg,beach.mp4"}, // hidden ones too, as before
		{drive.SearchQuery{Q: "beach", NoHidden: true}, "Beach report.PDF,Beach trips,beach-notes.txt,beach-old.jpg,beach.jpg,beach.mp4"},
		{drive.SearchQuery{Q: "beach", Category: drive.CategoryImages}, "beach-old.jpg,beach.jpg"},
		{drive.SearchQuery{Q: "beach", Category: drive.SearchFolders}, "Beach trips"},
		{drive.SearchQuery{Q: "beach", Ext: []string{"pdf", "mp4"}}, "Beach report.PDF,beach.mp4"},
		{drive.SearchQuery{Q: "beach", MinSize: 4000}, "Beach report.PDF,beach-old.jpg,beach.mp4"},
		{drive.SearchQuery{Q: "beach", Category: drive.CategoryImages, ModifiedSince: time.Now().AddDate(0, 0, -7).UnixMilli()}, "beach.jpg"},
		{drive.SearchQuery{MinSize: 5000}, "Beach report.PDF,beach.mp4"}, // no name: everything over the size
		{drive.SearchQuery{Ext: []string{"conf"}}, "beach.conf"},         // in a hidden folder, found unless left out
		{drive.SearchQuery{Ext: []string{"conf"}, NoHidden: true}, ""},
		{drive.SearchQuery{}, ""}, // nothing asked, nothing found
	}
	for _, c := range cases {
		if got := found(c.q); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.q, got, c.want)
		}
	}
	if res, _ := e.d.SearchWith(e.ctx, "someone-else", drive.SearchQuery{MinSize: 1}, 50); len(res) != 0 {
		t.Fatal("other users' files must not be found")
	}
	// The hits inside files answer to the same filters.
	hits := []drive.ContentHit{{Node: jpg}, {Node: notes}, {Node: conf}, {Node: gone}}
	kept := func(q drive.SearchQuery) string {
		var out []string
		for _, h := range e.d.SearchHits(e.ctx, e.user.ID, q, hits) {
			out = append(out, h.Node.Name)
		}
		return strings.Join(out, ",")
	}
	if got := kept(drive.SearchQuery{Q: "x", NoHidden: true}); got != "beach.jpg,beach-notes.txt" {
		t.Errorf("no hidden: %q", got)
	}
	if got := kept(drive.SearchQuery{Q: "x", Category: drive.CategoryImages}); got != "beach.jpg" {
		t.Errorf("images: %q", got)
	}
	if got := kept(drive.SearchQuery{Q: "x", MinSize: 2000}); got != "beach.jpg" {
		t.Errorf("min size: %q", got)
	}
	if got := kept(drive.SearchQuery{Q: "x", Ext: []string{"conf"}}); got != "beach.conf" {
		t.Errorf("ext: %q", got)
	}
}

func TestSearch(t *testing.T) {
	e := setup(t)
	docs := e.mkdir(e.root, "Belgeler")
	e.upload(docs, "Fatura-2026.PDF", "x", "")
	e.upload(e.root, "faturalar.xlsx", "x", "")
	e.upload(e.root, "100%_done.txt", "x", "")
	e.upload(e.root, "100x_done.txt", "x", "")
	old := e.mkdir(e.root, "Old")
	e.upload(old, "fatura-eski.pdf", "x", "")
	old, _ = e.d.Get(e.ctx, e.user.ID, old.ID)
	e.d.Trash(e.ctx, e.user.ID, old.ID, old.Rev)

	names := func(q string) string {
		res, err := e.d.Search(e.ctx, e.user.ID, q, 50)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, n := range res {
			out = append(out, n.Name)
		}
		return strings.Join(out, ",")
	}
	if got := names("FATURA"); got != "Fatura-2026.PDF,faturalar.xlsx" { // case-insensitive, trashed folder's content left out
		t.Fatalf("FATURA: %q", got)
	}
	if got := names("belge"); got != "Belgeler" {
		t.Fatalf("belge: %q", got)
	}
	if got := names("100%"); got != "100%_done.txt" { // % and _ are literal, not wildcards
		t.Fatalf("100%%: %q", got)
	}
	if got := names("   "); got != "" {
		t.Fatalf("blank: %q", got)
	}
	if res, _ := e.d.Search(e.ctx, "someone-else", "fatura", 50); len(res) != 0 {
		t.Fatal("other users' files must not be found")
	}
}
