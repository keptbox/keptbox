package drive

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// Many to the trash at once (K1770): the owner chose 2900 photos and waited minutes, each one its own request,
// its own transaction and its own flush of the trash folder, which on a hard disk is tens of milliseconds each.
// Here a few hundred go in one transaction, and each trash folder is flushed once for them. What may not go
// is answered alongside and stops nothing else.

// TrashItem is one node to move to the trash, at the revision the person saw.
type TrashItem struct {
	ID  string `json:"id"`
	Rev int64  `json:"rev"`
}

// TrashRefusal is one that did not go, and why.
type TrashRefusal struct {
	ID  string
	Err error
}

// trashChunk is how many go in one transaction: enough to save the flushes, few enough not to hold the
// line of writes for long.
const trashChunk = 250

// TrashMany moves these to the trash, as Trash does each. It answers the IDs that went and those that did
// not with why; err is only for something that stopped the whole of a part, which then left nothing changed.
func (d *Drive) TrashMany(ctx context.Context, userID string, items []TrashItem) (trashed []string, refused []TrashRefusal, err error) {
	gone := map[string]bool{}
	for part := range slices.Chunk(items, trashChunk) {
		var went []string
		var said []TrashRefusal
		err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
			went, said = nil, nil
			var undo []func()
			rollback := func() {
				for i := len(undo) - 1; i >= 0; i-- {
					undo[i]()
				}
			}
			flush, seen := map[string]bool{}, orphans{}
			for _, it := range part {
				n, anc, err := d.live(ctx, tx, userID, it.ID)
				if errors.Is(err, ErrNotFound) && d.underGone(ctx, tx, it.ID, gone, went) {
					went = append(went, it.ID) // in a folder that went just before: it is in the trash with it
					continue
				}
				if err == nil && n.ParentID == nil {
					err = ErrRoot
				}
				if err == nil && n.Rev != it.Rev {
					err = ErrStale
				}
				var from string
				if err == nil {
					from, err = d.diskPath(ctx, tx, anc)
				}
				if err == nil {
					err = d.checkWrite(from)
				}
				if err == nil && d.isDiskItself(from) {
					err = ErrDiskItself
				}
				if err != nil {
					said = append(said, TrashRefusal{ID: it.ID, Err: err})
					continue
				}
				trash, err := d.trashOf(ctx, tx, anc)
				if err != nil {
					rollback()
					return nil, err
				}
				if !flush[trash] {
					if err := d.makeTrash(trash); err != nil {
						rollback()
						return nil, err
					}
				}
				// The disk first: what it does not allow (another user's folder, made by another program) is said of
				// this one alone, with nothing changed. It took all of the part with it, up to 250.
				if from, err = d.liesAt(ctx, tx, n.ID, from, seen); err != nil {
					rollback()
					return nil, err
				}
				to, there := filepath.Join(trash, n.ID), from != ""
				if there && from != to {
					if err := d.renameMaybeSync(from, to, false); errors.Is(err, fs.ErrPermission) {
						said = append(said, TrashRefusal{ID: it.ID, Err: err})
						continue
					} else if err != nil {
						rollback()
						return nil, err
					}
					undo = append(undo, func() { d.renameBack(to, from) })
					flush[trash] = true
				}
				n.Rev++
				if _, err := tx.ExecContext(ctx, `UPDATE nodes SET trashed_at = ?, rev = ? WHERE id = ?`, d.now().UnixMilli(), n.Rev, n.ID); err != nil {
					rollback()
					return nil, err
				}
				if err := d.logChange(ctx, tx, n, "trash"); err != nil {
					rollback()
					return nil, err
				}
				if !there { // nothing on the disk to move: its rows alone (K1792)
					went = append(went, n.ID)
					continue
				}
				if err := d.recordStat(ctx, tx, n.ID, to); err != nil {
					rollback()
					return nil, err
				}
				went = append(went, n.ID)
			}
			// Once for each trash folder they went to, not once each.
			for dir := range flush {
				if f, err := os.Open(dir); err == nil {
					f.Sync()
					f.Close()
				}
			}
			return rollback, nil
		})
		if err != nil {
			return trashed, refused, err
		}
		for _, id := range went {
			gone[id] = true
		}
		trashed = append(trashed, went...)
		refused = append(refused, said...)
	}
	return trashed, refused, nil
}

// underGone reports whether a node is below one that went to the trash in this same call.
// went are those of the part under way, not yet among gone.
func (d *Drive) underGone(ctx context.Context, q querier, id string, gone map[string]bool, went []string) bool {
	if len(gone) == 0 && len(went) == 0 {
		return false
	}
	anc, err := d.ancestors(ctx, q, id)
	if err != nil {
		return false
	}
	for _, a := range anc[1:] {
		if gone[a.ID] || slices.Contains(went, a.ID) {
			return true
		}
	}
	return false
}
