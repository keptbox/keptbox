package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// pulled is a disk that is pulled out before one Put, and put back before another (0: never). What it leaves is the empty folder it
// was mounted on, or nothing at all, as a USB disk of a desktop does.
type pulled struct {
	*Folder
	nothing    bool
	away, back int
	puts       int
}

func (p *pulled) Put(ctx context.Context, name string, r io.Reader) error {
	p.puts++
	disk := p.Dir + ".disk"
	switch p.puts {
	case p.away:
		if err := os.Rename(p.Dir, disk); err != nil {
			return err
		}
		if !p.nothing {
			if err := os.Mkdir(p.Dir, 0o750); err != nil {
				return err
			}
		}
	case p.back:
		if err := os.Rename(p.Dir, p.Dir+".under"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := os.Rename(disk, p.Dir); err != nil {
			return err
		}
	}
	return p.Folder.Put(ctx, name, r)
}

func filesBelow(t *testing.T, dir string) (n int) {
	t.Helper()
	if err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	}); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return n
}

// A disk that goes while a backup is written: nothing is written into the folder it leaves, which is on the system's own disk, the run
// does not say that it went well, and a snapshot that says it has a file has it.
func TestADiskThatGoesDuringABackup(t *testing.T) {
	const files = 6 // each is one Put, and the snapshot is the last
	for away := 1; away <= files+1; away++ {
		for _, back := range []int{0, away + 1, away + 3, -1} {
			t.Run(fmt.Sprintf("away %d back %d", away, back), func(t *testing.T) {
				ctx, dir := context.Background(), filepath.Join(t.TempDir(), "disk")
				place := &pulled{Folder: &Folder{Dir: dir}, nothing: back < 0}
				e := newRepo(t, place)
				want := manyFiles(files)
				place.puts, place.away, place.back = 0, away, back
				res, err := e.Run(ctx, &memSource{files: want})
				under, isBack := dir, back > 0 && place.puts >= back
				if isBack {
					under = dir + ".under"
				}
				if n := filesBelow(t, under); n != 0 {
					t.Errorf("%d files were written where the disk had been", n)
				}
				if err == nil && res.Skipped == 0 {
					t.Error("it says that all went well")
				}
				if !isBack {
					if !errors.Is(err, ErrTargetGone) {
						t.Errorf("it says %v", err)
					}
					if err := os.Remove(dir); err != nil && !place.nothing {
						t.Fatal(err)
					}
					if err := os.Rename(dir+".disk", dir); err != nil {
						t.Fatal(err)
					}
				}
				place.away, place.back = 0, 0
				snaps, err := e.Snapshots(ctx)
				if err != nil {
					t.Fatal(err)
				}
				for _, s := range snaps { // Restore ends the test when one lacks a file it names
					for name, content := range restored(t, e, s) {
						if content != want[name] {
							t.Errorf("%s: %q", name, content)
						}
					}
				}
				res, err = e.Run(ctx, &memSource{files: want})
				if err != nil || res.Skipped != 0 {
					t.Fatal("with the disk there again:", res, err)
				}
				if got := restored(t, e, res.Snapshot); len(got) != files {
					t.Errorf("%d files came back", len(got))
				}
			})
		}
	}
}
