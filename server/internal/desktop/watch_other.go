//go:build !windows && !(darwin && cgo)

package desktop

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/fsnotify/fsnotify"
)

// watch hears what changes in the folders kept, and in all that is in them.
type watch struct {
	changed chan string // the path; "" when more changed than could be said
	w       *fsnotify.Watcher
	roots   map[string]bool
	stopped chan struct{}
}

func newWatch() *watch {
	w := &watch{changed: make(chan string), roots: map[string]bool{}, stopped: make(chan struct{})}
	if w.w, _ = fsnotify.NewWatcher(); w.w != nil { // without it the passes every half minute are left
		go w.hear()
	}
	return w
}

func (w *watch) hear() {
	for {
		p := ""
		select {
		case ev, on := <-w.w.Events:
			if !on {
				return
			}
			if ev.Has(fsnotify.Create) {
				if fi, err := os.Stat(ev.Name); err == nil && fi.IsDir() {
					addTree(w.w, ev.Name)
				}
			}
			p = ev.Name
		case _, on := <-w.w.Errors: // too much at once; unread, nothing would be heard after it
			if !on {
				return
			}
		}
		select {
		case w.changed <- p:
		case <-w.stopped:
			return
		}
	}
}

// Add watches root, and says whether that is new.
func (w *watch) Add(root string) bool {
	if w.w == nil || w.roots[root] {
		return false
	}
	w.roots[root] = true
	addTree(w.w, root)
	return true
}

func (w *watch) Remove(root string) {
	delete(w.roots, root)
	if w.w != nil {
		removeTree(w.w, root)
	}
}

func (w *watch) Close() {
	close(w.stopped)
	if w.w != nil {
		w.w.Close()
	}
}

func addTree(w *fsnotify.Watcher, root string) {
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if d.Name() == Kept {
			return filepath.SkipDir
		}
		w.Add(p)
		return nil
	})
}

func removeTree(w *fsnotify.Watcher, root string) {
	for _, p := range w.WatchList() {
		if p == root || strings.HasPrefix(p, root+string(filepath.Separator)) {
			w.Remove(p)
		}
	}
}
