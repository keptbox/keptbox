package drive

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// Folder sizes (K728): a folder's size is the sum of the live files below it. Worked out when a folder
// is listed, for the folders in it, and kept until the owner's next change: the change journal's last
// number says when that is, so a listing after nothing changed costs one cheap query.

type sizeCache struct {
	mu   sync.Mutex
	seq  map[string]int64 // per owner: the journal number the sizes are for
	size map[string]int64 // per folder
}

func (c *sizeCache) get(owner string, seq int64, id string) (int64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seq == nil || c.seq[owner] != seq {
		return 0, false
	}
	v, ok := c.size[id]
	return v, ok
}

// last is what a folder's size was when it was last worked out, before the owner's latest changes maybe.
func (c *sizeCache) last(id string) (int64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.size[id]
	return v, ok
}

func (c *sizeCache) put(owner string, seq int64, sizes map[string]int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seq == nil || len(c.size) > 50_000 {
		c.seq, c.size = map[string]int64{}, map[string]int64{}
	}
	if c.seq[owner] != seq {
		c.seq[owner] = seq // what was kept for this owner is older: only last still reads it
	}
	for id, v := range sizes {
		c.size[id] = v
	}
}

// FolderSizes gives the size of each of ownerID's folders in ids: the live files below, at any depth.
func (d *Drive) FolderSizes(ctx context.Context, ownerID string, ids []string) (map[string]int64, error) {
	out := map[string]int64{}
	if len(ids) == 0 {
		return out, nil
	}
	var seq int64
	if err := d.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM change_log WHERE owner_id = ?`, ownerID).Scan(&seq); err != nil {
		return nil, err
	}
	var missing []string
	for _, id := range ids {
		if v, ok := d.sizes.get(ownerID, seq, id); ok {
			out[id] = v
		} else {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return out, nil
	}
	run := d.askSizes(ownerID, missing)
	select {
	case <-ctx.Done():
		return nil, ctx.Err() // the work goes on: it is cached for the next ask
	case <-run.done:
	}
	if run.err != nil {
		return nil, run.err
	}
	for _, id := range missing {
		if v, ok := run.sizes[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}

// sizeRun is one walk through an owner's folders, for everyone who asked before it began.
type sizeRun struct {
	ids   map[string]bool
	done  chan struct{}
	sizes map[string]int64 // once done
	err   error
}

// sizeRuns has one walk an owner at a time, and at most one more waiting. Each listing used to start its own,
// which went on without it: with files coming in or going, so that no size stayed known, a hundred of them
// ran at once and kept the server from everything else (ADR 0053).
type sizeRuns struct {
	mu      sync.Mutex
	walking map[string]bool
	next    map[string]*sizeRun
}

// askSizes answers the walk that will tell these folders' sizes: one that has not begun yet, so that what
// changed before the asking is in it.
func (d *Drive) askSizes(ownerID string, ids []string) *sizeRun {
	q := &d.sizeRuns
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.next == nil {
		q.next, q.walking = map[string]*sizeRun{}, map[string]bool{}
	}
	run := q.next[ownerID]
	if run == nil {
		run = &sizeRun{ids: map[string]bool{}, done: make(chan struct{})}
		q.next[ownerID] = run
	}
	for _, id := range ids {
		run.ids[id] = true
	}
	if !q.walking[ownerID] {
		q.walking[ownerID] = true
		d.sizing.Add(1)
		go d.walkSizes(ownerID)
	}
	return run
}

// walkSizes does the walks an owner's listings asked for, until none is, resting after each as long as it took.
func (d *Drive) walkSizes(ownerID string) {
	defer d.sizing.Done()
	q := &d.sizeRuns
	for {
		q.mu.Lock()
		run := q.next[ownerID]
		delete(q.next, ownerID)
		if run == nil {
			delete(q.walking, ownerID)
			q.mu.Unlock()
			return
		}
		q.mu.Unlock()
		ctx, stop := context.WithTimeout(context.Background(), 5*time.Minute)
		began := time.Now()
		if run.sizes, run.err = d.sumFolders(ctx, ownerID, slices.Collect(maps.Keys(run.ids))); run.err != nil {
			d.log.Warn("folder sizes", "err", run.err)
		}
		close(run.done)
		rest(ctx, time.Since(began))
		stop()
	}
}

// sumFolders adds up the live files below each of these folders, and keeps the sums.
func (d *Drive) sumFolders(ctx context.Context, ownerID string, ids []string) (map[string]int64, error) {
	var seq int64
	if err := d.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM change_log WHERE owner_id = ?`, ownerID).Scan(&seq); err != nil {
		return nil, err
	}
	found := map[string]int64{}
	for part := range slices.Chunk(ids, 5000) { // a statement takes only so many
		args := []any{ownerID}
		for _, id := range part {
			args = append(args, id)
		}
		rows, err := d.db.QueryContext(ctx, `WITH RECURSIVE t(top, id) AS (
			SELECT id, id FROM nodes WHERE owner_id = ? AND kind = 'dir' AND trashed_at IS NULL AND id IN (?`+strings.Repeat(", ?", len(part)-1)+`)
			UNION ALL
			SELECT t.top, n.id FROM nodes n JOIN t ON n.parent_id = t.id WHERE n.trashed_at IS NULL
		)
		SELECT t.top, COALESCE(SUM(CASE WHEN n.kind = 'file' THEN n.size ELSE 0 END), 0) FROM t CROSS JOIN nodes n WHERE n.id = t.id GROUP BY t.top`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var size int64
			if err := rows.Scan(&id, &size); err != nil {
				rows.Close()
				return nil, err
			}
			found[id] = size
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	d.sizes.put(ownerID, seq, found)
	return found, nil
}

// SizeLater is what a folder's Size says while its size is still being worked out (K902): the listing
// does not wait for it; the size comes from FolderSizes a moment later.
const SizeLater = -1

// WithFolderSizesIn is WithFolderSizes within a time budget (K902): what is known by then is filled in, and
// the other folders say the size they had before, marked SizeOld, or SizeLater where none is known, while the
// work goes on in the background, landing in the cache for the call that asks for them. A big tree on a slow disk took the listing seconds.
func (d *Drive) WithFolderSizesIn(ctx context.Context, ownerID string, items []Node, budget time.Duration) ([]Node, error) {
	quick, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	out, err := d.WithFolderSizes(quick, ownerID, items)
	if err == nil {
		return out, nil
	}
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(quick.Err(), context.DeadlineExceeded) {
		return items, err
	}
	for i, n := range items {
		if !n.IsDir() {
			continue
		}
		if v, ok := d.sizes.last(n.ID); ok {
			items[i].Size, items[i].SizeOld = v, true
		} else {
			items[i].Size = SizeLater
		}
	}
	return items, nil
}

// WithFolderSizes puts each folder's size in its Size.
func (d *Drive) WithFolderSizes(ctx context.Context, ownerID string, items []Node) ([]Node, error) {
	var dirs []string
	for _, n := range items {
		if n.IsDir() {
			dirs = append(dirs, n.ID)
		}
	}
	sizes, err := d.FolderSizes(ctx, ownerID, dirs)
	if err != nil {
		return items, err
	}
	for i, n := range items {
		if v, ok := sizes[n.ID]; ok && n.IsDir() {
			items[i].Size = v
		}
	}
	return items, nil
}

// WaitSizes waits for folder sizes still being worked out in the background (for a clean stop, and tests).
func (d *Drive) WaitSizes() { d.sizing.Wait() }
