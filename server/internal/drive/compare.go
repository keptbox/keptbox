package drive

import (
	"context"
	"database/sql"
	"errors"
	"os"
)

// What a file here is to one a phone has (Compare).
const (
	CompareSame   = "same"   // it holds these bytes
	CompareEdited = "edited" // it held them, and still does as an earlier version: it was edited here since
	CompareOther  = "other"  // it holds something else
	CompareGone   = "gone"   // not there, or not to be reached: in the trash, locked, lost from its disk, someone else's
)

// maxComparedVersions is how many earlier versions of the same length are read for one answer.
const maxComparedVersions = 16

// Compare says of each file, named by its ID, whether it holds the bytes a phone has (ADR 0085). HaveContents looks for
// a content among all of a person's own files; a phone that shows a photo as backed up knows which file it means, and
// that one may be edited here since, in a folder somebody shares, on an attached disk, or one of hundreds of its length.
// All of them were "could not be verified".
//
// Nothing is the same by what is written down alone: the file is opened, and unless known also read. With known a sum
// made earlier will do while the file's length and time are as KeptBox last saw them.
func (d *Drive) Compare(ctx context.Context, userID string, wanted []Content, known bool) ([]string, error) {
	out := make([]string, 0, len(wanted))
	for _, c := range wanted {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		state, err := d.compare(ctx, userID, c, known)
		if err != nil {
			return nil, err
		}
		out = append(out, state)
	}
	return out, nil
}

func (d *Drive) compare(ctx context.Context, userID string, c Content, known bool) (string, error) {
	n, _, err := d.live(ctx, d.db, userID, c.ID)
	if errors.Is(err, ErrNotFound) {
		// In a folder somebody shares with them: read as its owner, as everything else there is.
		owner, root, ok, err := d.SharedScope(ctx, userID, c.ID)
		if err != nil {
			return "", err
		}
		if !ok {
			return CompareGone, nil
		}
		ctx = WithinFolder(WithActor(ctx, userID), root) // of its earlier versions only those they could get back
		userID = owner
		if n, _, err = d.live(ctx, d.db, userID, c.ID); errors.Is(err, ErrNotFound) {
			return CompareGone, nil
		} else if err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	var written sql.NullInt64
	var sum sql.NullString
	err = d.db.QueryRowContext(ctx, `SELECT n.disk_mtime, s.sha256 FROM nodes n
		LEFT JOIN content_sums s ON s.node_id = n.id AND s.rev = n.rev
		WHERE n.id = ? AND n.rev = ? AND n.kind = 'file'`+notVault("n."), n.ID, n.Rev).Scan(&written, &sum)
	if errors.Is(err, sql.ErrNoRows) {
		return CompareGone, nil // a folder, the vault's, or changed this moment
	}
	if err != nil {
		return "", err
	}
	if n.Size == c.Size {
		has := ""
		if known && sum.String != "" && d.untouched(ctx, userID, n.ID, n.Size, written) {
			has = sum.String
		} else if has = d.sha256OnDisk(ctx, userID, n.ID, n.Size, false); has != "" {
			if _, err := d.db.ExecContext(context.WithoutCancel(ctx), `INSERT INTO content_sums (node_id, rev, sha256) VALUES (?, ?, ?)
				ON CONFLICT (node_id) DO UPDATE SET rev = excluded.rev, sha256 = excluded.sha256`, n.ID, n.Rev, has); err != nil {
				return "", err
			}
		}
		if has == c.SHA256 {
			return CompareSame, nil
		}
	}
	// Whatever it is now, it must be there: an earlier version of a file that is lost is no copy to rely on.
	f, _, err := d.Open(ctx, userID, n.ID)
	if errors.Is(err, ErrBusy) {
		return "", err
	}
	if err != nil {
		return CompareGone, nil
	}
	f.Close()
	versions, err := d.Versions(ctx, userID, n.ID)
	if err != nil {
		return "", err
	}
	read := 0
	for _, v := range versions {
		if v.Size != c.Size || read == maxComparedVersions {
			continue
		}
		read++
		has, err := hashNow(v.Size, func() (*os.File, Node, error) {
			f, n, _, err := d.OpenVersion(ctx, userID, n.ID, v.ID)
			return f, n, err
		})
		if err != nil {
			return "", err
		}
		if has == c.SHA256 {
			return CompareEdited, nil
		}
	}
	return CompareOther, nil
}
