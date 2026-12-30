package desktop

import (
	"context"
	"crypto/sha256"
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
	e.disturb("prepare")
	if err := e.plain(Kept + "/tmp"); err != nil {
		return err
	}
	if err := e.makeHere(Kept+"/tmp", 0o700); err != nil {
		return err
	}
	hideOwn(e.F.Local)
	return nil
}

func (b Entry) online(n Node) Entry {
	var mode *os.FileMode
	if b.NodeID == n.ID && b.Hash != "" && b.Hash == n.Hash() && b.Size == n.Size {
		mode = b.LocalMode
	}
	return Entry{Online: true, LocalMode: mode, NodeID: n.ID, Rev: n.Rev, Size: n.Size, Hash: n.Hash(), Mtime: time.UnixMilli(n.Mtime).UnixNano()}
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
		(l.ino == 0 || inode(fi) == l.ino) && (l.ctime == 0 || ctime(fi) == 0 || l.ctime == ctime(fi))
}

// Check the bytes again. A size and a date are not enough to give up a copy.
func (e *Engine) checkFile(p string, b Entry) (fs.FileInfo, error) {
	return e.checkBytes(p, p, b, io.Discard)
}

func (e *Engine) checkBytes(p, reserve string, b Entry, extra io.Writer) (fs.FileInfo, error) {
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
	if err := e.transfer(reserve, func() error {
		_, err := io.Copy(io.MultiWriter(h, extra), f)
		return err
	}); err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if e.open[inode(after)] != 0 || !unchanged(fi, after) || hex.EncodeToString(h.Sum(nil)) != b.Hash {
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
	pending.Online, pending.Ino, pending.Born = true, 0, 0
	if err := e.setEntries(map[string]*Entry{p: &pending}, p); err != nil {
		return err
	}
	if now, err := os.Lstat(e.abs(p)); err != nil || !unchanged(fi, now) || e.open[inode(fi)] != 0 {
		e.live(p, b)
		return errors.New("The file changed. Sync again.")
	}
	e.live(p, pending) // the view shows it online now, not when the whole pass ends
	if err := e.trash(p); err != nil {
		if _, lerr := os.Lstat(e.abs(p)); lerr == nil {
			// It is still here: the state must say so again, or the next pass takes a real file for online.
			restored := b
			if e.setEntries(map[string]*Entry{p: &restored}, p) == nil {
				e.live(p, b)
			}
		}
		return err
	}
	return nil
}

// fetch is called with the engine locked. A real file always wins, even
// if the previous run stopped before it could save the new state.
func (e *Engine) fetch(ctx context.Context, p string) (err error) {
	for done := e.busy(p); done != nil; done = e.busy(p) {
		e.mu.Unlock()
		<-done
		e.mu.Lock()
	}
	defer func() { e.result(p, "open", err) }()
	online := e.base[p].Online
	if online {
		e.edited(p)
	}
	if err := e.loadFile(ctx, p); err != nil {
		return err
	}
	if !online {
		return nil
	}
	e.publish(false)
	return e.save(p)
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
	e.batch.Lock()
	defer e.batch.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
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
	e.trackEdits()
	defer func() { e.edits = nil }()
	pins := maps.Clone(e.pins)
	for p := range pins {
		if under(p, root) {
			delete(pins, p)
		}
	}
	pins[root] = keep
	if err := e.setPins(pins); err != nil {
		return err
	}
	defer e.publish(false)
	var first error
	if keep {
		for p, b := range e.base {
			if err := ctx.Err(); err != nil {
				first = err
				break
			}
			if b.Online && under(p, root) && !e.changedSinceScan(p) {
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
	e.pending = map[string]Entry{}
	for p, b := range e.base {
		if b.Online || b.Dir || b.Size == 0 || !under(p, root) || e.changedSinceScan(p) {
			continue
		}
		if err := e.plain(path.Dir(p)); err != nil {
			e.result(p, "free", err)
			if first == nil {
				first = err
			}
			continue
		}
		fi, err := os.Lstat(e.abs(p))
		if err != nil || !fi.Mode().IsRegular() {
			e.result(p, "free", errors.New("Sync this file first."))
			if first == nil {
				first = fmt.Errorf("%s: sync this file first", p)
			}
			continue
		}
		mode := fi.Mode().Perm()
		b.LocalMode = &mode
		b.Online, b.Ino, b.Born = true, 0, 0
		e.pending[p] = b
	}
	if err := e.save(); err != nil {
		e.pending = nil
		return err
	}
	// The disk state reserves these names for crash recovery. Until each
	// file moves, the view still sees its ordinary, local entry.
	for p := range e.pending {
		if e.changedSinceScan(p) {
			delete(e.pending, p)
			continue
		}
		b := e.base[p]
		if err := ctx.Err(); err != nil {
			first = err
			break
		}
		err := e.free(ctx, p, b)
		delete(e.pending, p)
		e.result(p, "free", err)
		if err != nil {
			e.live(p, b)
			if first == nil {
				first = fmt.Errorf("%s: %w", p, err)
			}
		}
	}
	e.pending = nil
	return errors.Join(first, e.save())
}

func (e *Engine) free(ctx context.Context, p string, b Entry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	sum := sha256.New()
	fi, err := e.checkBytes(p, p, b, sum)
	if err != nil {
		return err
	}
	if err := canRestoreMode(e.abs(p), fi); err != nil {
		return err
	}
	n, err := e.getNode(ctx, p, b.NodeID)
	if err != nil {
		return err
	}
	if n.ID != b.NodeID || n.IsDir() || n.Hash() != b.Hash || n.Size != b.Size {
		return errors.New("the server has a different copy. Sync first")
	}
	if err := e.transfer(p, func() error { return e.R.verifyCopy(ctx, n, hex.EncodeToString(sum.Sum(nil))) }); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := e.plain(path.Dir(p)); err != nil {
		return err
	}
	now, err := os.Lstat(e.abs(p))
	if err != nil || e.open[inode(fi)] != 0 || !unchanged(fi, now) {
		return errors.New("the file changed here. Sync first")
	}

	// The view shows the name online from the moment the bytes leave it; the caller puts the entry back
	// when this fails.
	mode := fi.Mode().Perm()
	b.LocalMode = &mode
	e.live(p, b.online(n))
	return e.takeAway(ctx, p, b, fi)
}

// takeAway removes the file at p, seen whole as fi with b's bytes, and proven to be on the server.
//
// It takes the file out of reach of a save by name. Check what actually moved. If a new file won the race,
// put it back without overwriting.
func (e *Engine) takeAway(ctx context.Context, p string, b Entry, fi fs.FileInfo) error {
	if err := e.plain(path.Dir(p)); err != nil {
		return err
	}
	if now, err := os.Lstat(e.abs(p)); err != nil || !unchanged(fi, now) {
		return errors.New("the file changed here. Sync first")
	}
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
	taken, err := e.checkBytes(relOf(e.F.Local, held), p, b, io.Discard)
	if err == nil && !os.SameFile(fi, taken) {
		err = errors.New("the file was replaced here")
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = os.Remove(held)
	}
	if err != nil {
		if restore := renameNew(held, e.abs(p)); restore != nil {
			return fmt.Errorf("%w. Quit KeptBox, show hidden files and recover the file from %s", err, relOf(e.F.Local, held))
		}
		return err
	}
	return nil
}

// The caller holds mu. Reserve both ends of a move together. A waiter
// always listens to the operation that owns the overlapping path.
func (e *Engine) busy(paths ...string) <-chan struct{} {
	for p, done := range e.moving {
		for _, q := range paths {
			if q != "" && (under(p, q) || under(q, p)) {
				return done
			}
		}
	}
	return nil
}

func (e *Engine) transfer(p string, run func() error) error {
	return e.unlocked(run, p)
}

func (e *Engine) unlocked(run func() error, paths ...string) error {
	if !e.F.OnDemand && !e.together {
		return run()
	}
	if e.busy(paths...) != nil {
		return errors.New("This file is busy. Try again.")
	}
	done := make(chan struct{})
	for _, p := range paths {
		if p != "" {
			e.moving[p] = done
		}
	}
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		for _, p := range paths {
			delete(e.moving, p)
		}
		close(done)
	}()
	return run()
}

func (e *Engine) getNode(ctx context.Context, p, id string) (n Node, err error) {
	err = e.transfer(p, func() error {
		n, err = e.R.Get(ctx, id)
		return err
	})
	return n, err
}

func (e *Engine) trackEdits() {
	if e.F.OnDemand {
		e.edits = map[string]bool{}
		for p := range e.moving {
			e.edited(p)
		}
	}
}

// A path changed through the mount may no longer match the pass's
// listing. Leave it and its children for the next pass.
func (e *Engine) edited(p string) {
	if e.edits != nil {
		e.edits[p] = true
	}
}

func (e *Engine) changedSinceScan(p string) bool {
	if len(e.edits) == 0 {
		return false
	}
	for ; p != "." && p != ""; p = path.Dir(p) {
		if e.edits[p] {
			return true
		}
	}
	return false
}

func (e *Engine) children(ctx context.Context, id string, paths ...string) (kids []Node, err error) {
	err = e.unlocked(func() error { kids, err = e.R.Children(ctx, id); return err }, paths...)
	return
}

func (e *Engine) mkdir(ctx context.Context, parent, p string, rem map[string]Node) (n Node, err error) {
	// A file going in or out under it (opened through the view) is waited for, not a failure of the pass.
	for done := e.busy(p); done != nil; done = e.busy(p) {
		e.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done(): // a window action stops the pass: it does not wait for a long download
		}
		e.mu.Lock()
		if err := ctx.Err(); err != nil {
			return Node{}, err
		}
	}
	if e.changedSinceScan(p) {
		return Node{}, errors.New("The folder changed. Sync again.")
	}
	if n, ok := rem[p]; ok && n.IsDir() {
		return n, nil // a file going beside this made it meanwhile
	}
	e.wrote = true
	err = e.transfer(p, func() error { n, err = e.R.Mkdir(ctx, parent, path.Base(p)); return err })
	if err == nil && (n.ID == "" || !n.IsDir() || n.ParentID == nil || *n.ParentID != parent || fold(n.Name) != fold(path.Base(p))) {
		return Node{}, errors.New("the server made another folder than the one asked for") // taken for this one, it could cost the one here
	}
	if err == nil {
		e.sent = append(e.sent, n.ID)
	}
	return
}

// A folder move changes the paths of all its children too.
func (e *Engine) changedTree(p string) bool {
	if e.changedSinceScan(p) {
		return true
	}
	for q := range e.edits {
		if under(q, p) {
			return true
		}
	}
	return false
}
