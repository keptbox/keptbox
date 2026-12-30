package drive

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

// --- Deleting for good, in the background (ADR 0053) -------------------------------
//
// Emptying a trash of 50,000 files was one transaction of minutes, and everyone's sign-ins, lists and uploads
// waited for it. Now what is to go is only marked, in a moment: trashed_at 0, which nothing lists, finds,
// opens or brings back. Its rows and its files go after that, a little at a time, with rests in between for
// everyone else. What was asked for is in the table deletions until it is done: a restart goes on with it.

// turnLength is how long one transaction of the background work may hold the line of writes.
const turnLength = 80 * time.Millisecond

// DeletingProgress is how far the deleting of what a person deleted for good is.
type DeletingProgress struct {
	Items int   `json:"items"` // what they asked for and is not gone yet; 0 when nothing is under way
	Files int64 `json:"files"` // the files in all of it, 0 until they are counted
	Done  int64 `json:"done"`  // of those, how many are gone
}

// halves counts each file twice: once its row is gone, and once the file is.
type halves struct{ files, done int64 }

// markDeleted marks a node, with all in it, as being deleted for good, in a transaction under way. path is
// where its files are, empty when there are none.
func (d *Drive) markDeleted(ctx context.Context, tx *sql.Tx, n Node, path string) error {
	n.Rev++
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET trashed_at = 0, rev = ? WHERE id = ?`, n.Rev, n.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO deletions (node_id, owner_id, path, asked_at) VALUES (?, ?, ?, ?)`,
		n.ID, n.OwnerID, path, d.now().UnixMilli()); err != nil {
		return err
	}
	d.afterCommit(d.wakeDeleting)
	if strings.HasPrefix(path, lockedPrefix) {
		return d.logQuietPurge(ctx, tx, n)
	}
	return d.logChange(ctx, tx, n, "purge")
}

func (d *Drive) wakeDeleting() {
	select {
	case d.deleting <- struct{}{}:
	default:
	}
}

// Deleting says how far the deleting of a person's files is. Rows alone, of files that went from the disk by
// themselves, are not among it, nor what waits for a disk that is not there.
func (d *Drive) Deleting(ctx context.Context, userID string) (p DeletingProgress, err error) {
	waiting := 0
	d.progressMu.Lock()
	if h := d.progress[userID]; h != nil {
		p.Files, p.Done = h.files, min(h.done/2, h.files)
	}
	waiting = d.awaited[userID]
	d.progressMu.Unlock()
	err = d.db.QueryRowContext(ctx, `SELECT count(*) FROM deletions WHERE owner_id = ? AND path <> '' AND `+mayGo, userID).Scan(&p.Items)
	if p.Items = max(0, p.Items-waiting); p.Items == 0 {
		p.Files, p.Done = 0, 0
	}
	return p, err
}

func (d *Drive) count(owner string, files, done int64) {
	d.progressMu.Lock()
	defer d.progressMu.Unlock()
	h := d.progress[owner]
	if h == nil {
		h = &halves{}
		d.progress[owner] = h
	}
	h.files += files
	h.done += done
}

// DeleteLoop deletes what was asked for, until ctx ends: what an earlier run left first, then as it is asked.
func (d *Drive) DeleteLoop(ctx context.Context) {
	again := time.NewTimer(0)
	defer again.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-d.deleting:
		case <-again.C:
		}
		next := time.Hour // for what waits for its disk
		if err := d.FinishDeleting(ctx); err != nil && ctx.Err() == nil {
			d.log.Warn("deleting for good: will be tried again in a minute", "err", err)
			next = time.Minute
		}
		again.Reset(next)
	}
}

// deletion is one thing someone deleted for good.
type deletion struct {
	id, owner, path string
	files           int64 // in it, as the database knew them
	removed         int64 // of those, gone from the disk
}

// doomed is one row to go, and whose it is.
type doomed struct {
	id, owner string
	dir       bool
	depth     int // how far down in what was deleted
}

// FinishDeleting deletes all that is marked, rows first and then files, and answers once it is gone.
func (d *Drive) FinishDeleting(ctx context.Context) error {
	d.deleteMu.Lock()
	defer d.deleteMu.Unlock()
	for {
		went, err := d.deleteRound(ctx)
		if err != nil {
			return err
		}
		if !went {
			return d.removeAccounts(ctx)
		}
	}
}

// accountPrefix begins the name a deleted account's folder has in the trash folder until its files are gone.
const accountPrefix = "account-"

// leavingPrefix begins the name an account's folder has while the account is being deleted: never removed as
// it is, only put back or made an account's to remove (settleLeaving).
const leavingPrefix = "leaving-"

// leavingPath begins the path of what was in the trash or the locked folder of an account that is being deleted. Its
// row is gone, its files wait for the end: if that never comes, the account is there and they are too.
const leavingPath = "leaving/"

// mayGo is what is deleted now: not what waits for the end of an account, and nothing a row still says is there. An
// account's trash was written down here before its rows went, and a server that stopped in between lost the files of
// what the database still had (2026-12-25).
const mayGo = `path NOT LIKE '` + leavingPath + `%' AND NOT EXISTS (SELECT 1 FROM nodes n WHERE n.id = deletions.node_id AND (n.trashed_at IS NULL OR n.trashed_at <> 0))`

// removeAccounts removes the files of accounts that were deleted.
func (d *Drive) removeAccounts(ctx context.Context) error {
	if err := d.settleLeaving(ctx); err != nil {
		return err
	}
	entries, err := os.ReadDir(d.trashDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), accountPrefix) {
			continue
		}
		j := deletion{id: e.Name(), path: filepath.Join(d.trashDir, e.Name())}
		if err := d.removeFiles(ctx, &pacer{rest: d.giveWay}, &j); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			d.log.Error("delete account: removing files failed; remove them by hand", "path", j.path, "err", err)
		}
	}
	return nil
}

// deleteRound deletes what is marked now. It answers whether there was anything it could finish.
func (d *Drive) deleteRound(ctx context.Context) (bool, error) {
	if err := d.StorageProblem(); err != nil {
		return false, err // without its disk every file would look gone already
	}
	jobs, err := d.deletions(ctx)
	if err != nil || len(jobs) == 0 {
		return false, err
	}
	owners := map[string]bool{}
	for _, j := range jobs {
		owners[j.owner] = true
	}
	defer func() {
		d.progressMu.Lock()
		for o := range owners {
			delete(d.progress, o)
		}
		d.progressMu.Unlock()
		for o := range owners {
			d.events.publish(o) // what is free, and that it is over
		}
	}()

	// What is in all of it, read without holding anyone up: nothing can come into it or leave it any more.
	var rows []doomed
	for i := range jobs {
		in, kept, err := d.insideDeleted(ctx, jobs[i].id)
		if err != nil {
			return false, err
		}
		if err := d.keepTrashed(ctx, jobs[i], kept); err != nil {
			return false, err
		}
		for _, r := range in {
			r.owner = jobs[i].owner
			if !r.dir {
				jobs[i].files++
			}
			rows = append(rows, r)
		}
		d.count(jobs[i].owner, jobs[i].files, 0)
	}
	if err := d.leavePeople(ctx, rows); err != nil {
		return false, err
	}
	if err := d.deleteRows(ctx, rows); err != nil {
		return false, err
	}

	// The files, only now that no row refers to them.
	var finished []deletion
	awaited := map[string]int{}
	pace := &pacer{rest: d.giveWay}
	for i := range jobs {
		j := &jobs[i]
		if j.path != "" {
			if d.awayDisk(j.path) {
				awaited[j.owner]++
				continue
			}
			if err := d.removeFiles(ctx, pace, j); err != nil {
				if ctx.Err() != nil {
					return false, ctx.Err()
				}
				// Said, and not tried for ever: what it could not remove stays in the trash folder.
				d.log.Error("deleting for good: some files could not be removed; they are left in the trash folder", "path", j.path, "err", err)
			}
		}
		finished = append(finished, *j)
	}
	// On the disk before it is forgotten that they were to go (ADR 0134).
	left := map[string]bool{}
	for _, j := range finished {
		if j.path != "" {
			left[filepath.Dir(j.path)] = true
		}
	}
	for dir := range left {
		d.syncDir(dir)
	}
	d.progressMu.Lock()
	d.awaited = awaited
	d.progressMu.Unlock()
	went := false
	if err := d.inTurns(ctx, len(finished), func(tx *turn, i int) error {
		res, err := tx.exec(ctx, `DELETE FROM deletions WHERE node_id = ? AND NOT EXISTS (SELECT 1 FROM nodes WHERE id = ?)`, finished[i].id, finished[i].id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		went = went || n > 0
		return err
	}, nil); err != nil {
		return false, err
	}
	if err := d.ForgetWords(ctx); err != nil {
		return false, err
	}
	d.Scrub(ctx)
	return went, nil
}

func (d *Drive) deletions(ctx context.Context) ([]deletion, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT node_id, owner_id, path FROM deletions WHERE `+mayGo+` ORDER BY asked_at, node_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []deletion
	for rows.Next() {
		var j deletion
		if err := rows.Scan(&j.id, &j.owner, &j.path); err != nil {
			return nil, err
		}
		if name, ok := strings.CutPrefix(j.path, lockedPrefix); ok {
			j.path = filepath.Join(d.lockedDir, name)
		} else if j.path != "" && !filepath.IsAbs(j.path) {
			j.path = filepath.Join(d.trashDir, j.path)
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// insideDeleted lists a node and what is in it, those deepest in first, and apart from them what was moved to
// the trash by itself before: that is an item of the trash of its own, and stays one.
func (d *Drive) insideDeleted(ctx context.Context, id string) (in []doomed, kept []string, err error) {
	rows, err := d.db.QueryContext(ctx, `
		WITH RECURSIVE sub(id, depth, kind, own) AS (
			SELECT id, 0, kind, 0 FROM nodes WHERE id = ? AND trashed_at = 0
			UNION ALL
			SELECT c.id, sub.depth + 1, c.kind, CASE WHEN c.trashed_at IS NULL THEN 0 ELSE 1 END
			FROM nodes c JOIN sub ON c.parent_id = sub.id WHERE sub.own = 0
		)
		SELECT id, kind, own, depth FROM sub ORDER BY depth DESC, kind DESC, id`, id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r doomed
		var kind string
		var own int
		if err := rows.Scan(&r.id, &kind, &own, &r.depth); err != nil {
			return nil, nil, err
		}
		if own == 1 {
			kept = append(kept, r.id)
			continue
		}
		r.dir = kind == "dir"
		in = append(in, r)
	}
	return in, kept, rows.Err()
}

// keepTrashed takes what was moved to the trash by itself out of a folder about to go, whose row would take
// theirs with it: to the top of My files, or of the disk they are on, which says where their files are.
func (d *Drive) keepTrashed(ctx context.Context, j deletion, kept []string) error {
	if len(kept) == 0 {
		return nil
	}
	return d.inTurns(ctx, len(kept), func(tx *turn, i int) error {
		anc, err := d.chain(ctx, tx, kept[i])
		if errors.Is(err, ErrNotFound) {
			return nil // deleted meanwhile, for good
		}
		if err != nil {
			return err
		}
		if anc[0].TrashedAt == nil {
			return nil // brought back meanwhile, so no longer in there
		}
		trash, err := d.trashOf(ctx, tx, anc)
		if err != nil {
			return err
		}
		top := anc[len(anc)-1]
		if trash != d.trashDir && len(anc) > 2 && anc[len(anc)-2].ID != j.id {
			top = anc[len(anc)-2]
		}
		_, err = tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ? WHERE id = ? AND trashed_at IS NOT NULL`, top.ID, kept[i])
		return err
	}, nil)
}

// leavePeople takes the faces of files about to go out of the people they are of, and forgets who has none left: a person carries the sum of
// their faces and a name, and both stayed after the last photo of them was deleted or put into the vault.
func (d *Drive) leavePeople(ctx context.Context, rows []doomed) error {
	const part = 200
	files := []string{}
	for _, r := range rows {
		if !r.dir {
			files = append(files, r.id)
		}
	}
	for ids := range slices.Chunk(files, part) {
		in, args := `(?`+strings.Repeat(`,?`, len(ids)-1)+`)`, make([]any, len(ids))
		for i, id := range ids {
			args[i] = id
		}
		var some bool // most files are of nobody: only looked at, that holds nobody up
		if err := d.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM faces WHERE node_id IN `+in+` AND person_id IS NOT NULL)`, args...).Scan(&some); err != nil {
			return err
		}
		if !some {
			continue
		}
		if err := d.takeFacesOut(ctx, in, args); err != nil {
			return err
		}
	}
	return nil
}

func (d *Drive) takeFacesOut(ctx context.Context, in string, args []any) error {
	d.faceMu.Lock()
	defer d.faceMu.Unlock()
	return d.inTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT person_id, embedding FROM faces WHERE node_id IN `+in+` AND person_id IS NOT NULL`, args...)
		if err != nil {
			return err
		}
		of := map[string][][]float32{}
		for rows.Next() {
			var person string
			var raw []byte
			if err := rows.Scan(&person, &raw); err != nil {
				rows.Close()
				return err
			}
			of[person] = append(of[person], decodeFace(raw))
		}
		if err := cmpErr(rows.Err(), rows.Close()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM faces WHERE node_id IN `+in, args...); err != nil {
			return err
		}
		for person, faces := range of {
			for _, f := range faces {
				if err := addToPerson(ctx, tx, person, f, -1); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM people WHERE id = ? AND NOT EXISTS (SELECT 1 FROM faces WHERE person_id = ?)`, person, person); err != nil {
				return err
			}
		}
		return nil
	})
}

// deleteRows deletes these, each after what is in it, and what the files' old versions held.
//
// Many with one statement: SQLite keeps what a statement has changed until it is over, to be able to take it
// back, and one row alone changes a page in each of some thirty indexes. A row at a time wrote the same pages
// again and again, and took twice as long.
func (d *Drive) deleteRows(ctx context.Context, rows []doomed) error {
	var sums, files []string
	many := 32
	err := d.inTurnsOfMany(ctx, len(rows), func(tx *turn, from int) (int, error) {
		part := alike(rows[from:min(len(rows), from+many)])
		ids := make([]any, many)
		for i := range ids {
			ids[i] = part[min(i, len(part)-1)].id // the last one again and again, for the same statement each time
		}
		in := `(?` + strings.Repeat(`,?`, many-1) + `)`
		began := time.Now()
		if part[0].dir {
			// Never with something still in it: the database would take that along.
			if _, err := tx.exec(ctx, `DELETE FROM nodes WHERE id IN `+in+` AND NOT EXISTS (SELECT 1 FROM nodes c WHERE c.parent_id = nodes.id)`, ids...); err != nil {
				return 0, err
			}
		} else {
			versions, err := tx.prepared(ctx, `SELECT DISTINCT content_hash FROM node_versions WHERE node_id IN `+in)
			if err != nil {
				return 0, err
			}
			got, err := scanSums(versions.QueryContext(ctx, ids...))
			if err != nil {
				return 0, err
			}
			if _, err := tx.exec(ctx, `DELETE FROM nodes WHERE id IN `+in, ids...); err != nil {
				return 0, err
			}
			sums = append(sums, got...)
			for _, r := range part {
				files = append(files, r.id)
			}
		}
		// Long texts take long to go from the search index: never so many that others wait for them.
		if took := time.Since(began); took > turnLength {
			many = max(1, many/2)
		} else if took < turnLength/4 && len(part) == many {
			many = min(512, many*2)
		}
		return len(part), nil
	}, func(from, to int) {
		for _, r := range rows[from:to] {
			if !r.dir {
				d.count(r.owner, 0, 1)
			}
		}
		d.removeUnreferenced(context.Background(), sums)
		sums = nil
	})
	if len(files) > 0 && d.OnDeleted != nil {
		d.OnDeleted(files)
	}
	return err
}

// alike is how many of the first rows can go together: files, or folders of which none is inside another.
func alike(rows []doomed) []doomed {
	for i, r := range rows {
		if r.dir != rows[0].dir || r.dir && r.depth != rows[0].depth {
			return rows[:i]
		}
	}
	return rows
}

// turn is one transaction of the background work. Its statements are read once each: those that change nodes
// take the database a millisecond to read, longer than to do.
type turn struct {
	*sql.Tx
	ready map[string]*sql.Stmt
}

func (t *turn) prepared(ctx context.Context, query string) (*sql.Stmt, error) {
	if s := t.ready[query]; s != nil {
		return s, nil
	}
	s, err := t.PrepareContext(ctx, query) // closed with the transaction
	if err == nil {
		t.ready[query] = s
	}
	return s, err
}

func (t *turn) exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	s, err := t.prepared(ctx, query)
	if err != nil {
		return nil, err
	}
	return s.ExecContext(ctx, args...)
}

// inTurns runs step for 0..count-1 in transactions that each end after turnLength, and rests after each for as
// long as it took: whoever signs in, lists or uploads meanwhile gets their turn. committed hears of each part
// once it is committed. An error stops it: the part under way is undone, those before stay done.
func (d *Drive) inTurns(ctx context.Context, count int, step func(tx *turn, i int) error, committed func(from, to int)) error {
	return d.inTurnsOfMany(ctx, count, func(tx *turn, i int) (int, error) { return 1, step(tx, i) }, committed)
}

// inTurnsOfMany is inTurns for a step that does several at once: it is told the first of them and answers how many.
func (d *Drive) inTurnsOfMany(ctx context.Context, count int, step func(tx *turn, from int) (int, error), committed func(from, to int)) error {
	for next := 0; next < count; {
		var began time.Time
		from := next
		err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
			began = time.Now()
			t := &turn{tx, map[string]*sql.Stmt{}}
			for next < count && (next == from || time.Since(began) < turnLength) {
				did, err := step(t, next)
				if err != nil {
					return nil, err
				}
				next += did
			}
			return nil, nil
		})
		if err != nil {
			return err
		}
		took := time.Since(began)
		if committed != nil {
			committed(from, next)
		}
		if next < count {
			if err := d.giveWay(ctx, took); err != nil {
				return err
			}
		}
	}
	return nil
}

// soonAgain is how long after an answer others still count as there: whoever asked for one thing often asks for
// the next right after.
const soonAgain = 300 * time.Millisecond

// use is who is asking something of the server now.
type use struct {
	now  atomic.Int64
	last atomic.Int64 // when the last of them was answered, in Unix milliseconds
}

// Asking says that someone is asking something of the server, until over is called: the background work gives
// way to them.
func (d *Drive) Asking() (over func()) {
	d.use.now.Add(1)
	return func() {
		d.use.last.Store(time.Now().UnixMilli())
		d.use.now.Add(-1)
	}
}

// OthersThere says whether someone is asking something of the server, or did a moment ago.
func (d *Drive) OthersThere() bool {
	return d.use.now.Load() > 0 || time.Since(time.UnixMilli(d.use.last.Load())) < soonAgain
}

// giveWay rests after a turn of work: for as long as it took while others are there, and only for a moment
// while nobody is, for whatever else writes to the database.
func (d *Drive) giveWay(ctx context.Context, took time.Duration) error {
	if !d.OthersThere() {
		took = 0
	}
	return rest(ctx, took)
}

// rest waits for as long as the work before it took, within reason.
func rest(ctx context.Context, took time.Duration) error {
	t := time.NewTimer(min(max(took, 10*time.Millisecond), 2*time.Second))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// awayDisk says that the files are on an attached disk that is not there now: they wait for it. Without this
// they would count as removed, and be there again with the disk, belonging to nobody. A disk no longer
// attached is not waited for.
func (d *Drive) awayDisk(path string) bool {
	trash := filepath.Dir(path)
	if trash == d.trashDir || trash == d.lockedDir {
		return false
	}
	d.disksMu.RLock()
	defer d.disksMu.RUnlock()
	for _, of := range d.disks {
		for _, m := range of {
			if trash == filepath.Join(m.Path, keptOnDisk, "trash") {
				return !m.ready() // as whatever else is done there goes by it
			}
		}
	}
	return false
}

// pacer gives the disk to others now and then while thousands of files are removed.
type pacer struct {
	since time.Time
	rest  func(ctx context.Context, took time.Duration) error
}

func (p *pacer) breathe(ctx context.Context) error {
	if p.since.IsZero() {
		p.since = time.Now()
	}
	if took := time.Since(p.since); took > turnLength {
		if err := p.rest(ctx, took/2); err != nil {
			return err
		}
		p.since = time.Now()
	}
	return ctx.Err()
}

// removeFiles removes a deletion's files, one at a time.
func (d *Drive) removeFiles(ctx context.Context, pace *pacer, j *deletion) error {
	if dir := filepath.Dir(j.path); filepath.Base(j.path) != j.id || (filepath.Base(dir) != "trash" && dir != d.lockedDir) {
		return errors.New("not a place in a trash folder")
	}
	in, _, ok, err := d.rootFor(filepath.Dir(j.path), true) // what is below is never followed out of it, whatever links there are
	if !ok {
		in, err = os.OpenRoot(filepath.Dir(j.path))
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer in.Close()
	err = removeTree(ctx, pace, in, filepath.Base(j.path), func() {
		if j.removed < j.files { // the disk may hold more than the database knew
			j.removed++
			d.count(j.owner, 0, 1)
		}
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		err = in.RemoveAll(filepath.Base(j.path)) // once more, for what one failure left
	}
	d.count(j.owner, 0, j.files-j.removed) // those the disk did not have
	j.removed = j.files
	return err
}

// removeTree removes what is at name in a folder, with all in it. It goes on past what it cannot remove and
// answers the first of those errors.
func removeTree(ctx context.Context, pace *pacer, in *os.Root, name string, gone func()) error {
	fi, err := in.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		if err := in.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		gone()
		return pace.breathe(ctx)
	}
	first := func() error {
		sub, err := in.OpenRoot(name)
		if err != nil {
			return err
		}
		defer sub.Close()
		dir, err := sub.Open(".")
		if err != nil {
			return err
		}
		names, err := dir.Readdirnames(-1)
		dir.Close()
		slices.Sort(names)
		for _, n := range names {
			if e := removeTree(ctx, pace, sub, n, gone); e != nil && err == nil {
				err = e
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
		return err
	}()
	if first != nil {
		return first
	}
	return in.Remove(name)
}

// ForgetWords writes the search index anew when words were deleted from it, so that they are nowhere in it:
// a delete only marks them, and a file deleted for good must not stay readable there. It goes in steps of some
// pages each, resting in between; what the steps leave behind the database overwrites. PostgreSQL has its
// own way (VACUUM, ADR 0040).
func (d *Drive) ForgetWords(ctx context.Context) error {
	if d.postgres {
		return nil
	}
	var due int64
	if err := d.db.QueryRowContext(ctx, `SELECT due FROM content_fts_due`).Scan(&due); err != nil || due == 0 {
		return err
	}
	c, err := d.db.Conn(ctx) // one connection: how much it changed is counted by connection
	if err != nil {
		return err
	}
	defer c.Close()
	step := func(pages int) (changed int64, took time.Duration, err error) {
		d.mu.Lock()
		defer d.mu.Unlock()
		began := time.Now()
		var before, after int64
		if err := c.QueryRowContext(ctx, `SELECT total_changes()`).Scan(&before); err != nil {
			return 0, 0, err
		}
		if _, err := c.ExecContext(ctx, `INSERT INTO content_fts (content_fts, rank) VALUES ('merge', ?)`, pages); err != nil {
			return 0, 0, err
		}
		err = c.QueryRowContext(ctx, `SELECT total_changes()`).Scan(&after)
		return after - before, time.Since(began), err
	}
	// The first, with a minus, takes all parts of the index together; the others go on with that. Less than
	// two changes says there is nothing left to do (SQLite's documentation of "merge").
	pages := 32
	for ask := -pages; ; ask = pages {
		changed, took, err := step(ask)
		if err != nil {
			return err
		}
		if changed < 2 {
			break
		}
		if took > turnLength {
			pages = max(1, pages/2)
		} else if took < turnLength/4 {
			pages = min(512, pages*2)
		}
		if err := d.giveWay(ctx, took); err != nil {
			return err
		}
	}
	// What was deleted while this went on is counted above due, and gets a round of its own.
	_, err = d.db.ExecContext(ctx, `UPDATE content_fts_due SET due = due - ?`, due)
	return err
}

// settleLeaving finishes what a stop in the middle of deleting an account left: its folder goes back where it
// was if the account is still there (the deletion did not happen), and becomes an account's to remove if not.
func (d *Drive) settleLeaving(ctx context.Context) error {
	entries, err := os.ReadDir(d.trashDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		id, ok := strings.CutPrefix(e.Name(), leavingPrefix)
		if !ok || id == "" {
			continue
		}
		from := filepath.Join(d.trashDir, e.Name())
		var username string
		err := d.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, id).Scan(&username)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if err := os.Rename(from, filepath.Join(d.trashDir, accountPrefix+id)); err != nil {
				d.log.Error("delete account: could not finish moving the folder aside", "path", from, "err", err)
			}
		case err != nil:
			return err
		default:
			back := filepath.Join(d.filesDir, username)
			if username == "" || filepath.Dir(back) != d.filesDir {
				d.log.Error("delete account: unsafe user folder; left where it is", "path", from, "username", username)
				continue
			}
			if err := putBack(d.trashDir, e.Name(), d.filesDir, username); err != nil {
				d.log.Error("delete account: could not put the folder back; it is left where it is", "path", from, "err", err)
			}
		}
	}
	return nil
}

// putBack moves name in from to as in to, never over something already there.
func putBack(from, name, to, as string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.Open(to)
	if err != nil {
		return err
	}
	defer dst.Close()
	return renameAt(src, name, dst, as)
}
