package drive_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// K1782 (audit A5): an upload link's byte limit holds when its folder is on a disk.
func TestALinksLimitHoldsOnADisk(t *testing.T) {
	e, _, top := writableDisk(t)
	if _, err := e.db.Exec(`INSERT INTO share_links (id, node_id, token_hash, allow_upload, max_upload_bytes, created_by, created_at)
		VALUES ('link-1', ?, 'hash-1', 1, 10, ?, 1)`, top.ID, e.user.ID); err != nil {
		t.Fatal(err)
	}
	_, err := e.d.CreateUploadVia(e.ctx, e.user.ID, top.ID, "big.bin", 20, "", "link-1")
	mustErr(t, err, drive.ErrLinkFull)
	if _, err := e.d.CreateUploadVia(e.ctx, e.user.ID, top.ID, "small.bin", 5, "", "link-1"); err != nil {
		t.Fatalf("within the limit: %v", err)
	}
	// The one under way counts: another 6 does not fit beside it.
	_, err = e.d.CreateUploadVia(e.ctx, e.user.ID, top.ID, "more.bin", 6, "", "link-1")
	mustErr(t, err, drive.ErrLinkFull)
}

// K1785 (audit A8): a disk's limit holds for every way in, not only an upload: unpacking a zip into it,
// WebDAV, and a file brought in from another service.
func TestEveryWayInKeepsADisksLimit(t *testing.T) {
	e, disk := setupRoots(t)
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, Limit: i64(10),
		People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
	top := e.child(e.root.ID, "Big")
	z := e.upload(e.root, "big.zip", makeZip(t, zipFile{name: "a.txt", body: strings.Repeat("z", 500)}), "")
	_, err := e.d.Extract(e.ctx, e.user.ID, z.ID, top.ID)
	mustErr(t, err, drive.ErrDiskLimit)

	tmp := filepath.Join(t.TempDir(), "w.txt")
	if err := os.WriteFile(tmp, []byte(strings.Repeat("w", 500)), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = e.d.ImportFile(e.ctx, e.user.ID, top.ID, "w.txt", tmp)
	mustErr(t, err, drive.ErrDiskLimit)

	_, err = e.d.BringIn(e.ctx, e.user.ID, top.ID, "b.txt", strings.NewReader(strings.Repeat("b", 500)), 500, 0)
	mustErr(t, err, drive.ErrDiskLimit)
	if got := e.namesIn(top.ID); len(got) != 1 { // Films, from before
		t.Fatalf("something got in: %v", got)
	}
	// What fits still goes.
	if _, err := e.d.BringIn(e.ctx, e.user.ID, top.ID, "s.txt", strings.NewReader("12345"), 5, 0); err != nil {
		t.Fatalf("within the limit: %v", err)
	}
}

// K1784 (audit A7): bringing back an older, larger version is checked against the quota.
func TestBringingBackALargerVersionKeepsTheQuota(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "film.txt", strings.Repeat("x", 1000), "")
	cur := e.upload(e.root, "film.txt", "small now", "replace")
	if _, err := e.db.Exec(`UPDATE users SET quota_bytes = ? WHERE id = ?`, 200, e.user.ID); err != nil {
		t.Fatal(err)
	}
	vs, err := e.d.Versions(e.ctx, e.user.ID, f.ID)
	if err != nil || len(vs) != 1 {
		t.Fatalf("%v %+v", err, vs)
	}
	_, err = e.d.RestoreVersion(e.ctx, e.user.ID, f.ID, vs[0].ID, cur.Rev)
	mustErr(t, err, drive.ErrQuotaExceeded)
	if got := e.read(f.ID); got != "small now" {
		t.Fatalf("the file changed: %q", got)
	}
}

func TestBringInSumsWhatComes(t *testing.T) {
	e := setup(t)
	if e.d.BringingIn() {
		t.Fatal("nothing comes yet")
	}
	content := strings.Repeat("a photo ", 40_000)
	seen := false
	r := io.TeeReader(strings.NewReader(content), writerFunc(func(p []byte) (int, error) { seen = seen || e.d.BringingIn(); return len(p), nil }))
	n, err := e.d.BringIn(e.ctx, e.user.ID, e.root.ID, "a.txt", r, int64(len(content)), 0)
	if err != nil {
		t.Fatal(err)
	}
	same := e.upload(e.root, "same.txt", content, "")
	if n.ContentHash == nil || *n.ContentHash != *same.ContentHash || n.Size != int64(len(content)) || e.read(n.ID) != content {
		t.Fatalf("%+v, want the sum %s", n, *same.ContentHash)
	}
	if !seen || !e.d.BringingIn() {
		t.Fatal("while it comes, and a moment after, an import is under way")
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// An answer sent in chunks can end early without an error: what came is not the file, and is not kept as it.
func TestAnImportThatEndsEarlyIsNotKept(t *testing.T) {
	e := setup(t)
	if _, err := e.d.BringIn(e.ctx, e.user.ID, e.root.ID, "short.jpg", strings.NewReader("abc"), 100, 0); !errors.Is(err, drive.ErrImportShorter) {
		t.Errorf("%v", err)
	}
	if in := e.namesIn(e.root.ID); len(in) != 0 {
		t.Errorf("kept: %v", in)
	}
	for size, name := range map[int64]string{3: "said.txt", -1: "not said.txt"} {
		if n, err := e.d.BringIn(e.ctx, e.user.ID, e.root.ID, name, strings.NewReader("abc"), size, 0); err != nil || n.Size != 3 {
			t.Errorf("%s: %v %v", name, n.Size, err)
		}
	}
}
