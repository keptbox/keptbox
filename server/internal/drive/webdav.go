package drive

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/names"
)

// Support for path-based access (WebDAV): the API is ID-based, WebDAV names
// everything by path.

// Clutter reports names of what operating systems and office programs leave behind, which is never indexed
// (see scan.go). KeptBox's own folder is not of them: nobody writes one by accident, so it is refused, not dropped.
func Clutter(name string) bool { return name != keptOnDisk && clutter(name) }

// ResolvePath finds the live node at a slash-separated path below the
// user's root ("/" is the root). Names match ignoring case, like everywhere.
func (d *Drive) ResolvePath(ctx context.Context, userID, p string) (Node, error) {
	n, err := d.Root(ctx, userID)
	if err != nil {
		return Node{}, err
	}
	for _, part := range strings.Split(strings.Trim(path.Clean("/"+p), "/"), "/") {
		if part == "" {
			continue
		}
		if !n.IsDir() {
			return Node{}, ErrNotFound
		}
		if n, err = d.sibling(ctx, d.db, n.ID, part); err != nil {
			return Node{}, err
		}
	}
	return n, nil
}

// CheckSpace reports whether size more bytes fit the user's quota and the
// disk, before a client starts sending them.
func (d *Drive) CheckSpace(ctx context.Context, userID string, size int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.checkSpace(ctx, userID, "", size)
}

// TempFor is TempFile for content whose folder is known: on the disk it will go to.
func (d *Drive) TempFor(ctx context.Context, userID, parentID string) (*Temp, error) {
	return d.tempFor(ctx, userID, parentID)
}

// TempFile creates a file for content that will be imported with ImportFile.
// Stray ones are removed by CleanupUploads after a day.
func (d *Drive) TempFile() (*os.File, error) {
	if err := os.MkdirAll(d.uploadsDir, 0o750); err != nil {
		return nil, err
	}
	return os.CreateTemp(d.uploadsDir, "dav-*")
}

// ImportFile moves the complete file at tmp into parentID as name. An
// existing file of that name gets a new version (its current content is
// kept); a folder of that name is an error. tmp is consumed on success.
func (d *Drive) ImportFile(ctx context.Context, userID, parentID, name, tmp string) (Node, error) {
	name, err := names.Clean(name)
	if err != nil {
		return Node{}, err
	}
	fi, err := d.lstat(tmp)
	if err != nil {
		return Node{}, err
	}
	// The room where it goes: a disk's limit on a disk, the quota elsewhere (K1785, audit A8).
	if h := holdOf(ctx); h != nil { // kept since before it came
		if err := h.atLeast(ctx, fi.Size()); err != nil {
			return Node{}, err
		}
	} else {
		h, err := d.HoldIn(ctx, userID, parentID, fi.Size())
		if err != nil {
			return Node{}, err
		}
		defer h.Release()
		ctx = WithHold(ctx, h)
	}
	sum, err := d.hashFile(tmp)
	if err != nil {
		return Node{}, err
	}
	if err := StillAllowed(ctx); err != nil {
		return Node{}, err
	}
	u := Upload{ID: ids.New(), UserID: userID, ParentID: parentID, Name: name, Size: fi.Size(), OnConflict: "replace"}
	n, err := d.commitFile(ctx, u, tmp, sum, d.detectMime(tmp, name))
	if errors.Is(err, ErrIsDir) {
		return Node{}, ErrConflict
	}
	return n, err
}

// Discard removes a file TempFor made that is not to be put in place.
func (d *Drive) Discard(t *Temp) {
	t.Close()
	d.remove(t.Name())
}

// SetMtime sets a file's modification time, on disk and in the database, as
// sent by a sync client (WebDAV X-OC-Mtime): sync tools compare times to find
// changed files, so the time must be the file's own, not the upload's.
func (d *Drive) SetMtime(ctx context.Context, userID, id string, t time.Time) (Node, error) {
	var out Node
	err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
		n, anc, err := d.live(ctx, tx, userID, id)
		if err != nil {
			return nil, err
		}
		if n.IsDir() {
			return nil, ErrIsDir
		}
		p, err := d.diskPath(ctx, tx, anc)
		if err != nil {
			return nil, err
		}
		if err := d.chtimes(p, t); err != nil {
			return nil, err
		}
		n.Mtime = t.UnixMilli()
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET mtime = ? WHERE id = ?`, n.Mtime, n.ID); err != nil {
			return nil, err
		}
		// What KeptBox last saw on disk, so the scanner does not mistake
		// this for an outside change.
		if err := d.recordStat(ctx, tx, n.ID, p); err != nil {
			return nil, err
		}
		out = n
		return nil, nil
	})
	return out, err
}
