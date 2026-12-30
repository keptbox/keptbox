package backup

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// written notes what was at a place each time its disk was asked to write everything down: that much is there after a power cut.
func written(t *testing.T, fails *bool) *[]string {
	t.Helper()
	var had []string
	real := writeOut
	t.Cleanup(func() { writeOut = real })
	writeOut = func(root *os.Root) error {
		if *fails {
			return syscall.EIO
		}
		var names []string
		fs.WalkDir(root.FS(), ".", func(p string, de fs.DirEntry, err error) error {
			if err == nil && !de.IsDir() {
				names = append(names, p)
			}
			return err
		})
		had = append(had, strings.Join(names, " "))
		return real(root)
	}
	return &had
}

// A backup is done when its snapshot is there, and the snapshot says that all it names is there.
func TestABackupIsDoneOnceItIsOnTheDisk(t *testing.T) {
	ctx, place := context.Background(), &Folder{Dir: t.TempDir()}
	var fails bool
	had := written(t, &fails)
	for _, name := range []string{"r/config", "r/packs/aa/one"} {
		if err := place.Put(ctx, name, strings.NewReader("{}")); err != nil {
			t.Fatal(err)
		}
	}
	const name = "r/snapshots/20261230T120000.000Z"
	if err := place.Put(ctx, name, strings.NewReader("one")); err != nil {
		t.Fatal(err)
	}
	if n := len(*had); n != 2 {
		t.Fatalf("the disk was asked %d times", n)
	}
	if before := (*had)[0]; !strings.Contains(before, "r/packs/aa/one") || strings.Contains(before, name) {
		t.Errorf("on the disk before the snapshot: %s", before)
	}
	if !strings.Contains((*had)[1], name) {
		t.Errorf("on the disk when it is said to be done: %s", (*had)[1])
	}
	fails = true
	const second = "r/snapshots/20261230T130000.000Z"
	if err := place.Put(ctx, second, strings.NewReader("two")); !errors.Is(err, syscall.EIO) {
		t.Errorf("a disk that fails: %v", err)
	}
	if _, err := os.Stat(filepath.Join(place.Dir, second)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a snapshot of what may not be on the disk: %v", err)
	}
}

func TestAPlainCopyIsDoneOnceItIsOnTheDisk(t *testing.T) {
	dir := t.TempDir()
	if err := PrepareMirror(dir, "alice"); err != nil {
		t.Fatal(err)
	}
	var fails bool
	had := written(t, &fails)
	src := &memSource{files: map[string]string{"a.txt": "a"}}
	mirror(t, dir, src, at)
	if n := len(*had); n == 0 || !strings.Contains((*had)[n-1], "files/a.txt") {
		t.Fatalf("on the disk when it is said to be done: %v", *had)
	}
	fails = true
	if _, err := Mirror(context.Background(), dir, "alice", src, newSHA, at); !errors.Is(err, syscall.EIO) {
		t.Errorf("a disk that fails: %v", err)
	}
}
