package drive

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Rewind (K1137): a folder as it was at a date, to look at, as far as KeptBox kept it. What was there then
// and is still kept: items made before the date and not in the trash since before it; for a file changed
// since, the version it had then. Nothing is changed by looking. Not known: where an item was before a move,
// its name before a rename, and anything deleted for good.

// RewindItem is an item as it was then.
type RewindItem struct {
	Node    Node   `json:"node"`
	Version string `json:"version_id,omitempty"` // the content it had then, when it changed since
	Size    int64  `json:"size"`                 // its size then
	Trashed bool   `json:"trashed,omitempty"`    // in the trash now
}

// ListAt lists a folder as it was at [at], folders first, then by name. The folder itself must be there now.
func (d *Drive) ListAt(ctx context.Context, userID, dirID string, at int64) ([]RewindItem, error) {
	if _, _, err := d.liveDir(ctx, d.db, userID, dirID); err != nil {
		return nil, err
	}
	nodes, err := scanNodes(d.db.QueryContext(ctx, `SELECT `+nodeCols+` FROM nodes WHERE parent_id = ? AND created_at <= ?
		AND (trashed_at IS NULL OR trashed_at > ?)`+notVault("")+` ORDER BY kind, name_key`, dirID, at, at))
	if err != nil {
		return nil, err
	}
	out := make([]RewindItem, 0, len(nodes))
	for _, n := range nodes {
		item := RewindItem{Node: n, Size: n.Size, Trashed: n.TrashedAt != nil}
		if !n.IsDir() {
			// The first version that stopped being current after the date is what the file held then.
			var id string
			var size int64
			err := d.db.QueryRowContext(ctx, `SELECT id, size FROM node_versions WHERE node_id = ? AND created_at > ?
				ORDER BY created_at, rev LIMIT 1`, n.ID, at).Scan(&id, &size)
			switch {
			case errors.Is(err, sql.ErrNoRows):
			case err != nil:
				return nil, err
			default:
				item.Version, item.Size = id, size
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// RewindRange is what Rewind may go back to (K1201): from the first item of the person's, or as far as old
// versions are kept ([keep], 0 = for ever), whichever is later; and how many changes each hour had since, for
// the calendar to mark the days something happened.
type RewindRange struct {
	From    int64         `json:"from"`
	Changes []RewindHours `json:"changes"`
}

// RewindHours is an hour that had changes: its start, in Unix milliseconds, and how many.
type RewindHours struct {
	At    int64 `json:"at"`
	Count int   `json:"count"`
}

func (d *Drive) RewindRange(ctx context.Context, userID string, keep time.Duration) (RewindRange, error) {
	out := RewindRange{Changes: []RewindHours{}}
	var first sql.NullInt64
	err := d.db.QueryRowContext(ctx, `SELECT MIN(created_at) FROM nodes WHERE owner_id = ? AND parent_id IS NOT NULL`+notVault(""), userID).Scan(&first)
	if err != nil {
		return out, err
	}
	now := time.Now().UnixMilli()
	out.From = now
	if first.Valid {
		out.From = first.Int64
	}
	if keep > 0 {
		out.From = max(out.From, now-keep.Milliseconds())
	}
	const hour = int64(time.Hour / time.Millisecond)
	rows, err := d.db.QueryContext(ctx, `SELECT (at / ?) * ?, count(*) FROM change_log WHERE owner_id = ? AND at >= ? GROUP BY 1 ORDER BY 1`,
		hour, hour, userID, out.From-out.From%hour)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var h RewindHours
		if err := rows.Scan(&h.At, &h.Count); err != nil {
			return out, err
		}
		out.Changes = append(out.Changes, h)
	}
	return out, rows.Err()
}
