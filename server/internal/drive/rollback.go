package drive

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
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

// PlanRollback works out what going back to a date means for a folder, the
// user's root meaning everything. Attached disks are read-only and left out.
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
	var walk func(dirID, dir string) error
	walk = func(dirID, dir string) error {
		children, err := scanNodes(d.db.QueryContext(ctx,
			`SELECT `+nodeCols+` FROM nodes WHERE parent_id = ? AND trashed_at IS NULL ORDER BY kind, name_key`, dirID))
		if err != nil {
			return err
		}
		for _, c := range children {
			p := filepath.Join(dir, c.Name)
			if d.onAttachedDisk(p) {
				continue
			}
			if c.CreatedAt > at {
				plan.Items = append(plan.Items, RollbackItem{Node: c, Action: "trash"})
				continue
			}
			if c.IsDir() {
				if err := walk(c.ID, p); err != nil {
					return err
				}
				continue
			}
			id, hash, err := d.versionAt(ctx, c.ID, at)
			if err != nil {
				return err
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
		return nil
	}
	if err := walk(root.ID, base); err != nil {
		return plan, err
	}
	trashed, err := d.TrashWithin(ctx, userID, rootID, "")
	if err != nil {
		return plan, err
	}
	for _, n := range trashed {
		if n.TrashedAt != nil && *n.TrashedAt > at && n.CreatedAt <= at {
			plan.Items = append(plan.Items, RollbackItem{Node: n, Action: "restore"})
		}
	}
	return plan, nil
}

// ApplyRollback carries out a plan made now. A step that fails is counted and
// the rest goes on: each step stands by itself.
func (d *Drive) ApplyRollback(ctx context.Context, userID, rootID string, at int64) (Rollback, error) {
	plan, err := d.PlanRollback(ctx, userID, rootID, at)
	if err != nil {
		return plan, err
	}
	return d.carryOut(ctx, userID, plan), nil
}

func (d *Drive) carryOut(ctx context.Context, userID string, plan Rollback) Rollback {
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
			plan.Failed++
		}
	}
	return plan
}
