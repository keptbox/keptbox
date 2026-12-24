package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const trashDir = Kept + "/trash"

// A name in the trash alone says nothing about whether the file was sent.
// Keep the identity and hash from the last sync, outside the mounted folder.
type copyOrigin struct {
	Node string
	Hash string
	Size int64
	Sum  string `json:",omitempty"`
}

// The window can read this list without waiting for the engine. Keep the
// exact snapshot shown in the confirmation, even if more files arrive.
type copyIndex struct {
	mu       sync.Mutex
	files    map[string]fs.FileInfo
	snapshot *SafetyCopies
}

type SafetyCopies struct {
	engine *Engine
	files  map[string]fs.FileInfo
	size   int64
}

func (s *SafetyCopies) Bytes() int64    { return s.size }
func (s *SafetyCopies) Paths() []string { return slices.Sorted(maps.Keys(s.files)) }

func (c *Client) SafetyCopies(root string) *SafetyCopies {
	e, pair, _ := c.demandPath(root)
	if e == nil || root != pair.Local {
		return nil
	}
	idx := &e.copies
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if len(idx.files) == 0 {
		return nil
	}
	if idx.snapshot == nil {
		s := &SafetyCopies{engine: e, files: maps.Clone(idx.files)}
		for _, fi := range s.files {
			s.size += fi.Size()
		}
		idx.snapshot = s
	}
	return idx.snapshot
}

func (e *Engine) indexCopies() {
	if !e.F.OnDemand {
		return
	}
	if e.plain(trashDir) == nil {
		// Old and unrecognised files are available for manual recovery only.
		filepath.WalkDir(e.abs(trashDir), func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() {
					e.setCopy(relOf(e.F.Local, p), fi)
				}
			}
			return nil
		})
	}
	// A copy taken out by hand while KeptBox was closed leaves its origin behind; a pass would ask the
	// server's trash about it every time.
	for p := range e.origins {
		if _, here := e.copies.files[p]; !here {
			delete(e.origins, p)
		}
	}
}

func (e *Engine) setCopy(p string, fi fs.FileInfo) {
	idx := &e.copies
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.snapshot = nil
	if fi == nil {
		delete(idx.files, p)
		delete(e.origins, p)
		return
	}
	if idx.files == nil {
		idx.files = map[string]fs.FileInfo{}
	}
	idx.files[p] = fi
}

func (e *Engine) rememberCopy(src, dst string) {
	p := relOf(e.F.Local, dst)
	fi, err := os.Lstat(dst)
	if err != nil || !fi.Mode().IsRegular() {
		return
	}
	e.setCopy(p, fi)
	delete(e.origins, p)
	b := e.base[src]
	if b.NodeID != "" && b.Hash != "" && b.Size > 0 && fi.Size() == b.Size && fs.ValidPath(p) {
		if e.origins == nil {
			e.origins = map[string]copyOrigin{}
		}
		e.origins[p] = copyOrigin{Node: b.NodeID, Hash: b.Hash, Size: b.Size}
	}
}

// Remove only regular files still at the names and identities reviewed.
// Never follow links, remove a tree, or unlink a file still open for edits.
func (e *Engine) removeCopy(p string, fi fs.FileInfo) error {
	if !strings.HasPrefix(p, trashDir+"/") || !filepath.IsLocal(filepath.FromSlash(p)) || path.Clean(p) != p || e.plain(path.Dir(p)) != nil {
		return fs.ErrInvalid
	}
	now, err := os.Lstat(e.abs(p))
	if err != nil {
		return err
	}
	if !now.Mode().IsRegular() || !unchanged(fi, now) || e.open[inode(now)] != 0 {
		if now.Mode().IsRegular() {
			e.setCopy(p, now)
		}
		return errors.New("Close the file and check the list again.")
	}
	root, err := os.OpenRoot(e.abs(trashDir))
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Remove(strings.TrimPrefix(p, trashDir+"/")); err != nil {
		return err
	}
	e.setCopy(p, nil)
	return nil
}

func (c *Client) RemoveCopies(shown *SafetyCopies) error {
	if shown == nil || shown.engine == nil {
		return ErrNoFolder
	}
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
	e.mu.Lock()
	defer e.mu.Unlock()
	var first error
	for p, fi := range shown.files {
		err := e.removeCopy(p, fi)
		if errors.Is(err, fs.ErrNotExist) {
			e.setCopy(p, nil) // already gone: cleaned up by a pass while the question was open
			continue
		}
		if err != nil && first == nil {
			first = err
		}
	}
	return errors.Join(first, e.save())
}

// Check the server's trash first. A live duplicate must never authorise
// cleanup: the server is asked about its trash copy, read from its disk now.
// An older server refuses the question or answers about live files only, so it leaves every copy here.
func (e *Engine) cleanCopies(ctx context.Context) {
	if !e.F.OnDemand || len(e.origins) == 0 || ctx.Err() != nil {
		return
	}
	byID := e.serverTrash(ctx)
	if byID == nil {
		return
	}
	verified := map[string]copyOrigin{}
	for p, origin := range e.origins {
		if ctx.Err() != nil {
			return
		}
		n, ok := byID[origin.Node]
		if !ok || n.Kind != "file" || n.Size <= 0 || n.Size != origin.Size || n.Hash() == "" || n.Hash() != origin.Hash {
			continue
		}
		if !fs.ValidPath(p) || !strings.HasPrefix(p, trashDir+"/") {
			continue
		}
		// Cache the question only. Re-read the local file before acting on
		// a positive reply, even if its size and date still match.
		b := Entry{Hash: origin.Hash, Size: origin.Size}
		if origin.Sum == "" {
			h := sha256.New()
			if _, err := e.checkBytes(p, p, b, h); err != nil {
				continue
			}
			origin.Sum = hex.EncodeToString(h.Sum(nil))
			e.origins[p] = origin
		}
		if err := e.transfer(p, func() error { return e.R.verifyExact(ctx, n, origin.Sum) }); err != nil {
			continue
		}
		verified[p] = origin
	}
	if len(verified) == 0 {
		return
	}
	// A restore during verification can produce a match for a live file.
	// Require the same node to still be in the trash.
	after := e.serverTrash(ctx)
	for p, origin := range verified {
		n := after[origin.Node]
		if n.Kind != "file" || n.ID == "" || n.Rev != byID[origin.Node].Rev || n.Size != origin.Size || n.Hash() != origin.Hash || e.origins[p] != origin {
			continue
		}
		b := Entry{Hash: origin.Hash, Size: origin.Size}
		h := sha256.New()
		fi, err := e.checkBytes(p, p, b, h)
		if err != nil || ctx.Err() != nil || hex.EncodeToString(h.Sum(nil)) != origin.Sum {
			continue
		}
		if err := e.removeCopy(p, fi); err != nil {
			e.problem(p, words(err))
		}
	}
}

func (e *Engine) serverTrash(ctx context.Context) map[string]Node {
	var trash struct{ Items []Node }
	if err := e.unlocked(func() error { return e.R.json(ctx, "GET", "/api/v1/trash", nil, &trash, nil) }); err != nil {
		return nil
	}
	byID := map[string]Node{}
	for _, n := range trash.Items {
		byID[n.ID] = n
	}
	return byID
}
