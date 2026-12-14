package drive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"
)

// Content is a file by what is in it: its SHA-256 and its length.
type Content struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	// ID is a live file of the person with exactly this content, in an answer.
	ID string `json:"id,omitempty"`
}

// maxSameSize is how many files of one length are read for one question. A phone file that needs more
// is simply not called safe, which only leaves it where it is.
const maxSameSize = 16

// HaveContents says which of these the person has as a file they can reach: not in the trash, not
// inside anything in the trash, not sealed in the vault (the server cannot give that back as it was).
// A phone uses the answer to delete its own copy, so nothing recorded is trusted: the files are read
// from the disk now and hashed, so a file that rotted or was changed behind the server's back does not
// count. The hash the server keeps is of another kind and could not answer this anyway.
//
// With known, a sum this revision got earlier will do. That is for finding what might go, where going
// through thousands should not read them all again: a phone asks without it, and so reads the disk, for what
// it is about to delete.
func (d *Drive) HaveContents(ctx context.Context, userID string, wanted []Content, known bool) ([]Content, error) {
	out := []Content{}
	if len(wanted) == 0 {
		return out, nil
	}
	// A copy on an attached disk does not count (ADR 0044): it is not in the nightly backup, and a phone
	// that freed its space on its word would leave the disk as the only copy.
	skip, skipArgs, err := d.notOnDisk(ctx, userID)
	if err != nil {
		return nil, err
	}
	args := []any{userID, userID}
	marks := make([]string, 0, len(wanted))
	for _, c := range wanted {
		args = append(args, c.Size)
		marks = append(marks, "?")
	}
	args = append(args, skipArgs...)
	rows, err := d.db.QueryContext(ctx, liveTree+`SELECT n.id, n.size, n.rev
		FROM nodes n
		WHERE n.parent_id IN (SELECT id FROM t) AND n.owner_id = ? AND n.kind = 'file' AND n.trashed_at IS NULL AND n.size > 0`+notVault("n.")+`
		AND n.size IN (`+strings.Join(marks, ",")+`)`+skip+` ORDER BY n.id`, args...)
	if err != nil {
		return nil, err
	}
	bySize := map[int64][]string{}
	revs := map[string]int64{}
	for rows.Next() {
		var id string
		var size, rev int64
		if err := rows.Scan(&id, &size, &rev); err != nil {
			rows.Close()
			return nil, err
		}
		if len(bySize[size]) < maxSameSize {
			bySize[size] = append(bySize[size], id)
			revs[id] = rev
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	hashed := map[string]string{} // read once, however often it is asked about
	for _, c := range wanted {
		for _, id := range bySize[c.Size] {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			sum, ok := hashed[id]
			if !ok {
				if known {
					// sql.ErrNoRows leaves it empty: then it is read.
					_ = d.db.QueryRowContext(ctx, `SELECT sha256 FROM content_sums WHERE node_id = ? AND rev = ?`, id, revs[id]).Scan(&sum)
				}
				if sum == "" {
					sum = d.sha256OnDisk(ctx, userID, id, c.Size)
					if sum != "" {
						if _, err := d.db.ExecContext(ctx, `INSERT INTO content_sums (node_id, rev, sha256) VALUES (?, ?, ?)
							ON CONFLICT (node_id) DO UPDATE SET rev = excluded.rev, sha256 = excluded.sha256`, id, revs[id], sum); err != nil {
							return nil, err
						}
					}
				}
				hashed[id] = sum
			}
			if sum != "" && sum == c.SHA256 {
				out = append(out, Content{SHA256: c.SHA256, Size: c.Size, ID: id})
				break
			}
		}
	}
	return out, nil
}

// sha256OnDisk is the hash of what is really there, or nothing if it cannot be read to the end at the
// length it should have.
func (d *Drive) sha256OnDisk(ctx context.Context, userID, id string, size int64) string {
	f, _, err := d.Open(ctx, userID, id)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	read, err := io.Copy(h, f)
	if err != nil || read != size {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}
