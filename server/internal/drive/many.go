package drive

import (
	"context"
	"database/sql"
	"maps"
	"os"
)

// Many at once (K1770, K1774): the owner's hard disk takes tens of milliseconds for each transaction and
// each flush of a folder, so thousands of items one at a time took minutes. Here a few hundred go in one
// transaction, each in a savepoint of its own so that one that cannot go is undone alone and said, and each
// folder that changed is flushed once.

// manyChunk is how many go in one transaction: enough to save the flushes, few enough not to hold the line
// of writes for long.
const manyChunk = 250

// inParts runs step for items 0..count-1 in parts of manyChunk, each part one transaction. step answers how
// to undo what it did on disk and the folder to flush; an item it fails is rolled back to its savepoint and
// answered in refused. err stops all: the part under way is left unchanged, those before it stay done.
func (d *Drive) inParts(ctx context.Context, count int, step func(tx *sql.Tx, i int) (func(), string, error)) (done []int, refused map[int]error, err error) {
	refused = map[int]error{}
	for start := 0; start < count; start += manyChunk {
		end := min(start+manyChunk, count)
		var part []int
		var said map[int]error
		err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
			part, said = nil, map[int]error{}
			var undo []func()
			rollback := func() {
				for i := len(undo) - 1; i >= 0; i-- {
					undo[i]()
				}
			}
			flush := map[string]bool{}
			for i := start; i < end; i++ {
				if _, err := tx.ExecContext(ctx, `SAVEPOINT one`); err != nil {
					rollback()
					return nil, err
				}
				u, dir, err := step(tx, i)
				if err != nil {
					if _, e := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT one`); e != nil {
						rollback()
						return nil, e
					}
				}
				if _, e := tx.ExecContext(ctx, `RELEASE SAVEPOINT one`); e != nil {
					if u != nil {
						u()
					}
					rollback()
					return nil, e
				}
				if err != nil {
					said[i] = err
					continue
				}
				if u != nil {
					undo = append(undo, u)
				}
				if dir != "" {
					flush[dir] = true
				}
				part = append(part, i)
			}
			for dir := range flush { // once each, not once an item
				d.syncDir(dir)
			}
			return rollback, nil
		})
		if err != nil {
			return done, refused, err
		}
		maps.Copy(refused, said)
		done = append(done, part...)
	}
	return done, refused, nil
}

// syncDir flushes a folder's entries to the disk.
func syncDir(dir string) {
	if f, err := os.Open(dir); err == nil {
		f.Sync()
		f.Close()
	}
}

// refusals turns inParts' refused into TrashRefusals by ID, in the order asked.
func refusals(ids []string, refused map[int]error) []TrashRefusal {
	out := []TrashRefusal{}
	for i, id := range ids {
		if err, ok := refused[i]; ok {
			out = append(out, TrashRefusal{ID: id, Err: err})
		}
	}
	return out
}

// PurgeMany deletes these, in the trash, for good, as Purge does one. It answers the IDs that went, and those that did not
// with why.
func (d *Drive) PurgeMany(ctx context.Context, userID string, ids []string) ([]string, []TrashRefusal, error) {
	done, refused, err := d.inParts(ctx, len(ids), func(tx *sql.Tx, i int) (func(), string, error) {
		return nil, "", d.purgeTx(ctx, tx, userID, ids[i])
	})
	purged := make([]string, len(done))
	for k, i := range done {
		purged[k] = ids[i]
	}
	return purged, refusals(ids, refused), err
}

// RestoreMany brings these back from the trash, as Restore does each.
func (d *Drive) RestoreMany(ctx context.Context, userID string, ids []string) ([]Node, []TrashRefusal, error) {
	nodes := make([]Node, len(ids))
	done, refused, err := d.inParts(ctx, len(ids), func(tx *sql.Tx, i int) (func(), string, error) {
		n, undo, dir, err := d.restoreTx(ctx, tx, userID, ids[i], false)
		nodes[i] = n
		return undo, dir, err
	})
	out := make([]Node, len(done))
	for k, i := range done {
		out[k] = nodes[i]
	}
	return out, refusals(ids, refused), err
}

// MoveMany moves these into parentID, each at the revision the person saw, as Update does each. Those
// going to another disk are copied, compared and their originals trashed one at a time, as ever. When ctx ends
// in the middle, it answers with those that went, and the others are where they were.
func (d *Drive) MoveMany(ctx context.Context, userID string, items []TrashItem, parentID string) ([]Node, []TrashRefusal, error) {
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	nodes := make([]Node, len(items))
	refusedAcross := map[int]error{}
	var near, far []int
	for i, it := range items {
		across, err := d.acrossDisks(ctx, userID, it.ID, parentID)
		switch {
		case err != nil:
			refusedAcross[i] = err
		case across:
			far = append(far, i)
		default:
			near = append(near, i)
		}
	}
	change := Change{ParentID: &parentID}
	done, refused, err := d.inParts(ctx, len(near), func(tx *sql.Tx, k int) (func(), string, error) {
		i := near[k]
		n, undo, dir, err := d.updateTx(ctx, tx, userID, items[i].ID, items[i].Rev, change, false)
		nodes[i] = n
		return undo, dir, err
	})
	went := map[int]bool{}
	for _, k := range done {
		went[near[k]] = true
	}
	for k, e := range refused {
		refusedAcross[near[k]] = e
	}
	if err != nil {
		return collect(nodes, went), refusals(ids, refusedAcross), err
	}
	across := make([]string, len(far))
	for k, i := range far {
		across[k] = items[i].ID
	}
	d.Expect(ctx, userID, across)
	for _, i := range far {
		n, err := d.moveAcross(ctx, userID, items[i].ID, items[i].Rev, parentID, nil)
		if ctx.Err() != nil && err != nil { // stopped, which says nothing about this one
			return collect(nodes, went), refusals(ids, refusedAcross), ctx.Err()
		}
		if err != nil {
			refusedAcross[i] = err
			continue
		}
		n.Was = items[i].ID
		nodes[i], went[i] = n, true
	}
	return collect(nodes, went), refusals(ids, refusedAcross), nil
}

// collect answers the nodes that went, in the order asked.
func collect(nodes []Node, went map[int]bool) []Node {
	out := []Node{}
	for i, n := range nodes {
		if went[i] {
			out = append(out, n)
		}
	}
	return out
}
