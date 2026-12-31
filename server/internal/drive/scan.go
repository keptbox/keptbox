package drive

// Reconciliation of each user's folder on disk with the database, so files
// added, changed, moved or deleted outside KeptBox (SMB, rsync, a file
// manager on the server) show up like any other change.
//
// A scan first walks disk and database without the write lock and builds a
// plan. Each step of the plan is then re-checked under the write lock right
// before it is applied, so a scan never undoes a change KeptBox made in
// the meantime. Safety rules:
//   - If a user's folder is missing, nothing is changed for that user (an
//     unmounted disk must not look like "everything was deleted").
//   - If a scan would remove a large share of a user's files, removals are
//     withheld and logged instead.
//   - Symbolic links, devices and sockets are never indexed.
//   - Names that are invalid on other platforms are reported, never renamed.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/filetypes"
	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/names"
)

var ErrStorageUnavailable = errors.New("the user's folder is missing on disk; is the storage mounted?")

// Removal guard: withhold removals that would affect more than this share of
// a user's items, once more than guardMinItems would go.
const (
	guardMinItems = 50
	guardFraction = 0.25
	applyBatch    = 200
)

type ScanResult struct {
	Added, Updated, Moved, Removed int
	// Skipped lists items on disk that were not indexed, with the reason.
	Skipped []string
	// Withheld is the number of removals not applied because of the guard.
	Withheld int
}

func (r ScanResult) Changed() bool { return r.Added+r.Updated+r.Moved+r.Removed > 0 }

var ignoredNames = map[string]bool{
	".DS_Store": true, ".localized": true, "Thumbs.db": true, "ehthumbs.db": true, "desktop.ini": true,
	keptOnDisk: true, // KeptBox's own folder on a disk it writes to (ADR 0044)
}

// ignored reports names that are OS or application clutter, or KeptBox's
// own temporary files.
func ignored(name string) bool { return clutter(name) || ownTemp(name) }

func clutter(name string) bool {
	return ignoredNames[name] ||
		strings.HasPrefix(name, "._") || // AppleDouble resource forks
		strings.HasPrefix(name, "~$") || strings.HasPrefix(name, ".~lock.") // office lock files
}

// ownTemp is a name KeptBox gives a file for a moment (rename_unix.go, asideOf): only the whole of it counts,
// not a file of somebody's that has it somewhere in its name.
func ownTemp(name string) bool {
	if strings.HasSuffix(name, partialEnd) {
		return true
	}
	return asideName(name)
}

// partialEnd ends the name of a file on its way to another file system, after an id of its own.
const partialEnd = ".kept-partial"

func partialName(name string) bool {
	stem, ok := strings.CutSuffix(name, partialEnd)
	return ok && ids.Valid(stem[strings.LastIndex(stem, ".")+1:])
}

// dropPartials clears away what is left of moves that were cut off. One that goes on is written to all the time.
func (d *Drive) dropPartials(partials []string) {
	for _, p := range partials {
		fi, err := d.lstat(p)
		if err != nil || !fi.Mode().IsRegular() || d.now().Sub(fi.ModTime()) < 24*time.Hour {
			continue
		}
		if err := d.remove(p); err != nil {
			d.log.Warn("scan: what was left of a move that was cut off", "path", p, "err", err)
		}
	}
}

func asideName(name string) bool {
	i := strings.LastIndex(name, asideMark)
	return i >= 0 && ids.Valid(name[i+len(asideMark):])
}

type diskEntry struct {
	name  string
	isDir bool
	size  int64
	mtime int64 // nanoseconds
	ino   uint64
}

func entryOf(name string, fi fs.FileInfo) diskEntry {
	e := diskEntry{name: name, isDir: fi.IsDir(), mtime: fi.ModTime().UnixNano(), ino: inode(fi)}
	if !e.isDir {
		e.size = fi.Size()
	}
	return e
}

// tracked is a node together with what KeptBox last saw on disk.
type tracked struct {
	Node
	ino, mtime sql.NullInt64
}

func (t tracked) matches(e diskEntry) bool {
	return t.ino.Valid && uint64(t.ino.Int64) == e.ino && t.mtime.Int64 == e.mtime && t.Size == e.size
}

type plan struct {
	missing  []planItem // tracked, gone from disk
	added    []planItem // on disk, not tracked
	changed  []planItem // tracked, different on disk (or not recorded yet)
	blocked  []planItem // new, but a tracked item still holds the name; retried after removals
	madeWay  []planItem // tracked, gone to the trash or the locked folder, and something else is in its place (interrupted.go)
	partials []string   // what is left of moves to another file system that were cut off
	asides   []string   // what waits under another name while its file is replaced (interrupted.go)
	skipped  []string

	// leave names attached disks that are not looked at: nothing changed there, so what is known of them stays as it is.
	leave map[string]bool

	inTrash map[string]map[string]bool // per attached disk, "" for the data folder: the folders in its trash, on a pool (pool.go)
}

type planItem struct {
	node       tracked
	parentID   string
	parentPath string
	path       string
	e          diskEntry
}

func (p *plan) skip(path, reason string) { p.skipped = append(p.skipped, path+": "+reason) }

// ScanUser reconciles one user's folder and every disk attached for them.
func (d *Drive) ScanUser(ctx context.Context, userID string) (ScanResult, error) {
	return d.scanUser(ctx, userID, nil, nil)
}

// scanUser reconciles one user's folder but for the disks in leave, which keep what is known of them. Those also in
// unsure may have changed: when something is missing or new they are looked at after all, as it may have been moved there or
// come from there.
func (d *Drive) scanUser(ctx context.Context, userID string, leave, unsure map[string]bool) (ScanResult, error) {
	ctx = Through(ctx, "disk") // whatever is found was done outside KeptBox (ADR 0070)
	var res ScanResult
	var username string
	var disabled bool
	if err := d.db.QueryRowContext(ctx, `SELECT username, disabled_at IS NOT NULL FROM users WHERE id = ?`, userID).Scan(&username, &disabled); err != nil {
		return res, err
	}
	if disabled {
		return res, nil // nobody sees these files now, and the account may be on its way out (DeleteAccount)
	}
	if d.beforeScan != nil {
		d.beforeScan(username, leave)
	}
	root, err := d.Root(ctx, userID)
	if err != nil {
		return res, err
	}
	rootPath := filepath.Join(d.filesDir, username)
	if fi, err := os.Lstat(rootPath); err != nil || !fi.IsDir() {
		return res, fmt.Errorf("%w (%s)", ErrStorageUnavailable, rootPath)
	}

	// A moved folder is applied in one pass; changes inside it are found in
	// the next, now that its path lines up again.
	for pass := 0; pass < 4; pass++ {
		p := plan{leave: leave}
		if err := d.collect(ctx, root, rootPath, &p); err != nil {
			return res, err
		}
		if len(p.missing)+len(p.added) > 0 && len(unsure) > 0 {
			leave = maps.Clone(leave)
			for name := range unsure {
				delete(leave, name)
			}
			unsure = nil
			p = plan{leave: leave}
			if err := d.collect(ctx, root, rootPath, &p); err != nil {
				return res, err
			}
		}
		if d.beforeApply != nil {
			d.beforeApply()
		}
		moved, err := d.apply(ctx, userID, &p, &res)
		if pass == 0 {
			res.Skipped = p.skipped // includes what was found inside newly added folders
		}
		if err != nil {
			return res, err
		}
		if moved == 0 {
			break
		}
	}
	if res.Withheld == 0 {
		d.noteRoot(ctx, root.ID, rootPath)
	}
	// The others of a disk in this person's files reach it once its folder is listed (ADR 0044).
	if err := d.syncDiskMembers(ctx, userID); err != nil {
		d.log.Warn("disk members", "err", err)
	}
	return res, nil
}

// noteRoot remembers which folder an account's is, once there is something in it: its disk may be one of its own, and then the empty folder that
// disk is mounted on is another (rootAway).
func (d *Drive) noteRoot(ctx context.Context, id, path string) {
	fi, err := d.lstat(path)
	if err != nil || inode(fi) == 0 {
		return
	}
	if in, err := os.ReadDir(path); err != nil || len(in) == 0 {
		return
	}
	if _, err := d.db.ExecContext(ctx, `UPDATE nodes SET disk_ino = ? WHERE id = ? AND (disk_ino IS NULL OR disk_ino <> ?)`, int64(inode(fi)), id, int64(inode(fi))); err != nil {
		d.log.Warn("scan: the account's folder could not be noted", "err", err)
	}
}

// rootAway says that in the place of an account's folder there is an empty one that is not it, and that there should be something in it. One emptied by hand is the same folder still.
func (d *Drive) rootAway(ctx context.Context, userID, path string) (bool, error) {
	var id string
	var was sql.NullInt64
	if err := d.db.QueryRowContext(ctx, `SELECT id, disk_ino FROM nodes WHERE owner_id = ? AND parent_id IS NULL`, userID).Scan(&id, &was); errors.Is(err, sql.ErrNoRows) || err == nil && was.Int64 == 0 {
		return false, nil
	} else if err != nil {
		return false, err
	}
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if in, err := os.ReadDir(path); err != nil || len(in) > 0 || int64(inode(fi)) == was.Int64 {
		return false, err
	}
	live, err := queryStrings(ctx, d.db, `SELECT name FROM nodes WHERE parent_id = ? AND trashed_at IS NULL`, id)
	return slices.ContainsFunc(live, func(name string) bool { return !d.onAttachedDisk(filepath.Join(path, name)) }), err
}

func (d *Drive) trackedChildren(ctx context.Context, parentID string) ([]tracked, error) {
	rows, err := d.db.QueryContext(ctx,
		`SELECT `+nodeCols+`, disk_ino, disk_mtime FROM nodes WHERE parent_id = ? AND trashed_at IS NULL`, parentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []tracked
	for rows.Next() {
		var t tracked
		n := &t.Node
		if err := rows.Scan(&n.ID, &n.OwnerID, &n.ParentID, &n.Name, &n.Kind, &n.Size, &n.ContentHash, &n.Mime,
			&n.Rev, &n.Mtime, &n.CreatedAt, &n.TrashedAt, &n.EditedFrom, &t.ino, &t.mtime); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// stillAt says whether a node, given its ancestors, is where the scan saw it. A folder renamed or moved in
// KeptBox since then takes what is in it along, and the revisions in it stay as they were: what the scan saw
// at the old path says nothing about those any more, and the next scan looks again.
func (d *Drive) stillAt(ctx context.Context, tx *sql.Tx, anc []Node, path string) bool {
	now, err := d.diskPath(ctx, tx, anc)
	return err == nil && now == path
}

// senseless is a size, 70 TB, that no file here has. One full of holes can say any, and a few of the largest add up to more than a number holds.
const senseless = 1 << 46

// listDisk returns the indexable entries of a directory, grouped by name key.
// When several names share a key (only possible on case-sensitive disks),
// the one KeptBox already tracks wins, and the others are reported.
func (d *Drive) listDisk(dirPath string, preferred map[string]string, p *plan) (map[string]diskEntry, error) {
	// Never through a link, here or on the way (see safefs.go). One root for
	// the whole folder: opening one per entry doubled the time of a rescan.
	root, rel, ok, err := d.rootFor(dirPath, true)
	if !ok {
		err = fmt.Errorf("%s: not below the files folder", dirPath)
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	des, err := dir.ReadDir(-1)
	dir.Close()
	if err != nil {
		return nil, err
	}
	out := map[string]diskEntry{}
	var own []string // on a disk that holds the data folder, or that of the database: the folders here on the way to them, passed over
	real := ""
	if m, onDisk := d.diskAt(dirPath); onDisk {
		if r, err := filepath.Rel(d.filesDir, dirPath); err == nil {
			parts := strings.Split(r, string(filepath.Separator))
			real = filepath.Join(append([]string{m.Path}, parts[2:]...)...)
			own = d.ownIn(real)
		}
	}
	for _, de := range des {
		name := de.Name()
		path := filepath.Join(dirPath, name)
		if ignored(name) || slices.Contains(own, name) || name == stateFolder && real != "" && config.HasData(real) { // another server's, as in holdsData
			if asideName(name) {
				p.asides = append(p.asides, path)
			} else if partialName(name) {
				p.partials = append(p.partials, path)
			}
			continue
		}
		fi, err := root.Lstat(filepath.Join(rel, name)) // does not follow a symlink
		if err != nil {
			continue
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			p.skip(path, "symbolic links are not followed")
			continue
		}
		if !fi.IsDir() && !fi.Mode().IsRegular() {
			continue
		}
		if !fi.IsDir() && fi.Size() > senseless {
			p.skip(path, "it says it is larger than any disk")
			continue
		}
		if clean, err := names.Clean(name); err != nil {
			p.skip(path, err.Error())
			continue
		} else if clean != name {
			p.skip(path, "the name is not in Unicode NFC form; rename it to use it in KeptBox")
			continue
		}
		k := names.Key(name)
		if prev, dup := out[k]; dup {
			keep, drop := prev, entryOf(name, fi)
			if preferred[k] == name {
				keep, drop = drop, prev
			}
			out[k] = keep
			p.skip(filepath.Join(dirPath, drop.name), fmt.Sprintf("“%s” differs only in upper/lower case; Windows and macOS cannot hold both", keep.name))
			continue
		}
		out[k] = entryOf(name, fi)
	}
	if filepath.Dir(dirPath) == d.filesDir {
		d.addDisks(filepath.Base(dirPath), out, p)
	}
	return out, nil
}

// addDisks lists the user's attached disks among the top-level folders.
func (d *Drive) addDisks(user string, out map[string]diskEntry, p *plan) {
	for name := range d.disksOf(user) {
		if p.leave[name] {
			continue
		}
		m, ok := d.mountOf(user, name)
		if !ok {
			p.skip(filepath.Join(d.filesDir, user, name), "a folder with the name of an attached disk exists; the disk is not attached")
			continue
		}
		fi, err := os.Stat(m.Path)
		if err == nil && fi.IsDir() && m.ready() {
			out[names.Key(name)] = entryOf(name, fi)
		}
	}
}

func (d *Drive) collect(ctx context.Context, dir Node, dirPath string, p *plan) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	children, err := d.trackedChildren(ctx, dir.ID)
	if err != nil {
		return err
	}
	preferred := make(map[string]string, len(children))
	for _, c := range children {
		preferred[names.Key(c.Name)] = c.Name
	}
	onDisk, err := d.listDisk(dirPath, preferred, p)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
		return nil // vanished or unreadable mid-scan; the next scan sees the parent change
	}
	if errors.Is(err, ErrDiskAway) {
		p.skip(dirPath, "the attached disk went away in the middle; nothing is changed")
		return nil
	}
	if err != nil {
		return err
	}

	for _, c := range children {
		k := names.Key(c.Name)
		path := filepath.Join(dirPath, c.Name)
		if disk, attached := d.mountOf(filepath.Base(dirPath), c.Name); attached && filepath.Dir(dirPath) == d.filesDir {
			if p.leave[c.Name] {
				continue // not even asked whether it is there: that would wake it up
			}
			if !disk.ready() {
				p.skip(path, "the attached disk is empty or missing, so it may not be mounted; nothing is changed")
				continue
			}
		}
		e, ok := onDisk[k]
		if !ok {
			p.missing = append(p.missing, planItem{node: c, path: path})
			continue
		}
		delete(onDisk, k)
		if d.madeWay(c, path, e, p) {
			p.madeWay = append(p.madeWay, planItem{node: c, path: path})
			p.added = append(p.added, planItem{parentID: dir.ID, parentPath: dirPath, path: filepath.Join(dirPath, e.name), e: e})
			continue
		}
		if e.name != c.Name || e.isDir != c.IsDir() {
			// Renamed (e.g. only the case changed) or replaced by another kind.
			p.missing = append(p.missing, planItem{node: c, path: path})
			p.added = append(p.added, planItem{parentID: dir.ID, parentPath: dirPath, path: filepath.Join(dirPath, e.name), e: e})
			continue
		}
		if e.isDir {
			if !c.ino.Valid || uint64(c.ino.Int64) != e.ino {
				p.changed = append(p.changed, planItem{node: c, path: path, e: e})
			}
			if err := d.collect(ctx, c.Node, path, p); err != nil {
				return err
			}
		} else if !c.matches(e) {
			p.changed = append(p.changed, planItem{node: c, path: path, e: e})
		}
	}
	for _, e := range onDisk {
		p.added = append(p.added, planItem{parentID: dir.ID, parentPath: dirPath, path: filepath.Join(dirPath, e.name), e: e})
	}
	return nil
}

// apply carries out a plan and returns how many moves it applied.
//
// A tracked item that disappeared and an untracked one that appeared with
// the same inode are the same file or folder, moved or renamed; it keeps its
// identity. Candidates include everything inside folders that disappeared,
// and new entries are matched at any depth of newly appearing folders, so
// "mv Docs/report.pdf Archive/" into a new Archive folder is still a move.
func (d *Drive) apply(ctx context.Context, userID string, p *plan, res *ScanResult) (int, error) {
	// What KeptBox itself was moving when the server stopped is not missing (interrupted.go).
	var gone []planItem
	seen := orphans{}
	for _, m := range p.missing {
		back, err := d.putBack(ctx, m, seen)
		if err != nil {
			return 0, err
		}
		if !back {
			gone = append(gone, m)
		}
	}
	p.missing = gone
	for _, m := range p.madeWay {
		if err := d.finishAway(ctx, m); err != nil {
			return 0, err
		}
	}
	if err := d.dropAsides(ctx, p.asides); err != nil {
		return 0, err
	}
	d.dropPartials(p.partials)
	finished, err := d.finishBack(ctx, userID, p)
	if err != nil {
		return 0, err
	}
	res.Updated += finished
	lost, err := d.lostByInode(ctx, p.missing)
	if err != nil {
		return 0, err
	}
	used := map[string]bool{}
	pooled := d.newOnPool(lost)

	for start := 0; start < len(p.changed); start += applyBatch {
		n, err := d.applyChanged(ctx, p.changed[start:min(start+applyBatch, len(p.changed))])
		if err != nil {
			return 0, err
		}
		res.Updated += n
	}

	moved := finished // looked through once more: what is in a folder that came back
	for start := 0; start < len(p.added); {
		// What is new in one folder goes in together: a new disk is all new at its top (showDisk), and a transaction for
		// each entry there keeps a hard disk busy for long.
		a, entries := p.added[start], []diskEntry(nil)
		for ; start < len(p.added) && len(entries) < applyBatch && p.added[start].parentID == a.parentID; start++ {
			entries = append(entries, p.added[start].e)
		}
		m, added, err := d.addEntries(ctx, userID, a.parentID, a.parentPath, entries, lost, used, pooled, p)
		if err != nil {
			return moved, err
		}
		moved += m
		res.Moved += m
		res.Added += added
	}

	var missing []planItem
	for _, m := range p.missing {
		if !used[m.node.ID] {
			missing = append(missing, m)
		}
	}
	if len(missing) > 0 {
		n, withheld, err := d.applyRemovals(ctx, userID, missing)
		if err != nil {
			return moved, err
		}
		res.Removed += n
		res.Withheld += withheld
	}

	// Entries whose name was held by an item that is now removed (e.g. a
	// file replaced by a folder of the same name).
	blocked := p.blocked
	p.blocked = nil
	for _, b := range blocked {
		m, added, err := d.addEntries(ctx, userID, b.parentID, b.parentPath, []diskEntry{b.e}, lost, used, pooled, p)
		if err != nil {
			return moved, err
		}
		moved += m
		res.Moved += m
		res.Added += added
	}
	return moved, nil
}

// lostByInode indexes missing items and everything tracked inside missing
// folders by their recorded inode.
func (d *Drive) lostByInode(ctx context.Context, missing []planItem) (map[uint64]planItem, error) {
	lost := map[uint64]planItem{}
	add := func(it planItem) {
		if it.node.ino.Valid && it.node.ino.Int64 != 0 {
			lost[uint64(it.node.ino.Int64)] = it
		}
	}
	for _, m := range missing {
		add(m)
		if !m.node.IsDir() {
			continue
		}
		stack := []planItem{m}
		for len(stack) > 0 {
			dir := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			children, err := d.trackedChildren(ctx, dir.node.ID)
			if err != nil {
				return nil, err
			}
			for _, c := range children {
				it := planItem{node: c, path: filepath.Join(dir.path, c.Name)}
				add(it)
				if c.IsDir() {
					stack = append(stack, it)
				}
			}
		}
	}
	return lost, nil
}

// addEntries handles entries that appeared in parentPath: each one is either
// a lost item that moved here, or new and indexed, folders recursively.
func (d *Drive) addEntries(ctx context.Context, userID, parentID, parentPath string, entries []diskEntry,
	lost map[uint64]planItem, used map[string]bool, pooled *newOnPool, p *plan) (moved, added int, err error) {
	var fresh []diskEntry
	for _, e := range entries {
		a := planItem{parentID: parentID, parentPath: parentPath, path: filepath.Join(parentPath, e.name), e: e}
		m, ok := lost[e.ino]
		if ok = ok && e.ino != 0 && !used[m.node.ID] && m.node.IsDir() == e.isDir; ok {
			if ok, err = d.isMoved(ctx, m.node, a.path, e); err != nil {
				return moved, added, err
			}
		}
		if !ok && e.isDir {
			if m, ok, err = pooled.was(ctx, a.path, e); err != nil {
				return moved, added, err
			}
			ok = ok && !used[m.node.ID]
		}
		if ok {
			ok, err := d.applyMove(ctx, m, a)
			if err != nil {
				return moved, added, err
			}
			if ok {
				used[m.node.ID] = true
				moved++
				continue // a moved folder brings its contents along
			}
		}
		fresh = append(fresh, e)
	}
	if len(fresh) == 0 {
		return moved, added, nil
	}
	if len(lost) == 0 && d.onAttachedDisk(filepath.Join(parentPath, "x")) {
		n, err := d.addTree(ctx, userID, parentID, parentPath, fresh, p)
		return moved, added + n, err
	}
	dirs, n, err := d.insertEntries(ctx, userID, parentID, parentPath, fresh, p)
	added += n
	if err != nil {
		return moved, added, err
	}
	for _, dir := range dirs {
		children, err := d.listDisk(dir.path, nil, p)
		if err != nil {
			continue
		}
		list := make([]diskEntry, 0, len(children))
		for _, e := range children {
			list = append(list, e)
		}
		for start := 0; start < len(list); start += applyBatch {
			m, a, err := d.addEntries(ctx, userID, dir.id, dir.path, list[start:min(start+applyBatch, len(list))], lost, used, pooled, p)
			moved += m
			added += a
			if err != nil {
				return moved, added, err
			}
		}
	}
	return moved, added, nil
}

// isMoved says whether what is new at path is a tracked item that is gone from its place, and not only something with its number on the disk: a file
// system gives the number of what was deleted to what is made next. A file is the same with its size and its time, a folder when something in it is the same. What was changed after it was moved is the same if it is
// no younger than what the server knows.
func (d *Drive) isMoved(ctx context.Context, t tracked, path string, e diskEntry) (bool, error) {
	if t.matches(e) && !e.isDir {
		return true, nil
	}
	if e.isDir {
		known, err := d.trackedChildren(ctx, t.ID)
		if err != nil {
			return false, err
		}
		in, err := d.listDisk(path, nil, &plan{})
		if err != nil {
			return false, nil // away again: the next scan looks
		}
		if len(known) == 0 && len(in) == 0 {
			return true, nil
		}
		byIno := map[uint64]tracked{}
		for _, c := range known {
			if c.ino.Valid && c.ino.Int64 != 0 {
				byIno[uint64(c.ino.Int64)] = c
			}
		}
		for _, ce := range in {
			c, ok := byIno[ce.ino]
			if !ok || c.IsDir() != ce.isDir || ce.isDir && names.Key(c.Name) != names.Key(ce.name) {
				continue
			}
			if same, err := d.isMoved(ctx, c, filepath.Join(path, ce.name), ce); same || err != nil {
				return same, err
			}
		}
	}
	at, ok := born(path)
	if !ok {
		return false, nil
	}
	var since int64
	err := d.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(created_at), 0) FROM node_versions WHERE node_id = ?`, t.ID).Scan(&since)
	return at.UnixMilli() <= max(since, t.CreatedAt)+2000, err
}

func (d *Drive) applyMove(ctx context.Context, m, a planItem) (bool, error) {
	applied := false
	err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
		n, anc, err := d.live(ctx, tx, m.node.OwnerID, m.node.ID)
		if err != nil || n.Rev != m.node.Rev {
			return nil, nil // changed meanwhile; the next scan decides
		}
		// Gone from where it was seen, and from where it belongs now: its folder can have moved, in KeptBox or
		// as an earlier step of this scan.
		now, err := d.diskPath(ctx, tx, anc)
		if err != nil {
			return nil, nil
		}
		for _, p := range []string{m.path, now} {
			if _, err := d.lstat(p); !errors.Is(err, fs.ErrNotExist) {
				return nil, nil
			}
		}
		fi, err := d.lstat(a.path)
		if err != nil || inode(fi) != a.e.ino {
			return nil, nil
		}
		if _, anc, err := d.liveDir(ctx, tx, m.node.OwnerID, a.parentID); err != nil || !d.stillAt(ctx, tx, anc, a.parentPath) {
			return nil, nil
		}
		if s, err := d.sibling(ctx, tx, a.parentID, a.e.name); err == nil && s.ID != n.ID {
			return nil, nil
		}
		n.ParentID, n.Name, n.Rev = &a.parentID, a.e.name, n.Rev+1 // and its date stays, as in updateTx
		seen := fi.ModTime().UnixNano()
		if !n.IsDir() && !m.node.matches(a.e) {
			seen = m.node.mtime.Int64 // changed as well: the next pass sees that
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE nodes SET moved_at = CASE WHEN parent_id = ? THEN moved_at ELSE ? END, parent_id = ?, name = ?, name_key = ?, rev = ?, disk_ino = ?, disk_mtime = ? WHERE id = ?`,
			a.parentID, d.now().UnixMilli(), a.parentID, n.Name, names.Key(n.Name), n.Rev, int64(inode(fi)), seen, n.ID); err != nil {
			return nil, err
		}
		applied = true
		return nil, d.logChange(ctx, tx, n, "move")
	})
	return applied, err
}

// applyChanged records new disk state. Content changes bump the revision
// and clear the hash (it is recomputed in the background); a node whose disk
// state simply was not recorded yet is adopted silently.
func (d *Drive) applyChanged(ctx context.Context, items []planItem) (int, error) {
	updated, seen := 0, orphans{}
	err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
		for _, it := range items {
			n, anc, err := d.live(ctx, tx, it.node.OwnerID, it.node.ID)
			if err != nil || n.Rev != it.node.Rev || !d.stillAt(ctx, tx, anc, it.path) {
				continue
			}
			fi, err := d.lstat(it.path)
			if err != nil || fi.IsDir() != n.IsDir() || (!fi.IsDir() && !fi.Mode().IsRegular()) {
				continue
			}
			e := entryOf(n.Name, fi)
			// Taken in quietly: folders; files whose disk state was not recorded yet; and files only their
			// inode tells apart, the same size and time to the nanosecond: the data folder copied to another
			// disk (cp -a, rsync -a) gives every file a new inode, and that is no edit.
			copied := it.node.mtime.Valid && it.node.mtime.Int64 == e.mtime && e.size == n.Size
			adopt := n.IsDir() || (!it.node.ino.Valid && e.size == n.Size) || copied
			if adopt {
				if _, err := tx.ExecContext(ctx, `UPDATE nodes SET disk_ino = ?, disk_mtime = ? WHERE id = ?`,
					int64(e.ino), e.mtime, n.ID); err != nil {
					return nil, err
				}
				continue
			}
			if err := d.keepReplaced(ctx, tx, it.node, it.path, seen); err != nil {
				return nil, err
			}
			n.Size, n.Rev, n.Mtime, n.ContentHash, n.EditedFrom = e.size, n.Rev+1, e.mtime/1e6, nil, nil
			if _, err := tx.ExecContext(ctx,
				`UPDATE nodes SET size = ?, content_hash = NULL, rev = ?, mtime = ?, edited_from = NULL, disk_ino = ?, disk_mtime = ? WHERE id = ?`,
				n.Size, n.Rev, n.Mtime, int64(e.ino), e.mtime, n.ID); err != nil {
				return nil, err
			}
			if err := d.logChange(ctx, tx, n, "update"); err != nil {
				return nil, err
			}
			updated++
		}
		return nil, nil
	})
	return updated, err
}

type dirToWalk struct{ id, path string }

// insertEntries indexes new entries of one folder and returns the folders
// among them, to be walked next.
func (d *Drive) insertEntries(ctx context.Context, userID, parentID, parentPath string, entries []diskEntry, p *plan) ([]dirToWalk, int, error) {
	items := make([]planItem, len(entries))
	for i, e := range entries {
		items[i] = planItem{parentID: parentID, parentPath: parentPath, path: filepath.Join(parentPath, e.name), e: e}
	}
	return d.insertItems(ctx, userID, items, p)
}

// addTreePart is how many entries of a disk's new folders go in one transaction (K1777).
const addTreePart = 2000

// addTree indexes new entries of a disk and everything below them, folder after folder, a few thousand
// entries to a transaction (K1777): an 8 TB disk has tens of thousands of folders, and one transaction
// each kept a hard disk busy for long. It stops when the scan is called off (the disk taken away).
func (d *Drive) addTree(ctx context.Context, userID, parentID, parentPath string, entries []diskEntry, p *plan) (int, error) {
	queue := make([]planItem, 0, len(entries))
	for _, e := range entries {
		queue = append(queue, planItem{parentID: parentID, parentPath: parentPath, path: filepath.Join(parentPath, e.name), e: e})
	}
	added := 0
	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return added, err
		}
		part := queue[:min(addTreePart, len(queue))]
		queue = queue[len(part):]
		dirs, n, err := d.insertItems(ctx, userID, part, p)
		added += n
		if err != nil {
			return added, err
		}
		for _, dir := range dirs {
			children, err := d.listDisk(dir.path, nil, p)
			if err != nil {
				continue
			}
			for _, e := range children {
				queue = append(queue, planItem{parentID: dir.id, parentPath: dir.path, path: filepath.Join(dir.path, e.name), e: e})
			}
		}
	}
	return added, nil
}

// insertItems indexes new entries, each into its own folder, in one transaction.
func (d *Drive) insertItems(ctx context.Context, userID string, items []planItem, p *plan) ([]dirToWalk, int, error) {
	var dirs []dirToWalk
	added := 0
	var counter *atomic.Int64 // a disk's first listing counts what it finds, for the apps to say (K1777)
	err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
		if d.beforeInsert != nil {
			d.beforeInsert()
		}
		dirs, added = nil, 0
		var disabled bool
		if err := tx.QueryRowContext(ctx, `SELECT disabled_at IS NOT NULL FROM users WHERE id = ?`, userID).Scan(&disabled); err != nil || disabled {
			return nil, err // since the scan began
		}
		alive := map[string]bool{}
		onDisks := map[string]bool{}
		// Each statement read once for the whole part (K1777): parsing it again for each entry took half the time.
		taken, err := tx.PrepareContext(ctx, `SELECT 1 FROM nodes WHERE parent_id = ? AND name_key = ? AND trashed_at IS NULL LIMIT 1`)
		if err != nil {
			return nil, err
		}
		defer taken.Close()
		insert, err := tx.PrepareContext(ctx, `INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, size, mime, rev, mtime, created_at, disk_ino, disk_mtime, unhashed)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?)`)
		if err != nil {
			return nil, err
		}
		defer insert.Close()
		journal, err := tx.PrepareContext(ctx, `INSERT INTO change_log (owner_id, node_id, op, rev, at) VALUES (?, ?, 'create', 1, ?)`)
		if err != nil {
			return nil, err
		}
		defer journal.Close()
		for _, it := range items {
			parentID, parentPath, e := it.parentID, it.parentPath, it.e
			live, seen := alive[parentID]
			if !seen {
				_, anc, err := d.liveDir(ctx, tx, userID, parentID)
				live = err == nil && d.stillAt(ctx, tx, anc, parentPath)
				alive[parentID] = live
			}
			if !live {
				continue
			}
			onDisk, seen := onDisks[parentPath]
			if !seen {
				m, ok := d.diskAt(filepath.Join(parentPath, "x"))
				onDisk = ok
				onDisks[parentPath] = ok
				if ok && counter == nil {
					if c, ok := d.indexing.Load(m.Path); ok {
						counter = c.(*atomic.Int64)
					}
				}
			}
			path := it.path
			// Looked at again right before it goes in, as every step of a scan (see the top of this file);
			// on a disk what was listed a moment ago is trusted: a look there can be slow, and what went
			// meanwhile is seen as gone at the next scan.
			if !onDisk {
				fi, err := d.lstat(path)
				if err != nil || fi.IsDir() != e.isDir || (!fi.IsDir() && !fi.Mode().IsRegular()) {
					continue
				}
				e = entryOf(e.name, fi)
			}
			var one int
			if err := taken.QueryRowContext(ctx, parentID, names.Key(e.name)).Scan(&one); err == nil {
				p.blocked = append(p.blocked, planItem{parentID: parentID, parentPath: parentPath, path: path, e: e})
				continue
			} else if !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			now := d.now().UnixMilli()
			kind := "file"
			var mimeType *string
			if e.isDir {
				kind = "dir"
			} else if t := filetypes.TypeOf(e.name); t != "" {
				mimeType = &t
			}
			n := Node{ID: ids.New(), OwnerID: userID, ParentID: &parentID, Name: e.name, Kind: kind, Size: e.size,
				Mime: mimeType, Rev: 1, Mtime: e.mtime / 1e6, CreatedAt: now}
			// On a disk a file is not hashed in the background (ADR 0044): it gets its hash when needed.
			unhashed := !e.isDir && onDisk
			if _, err := insert.ExecContext(ctx, n.ID, userID, parentID, n.Name, names.Key(n.Name), kind, n.Size, mimeType, n.Mtime, now, int64(e.ino), e.mtime, unhashed); err != nil {
				return nil, err
			}
			if _, err := journal.ExecContext(ctx, n.OwnerID, n.ID, d.now().UnixMilli()); err != nil { // as logChange
				return nil, err
			}
			d.changed[n.OwnerID] = true
			added++
			if e.isDir {
				dirs = append(dirs, dirToWalk{n.ID, path})
			}
		}
		return nil, nil
	})
	if err == nil && counter != nil {
		counter.Add(int64(added))
	}
	return dirs, added, err
}

// applyRemovals forgets items that are gone from disk, unless that would
// remove a suspiciously large share of the user's files.
func (d *Drive) applyRemovals(ctx context.Context, userID string, missing []planItem) (removed, withheld int, err error) {
	// What is inside a folder in the trash is not marked itself, and is not among what could be missing:
	// counted, it would hide that all of it is.
	var total int
	if err := d.db.QueryRowContext(ctx, liveTree+
		`SELECT count(*) FROM nodes n WHERE n.parent_id IN (SELECT id FROM t) AND n.trashed_at IS NULL`, userID).Scan(&total); err != nil {
		return 0, 0, err
	}
	affected := 0
	for _, m := range missing {
		affected++
		if m.node.IsDir() {
			var n int
			d.db.QueryRowContext(ctx, `
				WITH RECURSIVE sub(id) AS (
					SELECT ? UNION ALL SELECT c.id FROM nodes c JOIN sub ON c.parent_id = sub.id WHERE c.trashed_at IS NULL
				) SELECT count(*) - 1 FROM sub`, m.node.ID).Scan(&n)
			affected += n
		}
	}
	if total > 0 && ((affected > guardMinItems && float64(affected) > guardFraction*float64(total)) || affected == total && total > 1) {
		d.log.Error("scan: withholding removals; this many files missing at once usually means storage is not mounted or a sync tool misbehaved",
			"user", userID, "missing", affected, "total", total)
		return 0, len(missing), nil
	}

	for start := 0; start < len(missing); start += applyBatch {
		batch := missing[start:min(start+applyBatch, len(missing))]
		err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
			for _, m := range batch {
				n, anc, err := d.live(ctx, tx, userID, m.node.ID)
				if err != nil || n.Rev != m.node.Rev || !d.stillAt(ctx, tx, anc, m.path) {
					continue
				}
				if fi, err := d.lstat(m.path); err == nil && fi.IsDir() == n.IsDir() && (n.IsDir() || fi.Mode().IsRegular()) {
					continue // back again, or never gone
				} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
					continue
				}
				if err := d.markDeleted(ctx, tx, n, ""); err != nil { // its rows go in the background, however many
					return nil, err
				}
				removed++
			}
			return nil, nil
		})
		if err != nil {
			return removed, 0, err
		}
	}
	return removed, 0, nil
}

// HashPending computes content hashes of files indexed by a scan. It
// returns how many files were hashed.
func (d *Drive) HashPending(ctx context.Context) (int, error) {
	hashed, after := 0, ""
	for {
		rows, err := d.db.QueryContext(ctx,
			`SELECT `+nodeCols+`, disk_ino, disk_mtime FROM nodes WHERE kind = 'file' AND content_hash IS NULL AND unhashed = 0 AND id > ? ORDER BY id LIMIT 100`, after)
		if err != nil {
			return hashed, err
		}
		var batch []tracked
		for rows.Next() {
			var t tracked
			n := &t.Node
			if err := rows.Scan(&n.ID, &n.OwnerID, &n.ParentID, &n.Name, &n.Kind, &n.Size, &n.ContentHash, &n.Mime,
				&n.Rev, &n.Mtime, &n.CreatedAt, &n.TrashedAt, &n.EditedFrom, &t.ino, &t.mtime); err != nil {
				rows.Close()
				return hashed, err
			}
			batch = append(batch, t)
		}
		rows.Close()
		if len(batch) == 0 {
			return hashed, nil
		}
		for _, t := range batch {
			after = t.ID
			if err := ctx.Err(); err != nil {
				return hashed, err
			}
			ok, err := d.hashOne(ctx, t)
			if err != nil {
				return hashed, err
			}
			if ok {
				hashed++
			}
		}
	}
}

func (d *Drive) hashOne(ctx context.Context, t tracked) (bool, error) {
	anc, err := d.ancestors(ctx, d.db, t.ID)
	if err != nil {
		return false, nil
	}
	path, err := d.diskPath(ctx, d.db, anc)
	if err != nil {
		return false, nil
	}
	before, err := d.lstat(path)
	if err != nil || !before.Mode().IsRegular() || !t.matches(entryOf(t.Name, before)) {
		return false, nil // changed since indexed; the scanner will catch up
	}
	sum, err := d.hashFile(path)
	if err != nil {
		return false, nil
	}
	if after, err := d.lstat(path); err != nil || !t.matches(entryOf(t.Name, after)) {
		return false, nil // modified while hashing
	}
	mimeType := t.Mime
	if mimeType == nil {
		m := d.detectMime(path, t.Name)
		mimeType = &m
	}
	done := false
	err = d.write(ctx, func(tx *sql.Tx) (func(), error) {
		res, err := tx.ExecContext(ctx,
			`UPDATE nodes SET content_hash = ?, mime = ? WHERE id = ? AND rev = ? AND content_hash IS NULL AND disk_mtime = ?`,
			sum, *mimeType, t.ID, t.Rev, t.mtime.Int64)
		if err != nil {
			return nil, err
		}
		n, _ := res.RowsAffected()
		done = n == 1
		return nil, nil
	})
	return done, err
}

// Users returns the IDs of all accounts, for scanning everyone.
func (d *Drive) Users(ctx context.Context) ([]string, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT id FROM users ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// UserByFolder maps a top-level folder under files/ to its user ID.
func (d *Drive) UserByFolder(ctx context.Context, folder string) (string, error) {
	var id string
	err := d.db.QueryRowContext(ctx, `SELECT id FROM users WHERE username = ?`, folder).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}
