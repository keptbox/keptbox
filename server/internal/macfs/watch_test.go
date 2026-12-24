//go:build darwin && cgo

package macfs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func hear(t *testing.T, w *Watcher, want string) {
	t.Helper()
	var heard []string
	for end := time.After(10 * time.Second); ; {
		select {
		case p, on := <-w.Changed:
			if !on {
				t.Fatalf("it ended before %s was heard; heard: %q", want, heard)
			}
			heard = append(heard, p)
			if p == want {
				return
			}
		case <-end:
			t.Fatalf("not heard: %s\nbut: %q", want, heard)
		}
	}
}

func write(t *testing.T, p string) string {
	t.Helper()
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWatch(t *testing.T) {
	// Asked for by a link: the system says the real path, and what is told is under the name asked for.
	real := t.TempDir()
	if err := os.MkdirAll(filepath.Join(real, "a", "b", "c"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, root); err != nil {
		t.Fatal(err)
	}
	w, err := Watch(root)
	if err != nil {
		t.Fatal(err)
	}
	hear(t, w, write(t, filepath.Join(root, "top.txt")))
	hear(t, w, write(t, filepath.Join(root, "a", "b", "c", "agustos.txt")))
	if err := os.Rename(filepath.Join(root, "a"), filepath.Join(root, "new")); err != nil {
		t.Fatal(err)
	}
	hear(t, w, filepath.Join(root, "new"))
	hear(t, w, write(t, filepath.Join(root, "new", "b", "c", "eylul.txt")))
	made := write(t, filepath.Join(root, "made.txt"))
	hear(t, w, made)
	if err := os.Remove(made); err != nil {
		t.Fatal(err)
	}
	hear(t, w, made)
	w.Close()
	w.Close()
	for range w.Changed { // ends
	}
	if _, err := Watch(filepath.Join(root, "nothing")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err := Watch(filepath.Join(root, "top.txt")); err == nil {
		t.Fatal("a file is not a folder")
	}
}

// The folder renamed away, as when a disk is taken out: told, and then it ends, for whoever listens to begin again.
func TestWatchOfAFolderThatGoes(t *testing.T) {
	root := filepath.Join(t.TempDir(), "f")
	os.Mkdir(root, 0o755)
	w, err := Watch(root)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	hear(t, w, write(t, filepath.Join(root, "a.txt")))
	if err := os.Rename(root, root+"-gone"); err != nil {
		t.Fatal(err)
	}
	hear(t, w, root)
	end := time.After(10 * time.Second)
	for {
		select {
		case _, on := <-w.Changed:
			if !on {
				return
			}
		case <-end:
			t.Fatal("it goes on for a folder that is gone")
		}
	}
}

// Many thousands of files: all heard or said to be missed, with no handle for each.
func TestWatchOfMany(t *testing.T) {
	root := t.TempDir()
	for i := range 5000 {
		write(t, filepath.Join(root, "old"+strconv.Itoa(i)))
	}
	before, _ := os.ReadDir("/dev/fd")
	w, err := Watch(root)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if after, _ := os.ReadDir("/dev/fd"); len(after) > len(before)+20 {
		t.Fatalf("%d handles", len(after)-len(before))
	}
	last := ""
	for i := range 5000 {
		last = write(t, filepath.Join(root, "new"+strconv.Itoa(i)))
	}
	end := time.After(30 * time.Second)
	for {
		select {
		case p := <-w.Changed:
			if p == root || p == last {
				return
			}
		case <-end:
			t.Fatal("the last one was neither heard nor said to be missed")
		}
	}
}

// The folder is looked for by its place: gone with a folder above it, or another put in its place, it is not the one watched.
func TestWatchOfAFolderThatGoesWithAnother(t *testing.T) {
	for name, takeAway := range map[string]func(t *testing.T, above, root string){
		"the folder above renamed": func(t *testing.T, above, root string) {
			if err := os.Rename(above, above+"-gone"); err != nil {
				t.Fatal(err)
			}
		},
		"another in its place": func(t *testing.T, above, root string) {
			if err := os.Rename(root, root+"-gone"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(root, 0o755); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			above := filepath.Join(t.TempDir(), "above")
			root := filepath.Join(above, "f")
			if err := os.MkdirAll(root, 0o755); err != nil {
				t.Fatal(err)
			}
			w, err := Watch(root)
			if err != nil {
				t.Fatal(err)
			}
			defer w.Close()
			takeAway(t, above, root)
			for late := time.After(10 * time.Second); ; {
				select {
				case _, on := <-w.Changed:
					if !on {
						return
					}
				case <-late:
					t.Fatal("still watched")
				}
			}
		})
	}
}
