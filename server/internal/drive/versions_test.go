package drive_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func (e *env) blobs() int {
	n := 0
	filepath.WalkDir(filepath.Join(e.cfg.StateDir(), "versions"), func(p string, de os.DirEntry, err error) error {
		if err == nil && !de.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func TestVersionHistoryAndRestore(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "essay.txt", "draft one", "")
	e.upload(e.root, "essay.txt", "draft two", "replace")
	cur := e.upload(e.root, "essay.txt", "draft three", "replace")

	vs, err := e.d.Versions(e.ctx, e.user.ID, f.ID)
	if err != nil || len(vs) != 2 {
		t.Fatalf("%v %+v", err, vs)
	}
	oldest := vs[1]
	file, _, _, err := e.d.OpenVersion(e.ctx, e.user.ID, f.ID, oldest.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(file)
	file.Close()
	if string(b) != "draft one" {
		t.Fatalf("version content %q", b)
	}

	_, err = e.d.RestoreVersion(e.ctx, e.user.ID, f.ID, oldest.ID, cur.Rev-1)
	mustErr(t, err, drive.ErrStale)
	restored, err := e.d.RestoreVersion(e.ctx, e.user.ID, f.ID, oldest.ID, cur.Rev)
	if err != nil {
		t.Fatal(err)
	}
	if restored.ID != f.ID || readFile(t, e.disk("essay.txt")) != "draft one" {
		t.Fatalf("restore: %+v %q", restored, readFile(t, e.disk("essay.txt")))
	}
	// The content that was replaced is a version now: a restore can be undone.
	vs, _ = e.d.Versions(e.ctx, e.user.ID, f.ID)
	if len(vs) != 3 {
		t.Fatalf("after restore: %+v", vs)
	}
	file, _, _, _ = e.d.OpenVersion(e.ctx, e.user.ID, f.ID, vs[0].ID)
	b, _ = io.ReadAll(file)
	file.Close()
	if string(b) != "draft three" {
		t.Fatalf("newest version %q", b)
	}
	// The version restored from still exists, and its blob is intact.
	if file, _, _, err := e.d.OpenVersion(e.ctx, e.user.ID, f.ID, oldest.ID); err != nil {
		t.Fatalf("restoring must not consume the version: %v", err)
	} else {
		file.Close()
	}

	_, err = e.d.Versions(e.ctx, "someone-else", f.ID)
	mustErr(t, err, drive.ErrNotFound)
	_, _, _, err = e.d.OpenVersion(e.ctx, e.user.ID, f.ID, "nope")
	mustErr(t, err, drive.ErrVersionNotFound)
}

func TestVersionRetentionKeepsTheNewest(t *testing.T) {
	e := setup(t)
	start := time.Now()
	clock := start
	e.d.SetNow(func() time.Time { return clock })
	for i := 1; i <= 8; i++ {
		e.upload(e.root, "log.txt", fmt.Sprintf("content %d", i), "replace")
		clock = clock.Add(24 * time.Hour)
	}
	f := e.mustFind("log.txt")
	vs, _ := e.d.Versions(e.ctx, e.user.ID, f.ID)
	if len(vs) != 7 {
		t.Fatalf("versions: %d", len(vs))
	}
	// Ten days later, with a three-day limit: only the newest three survive.
	clock = clock.Add(10 * 24 * time.Hour)
	n, err := e.d.PruneVersions(e.ctx, 3*24*time.Hour)
	if err != nil || n != 4 {
		t.Fatalf("pruned %d, %v", n, err)
	}
	vs, _ = e.d.Versions(e.ctx, e.user.ID, f.ID)
	if len(vs) != drive.KeepNewestVersions {
		t.Fatalf("kept %d", len(vs))
	}
	before := e.blobs()
	freed, err := e.d.CollectVersionBlobs(e.ctx)
	if err != nil || freed == 0 || e.blobs() != before-4 {
		t.Fatalf("collect: freed %d, %d -> %d blobs, %v", freed, before, e.blobs(), err)
	}
	// What is left still opens.
	for _, v := range vs {
		file, _, _, err := e.d.OpenVersion(e.ctx, e.user.ID, f.ID, v.ID)
		if err != nil {
			t.Fatalf("kept version lost: %v", err)
		}
		file.Close()
	}
	if n, _ := e.d.PruneVersions(e.ctx, 0); n != 0 {
		t.Fatal("0 must keep versions for ever")
	}
}

func TestSharedBlobsAreKeptWhileReferenced(t *testing.T) {
	e := setup(t)
	// Two files had the same old content: one blob, two versions.
	e.upload(e.root, "a.txt", "same old", "")
	e.upload(e.root, "a.txt", "new a", "replace")
	e.upload(e.root, "b.txt", "same old", "")
	e.upload(e.root, "b.txt", "new b", "replace")
	if e.blobs() != 1 {
		t.Fatalf("blobs: %d", e.blobs())
	}
	a := e.mustFind("a.txt")
	e.d.Trash(e.ctx, e.user.ID, a.ID, a.Rev)
	e.purge(a.ID) // a's versions go with it
	e.d.CollectVersionBlobs(e.ctx)
	b := e.mustFind("b.txt")
	vs, _ := e.d.Versions(e.ctx, e.user.ID, b.ID)
	file, _, _, err := e.d.OpenVersion(e.ctx, e.user.ID, b.ID, vs[0].ID)
	if err != nil {
		t.Fatal("blob still used by b was collected")
	}
	content, _ := io.ReadAll(file)
	file.Close()
	if string(content) != "same old" {
		t.Fatalf("%q", content)
	}
	// Once nothing refers to it, it goes.
	e.d.Trash(e.ctx, e.user.ID, b.ID, b.Rev)
	e.purge(b.ID)
	e.d.CollectVersionBlobs(e.ctx)
	if e.blobs() != 0 {
		t.Fatalf("orphan blobs left: %d", e.blobs())
	}
}

func TestTrashEmptiesItselfAfterADelay(t *testing.T) {
	e := setup(t)
	clock := time.Now()
	e.d.SetNow(func() time.Time { return clock })
	old := e.upload(e.root, "old.txt", "x", "")
	e.d.Trash(e.ctx, e.user.ID, old.ID, old.Rev)
	clock = clock.Add(20 * 24 * time.Hour)
	recent := e.upload(e.root, "recent.txt", "y", "")
	e.d.Trash(e.ctx, e.user.ID, recent.ID, recent.Rev)
	clock = clock.Add(15 * 24 * time.Hour)

	n, err := e.d.PurgeOldTrash(e.ctx, 30*24*time.Hour)
	if err != nil || n != 1 {
		t.Fatalf("purged %d, %v", n, err)
	}
	trash, _ := e.d.ListTrash(e.ctx, e.user.ID)
	if len(trash) != 1 || trash[0].ID != recent.ID {
		t.Fatalf("trash: %+v", trash)
	}
	if n, _ := e.d.PurgeOldTrash(e.ctx, 0); n != 0 {
		t.Fatal("0 must keep the trash")
	}
	e.settle()
	if _, err := os.Stat(filepath.Join(e.cfg.StateDir(), "trash", old.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("purged content still on disk")
	}
}

// The revision is checked inside the commit: a change that lands while the
// old version is being copied is not overwritten, and a file that took over
// the name is not touched.
func TestRestoreVersionLosesToAConcurrentChange(t *testing.T) {
	setupFile := func(t *testing.T) (*env, drive.Node, string) {
		e := setup(t)
		e.upload(e.root, "a.txt", "one", "")
		n := e.upload(e.root, "a.txt", "two", "replace")
		vs, err := e.d.Versions(e.ctx, e.user.ID, n.ID)
		if err != nil || len(vs) != 1 {
			t.Fatalf("versions: %v %v", vs, err)
		}
		return e, n, vs[0].ID
	}

	t.Run("new content meanwhile", func(t *testing.T) {
		e, n, v := setupFile(t)
		e.d.SetBeforeRestoreCommit(func() { e.upload(e.root, "a.txt", "three", "replace") })
		_, err := e.d.RestoreVersion(e.ctx, e.user.ID, n.ID, v, n.Rev)
		mustErr(t, err, drive.ErrStale)
		if got := readFile(t, e.disk("a.txt")); got != "three" {
			t.Fatalf("content %q", got)
		}
	})

	t.Run("renamed, and another file took the name", func(t *testing.T) {
		e, n, v := setupFile(t)
		e.d.SetBeforeRestoreCommit(func() {
			name := "moved.txt"
			if _, err := e.d.Update(e.ctx, e.user.ID, n.ID, n.Rev, drive.Change{Name: &name}); err != nil {
				t.Fatal(err)
			}
			// The same revision as the restored file had: only its identity tells them apart.
			e.upload(e.root, "a.txt", "another file", "")
			if other := e.upload(e.root, "a.txt", "someone else", "replace"); other.Rev != n.Rev {
				t.Fatalf("revision %d, want %d", other.Rev, n.Rev)
			}
		})
		_, err := e.d.RestoreVersion(e.ctx, e.user.ID, n.ID, v, n.Rev)
		mustErr(t, err, drive.ErrStale)
		if got := readFile(t, e.disk("a.txt")); got != "someone else" {
			t.Fatalf("the other file became %q", got)
		}
		if entries, _ := os.ReadDir(filepath.Join(e.cfg.StateDir(), "uploads")); len(entries) != 0 {
			t.Fatalf("temporary file left behind: %v", entries)
		}
	})
}

// A file deleted for good takes its old versions with it at once (a move into the vault deletes the
// original so), not at the next collection; a content another file's version still has stays.
func TestPurgeTakesTheOldVersionsAtOnce(t *testing.T) {
	e := setup(t)
	letter := e.upload(e.root, "letter.txt", "first draft", "")
	e.upload(e.root, "letter.txt", "second draft", "replace")
	other := e.upload(e.root, "other.txt", "first draft", "")
	e.upload(e.root, "other.txt", "something else", "replace") // its old version is the same content
	if n := e.blobs(); n != 1 {
		t.Fatalf("%d stored contents before, want 1 (the shared first draft)", n)
	}
	lonely := e.upload(e.root, "lonely.txt", "only mine", "")
	e.upload(e.root, "lonely.txt", "changed", "replace")
	if n := e.blobs(); n != 2 {
		t.Fatalf("%d stored contents, want 2", n)
	}
	for _, n := range []drive.Node{letter, lonely} {
		got, err := e.d.Get(e.ctx, e.user.ID, n.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.d.Trash(e.ctx, e.user.ID, got.ID, got.Rev); err != nil {
			t.Fatal(err)
		}
		if err := e.purge(got.ID); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.blobs(); n != 1 {
		t.Fatalf("%d stored contents after, want 1: the first draft other.txt still has", n)
	}
	_ = other
}
