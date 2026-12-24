package drive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"hash"
	"slices"
	"strings"
	"time"
)

// TimelineMonth is one month of the photo list, newest first, for a phone that keeps the whole list (ADR 0069):
// Tag is another one as soon as anything a tile shows of any of them is.
type TimelineMonth struct {
	Month string   `json:"month"` // 2026-12, by the date Photos goes by
	Count int      `json:"count"`
	Tag   string   `json:"tag"`
	IDs   []string `json:"-"`
}

type timelineRow struct {
	id, sums string
	at       int64
}

// Timeline is all the user's files of a kind, by month: what is in Browse by date taken, in the same order.
func (d *Drive) Timeline(ctx context.Context, userID string, q BrowseQuery) ([]TimelineMonth, error) {
	shown, err := d.shownFor(ctx, userID, q.Category, q.NoDisks)
	if err != nil {
		return nil, err
	}
	if q.NoHidden {
		shown.withoutHidden()
	}
	var rows []timelineRow
	owners := shown.owners()
	for _, owner := range owners {
		if rows, err = d.timelineOf(ctx, rows, userID, owner, q, shown); err != nil {
			return nil, err
		}
	}
	if len(owners) > 1 {
		slices.SortFunc(rows, func(a, b timelineRow) int {
			if a.at != b.at {
				if a.at > b.at {
					return -1
				}
				return 1
			}
			return strings.Compare(b.id, a.id)
		})
	}
	out := []TimelineMonth{}
	var sum hash.Hash
	end := func() {
		if len(out) > 0 {
			out[len(out)-1].Tag = base64.RawURLEncoding.EncodeToString(sum.Sum(nil)[:12])
		}
	}
	for _, r := range rows {
		month := time.UnixMilli(r.at).UTC().Format("2006-01")
		if len(out) == 0 || out[len(out)-1].Month != month {
			end()
			out, sum = append(out, TimelineMonth{Month: month}), sha256.New()
		}
		m := &out[len(out)-1]
		m.Count++
		m.IDs = append(m.IDs, r.id)
		sum.Write([]byte(r.sums))
	}
	end()
	return out, nil
}

// timelineOf adds one owner's, with everything a tile shows of each in its sum.
func (d *Drive) timelineOf(ctx context.Context, out []timelineRow, userID, owner string, q BrowseQuery, shown shownFolders) ([]timelineRow, error) {
	where, args := q.where(owner, q.Category)
	rows, err := d.db.QueryContext(ctx, `SELECT n.id, n.parent_id, n.name, n.rev, n.size, n.shown_at, p.duration_ms, p.taken_at, p.thumbhash, f.user_id
		FROM nodes n LEFT JOIN photo_facts p ON p.node_id = n.id AND p.rev = n.rev LEFT JOIN favorites f ON f.node_id = n.id AND f.user_id = ?`+
		where+` ORDER BY n.shown_at DESC, n.id DESC`, append([]any{userID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r timelineRow
		var parent, name string
		var rev, size int64
		var duration, taken sql.NullInt64
		var thumb, liked sql.NullString
		if err := rows.Scan(&r.id, &parent, &name, &rev, &size, &r.at, &duration, &taken, &thumb, &liked); err != nil {
			return nil, err
		}
		if _, ok := shown[parent]; !ok {
			continue
		}
		b := make([]byte, 0, 160)
		for _, s := range []string{r.id, parent, name, thumb.String} {
			b = append(binary.AppendUvarint(b, uint64(len(s))), s...)
		}
		for _, v := range []int64{rev, size, r.at, duration.Int64, taken.Int64} {
			b = binary.AppendVarint(b, v)
		}
		for _, on := range []bool{duration.Valid, taken.Valid, thumb.Valid, liked.Valid} {
			if on {
				b = append(b, 1)
			} else {
				b = append(b, 0)
			}
		}
		r.sums = string(b)
		out = append(out, r)
	}
	return out, rows.Err()
}

// TimelineFiles are the files of some of those months, in their order.
func (d *Drive) TimelineFiles(ctx context.Context, m TimelineMonth) ([]Node, error) {
	return d.nodesInOrder(ctx, m.IDs)
}
