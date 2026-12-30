package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A backup's folder can be on a disk that others write to as well, or come from somebody else altogether.

func TestNoLinkLeadsOutOfTheBackupsFolder(t *testing.T) {
	ctx := context.Background()
	outside, dir := t.TempDir(), t.TempDir()
	theirs := filepath.Join(outside, "precious.txt")
	if err := os.WriteFile(theirs, []byte("not of the backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "repo"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, to := range map[string]string{"config": theirs, "snapshots": outside, "blobs": outside} {
		if err := os.Symlink(to, filepath.Join(dir, "repo", name)); err != nil {
			t.Skip("no links here:", err)
		}
	}
	f := &Folder{Dir: dir}
	if r, err := f.Get(ctx, "repo/config"); err == nil {
		b, _ := io.ReadAll(r)
		r.Close()
		t.Errorf("read %q", b)
	}
	f.Delete(ctx, "repo/snapshots/precious.txt")
	if _, err := os.Stat(theirs); err != nil {
		t.Error("deleted a file outside:", err)
	}
	f.Put(ctx, "repo/blobs/new", strings.NewReader("x"))
	if _, err := os.Stat(filepath.Join(outside, "new")); err == nil {
		t.Error("wrote a file outside")
	}
	// The folder itself may be reached by a link: whoever set the server up chose it.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	f = &Folder{Dir: link}
	for _, name := range []string{"repo/config", "repo/a"} {
		if err := f.Put(ctx, name, strings.NewReader("x")); err != nil {
			t.Fatal(err)
		}
	}
	r, err := f.Get(ctx, "repo/a")
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	if err := f.Delete(ctx, "repo/a"); err != nil {
		t.Fatal(err)
	}
}

// stored puts content on the target as a backup does.
func stored(t *testing.T, e *Engine, content string) (blob string) {
	t.Helper()
	blob, err := e.Keys.blobName(sum(content))
	if err != nil {
		t.Fatal(err)
	}
	var sealed bytes.Buffer
	if err := e.Keys.seal(&sealed, strings.NewReader(content), e.blobPath(blob)); err != nil {
		t.Fatal(err)
	}
	if err := e.Target.Put(context.Background(), e.blobPath(blob), &sealed); err != nil {
		t.Fatal(err)
	}
	return blob
}

func (e *Engine) writeSnapshot(t *testing.T, name string, s Snapshot) {
	t.Helper()
	raw, err := e.Keys.sealJSON(s, name)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Target.Put(context.Background(), name, bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
}

func TestASnapshotCannotLieAboutItsSize(t *testing.T) {
	content := strings.Repeat("A", 2<<20)
	full := errors.New("no room")
	for name, size := range map[string]int64{"nothing": 0, "a little": 100, "less than nothing": -(10 << 20)} {
		t.Run(name, func(t *testing.T) {
			e := newRepo(t, &Folder{Dir: t.TempDir()})
			snap := e.Repo + "/snapshots/20260101T000000.000Z"
			e.writeSnapshot(t, snap, Snapshot{Time: 1, Entries: []Entry{{Path: "a.bin", Size: size, Mtime: 1, Hash: sum(content), Blob: stored(t, e, content)}}})
			e.Room = func(need int64) error {
				if need > 4096 {
					return full
				}
				return nil
			}
			dir := t.TempDir()
			if _, err := e.Restore(context.Background(), snap, dir); err == nil {
				t.Error("restored more than there was room for")
			} else if size >= 0 && !errors.Is(err, full) {
				t.Error(err)
			}
			if left, _ := os.ReadDir(dir); len(left) > 0 {
				t.Error("a part of it was left")
			}
			// With room it comes back, whatever was said.
			e.Room = func(int64) error { return nil }
			if _, err := e.Restore(context.Background(), snap, t.TempDir()); (err == nil) != (size >= 0) {
				t.Errorf("with room: %v", err)
			}
		})
	}
}

// A file in the backup can hold what a snapshot would say. It is not one.
func TestOnlyASnapshotIsRestored(t *testing.T) {
	e := newRepo(t, &Folder{Dir: t.TempDir()})
	raw, _ := json.Marshal(Snapshot{Time: 1, Entries: []Entry{{Path: "a.txt", Size: 5, Mtime: 1, Hash: sum("hello"), Blob: stored(t, e, "hello")}}})
	dir := t.TempDir()
	if _, err := e.Restore(context.Background(), e.blobPath(stored(t, e, string(raw))), dir); err == nil {
		t.Error("a file was taken for a snapshot")
	}
	if left, _ := os.ReadDir(dir); len(left) > 0 {
		t.Error("something of it was restored")
	}
}

// A plain copy writes a file under another name first. That name must not be one that a person's own file can have.
func TestThePlainCopyTakesNobodysName(t *testing.T) {
	dir := t.TempDir()
	if err := PrepareMirror(dir, "alice"); err != nil {
		t.Fatal(err)
	}
	src := &memSource{files: map[string]string{"a.txt": "one", "a.txt.old": "an old one of theirs", "a.txt.kept-partial": "theirs too"}}
	mirror(t, dir, src, at)
	src.files["a.txt"] = "two, changed"
	when := at.Add(time.Hour)
	mirror(t, dir, src, when)
	for name, want := range src.files {
		if b, err := os.ReadFile(filepath.Join(dir, "alice", "files", name)); err != nil || string(b) != want {
			t.Errorf("%s: %q, %v", name, b, err)
		}
	}
	if got := read(t, dir, "alice", ".deleted", when.Format(mirrorStamp), "a.txt"); got != "one" {
		t.Errorf("the version before: %q", got)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "alice", mirrorPart)); len(left) > 0 {
		t.Error("a part was left")
	}
}
