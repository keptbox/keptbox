package drive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io"
	"os"
	"sort"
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

// maxSameSizeSent is that for a backup: one missed is sent, and stands there twice. Each is read once and its sum
// kept, and those with a sum cost nothing, so it can be many: chat pictures and stickers often share a length.
var maxSameSizeSent = 5000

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
	return d.haveContents(ctx, userID, wanted, known, false, false)
}

// BackedUp says which of these a phone's backup need not send, as the person has them already: wherever they are and
// whatever they are called, brought in from another program or sent by another device (the owner, 2026-12-22: a
// library that came from Immich was sent once more, and stood there twice). A copy on an attached disk counts too:
// nothing is deleted on this answer, and it is where the person has their photos. An earlier sum will do, if the file
// can be opened now: with its disk unplugged it is no copy anyone can count on.
func (d *Drive) BackedUp(ctx context.Context, userID string, wanted []Content) ([]Content, error) {
	return d.haveContents(ctx, userID, wanted, true, false, true)
}

// HaveSizes says which of these lengths any live file of the person has. A phone hashes only what could be here: with
// a length nothing has, a photo is new, and that costs it no reading.
func (d *Drive) HaveSizes(ctx context.Context, userID string, sizes []int64) ([]int64, error) {
	out := []int64{}
	if len(sizes) == 0 {
		return out, nil
	}
	args := []any{userID}
	marks := make([]string, 0, len(sizes))
	for _, size := range sizes {
		args = append(args, size)
		marks = append(marks, "?")
	}
	// Inside a trashed folder, or the vault, counts here: it only means that the phone looks closer.
	rows, err := d.db.QueryContext(ctx, `SELECT DISTINCT size FROM nodes
		WHERE owner_id = ? AND kind = 'file' AND trashed_at IS NULL AND size IN (`+strings.Join(marks, ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var size int64
		if err := rows.Scan(&size); err != nil {
			return nil, err
		}
		out = append(out, size)
	}
	return out, rows.Err()
}

// Gone says which of these files are no longer here: deleted, in the trash, or inside something that is. Phones pair
// their photos with files, and one paired with a copy that went is not backed up by it. One in a folder shared with
// them is asked about like their own; what they cannot get at is gone to them, so nobody learns of another's files.
func (d *Drive) Gone(ctx context.Context, userID string, ids []string) ([]string, error) {
	out := []string{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := d.db.QueryContext(ctx, `WITH RECURSIVE up(id, parent_id, trashed_at) AS (
			SELECT id, parent_id, trashed_at FROM nodes WHERE id IN (?`+strings.Repeat(",?", len(ids)-1)+`)
			UNION ALL
			SELECT up.id, n.parent_id, n.trashed_at FROM up JOIN nodes n ON n.id = up.parent_id
		) SELECT n.id, n.owner_id, COALESCE(n.parent_id, '') FROM nodes n
		WHERE n.id IN (SELECT id FROM up GROUP BY id HAVING COUNT(trashed_at) = 0)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen, others := map[string]bool{}, map[string][]string{} // others' files, by the folder they are in
	for rows.Next() {
		var id, owner, folder string
		if err := rows.Scan(&id, &owner, &folder); err != nil {
			return nil, err
		}
		if owner == userID {
			seen[id] = true
		} else {
			others[folder] = append(others[folder], id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for folder, there := range others { // folders are what is shared, so one look says it of all that is in it
		if _, _, ok, err := d.SharedScope(ctx, userID, folder); err != nil {
			return nil, err
		} else if ok {
			for _, id := range there {
				seen[id] = true
			}
		}
	}
	for _, id := range ids {
		if !seen[id] {
			out = append(out, id)
			seen[id] = true // once, however often it was asked
		}
	}
	return out, nil
}

// HaveInTrash says which of these the person has as a file they moved to the trash themselves (not one
// inside a trashed folder, not sealed in the vault), each read from the disk now. The desktop app keeps a
// safety copy of a file deleted through its view and lets it go only when the server's trash copy is
// whole, so an earlier sum never counts here.
func (d *Drive) HaveInTrash(ctx context.Context, userID string, wanted []Content) ([]Content, error) {
	return d.haveContents(ctx, userID, wanted, false, true, false)
}

func (d *Drive) haveContents(ctx context.Context, userID string, wanted []Content, known, trashed, onDisks bool) ([]Content, error) {
	out := []Content{}
	if len(wanted) == 0 {
		return out, nil
	}
	// A copy on an attached disk does not count (ADR 0044): it is not in the nightly backup, and a phone
	// that freed its space on its word would leave the disk as the only copy.
	var skip string
	var skipArgs []any
	var err error
	if !onDisks {
		if skip, skipArgs, err = d.notOnDisk(ctx, userID); err != nil {
			return nil, err
		}
	}
	args := []any{userID, userID}
	where := liveTree + `SELECT n.id, n.size, n.rev, s.sha256, n.disk_mtime
		FROM nodes n LEFT JOIN content_sums s ON s.node_id = n.id AND s.rev = n.rev
		WHERE n.parent_id IN (SELECT id FROM t) AND n.owner_id = ? AND n.kind = 'file' AND n.trashed_at IS NULL AND n.size > 0`
	if trashed {
		// Only a file trashed itself, not one being purged (trashed_at 0): OpenTrashed reads no other kind.
		args = []any{userID}
		where = `SELECT n.id, n.size, n.rev, s.sha256, n.disk_mtime
		FROM nodes n LEFT JOIN content_sums s ON s.node_id = n.id AND s.rev = n.rev
		WHERE n.owner_id = ? AND n.kind = 'file' AND n.trashed_at > 0 AND n.size > 0`
	}
	marks := make([]string, 0, len(wanted))
	for _, c := range wanted {
		args = append(args, c.Size)
		marks = append(marks, "?")
	}
	args = append(args, skipArgs...)
	rows, err := d.db.QueryContext(ctx, where+notVault("n.")+`
		AND n.size IN (`+strings.Join(marks, ",")+`)`+skip+` ORDER BY n.id`, args...)
	if err != nil {
		return nil, err
	}
	limit := maxSameSize
	if onDisks {
		limit = maxSameSizeSent
	}
	bySize := map[int64][]string{}
	revs := map[string]int64{}
	written := map[string]sql.NullInt64{}
	hashed := map[string]string{} // read once, however often it is asked about
	asked := map[string]bool{}
	for _, c := range wanted {
		asked[c.SHA256] = true
	}
	for rows.Next() {
		var id string
		var size, rev int64
		var sum sql.NullString
		var mtime sql.NullInt64
		if err := rows.Scan(&id, &size, &rev, &sum, &mtime); err != nil {
			rows.Close()
			return nil, err
		}
		// A known sum costs no reading: it answers however many there are of one length, or is passed over.
		knownHere := onDisks && known && sum.String != ""
		if knownHere && !asked[sum.String] {
			continue
		}
		if knownHere || len(bySize[size]) < limit {
			bySize[size] = append(bySize[size], id)
			revs[id], written[id] = rev, mtime
			if known && sum.String != "" {
				hashed[id] = sum.String
			}
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for _, c := range wanted {
		if onDisks {
			// Those whose sum is known answer first: the others then need not be read.
			sort.SliceStable(bySize[c.Size], func(i, j int) bool {
				return hashed[bySize[c.Size][i]] == c.SHA256 && hashed[bySize[c.Size][j]] != c.SHA256
			})
		}
		for _, id := range bySize[c.Size] {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			sum, ok := hashed[id]
			if !ok {
				sum = d.sha256OnDisk(ctx, userID, id, c.Size, trashed)
				if sum != "" {
					// Kept even if the phone gave up waiting while a long video was read: it asks again, and then
					// the answer is there.
					if _, err := d.db.ExecContext(context.WithoutCancel(ctx), `INSERT INTO content_sums (node_id, rev, sha256) VALUES (?, ?, ?)
						ON CONFLICT (node_id) DO UPDATE SET rev = excluded.rev, sha256 = excluded.sha256`, id, revs[id], sum); err != nil {
						return nil, err
					}
				}
				hashed[id] = sum
			} else if onDisks && sum == c.SHA256 && !d.untouched(ctx, userID, id, c.Size, written[id]) {
				// Away, or written over by another program and not scanned since: only what is there now counts.
				sum = d.sha256OnDisk(ctx, userID, id, c.Size, trashed)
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

// untouched says whether the file can be had now, at the length it should have and as KeptBox last saw it.
func (d *Drive) untouched(ctx context.Context, userID, id string, size int64, mtime sql.NullInt64) bool {
	f, _, err := d.Open(ctx, userID, id)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	return err == nil && info.Size() == size && (!mtime.Valid || info.ModTime().UnixNano() == mtime.Int64)
}

// sha256OnDisk is the hash of what is really there, or nothing if it cannot be read to the end at the
// length it should have.
func (d *Drive) sha256OnDisk(ctx context.Context, userID, id string, size int64, trashed bool) string {
	open := d.Open
	if trashed {
		open = d.OpenTrashed
	}
	return hashOf(size, func() (*os.File, Node, error) { return open(ctx, userID, id) })
}

func hashOf(size int64, open func() (*os.File, Node, error)) string {
	sum, _ := hashNow(size, open)
	return sum
}

// hashNow is hashOf for who concludes something from there being none: it fails if the file could not be opened for a moment.
func hashNow(size int64, open func() (*os.File, Node, error)) (string, error) {
	f, _, err := open()
	if IsBusy(err) {
		return "", err
	}
	if err != nil {
		return "", nil
	}
	defer f.Close()
	h := sha256.New()
	read, err := io.Copy(h, f)
	if err != nil || read != size {
		return "", nil
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Never says which of these ids the person's journal has no word of. A file that was deleted has an entry there, which outlives
// it; one without any was made after the backup this server was put back from, or is none of this person's (ADR 0138).
func (d *Drive) Never(ctx context.Context, userID string, ids []string) ([]string, error) {
	out := []string{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(ids)+1)
	args = append(args, userID)
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := d.db.QueryContext(ctx, `SELECT DISTINCT node_id FROM change_log WHERE owner_id = ? AND node_id IN (?`+strings.Repeat(",?", len(ids)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	known := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		known[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if !known[id] {
			out = append(out, id)
			known[id] = true // once, however often it was asked
		}
	}
	return out, nil
}
