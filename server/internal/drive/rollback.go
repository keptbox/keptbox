package drive

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"

	"github.com/keptbox/keptbox/server/internal/names"
)

// Going back to a date (ADR 0022): the way out after a mistake or ransomware,
// when many files changed at once. It uses only steps that can be undone:
// bringing back a version keeps what it replaces as a version, bringing back
// from the trash changes nothing else, and what is newer than the date goes to
// the trash. Nothing is overwritten or deleted.

// RollbackItem is one step of going back.
type RollbackItem struct {
	Node    Node   `json:"node"`
	Action  string `json:"action"` // "version", "restore" or "trash"
	Version string `json:"version,omitempty"`
}

// Rollback says what going back would do, or did.
type Rollback struct {
	Items []RollbackItem `json:"items"`
	// Unknown files changed after the date with no earlier version to go back to:
	// changed on the disk itself, where KeptBox could not keep one.
	Unknown []Node `json:"unknown"`
	Failed  int    `json:"failed"`
}

func (d *Drive) versionAt(ctx context.Context, nodeID string, at int64) (id, hash string, err error) {
	// A version's date is when it stopped being current: the first one after
	// the date is what the file held then.
	err = d.db.QueryRowContext(ctx, `SELECT id, content_hash FROM node_versions WHERE node_id = ? AND created_at > ?
		ORDER BY created_at, rev LIMIT 1`, nodeID, at).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return id, hash, err
}

// PlanRollback works out what going back to a date means for a folder, the user's root meaning everything but the
// vault, which Rewind does not show, and the disks, each of which goes back on its own: one attached since the date
// would go to the trash whole.
func (d *Drive) PlanRollback(ctx context.Context, userID, rootID string, at int64) (Rollback, error) {
	plan := Rollback{Items: []RollbackItem{}, Unknown: []Node{}}
	root, anc, err := d.liveDir(ctx, d.db, userID, rootID)
	if err != nil {
		return plan, err
	}
	base, err := d.diskPath(ctx, d.db, anc)
	if err != nil {
		return plan, err
	}
	if err := d.checkWrite(base); err != nil {
		return plan, err
	}
	onDisk := d.onAttachedDisk(base)
	back, replaced, err := d.trashedSince(ctx, userID, root, onDisk, at)
	if err != nil {
		return plan, err
	}
	var walk func(dirID, dir string) (stays bool, err error)
	walk = func(dirID, dir string) (bool, error) {
		children, err := scanNodes(d.db.QueryContext(ctx,
			`SELECT `+nodeCols+` FROM nodes WHERE parent_id = ? AND trashed_at IS NULL`+notVault("")+` ORDER BY kind, name_key`, dirID))
		if err != nil {
			return false, err
		}
		stays := false
		for _, c := range children {
			p := filepath.Join(dir, c.Name)
			if !onDisk && d.onAttachedDisk(p) {
				stays = true
				continue
			}
			if c.CreatedAt > at {
				known, err := d.cameLater(ctx, c, onDisk, at)
				if err != nil {
					return false, err
				}
				if c.IsDir() && !known {
					// Found on the disk: what is in it says whether it was there.
					before := len(plan.Items)
					in, err := walk(c.ID, p)
					if err != nil {
						return false, err
					}
					if in {
						stays = true
						continue
					}
					plan.Items = plan.Items[:before] // the folder takes all of it along
				} else if !known {
					plan.Unknown = append(plan.Unknown, c)
					stays = true
					continue
				}
				plan.Items = append(plan.Items, RollbackItem{Node: c, Action: "trash"})
				continue
			}
			stays = true
			if c.IsDir() {
				if _, err := walk(c.ID, p); err != nil {
					return false, err
				}
				continue
			}
			if replaced[place{dirID, names.Key(c.Name), c.CreatedAt}] {
				// A disk keeps no versions: what it held then lies in the trash under its name, and takes its place again.
				plan.Items = append(plan.Items, RollbackItem{Node: c, Action: "trash"})
				continue
			}
			id, hash, err := d.versionAt(ctx, c.ID, at)
			if err != nil {
				return false, err
			}
			switch {
			case id != "":
				if c.ContentHash == nil || *c.ContentHash != hash {
					plan.Items = append(plan.Items, RollbackItem{Node: c, Action: "version", Version: id})
				}
			case c.Mtime > at:
				plan.Unknown = append(plan.Unknown, c)
			}
		}
		return stays, nil
	}
	if _, err := walk(root.ID, base); err != nil {
		return plan, err
	}
	for _, n := range back {
		plan.Items = append(plan.Items, RollbackItem{Node: n, Action: "restore"})
	}
	return plan, nil
}

// cameLater is whether something KeptBox knows only since the date was not there before it. On a disk it may have been
// found late, when the disk was attached: only what came through KeptBox, or is newer than the date itself, is sure.
func (d *Drive) cameLater(ctx context.Context, n Node, onDisk bool, at int64) (bool, error) {
	if !onDisk || !n.IsDir() && n.Mtime > at {
		return true, nil
	}
	var by sql.NullString
	err := d.db.QueryRowContext(ctx, `SELECT added_by FROM nodes WHERE id = ?`, n.ID).Scan(&by)
	return by.Valid, err
}

// place says of a disk's file which one it is: a replaced one goes to the trash as an item of its own, with the name and
// the age of the one that took its place.
type place struct {
	parent, key string
	created     int64
}

// trashedSince is what was in a folder at a date and went to the trash since. On a disk each state a file had lies there:
// only the first to go is the one it had then, and those are told in replaced.
func (d *Drive) trashedSince(ctx context.Context, userID string, root Node, onDisk bool, at int64) (back []Node, replaced map[place]bool, err error) {
	trashed, err := scanNodes(d.db.QueryContext(ctx, `SELECT `+nodeCols+` FROM nodes
		WHERE owner_id = ? AND trashed_at > ? AND created_at <= ? AND parent_id IS NOT NULL`+notVault("")+` ORDER BY trashed_at, rev, id`, userID, at, at))
	if err != nil {
		return nil, nil, err
	}
	replaced = map[place]bool{}
	for _, n := range trashed {
		anc, err := d.ancestors(ctx, d.db, n.ID)
		if errors.Is(err, ErrNotFound) {
			continue // being deleted for good
		}
		if err != nil {
			return nil, nil, err
		}
		if !slices.ContainsFunc(anc[1:], func(a Node) bool { return a.ID == root.ID }) {
			continue
		}
		top := anc[max(0, len(anc)-2)] // the item of the account's root it is in, or is
		if root.ParentID == nil {
			if names.Key(top.Name) == names.Key(VaultFolder) {
				continue
			}
			var username string
			if err := d.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, userID).Scan(&username); err != nil {
				return nil, nil, err
			}
			if d.onAttachedDisk(filepath.Join(d.filesDir, username, top.Name)) {
				continue
			}
		}
		if onDisk {
			p := place{*n.ParentID, names.Key(n.Name), n.CreatedAt}
			if replaced[p] {
				continue
			}
			replaced[p] = true
		}
		back = append(back, n)
	}
	return back, replaced, nil
}

// ApplyRollback carries out a plan made now. A step that fails is counted and
// the rest goes on: each step stands by itself.
func (d *Drive) ApplyRollback(ctx context.Context, userID, rootID string, at int64) (Rollback, error) {
	plan, err := d.PlanRollback(ctx, userID, rootID, at)
	if err != nil {
		return plan, err
	}
	return d.carryOut(ctx, userID, plan)
}

// carryOut does the steps. Where the storage takes nothing (it is full, or only read), it says so once instead of
// failing at each: what went stays, and asked again the rest goes.
func (d *Drive) carryOut(ctx context.Context, userID string, plan Rollback) (Rollback, error) {
	ctx = context.WithoutCancel(ctx) // a phone that asked and left: half gone back would be worse than either
	// New items first: they may hold the names of what comes back.
	order := map[string]int{"trash": 0, "restore": 1, "version": 2}
	slices.SortStableFunc(plan.Items, func(a, b RollbackItem) int { return order[a.Action] - order[b.Action] })
	for _, item := range plan.Items {
		var err error
		switch item.Action {
		case "trash":
			err = d.Trash(ctx, userID, item.Node.ID, item.Node.Rev)
		case "restore":
			_, err = d.Restore(ctx, userID, item.Node.ID)
		case "version":
			_, err = d.RestoreVersion(ctx, userID, item.Node.ID, item.Version, item.Node.Rev)
		}
		if err != nil {
			d.log.Warn("rollback step failed", "node", item.Node.ID, "action", item.Action, "err", err)
			if known := StorageError(err); errors.Is(known, ErrDiskFull) || errors.Is(known, ErrStorageReadOnly) || errors.Is(known, ErrStorageOffline) {
				return plan, err
			}
			plan.Failed++
		}
	}
	return plan, nil
}
