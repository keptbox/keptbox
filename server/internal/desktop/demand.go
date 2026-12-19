package desktop

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/names"
	"github.com/zeebo/blake3"
)

func validPath(p string) bool {
	if !filepath.IsLocal(filepath.FromSlash(p)) {
		return false
	}
	for part := range strings.SplitSeq(p, "/") {
		if clean, err := names.Clean(part); err != nil || clean != part || ignored(part) {
			return false
		}
	}
	return true
}

func under(p, root string) bool {
	return root == "" || p == root || strings.HasPrefix(p, root+"/")
}

func (e *Engine) prepare() error {
	if err := e.plain(Kept + "/tmp"); err != nil {
		return err
	}
	return os.MkdirAll(e.abs(Kept+"/tmp"), 0700)
}

func online(n Node) Entry {
	return Entry{Online: true, NodeID: n.ID, Rev: n.Rev, Size: n.Size, Hash: n.Hash(), Mtime: time.UnixMilli(n.Mtime).UnixNano()}
}

// The nearest choice wins. A folder also covers files added later.
func (e *Engine) pinned(p string) bool {
	for ; p != "." && p != ""; p = path.Dir(p) {
		if keep, ok := e.pins[p]; ok {
			return keep
		}
	}
	return e.pins[""]
}

func (l *local) matches(fi fs.FileInfo) bool {
	return fi.Mode().IsRegular() && fi.Size() == l.size && fi.ModTime().UnixNano() == l.mtime &&
		(l.ino == 0 || inode(fi) == l.ino) && (l.ctime == 0 || l.ctime == ctime(fi))
}

// Check the bytes again. A size and a date are not enough to give up a copy.
func (e *Engine) checkFile(p string, b Entry) (fs.FileInfo, error) {
	if err := e.plain(path.Dir(p)); err != nil {
		return nil, err
	}
	fi, err := os.Lstat(e.abs(p))
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || b.Hash == "" || b.Size != fi.Size() || e.open[inode(fi)] != 0 {
		return nil, errors.New("the file is open or has changes. Close it and sync first")
	}
	f, err := os.Open(e.abs(p))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := blake3.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !unchanged(fi, after) || hex.EncodeToString(h.Sum(nil)) != b.Hash {
		return nil, errors.New("the file changed here. Sync first")
	}
	return after, nil
}

func unchanged(a, b fs.FileInfo) bool {
	return os.SameFile(a, b) && a.ModTime() == b.ModTime() && ctime(a) == ctime(b) && a.Size() == b.Size()
}

// Save the old copy when a newer revision takes its place. A crash after
// the move must never turn the missing bytes into a delete on the server.
func (e *Engine) archive(p string, want *local) error {
	b := e.base[p]
	fi, err := e.checkFile(p, b)
	if err != nil {
		return err
	}
	if !want.matches(fi) {
		return errors.New("the file changed here. Sync first")
	}
	pending := b
	pending.Online, pending.Ino = true, 0
	e.base[p] = pending
	if err := e.save(); err != nil {
		e.base[p] = b
		return err
	}
	return e.trash(p)
}

// fetch is called with the engine locked. A real file always wins, even
// if the previous run stopped before it could save the new state.
func (e *Engine) fetch(ctx context.Context, p string) (err error) {
	defer func() { e.result(p, "open", err) }()
	online := e.base[p].Online
	if err := e.loadFile(ctx, p); err != nil {
		return err
	}
	if !online {
		return nil
	}
	e.publish(false)
	return e.save()
}

func (e *Engine) loadFile(ctx context.Context, p string) error {
	if err := e.plain(path.Dir(p)); err != nil {
		return err
	}
	if fi, err := os.Lstat(e.abs(p)); err == nil {
		if !fi.Mode().IsRegular() {
			return fs.ErrInvalid
		}
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	b := e.base[p]
	if !b.Online {
		return fs.ErrNotExist
	}
	if err := e.prepare(); err != nil {
		return err
	}
	n := Node{ID: b.NodeID, Rev: b.Rev, Size: b.Size, Mtime: time.Unix(0, b.Mtime).UnixMilli(), ContentHash: &b.Hash}
	return e.download(ctx, p, n, nil)
}

var errNoDemand = errors.New("choose a file or folder in a folder with files on demand")

func (e *Engine) availability(ctx context.Context, root string, keep bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.F.OnDemand || root != "" && !validPath(root) {
		return errNoDemand
	}
	if err := e.plain(path.Dir(root)); err != nil {
		return err
	}
	if fi, err := os.Lstat(e.abs(root)); err == nil {
		if !fi.IsDir() && !fi.Mode().IsRegular() {
			return errNoDemand
		}
	} else if !errors.Is(err, fs.ErrNotExist) || !e.base[root].Online {
		return errNoDemand
	}
	if _, ok := e.base[root]; !keep && root != "" && !ok {
		return errors.New("sync this item first")
	}
	old := maps.Clone(e.pins)
	for p := range e.pins {
		if under(p, root) {
			delete(e.pins, p)
		}
	}
	e.pins[root] = keep
	if err := e.save(); err != nil {
		e.pins = old
		return err
	}
	defer e.publish(false)
	var first error
	if keep {
		for p, b := range e.base {
			if b.Online && under(p, root) {
				err := e.loadFile(ctx, p)
				e.result(p, "keep", err)
				if err != nil && first == nil {
					first = fmt.Errorf("%s: %w", p, err)
				}
			}
		}
		return errors.Join(first, e.save())
	}
	// Record the intended removals in one write. A real file left by a
	// crash takes precedence. Never mark an already missing file online.
	pending := map[string]Entry{}
	for p, b := range e.base {
		if b.Online || b.Dir || !under(p, root) {
			continue
		}
		if err := e.plain(path.Dir(p)); err != nil {
			e.result(p, "free", err)
			if first == nil {
				first = err
			}
			continue
		}
		if fi, err := os.Lstat(e.abs(p)); err != nil || !fi.Mode().IsRegular() {
			e.result(p, "free", errors.New("Sync this file first."))
			if first == nil {
				first = fmt.Errorf("%s: sync this file first", p)
			}
			continue
		}
		pending[p] = b
		b.Online, b.Ino = true, 0
		e.base[p] = b
	}
	if err := e.save(); err != nil {
		maps.Copy(e.base, pending)
		return err
	}
	for p, b := range pending {
		err := e.free(ctx, p, b)
		e.result(p, "free", err)
		if err != nil {
			e.base[p] = b
			if first == nil {
				first = fmt.Errorf("%s: %w", p, err)
			}
		}
	}
	return errors.Join(first, e.save())
}

func (e *Engine) free(ctx context.Context, p string, b Entry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fi, err := e.checkFile(p, b)
	if err != nil {
		return err
	}
	n, err := e.R.Get(ctx, b.NodeID)
	if err != nil {
		return err
	}
	if n.ID != b.NodeID || n.IsDir() || n.Hash() != b.Hash || n.Size != b.Size {
		return errors.New("the server has a different copy. Sync first")
	}
	if err := e.plain(path.Dir(p)); err != nil {
		return err
	}
	now, err := os.Lstat(e.abs(p))
	if err != nil || !unchanged(fi, now) {
		return errors.New("the file changed here. Sync first")
	}

	// Take the file out of reach of a save by name. Check what actually
	// moved. If a new file won the race, put it back without overwriting.
	if err := e.plain(Kept); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(e.abs(Kept), "free-*")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	held := filepath.Join(dir, path.Base(p))
	if err := renameNew(e.abs(p), held); err != nil {
		return err
	}
	taken, err := e.checkFile(relOf(e.F.Local, held), b)
	if err == nil && !os.SameFile(fi, taken) {
		err = errors.New("the file was replaced here")
	}
	if err == nil {
		err = os.Remove(held)
	}
	if err != nil {
		if restore := renameNew(held, e.abs(p)); restore != nil {
			return fmt.Errorf("%w. The file is safe in %s", err, relOf(e.F.Local, held))
		}
		return err
	}
	e.base[p] = online(n)
	return nil
}
