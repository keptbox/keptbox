package drive

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/keptbox/keptbox/server/internal/ids"
)

// What a change moves on the disk is moved before its transaction is committed, and put back when that
// fails. A process that is killed puts nothing back, and a power cut can also take the last commits, which
// SQLite writes out a little later (synchronous NORMAL). The database then says a file is where it no longer
// is, and the scanner, finding nothing there, would forget it, although KeptBox itself moved it and knows
// where to. So what is missing is looked for in those places before it counts as removed: the trash, the
// locked folder, the stored versions, and the name a replaced file waits under.

// asideOf is the name the current content waits under while it is replaced by one whose blob is there already.
func asideOf(path, id string) string { return path + asideMark + id }

const asideMark = ".kept-old-"

// orphans are the files in a disk's trash that no row knows, read once for a scan.
type orphans map[string][]diskEntry

// putBack looks for a tracked item that is gone from its place among what KeptBox itself moved, and puts it
// there again. It reports whether the item is one of those: then it is not gone, also when it could not be put
// back this time, and the next scan tries again.
func (d *Drive) putBack(ctx context.Context, m planItem, seen orphans) (bool, error) {
	from, shared, err := d.movedTo(ctx, d.db, m, seen)
	if err != nil || from == "" {
		return false, err
	}
	src := from
	if shared {
		// Since the server stopped it became the stored content of a version too: that keeps it, and the
		// file gets a copy.
		room, err := d.holdScratch(ctx, m.node.OwnerID, filepath.Dir(m.path), m.node.Size)
		if err == nil {
			defer room.Release()
			src, err = d.copyOut(from, d.uploadDirFor(filepath.Dir(m.path)), m.node.Size)
		}
		if err != nil {
			d.log.Warn("scan: an item KeptBox had moved could not be put back", "path", m.path, "from", from, "err", err)
			return true, ctx.Err()
		}
		defer d.remove(src) // does nothing once it is in place
	}
	if d.beforePutBack != nil {
		d.beforePutBack()
	}
	done := false
	err = d.write(ctx, func(tx *sql.Tx) (func(), error) {
		n, anc, err := d.live(ctx, tx, m.node.OwnerID, m.node.ID)
		if err != nil || n.Rev != m.node.Rev || !d.stillAt(ctx, tx, anc, m.path) {
			return nil, nil
		}
		if _, err := d.lstat(m.path); !errors.Is(err, fs.ErrNotExist) {
			return nil, nil // something is there, or it is put back already
		}
		// Asked again, now that nothing else is written: a version may have come to need the stored content.
		still, sharedNow, err := d.movedTo(ctx, tx, m, seen)
		if err != nil || still != from || (sharedNow && src == from) {
			return nil, err
		}
		if err := d.rename(src, m.path); err != nil {
			d.log.Warn("scan: an item KeptBox had moved could not be put back", "path", m.path, "from", from, "err", err)
			return nil, nil
		}
		undo := func() { d.rename(m.path, src) }
		// A file keeps its inode and its time as it is moved. Should they not be the ones recorded, then it was
		// changed before that, and the next scan has to see it.
		if src != from || n.IsDir() {
			if err := d.recordStat(ctx, tx, n.ID, m.path); err != nil {
				undo()
				return nil, err
			}
		}
		done = true
		return undo, nil
	})
	if err == nil && done {
		d.log.Warn("scan: the server stopped while this was being moved; put back", "path", m.path, "from", from)
	}
	return true, err
}

// copyOut makes a copy of a stored content in dir, which is on the same disk.
func (d *Drive) copyOut(from, dir string, size int64) (string, error) {
	in, err := os.Open(from)
	if err != nil {
		return "", err
	}
	defer in.Close()
	if err := d.mkdirAll(dir); err != nil {
		return "", err
	}
	tmp, err := d.create(filepath.Join(dir, "copy-"+ids.New()))
	if err != nil {
		return "", err
	}
	n, err := io.Copy(tmp, in)
	if err == nil && n != size {
		err = io.ErrUnexpectedEOF
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		d.remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

// movedTo is where KeptBox itself put a tracked item whose change was never committed, "" when nowhere, and
// whether a version has its content there too.
func (d *Drive) movedTo(ctx context.Context, q querier, m planItem, seen orphans) (string, bool, error) {
	trash, disk := d.trashDir, false
	if kept, ok := d.keptDirFor(m.path); ok {
		trash, disk = filepath.Join(kept, "trash"), true
	}
	// To the trash it goes under its own ID, which nothing else has.
	if p := filepath.Join(trash, m.node.ID); d.is(p, m.node.IsDir()) {
		return p, false, nil
	}
	if m.node.IsDir() {
		return "", false, nil
	}
	if !disk {
		if p := filepath.Join(d.lockedDir, m.node.ID); d.is(p, false) { // to the locked folder likewise
			return p, false, nil
		}
		if p := asideOf(m.path, m.node.ID); d.isStill(p, m.node) {
			return p, false, nil
		}
		p, refs, err := d.ownBlob(ctx, q, m.node)
		return p, refs > 0, err
	}
	// On a disk the replaced file went to its trash, as an item whose row was not committed.
	left, ok := seen[trash]
	if !ok {
		var err error
		if left, err = d.orphansIn(ctx, trash); err != nil {
			return "", false, err
		}
		seen[trash] = left
	}
	for _, e := range left {
		if p := filepath.Join(trash, e.name); m.node.matches(e) && d.isStill(p, m.node) {
			return p, false, nil
		}
	}
	return "", false, nil
}

// isStill says whether the file at p is the content recorded for t, and not one it had before: what waits aside
// stays there too when the server stopped between a commit and the cleaning up after it.
func (d *Drive) isStill(p string, t tracked) bool {
	fi, err := d.lstat(p)
	return err == nil && fi.Mode().IsRegular() && t.matches(entryOf(t.Name, fi))
}

func (d *Drive) orphansIn(ctx context.Context, trash string) ([]diskEntry, error) {
	entries, err := os.ReadDir(trash)
	if err != nil {
		return nil, nil // none, or away
	}
	var out []diskEntry
	for _, e := range entries {
		fi, err := e.Info()
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		var known int
		if err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM nodes WHERE id = ?`, e.Name()).Scan(&known); err != nil {
			return nil, err
		}
		if known == 0 {
			out = append(out, entryOf(e.Name(), fi))
		}
	}
	return out, nil
}

func (d *Drive) is(p string, dir bool) bool {
	fi, err := d.lstat(p)
	return err == nil && fi.IsDir() == dir && (dir || fi.Mode().IsRegular())
}

// ownBlob is the stored content that is a file's very own, moved there and not another of the same bytes, and
// how many versions refer to it; "" when there is none.
func (d *Drive) ownBlob(ctx context.Context, q querier, t tracked) (string, int, error) {
	if t.ContentHash == nil || len(*t.ContentHash) < 2 {
		return "", 0, nil
	}
	p := d.versionBlob(*t.ContentHash)
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || !t.matches(entryOf(t.Name, fi)) {
		return "", 0, nil
	}
	var refs int
	err = q.QueryRowContext(ctx, `SELECT count(*) FROM node_versions WHERE content_hash = ?`, *t.ContentHash).Scan(&refs)
	return p, refs, err
}

// keepReplaced keeps as a version what a file held before a replace whose commit was lost: the new content is
// in its place, and looks like a change made outside KeptBox.
func (d *Drive) keepReplaced(ctx context.Context, tx *sql.Tx, t tracked, path string) error {
	if t.ContentHash == nil || len(*t.ContentHash) < 2 || d.onAttachedDisk(path) {
		return nil
	}
	if aside := asideOf(path, t.ID); d.isStill(aside, t) {
		if blob := d.versionBlob(*t.ContentHash); d.exists(blob) {
			d.afterCommit(func() { d.remove(aside) })
		} else {
			// The content stored for a version is gone since; this is the same. Not put back should the
			// commit fail: there it is found again, by ownBlob.
			if err := os.MkdirAll(filepath.Dir(blob), 0o750); err != nil {
				return err
			}
			if err := d.rename(aside, blob); err != nil {
				return err
			}
		}
	} else if p, _, err := d.ownBlob(ctx, tx, t); err != nil || p == "" {
		return err
	}
	var kept int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM node_versions WHERE node_id = ? AND rev = ?`, t.ID, t.Rev).Scan(&kept); err != nil || kept > 0 {
		return err
	}
	d.log.Warn("scan: the server stopped while this was being replaced; its content before is kept as a version", "path", path)
	_, err := tx.ExecContext(ctx, `INSERT INTO node_versions (id, node_id, rev, size, content_hash, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		ids.New(), t.ID, t.Rev, t.Size, *t.ContentHash, d.now().UnixMilli())
	return err
}

// trackedNode is a live node with what was last seen of it on the disk.
func trackedNode(ctx context.Context, q querier, id string) (tracked, error) {
	var t tracked
	n := &t.Node
	err := q.QueryRowContext(ctx, `SELECT `+nodeCols+`, disk_ino, disk_mtime FROM nodes WHERE id = ? AND trashed_at IS NULL`, id).
		Scan(&n.ID, &n.OwnerID, &n.ParentID, &n.Name, &n.Kind, &n.Size, &n.ContentHash, &n.Mime,
			&n.Rev, &n.Mtime, &n.CreatedAt, &n.TrashedAt, &n.EditedFrom, &t.ino, &t.mtime)
	return t, err
}

// asRecorded is where a live node is, and whether the disk has there what is recorded of it.
func (d *Drive) asRecorded(ctx context.Context, q querier, t tracked) (string, bool, error) {
	anc, err := d.ancestors(ctx, q, t.ID)
	if err != nil {
		return "", false, err
	}
	path, err := d.diskPath(ctx, q, anc)
	if err != nil {
		return "", false, err
	}
	return path, d.isStill(path, t), nil
}

// dropAsides removes what still waits aside although its replace was committed: the server stopped before it
// cleaned up. Only when the file itself is as it is recorded; otherwise this may be what it held.
func (d *Drive) dropAsides(ctx context.Context, asides []string) error {
	for _, aside := range asides {
		id := aside[strings.LastIndex(aside, asideMark)+len(asideMark):]
		err := func() error {
			d.mu.Lock()
			defer d.mu.Unlock()
			t, err := trackedNode(ctx, d.db, id)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			if _, same, err := d.asRecorded(ctx, d.db, t); err != nil || !same || d.isStill(aside, t) {
				return ctx.Err()
			}
			return d.remove(aside)
		}()
		if err != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			d.log.Warn("scan: what was left of a replaced file", "path", aside, "err", err)
		}
	}
	return nil
}

// settleBefore makes what is recorded of a file right before an upload replaces it. Something may have changed
// it outside KeptBox since the last scan, or the server may have stopped while it was being replaced: what it
// holds would be kept as a version under the hash of what it held, for everyone who has a file of that hash.
func (d *Drive) settleBefore(ctx context.Context, u Upload) {
	n, err := d.sibling(ctx, d.db, u.ParentID, u.Name)
	if err != nil || n.IsDir() {
		return
	}
	t, err := trackedNode(ctx, d.db, n.ID)
	if err != nil {
		return
	}
	path, same, err := d.asRecorded(ctx, d.db, t)
	if err != nil || same {
		return
	}
	it := planItem{node: t, path: path}
	if _, err = d.lstat(path); errors.Is(err, fs.ErrNotExist) {
		_, err = d.putBack(ctx, it, orphans{})
	} else if err == nil {
		_, err = d.applyChanged(ctx, []planItem{it})
	}
	if err != nil {
		d.log.Warn("a file as it is on the disk, before it is replaced", "node", n.ID, "err", err)
	}
}

// ownedByAFile says whether a stored content no version refers to is a tracked file's own, waiting for the
// next scan to put it back.
func (d *Drive) ownedByAFile(ctx context.Context, sum string, fi fs.FileInfo) (bool, error) {
	var n int
	err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM nodes WHERE content_hash = ? AND size = ? AND disk_ino = ? AND disk_mtime = ?`,
		sum, fi.Size(), int64(inode(fi)), fi.ModTime().UnixNano()).Scan(&n)
	return n > 0, err
}
