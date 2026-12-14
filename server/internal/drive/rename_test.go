//go:build unix

package drive_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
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
