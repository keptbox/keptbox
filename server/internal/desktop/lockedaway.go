package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// A file that went into the locked folder is gone from its folder on the server, and so it goes to the trash here like any
// other (.keptbox/trash), where whoever uses this computer can read it. It does not go for good by itself: no file here is
// lost on a server's word alone. The person is asked, and what they say yes to goes only if the server has the very same
// bytes in the locked folder at that moment.

// lockedAway is a file in the trash here that may be in the locked folder there.
type lockedAway struct {
	Node string `json:"node"`
	Hash string `json:"hash"`
	Size int64  `json:"size"`
	Held bool   `json:"held,omitempty"` // the server said it is
}

// lockedList is what the window reads without waiting for the engine: the same one until something changes.
type lockedList struct {
	mu    sync.Mutex
	shown *LockedAway
}

// LockedAway are the copies here of files that are in the locked folder.
type LockedAway struct {
	engine *Engine
	files  map[string]lockedAway // by where they lie in the trash here
	size   int64
}

func (s *LockedAway) Bytes() int64    { return s.size }
func (s *LockedAway) Paths() []string { return slices.Sorted(maps.Keys(s.files)) }

// LockedAway are those of one folder, nil when there are none.
func (c *Client) LockedAway(root string) *LockedAway {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, pair := range c.s.Folders {
		if e := c.engines[pair.RemoteID]; pair.Local == root && e != nil {
			e.lockedShown.mu.Lock()
			defer e.lockedShown.mu.Unlock()
			return e.lockedShown.shown
		}
	}
	return nil
}

// wentAway remembers a file that just went to the trash here for being gone there: it may have been locked.
func (e *Engine) wentAway(dst string, b Entry) {
	if e.F.OnDemand || b.Dir || b.NodeID == "" || b.Hash == "" {
		return // a folder on demand shows all of its copies (SafetyCopies)
	}
	if e.lockedAway == nil {
		e.lockedAway = map[string]lockedAway{}
	}
	e.lockedAway[relOf(e.F.Local, dst)] = lockedAway{Node: b.NodeID, Hash: b.Hash, Size: b.Size}
}

const askedAtOnce = 500

// askLocked asks the server which of them are in the locked folder. The others were deleted, and are forgotten here; so is
// one that was taken out of it again, or that is not in the trash here any more.
func (e *Engine) askLocked(ctx context.Context) {
	defer e.showLocked()
	if e.folderHere() != nil {
		return // gone with its disk, and not out of the trash
	}
	ids := map[string]bool{}
	for p, f := range e.lockedAway {
		if !strings.HasPrefix(p, trashDir+"/") || !fs.ValidPath(p) {
			delete(e.lockedAway, p)
		} else if fi, err := os.Lstat(e.abs(p)); errors.Is(err, fs.ErrNotExist) || err == nil && (!fi.Mode().IsRegular() || fi.Size() != f.Size) {
			delete(e.lockedAway, p)
		} else {
			ids[f.Node] = true
		}
	}
	held := map[string]bool{}
	for part := range slices.Chunk(slices.Sorted(maps.Keys(ids)), askedAtOnce) {
		var got struct {
			Held []string `json:"held"`
		}
		err := e.unlocked(func() error {
			return e.R.json(ctx, http.MethodPost, "/api/v1/locked/held", map[string]any{"ids": part}, &got, e.R.asApp())
		})
		if IsStatus(err, http.StatusNotFound) || IsStatus(err, http.StatusMethodNotAllowed) {
			break // a server from before there was a locked folder
		}
		if err != nil {
			return // asked again after the next pass
		}
		for _, id := range got.Held {
			held[id] = true
		}
	}
	for p, f := range e.lockedAway {
		if f.Held = held[f.Node]; f.Held {
			e.lockedAway[p] = f
		} else {
			delete(e.lockedAway, p)
		}
	}
}

// asApp says who asks as the phone does: of the locked folder the server speaks to KeptBox's own programs only, and never to
// what a browser could send along.
func (r *Remote) asApp() map[string]string {
	if r == nil {
		return nil
	}
	return map[string]string{"Authorization": "Bearer " + r.token, "User-Agent": "KeptBox desktop"}
}

func (e *Engine) showLocked() {
	e.lockedShown.mu.Lock()
	defer e.lockedShown.mu.Unlock()
	now := &LockedAway{engine: e, files: map[string]lockedAway{}}
	for p, f := range e.lockedAway {
		if f.Held {
			now.files[p] = f
			now.size += f.Size
		}
	}
	if was := e.lockedShown.shown; was != nil && maps.Equal(was.files, now.files) {
		return
	}
	if e.lockedShown.shown = now; len(now.files) == 0 {
		e.lockedShown.shown = nil
	}
}

var errNotInLocked = errors.New("the locked folder does not have the same file any more. Its copy stays here")

// RemoveLockedAway deletes for good what the person was shown and said yes to: each only while the server has the same bytes
// in the locked folder.
func (c *Client) RemoveLockedAway(ctx context.Context, shown *LockedAway) error {
	if shown == nil || shown.engine == nil {
		return ErrNoFolder
	}
	ctx, done := c.workContext(ctx)
	defer done()
	c.lockWindow(false)
	defer c.work.Unlock()
	c.mu.Lock()
	e := c.engines[shown.engine.F.RemoteID]
	c.mu.Unlock()
	if e != shown.engine {
		return ErrNoFolder
	}
	defer c.set(func(*Status) {})
	defer c.SyncNow() // the pass the window interrupted
	return e.removeLockedAway(ctx, shown)
}

func (e *Engine) removeLockedAway(ctx context.Context, shown *LockedAway) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	var first error
	for _, p := range shown.Paths() {
		f := shown.files[p]
		if e.lockedAway[p] != f {
			continue // it is another one now, or none
		}
		err := e.removeLocked(ctx, p, f)
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			delete(e.lockedAway, p)
		} else if first == nil {
			first = err
		}
	}
	e.showLocked()
	return errors.Join(first, e.save())
}

func (e *Engine) removeLocked(ctx context.Context, p string, f lockedAway) error {
	if !strings.HasPrefix(p, trashDir+"/") || !fs.ValidPath(p) || !filepath.IsLocal(filepath.FromSlash(p)) {
		return fs.ErrInvalid
	}
	h := sha256.New()
	fi, err := e.checkBytes(p, p, Entry{Hash: f.Hash, Size: f.Size}, h)
	if err != nil {
		return err
	}
	var got struct {
		Same bool `json:"same"`
	}
	if err := e.R.json(ctx, http.MethodPost, "/api/v1/locked/items/"+url.PathEscape(f.Node)+"/verify", map[string]any{"sha256": hex.EncodeToString(h.Sum(nil)), "size": f.Size}, &got, e.R.asApp()); err != nil {
		return err
	}
	if !got.Same {
		return errNotInLocked
	}
	if err := e.plain(path.Dir(p)); err != nil {
		return err
	}
	root, err := os.OpenRoot(e.abs(trashDir))
	if err != nil {
		return err
	}
	defer root.Close()
	name := filepath.FromSlash(strings.TrimPrefix(p, trashDir+"/"))
	if now, err := root.Lstat(name); err != nil {
		return err
	} else if !now.Mode().IsRegular() || !unchanged(fi, now) {
		return errors.New("the file changed here. Its copy stays")
	}
	return root.Remove(name)
}
