package drive

// Old versions of files: kept when a file is replaced (uploads, WebDAV) as
// content-addressed blobs under .kept/versions/<hash[:2]>/<hash>, listed in
// node_versions. A blob can be shared by several versions with the same
// content, so blobs are never deleted directly: rows are, and the garbage
// collection removes blobs no row refers to any more.

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/ids"
)

var ErrVersionNotFound = errors.New("that version does not exist any more")

// KeepNewestVersions are always kept per file, however old.
const KeepNewestVersions = 3

type Version struct {
	ID          string `json:"id"`
	Rev         int64  `json:"rev"`
	Size        int64  `json:"size"`
	ContentHash string `json:"content_hash"`
	CreatedAt   int64  `json:"created_at"` // when it stopped being the current content
}

// seenSince is from when on the one asking may see what a file held: 0, always, for its owner, and for a member of a shared
// folder (WithinFolder, WithActor) since they were let in and the file, or a folder it is in, came there. What was cut out of
// a photo or a letter before it was shared is not shared with it; as with what went to the trash before (SharedScopeRole).
func (d *Drive) seenSince(ctx context.Context, q querier, userID, nodeID string) (int64, error) {
	member := actorOf(ctx, userID)
	if _, within := ctx.Value(withinKey{}).(string); !within || member == userID {
		return 0, nil
	}
	rows, err := q.QueryContext(ctx, `WITH RECURSIVE up(id, parent_id, depth) AS (
			SELECT id, parent_id, 0 FROM nodes WHERE id = ?
			UNION ALL
			SELECT n.id, n.parent_id, up.depth + 1 FROM nodes n JOIN up ON n.id = up.parent_id
		)
		SELECT s.created_at, COALESCE((SELECT MAX(w.moved_at) FROM up way JOIN nodes w ON w.id = way.id WHERE way.depth < up.depth), 0)
		FROM shared_folders s JOIN up ON up.id = s.node_id WHERE s.user_id = ?`, nodeID, member)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	since := int64(math.MaxInt64) // in no folder with them any more
	for rows.Next() {
		var letIn, came int64
		if err := rows.Scan(&letIn, &came); err != nil {
			return 0, err
		}
		since = min(since, max(letIn, came)) // of folders shared one in the other, whichever shows more
	}
	return since, rows.Err()
}

// Versions lists a file's previous contents, newest first: to a member of a shared folder those they could have seen.
func (d *Drive) Versions(ctx context.Context, userID, nodeID string) ([]Version, error) {
	n, _, err := d.live(ctx, d.db, userID, nodeID)
	if err != nil {
		return nil, err
	}
	if n.IsDir() {
		return nil, ErrIsDir
	}
	since, err := d.seenSince(ctx, d.db, userID, nodeID)
	if err != nil {
		return nil, err
	}
	rows, err := d.db.QueryContext(ctx,
		`SELECT id, rev, size, content_hash, created_at FROM node_versions WHERE node_id = ? AND created_at > ? ORDER BY rev DESC`, nodeID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Version{}
	for rows.Next() {
		var v Version
		if err := rows.Scan(&v.ID, &v.Rev, &v.Size, &v.ContentHash, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (d *Drive) version(ctx context.Context, userID, nodeID, versionID string) (Node, Version, error) {
	n, _, err := d.live(ctx, d.db, userID, nodeID)
	if err != nil {
		return Node{}, Version{}, err
	}
	since, err := d.seenSince(ctx, d.db, userID, nodeID)
	if err != nil {
		return Node{}, Version{}, err
	}
	var v Version
	err = d.db.QueryRowContext(ctx,
		`SELECT id, rev, size, content_hash, created_at FROM node_versions WHERE id = ? AND node_id = ? AND created_at > ?`, versionID, nodeID, since).
		Scan(&v.ID, &v.Rev, &v.Size, &v.ContentHash, &v.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Node{}, Version{}, ErrVersionNotFound
	}
	return n, v, err
}

// OpenVersion opens an old version's content for reading.
func (d *Drive) OpenVersion(ctx context.Context, userID, nodeID, versionID string) (*os.File, Node, Version, error) {
	n, v, err := d.version(ctx, userID, nodeID, versionID)
	if err != nil {
		return nil, Node{}, Version{}, err
	}
	blob := d.versionBlob(v.ContentHash)
	if err := mayOpen(blob); err != nil {
		return nil, Node{}, Version{}, err
	}
	f, err := os.Open(blob)
	if errors.Is(err, fs.ErrNotExist) {
		d.log.Error("version content missing on disk", "node", nodeID, "version", versionID)
		return nil, Node{}, Version{}, d.OrAway(ErrVersionNotFound)
	}
	return f, n, v, err
}

// RestoreVersion makes an old version the current content again. The
// content it replaces becomes a version itself, so a restore can be undone.
func (d *Drive) RestoreVersion(ctx context.Context, userID, nodeID, versionID string, baseRev int64) (Node, error) {
	n, v, err := d.version(ctx, userID, nodeID, versionID)
	if err != nil {
		return Node{}, err
	}
	if n.Rev != baseRev {
		return Node{}, ErrStale
	}
	// A photo or a film taken back stays where it is in the timeline, as when it was edited.
	if n.Mime != nil && (strings.HasPrefix(*n.Mime, "image/") || strings.HasPrefix(*n.Mime, "video/")) {
		ctx = context.WithValue(ctx, sameThing{}, broughtBack)
	}
	// What it adds must fit (K1784, audit A7): older versions are not counted, the file in use is.
	if grow := v.Size - n.Size; grow > 0 {
		h, err := d.HoldIn(ctx, userID, *n.ParentID, grow)
		if err != nil {
			return Node{}, err
		}
		defer h.Release()
	}
	// The rest of it is asked of the disk alone: both contents are there meanwhile, and the one replaced stays
	// as a version, which no quota counts.
	_, anc, err := d.liveDir(ctx, d.db, userID, *n.ParentID)
	if err != nil {
		return Node{}, err
	}
	dirPath, err := d.diskPath(ctx, d.db, anc)
	if err != nil {
		return Node{}, err
	}
	both, err := d.holdScratch(ctx, userID, dirPath, min(v.Size, n.Size))
	if err != nil {
		return Node{}, err
	}
	defer both.Release()
	// Copy, never move, the blob: other versions may share it.
	src, err := os.Open(d.versionBlob(v.ContentHash))
	if err != nil {
		return Node{}, d.OrAway(ErrVersionNotFound)
	}
	defer src.Close()
	tmp, err := d.tempFor(ctx, userID, *n.ParentID)
	if err != nil {
		return Node{}, err
	}
	if _, err := io.Copy(tmp, src); err != nil {
		tmp.Close()
		d.remove(tmp.Name())
		return Node{}, err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		d.remove(tmp.Name())
		return Node{}, err
	}
	tmp.Close()
	if d.beforeRestoreCommit != nil {
		d.beforeRestoreCommit()
	}
	u := Upload{ID: ids.New(), UserID: userID, ParentID: *n.ParentID, Name: n.Name, Size: v.Size, OnConflict: "replace",
		replaces: n.ID, replacesRev: baseRev}
	out, err := d.commitFile(ctx, u, tmp.Name(), v.ContentHash, d.detectMime(tmp.Name(), n.Name))
	if err != nil {
		d.remove(tmp.Name())
	}
	return out, err
}

// PruneVersions deletes versions older than maxAge, always keeping each
// file's KeepNewestVersions newest. maxAge 0 keeps everything. It returns
// how many were deleted; their content is reclaimed by CollectVersionBlobs.
func (d *Drive) PruneVersions(ctx context.Context, maxAge time.Duration) (int, error) {
	if maxAge <= 0 {
		return 0, nil
	}
	cutoff := d.now().Add(-maxAge).UnixMilli()
	res, err := d.db.ExecContext(ctx, `
		DELETE FROM node_versions WHERE id IN (
			SELECT id FROM (
				SELECT id, created_at, ROW_NUMBER() OVER (PARTITION BY node_id ORDER BY rev DESC) AS newest
				FROM node_versions
			) WHERE newest > ? AND created_at < ?
		)`, KeepNewestVersions, cutoff)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// TrimVersions keeps only a file's newest keep versions, however young the others are, and returns how
// many went. It is what a folder backup asks for when a file replaced every day should not pile up.
// Their content is reclaimed by CollectVersionBlobs.
func (d *Drive) TrimVersions(ctx context.Context, userID, nodeID string, keep int) (int, error) {
	n, _, err := d.live(ctx, d.db, userID, nodeID)
	if err != nil {
		return 0, err
	}
	if n.IsDir() {
		return 0, ErrIsDir
	}
	res, err := d.db.ExecContext(ctx, `
		DELETE FROM node_versions WHERE node_id = ? AND id NOT IN (
			SELECT id FROM node_versions WHERE node_id = ? ORDER BY rev DESC LIMIT ?
		)`, nodeID, nodeID, max(0, keep))
	if err != nil {
		return 0, err
	}
	gone, _ := res.RowsAffected()
	return int(gone), nil
}

// CollectVersionBlobs removes stored contents no version refers to any more
// (versions pruned, files deleted for good). It returns the bytes freed.
// Each blob is checked and removed under the write lock, so a blob being
// added by a replace that has not committed yet is never taken.
func (d *Drive) CollectVersionBlobs(ctx context.Context) (int64, error) {
	var freed int64
	err := filepath.WalkDir(d.versionsDir, func(p string, de fs.DirEntry, err error) error {
		if err != nil || de.IsDir() {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		sum := de.Name()
		info, err := de.Info()
		if err != nil {
			return nil
		}
		d.mu.Lock()
		var refs int
		qerr := d.db.QueryRowContext(ctx, `SELECT count(*) FROM node_versions WHERE content_hash = ?`, sum).Scan(&refs)
		waits := false
		if qerr == nil && refs == 0 {
			waits, qerr = d.ownedByAFile(ctx, sum, info)
		}
		if qerr == nil && refs == 0 && !waits {
			if os.Remove(p) == nil {
				freed += info.Size()
			}
		}
		d.mu.Unlock()
		return qerr
	})
	return freed, err
}

// ClockMoved puts right the dates given between from and to, by a clock that turned out to be behind by this
// much: of what went to the trash, and of older versions. Their age decides when they go. Dates only ever move
// forward: what was dated right and moved all the same is kept longer, and nothing goes too early. A node dated
// 0 is one being deleted for good (deletions.go), which is no date.
func (d *Drive) ClockMoved(ctx context.Context, from, to time.Time, by time.Duration) error {
	if by <= 0 {
		return nil
	}
	return d.write(ctx, func(tx *sql.Tx) (func(), error) {
		for _, q := range []string{
			`UPDATE nodes SET trashed_at = trashed_at + ? WHERE trashed_at > 0 AND trashed_at >= ? AND trashed_at <= ?`,
			`UPDATE node_versions SET created_at = created_at + ? WHERE created_at >= ? AND created_at <= ?`,
			// What the date of something in the trash is compared with, for who may see it (SharedScopeRole).
			`UPDATE nodes SET moved_at = moved_at + ? WHERE moved_at >= ? AND moved_at <= ?`,
			`UPDATE shared_folders SET created_at = created_at + ? WHERE created_at >= ? AND created_at <= ?`,
		} {
			if _, err := tx.ExecContext(ctx, q, by.Milliseconds(), from.UnixMilli(), to.UnixMilli()); err != nil {
				return nil, err
			}
		}
		return nil, nil
	})
}

// NoDatesAhead gives what is dated later than now, by a clock that was ahead, the date of now: it would stay
// until that day came, and for as long again as anything stays.
func (d *Drive) NoDatesAhead(ctx context.Context, now time.Time) error {
	return d.write(ctx, func(tx *sql.Tx) (func(), error) {
		for q, to := range map[string]int64{
			`UPDATE nodes SET trashed_at = ? WHERE trashed_at > ?`:         now.UnixMilli(),
			`UPDATE node_versions SET created_at = ? WHERE created_at > ?`: now.UnixMilli(),
			// After all that is in the trash by now: which of the two came first is not known any more, and
			// what was deleted stays its owner's alone (SharedScopeRole).
			`UPDATE nodes SET moved_at = ? WHERE moved_at > ?`:              now.UnixMilli() + 1,
			`UPDATE shared_folders SET created_at = ? WHERE created_at > ?`: now.UnixMilli() + 1,
		} {
			if _, err := tx.ExecContext(ctx, q, to, now.UnixMilli()); err != nil {
				return nil, err
			}
		}
		return nil, nil
	})
}

// PurgeOldTrash deletes for good what has been in the trash longer than
// maxAge (0 keeps the trash until it is emptied by hand).
func (d *Drive) PurgeOldTrash(ctx context.Context, maxAge time.Duration) (int, error) {
	if maxAge <= 0 {
		return 0, nil
	}
	rows, err := d.db.QueryContext(ctx, `SELECT id, owner_id FROM nodes WHERE trashed_at > 0 AND trashed_at < ?`,
		d.now().Add(-maxAge).UnixMilli())
	if err != nil {
		return 0, err
	}
	type item struct{ id, owner string }
	var items []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.owner); err != nil {
			rows.Close()
			return 0, err
		}
		items = append(items, it)
	}
	rows.Close()
	purged := 0
	for _, it := range items {
		if err := d.Purge(ctx, it.owner, it.id); err == nil {
			purged++
		} else if !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrNotInTrash) {
			return purged, err
		}
	}
	return purged, nil
}
