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
	if err := d.ownFolder(d.uploadsDir); err != nil {
		return nil, err
	}
	return os.CreateTemp(d.uploadsDir, "dav-*")
}

// ImportFile moves the complete file at tmp into parentID as name. An
// existing file of that name gets a new version (its current content is
// kept); a folder of that name is an error. tmp is consumed on success.
func (d *Drive) ImportFile(ctx context.Context, userID, parentID, name, tmp string) (Node, error) {
	return d.ImportFileIf(ctx, userID, parentID, name, tmp, Expected{})
}

// ImportFileIf is ImportFile for as long as what is expected there is there, asked in the step that puts the file in place: else it answers ErrStale.
func (d *Drive) ImportFileIf(ctx context.Context, userID, parentID, name, tmp string, exp Expected) (Node, error) {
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
	if exp.Same != nil {
		u.replaces, u.replacesRev = exp.Same.ID, exp.Same.Rev
	} else if exp.Nothing {
		u.OnConflict = "fail"
	}
	n, err := d.commitFile(ctx, u, tmp, sum, d.detectMime(tmp, name))
	if exp.Nothing && errors.Is(err, ErrConflict) {
		return Node{}, ErrStale
	}
	if errors.Is(err, ErrIsDir) {
		return Node{}, ErrConflict
	}
	return n, err
}

// takePlace gives an item the place and the name of another, which goes to the trash: both in one step, or neither.
func (d *Drive) takePlace(ctx context.Context, userID string, it TrashItem, parentID, name string, over TrashItem) (Node, error) {
	var out Node
	err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
		back, err := d.trashTx(ctx, tx, userID, over.ID, over.Rev, nil)
		if err != nil {
			return nil, err
		}
		n, undo, _, err := d.updateTx(ctx, tx, userID, it.ID, it.Rev, Change{Name: &name, ParentID: &parentID}, true)
		out = n
		if err != nil {
			undo = nil
		}
		both := func() {
			for _, f := range []func(){undo, back} { // the last first
				if f != nil {
					f()
				}
			}
		}
		if err != nil {
			both()
			return nil, err
		}
		return both, nil
	})
	if err != nil {
		return Node{}, err
	}
	return out, nil
}

// MoveOver moves an item to where another is, which goes to the trash. What cannot be done leaves both where they were.
func (d *Drive) MoveOver(ctx context.Context, userID string, it TrashItem, parentID, name string, over TrashItem) (Node, error) {
	across, err := d.acrossDisks(ctx, userID, it.ID, parentID)
	if err != nil {
		return Node{}, err
	}
	if !across {
		return d.takePlace(ctx, userID, it, parentID, name, over)
	}
	// To another disk it is copied, which takes its time: the place is made free first, and given back when that fails.
	if err := d.Trash(ctx, userID, over.ID, over.Rev); err != nil {
		return Node{}, err
	}
	n, err := d.moveAcross(ctx, userID, it.ID, it.Rev, parentID, &name)
	if err != nil {
		if _, berr := d.Restore(context.WithoutCancel(ctx), userID, over.ID); berr != nil {
			d.log.Warn("a move to another disk did not go, and what was in its place stays in the trash", "node", over.ID, "err", berr)
		}
	}
	return n, err
}

// CopyOver makes a copy with this very name in a folder: whole, or not at all. What is there (over) makes way for it only then. alone: of a
// folder, without what is in it.
func (d *Drive) CopyOver(ctx context.Context, userID, id, parentID, name string, over *TrashItem, alone bool) (Node, error) {
	return d.copyTo(ctx, userID, userID, id, parentID, copyAs{name: name, over: over, alone: alone})
}

// Expected is what a client knows of the place it writes to: that this very file is there, or that nothing is.
type Expected struct {
	Same    *TrashItem
	Nothing bool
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
