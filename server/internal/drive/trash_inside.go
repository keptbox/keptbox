package drive

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"

	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/names"
)

// --- Inside a folder in the trash (K815) ----------------------------------------
//
// A folder moved to the trash keeps what it holds: those nodes are not marked trashed themselves, they
// are below one that is. They can be looked at, found by name and brought back one by one.

// trashedAt is the index in anc (a node and its ancestors) of the nearest node marked
// trashed, or -1 when nothing on the way is in the trash.
func trashedAt(anc []Node) int {
	for i, a := range anc {
		if a.TrashedAt != nil {
			return i
		}
	}
	return -1
}

// ListInTrash lists a folder that is in the trash or inside one. What was moved to the trash on its own
// before its folder was is not among it: it is an item of the trash of its own.
func (d *Drive) ListInTrash(ctx context.Context, userID, id string) ([]Node, error) {
	anc, err := d.ancestors(ctx, d.db, id)
	if err != nil {
		return nil, err
	}
	if anc[0].OwnerID != userID {
		return nil, ErrNotFound
	}
	if trashedAt(anc) < 0 {
		return nil, ErrNotInTrash
	}
	if !anc[0].IsDir() {
		return nil, ErrNotDir
	}
	return scanNodes(d.db.QueryContext(ctx,
		`SELECT `+nodeCols+` FROM nodes WHERE parent_id = ? AND trashed_at IS NULL ORDER BY kind, name_key`, id))
}

// SearchTrash finds by name what is in the trash, inside trashed folders too. At most limit, folders first.
func (d *Drive) SearchTrash(ctx context.Context, userID, q string, limit int) ([]Node, error) {
	key := names.Key(strings.TrimSpace(typed(q)))
	if key == "" {
		return []Node{}, nil
	}
	esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(key)
	return scanNodes(d.db.QueryContext(ctx, `
		WITH RECURSIVE t(id) AS (
			SELECT id FROM nodes WHERE owner_id = ? AND trashed_at > 0
			UNION SELECT n.id FROM nodes n JOIN t ON n.parent_id = t.id WHERE n.trashed_at IS NULL
		)
		SELECT `+nodeCols+` FROM nodes WHERE id IN (SELECT id FROM t) AND owner_id = ? AND name_key LIKE ? ESCAPE '\'
		ORDER BY kind, name_key LIMIT ?`, userID, userID, "%"+esc+"%", limit))
}

// restoreFrom brings back a node from inside a folder in the trash, within tx: to its place, the folders
// above it made again there with their names (or a live folder of that name used, so that several brought
// back one by one meet again), the rest of the trashed folder staying in the trash. Where the trashed folder
// was is gone too: My files, or the top of the disk it was on. Undo puts all back on disk if the database does not take it.
func (d *Drive) restoreFrom(ctx context.Context, tx *sql.Tx, userID string, anc []Node, top int) (Node, func(), error) {
	var undo []func()
	rollback := func() {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
	}
	fail := func(err error) (Node, func(), error) {
		rollback()
		return Node{}, nil, err
	}
	n, folder := anc[0], anc[top]
	cur, curAnc, err := d.liveDir(ctx, tx, userID, *folder.ParentID)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNotDir) {
		if cur, curAnc, err = d.topFor(ctx, tx, userID, anc); err != nil {
			return Node{}, nil, err
		}
	} else if err != nil {
		return Node{}, nil, err
	}
	if err := mayLand(ctx, curAnc); err != nil {
		return Node{}, nil, err
	}
	for i := top; i >= 1; i-- {
		f := anc[i]
		if same, err := d.sibling(ctx, tx, cur.ID, f.Name); err == nil && same.IsDir() {
			cur, curAnc = same, append([]Node{same}, curAnc...)
			continue
		} else if err != nil && !errors.Is(err, ErrNotFound) {
			return fail(err)
		}
		parentPath, err := d.diskPath(ctx, tx, curAnc)
		if err != nil {
			return fail(err)
		}
		name, err := d.freeName(ctx, tx, cur.ID, parentPath, f.Name, true)
		if err != nil {
			return fail(err)
		}
		now := d.now().UnixMilli()
		parent := cur.ID
		made := Node{ID: ids.New(), OwnerID: userID, ParentID: &parent, Name: name, Kind: "dir", Rev: 1, Mtime: now, CreatedAt: now}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, rev, mtime, created_at) VALUES (?, ?, ?, ?, ?, 'dir', 1, ?, ?)`,
			made.ID, userID, parent, name, names.Key(name), now, now); err != nil {
			return fail(err)
		}
		if err := d.logChange(ctx, tx, made, "create"); err != nil {
			return fail(err)
		}
		p := filepath.Join(parentPath, name)
		if err := d.mkdir(p); err != nil {
			return fail(err)
		}
		undo = append(undo, func() { d.removeBack(p) })
		if err := d.recordStat(ctx, tx, made.ID, p); err != nil {
			return fail(err)
		}
		cur, curAnc = made, append([]Node{made}, curAnc...)
	}
	from, err := d.diskPath(ctx, tx, anc)
	if err != nil {
		return fail(err)
	}
	parentPath, err := d.diskPath(ctx, tx, curAnc)
	if err != nil {
		return fail(err)
	}
	name, err := d.freeName(ctx, tx, cur.ID, parentPath, n.Name, n.IsDir())
	if err != nil {
		return fail(err)
	}
	parent := cur.ID
	n.Name, n.ParentID, n.Rev = name, &parent, n.Rev+1
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET moved_at = ?, parent_id = ?, name = ?, name_key = ?, rev = ? WHERE id = ?`,
		d.now().UnixMilli(), parent, name, names.Key(name), n.Rev, n.ID); err != nil {
		return fail(err)
	}
	if err := d.logChange(ctx, tx, n, "restore"); err != nil {
		return fail(err)
	}
	to := filepath.Join(parentPath, name)
	if err := d.rename(from, to); err != nil {
		return fail(err)
	}
	undo = append(undo, func() { d.renameBack(to, from) })
	if err := d.recordStat(ctx, tx, n.ID, to); err != nil {
		return fail(err)
	}
	return n, rollback, nil
}
