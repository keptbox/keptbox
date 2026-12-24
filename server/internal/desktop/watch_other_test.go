//go:build !windows && !(darwin && cgo)

package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// More changed at once than the system keeps: the watcher says so where nobody read, and was deaf from then on.
func TestTheWatchHearsAfterTooMuch(t *testing.T) {
	root := t.TempDir()
	w := newWatch()
	defer w.Close()
	if !w.Add(root) || w.Add(root) {
		t.Fatal("new once, and then not")
	}
	hear := func(want string) {
		t.Helper()
		for end := time.After(5 * time.Second); ; {
			select {
			case p := <-w.changed:
				if p == want {
					return
				}
			case <-end:
				t.Fatalf("not heard: %q", want)
			}
		}
	}
	for range 2 {
		go func() { w.w.Errors <- errors.New("overflow") }()
		hear("")
	}
	inside := filepath.Join(root, "new", "in it")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	hear(filepath.Dir(inside))
	time.Sleep(50 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(inside, "a"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	hear(filepath.Join(inside, "a"))
	w.Remove(root)
	if !w.Add(root) {
		t.Fatal("taken back after it was let go")
	}
}
