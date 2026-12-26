package backup

import (
	"context"
	"crypto/sha256"
	"errors"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

var at = time.Date(2026, 11, 6, 3, 0, 0, 0, time.UTC)

func newSHA() hash.Hash { return sha256.New() }

func mirror(t *testing.T, dir string, src Source, when time.Time) Result {
	t.Helper()
	res, err := Mirror(context.Background(), dir, "alice", src, newSHA, when)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func read(t *testing.T, parts ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(parts...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPlainCopyIsOrdinaryFiles(t *testing.T) {
	dir := t.TempDir()
	if err := PrepareMirror(dir, "alice"); err != nil {
		t.Fatal(err)
	}
	src := &memSource{files: map[string]string{"docs/note.txt": "readable", "Türkçe ad.txt": "çalışıyor", "empty.txt": ""}}
	if res := mirror(t, dir, src, at); res.Uploaded != 3 || res.Files != 3 {
		t.Fatalf("%+v", res)
	}
	if got := read(t, dir, "alice", "files", "docs", "note.txt"); got != "readable" {
		t.Fatal(got)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "alice", "files", "docs", "note.txt")); fi.ModTime().UnixMilli() != 1700000000000 {
		t.Fatal("the date was not kept")
	}
	if res := mirror(t, dir, src, at.Add(time.Hour)); res.Uploaded != 0 || res.Files != 3 {
		t.Fatalf("second run sent again: %+v", res)
	}
}

// A mistake at the source must not take the copy with it.
func TestDeletedAndChangedFilesStayForAWhile(t *testing.T) {
	dir := t.TempDir()
	PrepareMirror(dir, "alice")
	src := &memSource{files: map[string]string{"a.txt": "first", "docs/gone.txt": "bye"}}
	mirror(t, dir, src, at)

	src.files = map[string]string{"a.txt": "encrypted by ransomware"}
	mirror(t, dir, src, at.Add(time.Hour))
	if got := read(t, dir, "alice", "files", "a.txt"); got != "encrypted by ransomware" {
		t.Fatal(got)
	}
	stamp := at.Add(time.Hour).UTC().Format(mirrorStamp)
	if got := read(t, dir, "alice", mirrorDeleted, stamp, "a.txt"); got != "first" {
		t.Fatalf("the old contents: %q", got)
	}
	if got := read(t, dir, "alice", mirrorDeleted, stamp, "docs", "gone.txt"); got != "bye" {
		t.Fatalf("the deleted file: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "alice", "files", "docs", "gone.txt")); err == nil {
		t.Fatal("the deleted file is still in the copy")
	}

	mirror(t, dir, src, at.AddDate(0, 0, MirrorKeepDays-1))
	if _, err := os.Stat(filepath.Join(dir, "alice", mirrorDeleted, stamp)); err != nil {
		t.Fatal("removed too early")
	}
	mirror(t, dir, src, at.AddDate(0, 0, MirrorKeepDays+1))
	if _, err := os.Stat(filepath.Join(dir, "alice", mirrorDeleted, stamp)); err == nil {
		t.Fatal("kept for ever")
	}
}

// An unmounted disk: nothing may be written into the empty folder it leaves.
func TestUnmountedCopyDiskWritesNothing(t *testing.T) {
	dir := t.TempDir()
	_, err := Mirror(context.Background(), dir, "alice", &memSource{files: map[string]string{"a.txt": "a"}}, newSHA, at)
	if !errors.Is(err, ErrTargetGone) {
		t.Fatal(err)
	}
	if list, _ := os.ReadDir(dir); len(list) != 0 {
		t.Fatalf("wrote into the mount point: %v", list)
	}
}

func TestEmptySourceLeavesTheCopyAlone(t *testing.T) {
	dir := t.TempDir()
	PrepareMirror(dir, "alice")
	mirror(t, dir, &memSource{files: map[string]string{"a.txt": "a"}}, at)
	if _, err := Mirror(context.Background(), dir, "alice", &emptySource{}, newSHA, at.Add(time.Hour)); err == nil {
		t.Fatal("an empty source must be reported")
	}
	if got := read(t, dir, "alice", "files", "a.txt"); got != "a" {
		t.Fatal(got)
	}
}

type emptySource struct{ memSource }

func (*emptySource) Entries(context.Context) ([]Entry, error) { return nil, nil }

// A file that cannot be read, or changes while read, keeps the good copy.
func TestBadFileKeepsTheCopyThatWasGood(t *testing.T) {
	dir := t.TempDir()
	PrepareMirror(dir, "alice")
	src := &memSource{files: map[string]string{"a.txt": "good", "b.txt": "fine"}}
	mirror(t, dir, src, at)
	src.files["a.txt"] = "half written"
	src.lie = map[string]bool{"a.txt": true}
	if res := mirror(t, dir, src, at.Add(time.Hour)); res.Skipped != 1 {
		t.Fatalf("%+v", res)
	}
	if got := read(t, dir, "alice", "files", "a.txt"); got != "good" {
		t.Fatalf("the copy was replaced: %q", got)
	}
	filepath.Walk(filepath.Join(dir, "alice"), func(p string, fi os.FileInfo, err error) error {
		if err == nil && (strings.HasSuffix(p, ".kept-partial") || strings.HasSuffix(p, ".old")) {
			t.Errorf("left behind: %s", p)
		}
		return nil
	})
}

func TestPlainCopyStaysInItsFolder(t *testing.T) {
	dir := t.TempDir()
	PrepareMirror(dir, "alice")
	mirror(t, dir, &memSource{files: map[string]string{"a.txt": "good"}}, at)
	for _, p := range []string{"../../outside.txt", ".", "", "a.txt/..", "/a.txt"} {
		if _, err := Mirror(context.Background(), dir, "alice", &memSource{files: map[string]string{p: "x"}}, newSHA, at.Add(time.Hour)); err == nil {
			t.Fatalf("%q was accepted", p)
		}
		if got := read(t, dir, "alice", "files", "a.txt"); got != "good" {
			t.Fatalf("%q: the copy holds %q", p, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "outside.txt")); err == nil {
		t.Fatal("wrote outside")
	}
}

func fullDisk(t *testing.T, free int64) {
	t.Helper()
	old := freeSpace
	freeSpace = func(string) (int64, bool) { return free, true }
	t.Cleanup(func() { freeSpace = old })
}

// A target too small is known before anything is written, and said plainly.
func TestFullDiskStopsBeforeStarting(t *testing.T) {
	dir := t.TempDir()
	PrepareMirror(dir, "alice")
	src := &memSource{files: map[string]string{"a.txt": "first", "b.txt": "second file"}}
	mirror(t, dir, src, at)
	src.files["c.txt"] = strings.Repeat("x", 2000)
	src.files["a.txt"] = "changed!"
	fullDisk(t, 1000)
	_, err := Mirror(context.Background(), dir, "alice", src, newSHA, at.Add(time.Hour))
	if !errors.Is(err, ErrTargetFull) || !strings.Contains(err.Error(), "Choose fewer folders") {
		t.Fatalf("%v", err)
	}
	if got := read(t, dir, "alice", "files", "a.txt"); got != "first" {
		t.Fatalf("started anyway: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "alice", "files", "c.txt")); err == nil {
		t.Fatal("started anyway")
	}
	// What is already there needs no room.
	fullDisk(t, 0)
	delete(src.files, "c.txt")
	src.files["a.txt"] = "first"
	if _, err := Mirror(context.Background(), dir, "alice", src, newSHA, at.Add(2*time.Hour)); err != nil {
		t.Fatalf("nothing to send: %v", err)
	}
}

func TestFullFolderStopsAnEncryptedBackup(t *testing.T) {
	e := newRepo(t, &Folder{Dir: t.TempDir()})
	fullDisk(t, 10)
	if _, err := e.Run(context.Background(), &memSource{files: map[string]string{"a.txt": strings.Repeat("x", 500)}}); !errors.Is(err, ErrTargetFull) {
		t.Fatal(err)
	}
	if names, _ := e.Snapshots(context.Background()); len(names) != 0 {
		t.Fatalf("a snapshot was stored: %v", names)
	}
}

type quotaTarget struct{ Target }

func (quotaTarget) Put(context.Context, string, io.Reader) error {
	return errors.New("rclone rcat: exit status 1: googleapi: Error 403: storageQuotaExceeded")
}

// A cloud runs out of room in its own words, during the run.
func TestFullCloudIsReportedAsFull(t *testing.T) {
	e := newRepo(t, &Folder{Dir: t.TempDir()})
	e.Target = quotaTarget{e.Target}
	_, err := e.Run(context.Background(), &memSource{files: map[string]string{"a.txt": "a"}})
	if !errors.Is(err, ErrTargetFull) {
		t.Fatal(err)
	}
	if !errors.Is(fullError(syscall.ENOSPC), ErrTargetFull) {
		t.Fatal("a disk that fills up during the run")
	}
	if errors.Is(fullError(errors.New("connection reset")), ErrTargetFull) {
		t.Fatal("any error is not a full disk")
	}
}

// There was asked for room for what the copy held then. What came into it since does not fill the disk.
func TestAPlainCopyThatGrowsMeanwhileIsNotBroughtBackPastItsRoom(t *testing.T) {
	big := strings.Repeat("x", 1<<20)
	for name, grow := range map[string]string{"a file grew": "a.txt", "another came": "b.txt"} {
		from, to := t.TempDir(), t.TempDir()
		if err := os.WriteFile(filepath.Join(from, "a.txt"), []byte("a"), 0o600); err != nil {
			t.Fatal(err)
		}
		err := copyPlain(t.Context(), from, to, func(int64) error { return os.WriteFile(filepath.Join(from, grow), []byte(big), 0o600) }, func(Progress) {})
		if !errors.Is(err, errChanged) {
			t.Errorf("%s: %v", name, err)
		}
		if fi, err := os.Stat(filepath.Join(to, grow)); err == nil && fi.Size() > 1 {
			t.Errorf("%s: %d bytes", name, fi.Size())
		}
	}
}
