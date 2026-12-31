package drive

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/names"
)

// What a change moves on the disk is moved before its transaction is committed, and put back when that
// fails. A process that is killed puts nothing back, and a power cut can also take the last commits, which
// SQLite writes out a little later (synchronous NORMAL). The database then says a file is where it no longer
// is, and the scanner, finding nothing there, would forget it, although KeptBox itself moved it and knows
// where to. So what is missing is looked for in those places before it counts as removed: the trash, the
// locked folder, the stored versions, and the name a replaced file waits under.

// asideOf is the name the current content waits under while it is replaced by one whose blob is there already.
func asideOf(path, id string) string {
	return filepath.Join(filepath.Dir(path), names.Fit(filepath.Base(path), asideMark+id)) // a name may be as long as a disk allows
}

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
		undo := func() { d.renameBack(m.path, src) }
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

// awayAt is where a live item lies under its own ID although it has a place among the files: in the trash or, a file alone, in the locked folder. Only KeptBox puts
// it there, just before its row says so.
func (d *Drive) awayAt(t tracked, path string) (at string, locked bool) {
	trash, onDisk := d.trashDir, false
	if kept, ok := d.keptDirFor(path); ok {
		trash, onDisk = filepath.Join(kept, "trash"), true
	}
	if p := filepath.Join(trash, t.ID); d.is(p, t.IsDir()) {
		return p, false
	}
	if p := d.lockedPath(t.ID); !onDisk && !t.IsDir() && d.is(p, false) {
		return p, true
	}
	return "", false
}

// madeWay says whether what is in a tracked item's place (e) is something else that came after KeptBox had moved the item away, and the server stopped before
// either was committed: something copied or moved over it, or sent under its name.
func (d *Drive) madeWay(t tracked, path string, e diskEntry, p *plan) bool {
	if e.name == t.Name && e.isDir == t.IsDir() && t.ino.Valid && uint64(t.ino.Int64) == e.ino && (e.isDir || t.matches(e)) {
		if !e.isDir || !d.foldersInTrash(p, path)[t.ID] {
			return false // it is that very one
		}
	}
	at, _ := d.awayAt(t, path)
	return at != ""
}

// finishAway finishes that: the item is in the trash, or locked, as it was to be. What is in its place is something of its own then.
func (d *Drive) finishAway(ctx context.Context, m planItem) error {
	done := false
	err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
		done = false
		n, anc, err := d.live(ctx, tx, m.node.OwnerID, m.node.ID)
		if err != nil || n.Rev != m.node.Rev || !d.stillAt(ctx, tx, anc, m.path) {
			return nil, nil // changed meanwhile; the next scan decides
		}
		at, locked := d.awayAt(m.node, m.path)
		if at == "" {
			return nil, nil
		}
		if locked {
			if err := d.lockRows(ctx, tx, n, anc); err != nil {
				return nil, err
			}
		} else {
			n.Rev++
			if _, err := tx.ExecContext(ctx, `UPDATE nodes SET trashed_at = ?, rev = ? WHERE id = ?`, d.now().UnixMilli(), n.Rev, n.ID); err != nil {
				return nil, err
			}
			if err := d.logChange(ctx, tx, n, "trash"); err != nil {
				return nil, err
			}
		}
		done = true
		return nil, d.recordStat(ctx, tx, n.ID, at)
	})
	if err == nil && done {
		d.log.Warn("scan: the server stopped after this had made way for something else; finished", "path", m.path)
	}
	return err
}

// finishBack finishes what was being brought back from the trash or the locked folder when the server stopped: it is in its new place, and
// its row still says that it is in the old one. Taken for something new, it would lose its albums and its versions, and leave an entry
// behind that opens to nothing. It returns how many there were, and takes them out of what is new.
func (d *Drive) finishBack(ctx context.Context, userID string, p *plan) (int, error) {
	if len(p.added) == 0 {
		return 0, nil
	}
	rows, err := d.db.QueryContext(ctx, `SELECT `+nodeCols+`, disk_ino, disk_mtime FROM nodes WHERE owner_id = ? AND trashed_at IS NOT NULL AND disk_ino IS NOT NULL`, userID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	away, across := map[uint64]tracked{}, map[[2]int64][]tracked{} // by their number on the disk, and by size and time (cameAcross)
	folders := map[int64][]tracked{}                               // by their time, for a pool (pool.go)
	for rows.Next() {
		var t tracked
		n := &t.Node
		if err := rows.Scan(&n.ID, &n.OwnerID, &n.ParentID, &n.Name, &n.Kind, &n.Size, &n.ContentHash, &n.Mime,
			&n.Rev, &n.Mtime, &n.CreatedAt, &n.TrashedAt, &n.EditedFrom, &t.ino, &t.mtime); err != nil {
			return 0, err
		}
		away[uint64(t.ino.Int64)] = t
		if !t.IsDir() {
			k := [2]int64{t.Size, acrossTime(t.mtime.Int64)}
			across[k] = append(across[k], t)
		} else {
			folders[t.mtime.Int64] = append(folders[t.mtime.Int64], t)
		}
	}
	if err := cmpErr(rows.Err(), rows.Close()); err != nil {
		return 0, err
	}
	done := 0
	var fresh []planItem
	for _, a := range p.added {
		t, ok := away[a.e.ino]
		if ok = ok && a.e.ino != 0 && t.IsDir() == a.e.isDir && t.mtime.Int64 == a.e.mtime && (a.e.isDir || t.Size == a.e.size); !ok && !a.e.isDir {
			t, ok = d.isAcross(across[[2]int64{a.e.size, acrossTime(a.e.mtime)}], a.path)
		}
		if ok {
			if ok, err = d.isBack(ctx, t, a); err != nil {
				return done, err
			}
		} else if some := folders[a.e.mtime]; a.e.isDir && len(some) > 0 && d.poolAt(a.path) {
			for i := 0; i < len(some) && !ok; i++ {
				if ok, err = d.holdsAsKnown(ctx, some[i], a.path); ok && err == nil {
					ok, err = d.isBack(ctx, some[i], a)
				}
				if err != nil {
					return done, err
				}
			}
		}
		if ok {
			done++
		} else {
			fresh = append(fresh, a)
		}
	}
	p.added = fresh
	return done, nil
}

// isAcross says which of these lies at path, brought back there from the trash or the locked folder on another file system.
func (d *Drive) isAcross(some []tracked, path string) (tracked, bool) {
	sum := ""
	for _, t := range some {
		from := d.trashDir
		if t.TrashedAt != nil && *t.TrashedAt == lockedMark {
			from = d.lockedDir
		}
		if t.ContentHash == nil || sameDevice(filepath.Dir(path), from) || d.exists(filepath.Join(from, t.ID)) {
			continue
		}
		if sum == "" {
			var err error
			if sum, err = d.hashFile(path); err != nil {
				return tracked{}, false
			}
		}
		if sum == *t.ContentHash {
			return t, true
		}
	}
	return tracked{}, false
}

// isBack makes t, which is in the trash or the locked folder as far as its row says, what lies at a, unless it is where the row says.
func (d *Drive) isBack(ctx context.Context, t tracked, a planItem) (bool, error) {
	done := false
	err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
		done = false
		var rev, since int64
		if err := tx.QueryRowContext(ctx, `SELECT rev, COALESCE(trashed_at, 0) FROM nodes WHERE id = ?`, t.ID).Scan(&rev, &since); err != nil || rev != t.Rev || since == 0 {
			if errors.Is(err, sql.ErrNoRows) {
				err = nil
			}
			return nil, err // changed meanwhile; the next scan decides
		}
		dir := d.lockedDir
		if since != lockedMark {
			anc, err := d.ancestors(ctx, tx, t.ID)
			if err != nil {
				return nil, err
			}
			if dir, err = d.trashOf(ctx, tx, anc); err != nil {
				return nil, err
			}
		}
		if _, err := d.lstat(dir); err != nil {
			return nil, nil // away, so nobody can say that it is not in there
		}
		if _, err := d.lstat(filepath.Join(dir, t.ID)); !errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		fi, err := d.lstat(a.path)
		if err != nil || inode(fi) != a.e.ino || fi.ModTime().UnixNano() != a.e.mtime {
			return nil, nil
		}
		if _, anc, err := d.liveDir(ctx, tx, t.OwnerID, a.parentID); err != nil || !d.stillAt(ctx, tx, anc, a.parentPath) {
			return nil, nil
		}
		if _, err := d.sibling(ctx, tx, a.parentID, a.e.name); !errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		if since == lockedMark {
			if err := d.endShowing(ctx, tx, t.ID); err != nil {
				return nil, err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM locked_items WHERE node_id = ?`, t.ID); err != nil {
				return nil, err
			}
		}
		n := t.Node
		n.Name, n.ParentID, n.TrashedAt, n.Rev = a.e.name, &a.parentID, nil, n.Rev+1
		if _, err := tx.ExecContext(ctx,
			`UPDATE nodes SET trashed_at = NULL, moved_at = CASE WHEN parent_id = ? THEN moved_at ELSE ? END, parent_id = ?, name = ?, name_key = ?, rev = ? WHERE id = ?`,
			a.parentID, d.now().UnixMilli(), a.parentID, n.Name, names.Key(n.Name), n.Rev, n.ID); err != nil {
			return nil, err
		}
		if err := d.recordStat(ctx, tx, n.ID, a.path); err != nil {
			return nil, err
		}
		done = true
		return nil, d.logChange(ctx, tx, n, "restore")
	})
	if err == nil && done {
		d.log.Warn("scan: the server stopped while this was being brought back; finished", "path", a.path)
	}
	return done && err == nil, err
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
		p, refs, err := d.ownBlob(ctx, q, m.node, m.path)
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

// liesAt is where the content of a live item is, on its way to the trash: at path as the list says; where KeptBox itself had moved it when a change did not go
// through, which no scan has put back yet; or "" when it is gone from the disk.
func (d *Drive) liesAt(ctx context.Context, tx *sql.Tx, id, path string, seen orphans) (string, error) {
	if !d.goneFromDisk(path) {
		return path, nil
	}
	t, err := trackedNode(ctx, tx, id)
	if err != nil {
		return "", err
	}
	from, shared, err := d.movedTo(ctx, tx, planItem{node: t, path: path}, seen)
	if err != nil || from == "" || !shared {
		return from, err
	}
	return d.copyOut(from, d.uploadDirFor(filepath.Dir(path)), t.Size) // it is a version's too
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

// takenAway says whether somebody took a tracked file off the disk: nothing is in its place, the folder it was in is there, and it is none of what KeptBox
// moved itself and puts back.
func (d *Drive) takenAway(ctx context.Context, q querier, t tracked, path string) bool {
	if _, err := d.lstat(path); !errors.Is(err, fs.ErrNotExist) || !d.is(filepath.Dir(path), true) {
		return false
	}
	from, _, err := d.movedTo(ctx, q, planItem{node: t, path: path}, orphans{})
	return err == nil && from == ""
}

// cameAcross says whether what is at p, with fi, is t from path, on another file system. A move is a copy there, with a number of its own on the
// disk, and is known by its size and its time. Whoever asks knows that the content is t's; but another file of the same content is not t.
func (d *Drive) cameAcross(t tracked, path, p string, fi fs.FileInfo) bool {
	return t.mtime.Valid && t.Size == fi.Size() && keptTime(t.mtime.Int64, fi.ModTime().UnixNano()) && !sameDevice(filepath.Dir(path), filepath.Dir(p))
}

// keptTime says whether a disk that was given the time was for a file says now: the same, or as much of it as it can hold.
func keptTime(was, now int64) bool {
	return was == now || slices.ContainsFunc([]time.Duration{100, time.Microsecond, time.Millisecond, 10 * time.Millisecond, time.Second, 2 * time.Second}, func(d time.Duration) bool {
		return now == was-was%int64(d)
	})
}

// acrossTime is a file's time as coarse as the coarsest disk has it.
func acrossTime(ns int64) int64 { return ns / int64(2*time.Second) }

// ownBlob is the stored content that is a file's very own, moved there and not another of the same bytes, and
// how many versions refer to it; "" when there is none.
func (d *Drive) ownBlob(ctx context.Context, q querier, t tracked, path string) (string, int, error) {
	if t.ContentHash == nil || len(*t.ContentHash) < 2 {
		return "", 0, nil
	}
	p := d.versionBlob(*t.ContentHash)
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || !t.matches(entryOf(t.Name, fi)) && !d.cameAcross(t, path, p, fi) {
		return "", 0, nil
	}
	var refs int
	err = q.QueryRowContext(ctx, `SELECT count(*) FROM node_versions WHERE content_hash = ?`, *t.ContentHash).Scan(&refs)
	return p, refs, err
}

// keepReplaced keeps as a version what a file held before a replace whose commit was lost: the new content is
// in its place, and looks like a change made outside KeptBox.
func (d *Drive) keepReplaced(ctx context.Context, tx *sql.Tx, t tracked, path string, seen orphans) error {
	if kept, ok := d.keptDirFor(path); ok {
		return d.keepInDisksTrash(ctx, tx, t, path, filepath.Join(kept, "trash"), seen)
	}
	if t.ContentHash == nil || len(*t.ContentHash) < 2 {
		return nil
	}
	if aside := asideOf(path, t.ID); d.isStill(aside, t) {
		if blob := d.versionBlob(*t.ContentHash); d.exists(blob) {
			d.afterCommit(func() { d.remove(aside) })
		} else {
			// The content stored for a version is gone since; this is the same. Not put back should the
			// commit fail: there it is found again, by ownBlob.
			if err := d.ownFolder(filepath.Dir(blob)); err != nil {
				return err
			}
			if err := d.rename(aside, blob); err != nil {
				return err
			}
		}
	} else if p, _, err := d.ownBlob(ctx, tx, t, path); err != nil || p == "" {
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

// keepInDisksTrash does it on a disk, where the file replaced lies in the disk's trash, as an item of its own whose row was not committed (replaceContent).
func (d *Drive) keepInDisksTrash(ctx context.Context, tx *sql.Tx, t tracked, path, trash string, seen orphans) error {
	left, ok := seen[trash]
	if !ok {
		var err error
		if left, err = d.orphansIn(ctx, trash); err != nil {
			return err
		}
		seen[trash] = left
	}
	for _, e := range left {
		at := filepath.Join(trash, e.name)
		if !ids.Valid(e.name) || !t.matches(e) || !d.isStill(at, t) {
			continue
		}
		now := d.now().UnixMilli()
		if err := d.replacedToTrash(ctx, tx, t.Node, e.name, at, now); err != nil {
			return err
		}
		d.log.Warn("scan: the server stopped while this was being replaced; its content before is in the trash", "path", path)
		return nil
	}
	return nil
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
	if err != nil || n > 0 {
		return n > 0, err
	}
	same, err := queryStrings(ctx, d.db, `SELECT id FROM nodes WHERE content_hash = ? AND size = ? AND trashed_at IS NULL`, sum, fi.Size())
	if err != nil {
		return false, err
	}
	for _, id := range same {
		t, err := trackedNode(ctx, d.db, id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return false, err
		}
		path, still, err := d.asRecorded(ctx, d.db, t)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return false, err
		}
		if err == nil && !still && d.cameAcross(t, path, d.versionBlob(sum), fi) {
			return true, nil
		}
	}
	return false, nil
}
