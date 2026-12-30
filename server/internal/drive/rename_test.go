//go:build unix

package drive_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
	newid "github.com/keptbox/keptbox/server/internal/ids"
)

// The rename itself refuses to replace, so a file that appears at the
// destination after the check (made outside KeptBox) survives.
func TestRenameNoReplaceIsAtomic(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "from"), []byte("moving"), 0o640)
	os.WriteFile(filepath.Join(dir, "to"), []byte("appeared meanwhile"), 0o640)
	if err := drive.RenameNoReplaceIn(dir, "from", "to"); err == nil {
		t.Fatal("replaced an existing file")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "to")); string(b) != "appeared meanwhile" {
		t.Fatalf("destination is now %q", b)
	}
	if err := drive.RenameNoReplaceIn(dir, "from", "free"); err != nil {
		t.Fatal(err)
	}
}

func TestMoveAcrossFileSystems(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(src, "a"), []byte("content"), 0o640)
	os.WriteFile(filepath.Join(dst, "taken"), []byte("keep me"), 0o640)

	// Never over an existing file, and nothing is lost when it refuses.
	if err := drive.MoveAcross(src, "a", dst, "taken"); !errors.Is(err, drive.ErrDiskConflict) {
		t.Fatalf("onto an existing file: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "taken")); string(b) != "keep me" {
		t.Fatalf("destination is now %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(src, "a")); string(b) != "content" {
		t.Fatal("source lost after a refused move")
	}
	if _, err := os.Stat(filepath.Join(dst, "taken.kept-partial")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial copy left behind")
	}

	if err := drive.MoveAcross(src, "a", dst, "b"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "b")); string(b) != "content" {
		t.Fatalf("moved content %q", b)
	}
	if _, err := os.Stat(filepath.Join(src, "a")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("source still there")
	}

	// A symbolic link in place of the source is not followed.
	secret := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(secret, []byte("secret"), 0o640)
	os.Symlink(secret, filepath.Join(src, "link"))
	if err := drive.MoveAcross(src, "link", dst, "c"); err == nil {
		t.Fatal("followed a link")
	}
}

// The power went while a file was on its way to another file system. What had come of it stood in the way of every later one of that name: where the
// accounts' files are on a disk of their own, that one could not be uploaded any more.
func TestAHalfMoveIsNotInTheWayOfTheNext(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	at := time.Unix(1700000000, 0)
	if err := errors.Join(os.WriteFile(filepath.Join(src, "a"), []byte("content"), 0o640), os.Chtimes(filepath.Join(src, "a"), at, at),
		os.WriteFile(filepath.Join(dst, "a.kept-partial"), []byte("con"), 0o640)); err != nil {
		t.Fatal(err)
	}
	if err := drive.MoveAcross(src, "a", dst, "a"); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "a")); err != nil || string(b) != "content" {
		t.Errorf("%q, %v", b, err)
	}
	if fi, err := os.Stat(filepath.Join(dst, "a")); err != nil || !fi.ModTime().Equal(at) {
		t.Errorf("it is of another time: %v", fi.ModTime())
	}
}

// Such remains are nobody's file and in no list, so nobody could clear them away. One that is still being written is not touched, and neither is
// one that somebody gave a name like that.
func TestWhatAHalfMoveLeftIsClearedAway(t *testing.T) {
	e := setup(t)
	e.upload(e.root, "a.txt", "one", "")
	old, now, theirs := "film.mkv."+newid.New()+".kept-partial", "b.mkv."+newid.New()+".kept-partial", "plan.kept-partial"
	for _, name := range []string{old, now, theirs} {
		if err := os.WriteFile(e.disk(name), []byte("half"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	long := time.Now().Add(-25 * time.Hour)
	if err := errors.Join(os.Chtimes(e.disk(old), long, long), os.Chtimes(e.disk(theirs), long, long)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.ScanUser(e.ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	for name, there := range map[string]bool{old: false, now: true, theirs: true} {
		if _, err := os.Lstat(e.disk(name)); (err == nil) != there {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Somebody who has the folder open over the network saves the file while it is on its way to another file system. What they saved was deleted, and
// the copy was of what was there before.
func TestAFileSavedWhileItMovesStays(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	at := filepath.Join(src, "plan.txt")
	for how, save := range map[string]func() error{
		"written on": func() error { return os.WriteFile(at, []byte("the new plan, longer"), 0o640) },
		"put in its place, as many programs save": func() error {
			return errors.Join(os.WriteFile(at+"~", []byte("the new plan, longer"), 0o640), os.Rename(at+"~", at))
		},
	} {
		if err := os.WriteFile(at, []byte("the plan"), 0o640); err != nil {
			t.Fatal(err)
		}
		drive.WhileMovingAcross(func() {
			if err := save(); err != nil {
				t.Fatal(err)
			}
		})
		err := drive.MoveAcross(src, "plan.txt", dst, "plan.txt")
		drive.WhileMovingAcross(nil)
		if !errors.Is(err, drive.ErrStale) {
			t.Errorf("%s: it says %v", how, err)
		}
		if b, _ := os.ReadFile(at); string(b) != "the new plan, longer" {
			t.Errorf("%s: %q is there", how, b)
		}
		if left, _ := os.ReadDir(dst); len(left) != 0 {
			t.Errorf("%s: a copy of what is no more: %v", how, left)
		}
	}
}

// The disk it comes from takes no change (it became read-only, or the folder is somebody else's). The copy was left where it was to go, and was in
// the way there for good: such a file could never be put in the trash again.
func TestAFileThatMayNotLeaveLeavesNoCopy(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may do everything")
	}
	src, dst := t.TempDir(), t.TempDir()
	if err := errors.Join(os.WriteFile(filepath.Join(src, "a"), []byte("content"), 0o640), os.Chmod(src, 0o500)); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(src, 0o700)
	if err := drive.MoveAcross(src, "a", dst, "a"); !errors.Is(err, os.ErrPermission) {
		t.Errorf("it says %v", err)
	}
	if left, _ := os.ReadDir(dst); len(left) != 0 {
		t.Errorf("a copy is in the way: %v", left)
	}
	os.Chmod(src, 0o700)
	if err := drive.MoveAcross(src, "a", dst, "a"); err != nil {
		t.Error(err)
	}
}
