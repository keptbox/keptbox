//go:build windows || (darwin && cgo)

package desktop

import "sync"

// watch hears what changes in the folders kept, and in all that is in them: each folder by one
// handle. On Windows those in it can so still be renamed, and macOS does not run out of handles.
type watch struct {
	changed chan string // the path; the folder itself when more changed than could be said
	stopped chan struct{}
	mu      sync.Mutex
	roots   map[string]*folderWatch
}

func newWatch() *watch {
	return &watch{changed: make(chan string), roots: map[string]*folderWatch{}, stopped: make(chan struct{})}
}

// Add watches root, and says whether that is new. One that went away with its disk is watched again once it is back.
func (w *watch) Add(root string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.roots[root] != nil {
		return false
	}
	one, err := watchFolder(root)
	if err != nil {
		return false // not there now: the passes say so
	}
	w.roots[root] = one
	go func() {
		for p := range one.Changed {
			select {
			case w.changed <- p:
			case <-w.stopped:
			}
		}
		w.mu.Lock()
		if w.roots[root] == one {
			delete(w.roots, root)
		}
		w.mu.Unlock()
		one.Close()
	}()
	return true
}

func (w *watch) Remove(root string) {
	w.mu.Lock()
	one := w.roots[root]
	delete(w.roots, root)
	w.mu.Unlock()
	if one != nil {
		go one.Close() // what it still says is being read
	}
}

func (w *watch) Close() {
	close(w.stopped)
	w.mu.Lock()
	all := w.roots
	w.roots = map[string]*folderWatch{}
	w.mu.Unlock()
	for _, one := range all {
		one.Close()
	}
}
