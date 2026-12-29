package drive

import (
	"context"
)

// Arrivals are the files that came through one's open links and were not said seen yet (ADR 0079).
type Arrivals struct {
	Files   int             `json:"files"`
	At      int64           `json:"at"` // when the last of them came, in Unix milliseconds
	To      int64           `json:"to"` // the last one's line in the change log: what is said seen
	Folders []ArrivalFolder `json:"folders"`
}

// ArrivalFolder is where they lie now, the one with the newest first.
type ArrivalFolder struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Files int    `json:"files"`
}

// Arrivals is what came in the last week; nil when there is nothing new. What went to the trash since is not counted.
func (d *Drive) Arrivals(ctx context.Context, userID string) (*Arrivals, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT p.id, p.name, count(DISTINCT n.id), max(c.at), max(c.seq)
		FROM change_log c JOIN nodes n ON n.id = c.node_id JOIN nodes p ON p.id = n.parent_id
		WHERE c.owner_id = ? AND c.via <> '' AND c.via = 'link' AND c.op = 'create' AND c.at > ?
			AND c.seq > (SELECT arrivals_seen FROM users WHERE id = ?)
			AND n.kind = 'file' AND n.trashed_at IS NULL`+notInTrashedFolder("n.")+`
		GROUP BY p.id, p.name ORDER BY max(c.seq) DESC`, userID, d.now().Add(-alarmBack).UnixMilli(), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &Arrivals{}
	for rows.Next() {
		var f ArrivalFolder
		var at, seq int64
		if err := rows.Scan(&f.ID, &f.Name, &f.Files, &at, &seq); err != nil {
			return nil, err
		}
		out.Files += f.Files
		out.At, out.To = max(out.At, at), max(out.To, seq)
		out.Folders = append(out.Folders, f)
	}
	if err := rows.Err(); err != nil || out.Files == 0 {
		return nil, err
	}
	return out, nil
}

// ArrivalsSeen puts away what was said of them, up to a line of the change log: what came after it is still new.
func (d *Drive) ArrivalsSeen(ctx context.Context, userID string, to int64) error {
	_, err := d.db.ExecContext(ctx, `UPDATE users SET arrivals_seen = (SELECT COALESCE(max(seq), 0) FROM change_log WHERE owner_id = ? AND seq <= ?)
		WHERE id = ? AND arrivals_seen < ?`, userID, to, userID, to)
	return err
}
