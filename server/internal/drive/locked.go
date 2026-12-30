package drive

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/keptbox/keptbox/server/internal/backup"
	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/names"
)

// The locked folder (ADR 0064): photos, videos and other files of a person that are in no list, no search, no
// album, no link and no device's copy, and are asked for only through this file. Who may ask is the API's to
// say; here nothing else gives them out.
//
// A file in it is a node with trashed_at -1. Whatever lists wants NULL there, and the trash, with all that
// empties it by itself, wants more than 0: something new that forgets the locked folder neither shows it nor
// deletes it. Its file is .kept/locked/<id>, and its parent is My files itself, so that deleting the folder it
// was in takes nothing of it along; where it goes back to is in locked_items.

var (
	ErrLockVault  = errors.New("the vault is locked already, with a password of its own")
	ErrLockOnDisk = errors.New("this is on an attached disk, and the locked folder is in KeptBox's own storage; move it to My files first")
)

const (
	lockedMark = -1 // trashed_at of what is in the locked folder

	// lockedPrefix begins the path of a deletion whose file is in the locked folder.
	lockedPrefix = "locked/"

	// notLocked leaves out what is in the locked folder or was until it is deleted for good, of nodes n.
	notLocked = ` AND NOT EXISTS (SELECT 1 FROM locked_items l WHERE l.node_id = n.id)`

	// LockedBackupFolder is where a backup has the locked folder's files, numbered when the name is taken.
	LockedBackupFolder = "Locked folder"
)

// LockMany moves these files into the locked folder. It answers the IDs that went, and those that did not with why.
func (d *Drive) LockMany(ctx context.Context, userID string, ids []string) ([]string, []TrashRefusal, error) {
	done, refused, err := d.inParts(ctx, len(ids), func(tx *sql.Tx, i int) (func(), string, error) {
		return d.lockTx(ctx, tx, userID, ids[i])
	})
	d.cleanMu.Lock() // found before, with these in it
	delete(d.cleanFound, userID)
	d.cleanMu.Unlock()
	return idsAt(ids, done), refusals(ids, refused), err
}

// UnlockMany takes these out of the locked folder: each into the folder it was in if that is still there, or else
// into My files. A name that is taken there is numbered.
func (d *Drive) UnlockMany(ctx context.Context, userID string, ids []string) ([]Node, []TrashRefusal, error) {
	nodes := make([]Node, len(ids))
	done, refused, err := d.inParts(ctx, len(ids), func(tx *sql.Tx, i int) (func(), string, error) {
		n, undo, dir, err := d.unlockTx(ctx, tx, userID, ids[i])
		nodes[i] = n
		return undo, dir, err
	})
	out := make([]Node, len(done))
	for k, i := range done {
		out[k] = nodes[i]
	}
	return out, refusals(ids, refused), err
}

// PurgeLocked deletes these files in the locked folder for good: they do not go through the trash, where they could be
// seen.
func (d *Drive) PurgeLocked(ctx context.Context, userID string, ids []string) ([]string, []TrashRefusal, error) {
	done, refused, err := d.inParts(ctx, len(ids), func(tx *sql.Tx, i int) (func(), string, error) {
		n, err := d.lockedNode(ctx, tx, userID, ids[i])
		if err != nil {
			return nil, "", err
		}
		return nil, "", d.markDeleted(ctx, tx, n, lockedPrefix+n.ID)
	})
	return idsAt(ids, done), refusals(ids, refused), err
}

func idsAt(ids []string, at []int) []string {
	out := make([]string, len(at))
	for k, i := range at {
		out[k] = ids[i]
	}
	return out
}

// Locked lists what is in the locked folder, newest first, limit of them after the first offset, and says how many
// there are in all.
func (d *Drive) Locked(ctx context.Context, userID string, offset, limit int) ([]Node, int, error) {
	var total int
	if err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM nodes WHERE owner_id = ? AND trashed_at = ?`, userID, lockedMark).Scan(&total); err != nil {
		return nil, 0, err
	}
	list, err := scanNodes(d.db.QueryContext(ctx, `SELECT `+nodeCols+` FROM nodes WHERE owner_id = ? AND trashed_at = ?
		ORDER BY COALESCE(taken_at, mtime) DESC, id LIMIT ? OFFSET ?`, userID, lockedMark, limit, offset))
	for i := range list {
		list[i].TrashedAt = nil // it is not in the trash, whatever the column is called
	}
	return list, total, err
}

// LockedNode is a file in the locked folder; for its picture, which needs no file.
func (d *Drive) LockedNode(ctx context.Context, userID, id string) (Node, error) {
	n, err := d.lockedNode(ctx, d.db, userID, id)
	n.TrashedAt = nil
	return n, err
}

// OpenLocked opens a file in the locked folder.
func (d *Drive) OpenLocked(ctx context.Context, userID, id string) (*os.File, Node, error) {
	n, err := d.LockedNode(ctx, userID, id)
	if err != nil {
		return nil, Node{}, err
	}
	f, err := d.openRead(d.lockedPath(n.ID))
	if IsBusy(err) {
		return nil, Node{}, fmt.Errorf("%w: %w", ErrBusy, err)
	}
	if err != nil {
		d.log.Warn("locked file missing on disk", "node", n.ID, "err", err) // never its name
		return nil, Node{}, ErrNotFound
	}
	return f, n, nil
}

// LockedHolds says whether a locked file is these very bytes on the disk now. Nothing written down earlier counts: a
// phone deletes its own copy on this answer.
func (d *Drive) LockedHolds(ctx context.Context, userID, id string, want Content) (bool, error) {
	n, err := d.LockedNode(ctx, userID, id)
	if err != nil || n.Size != want.Size {
		return false, err
	}
	return hashOf(want.Size, func() (*os.File, Node, error) { return d.OpenLocked(ctx, userID, id) }) == want.SHA256, nil
}

// LockedHeld answers which of these are in the user's locked folder now. A phone asks before it keeps a photo of its
// gallery out of the backup for being here: one taken out or deleted from another device is to be backed up again, and
// so is one whose file is no longer on the disk, or not whole.
func (d *Drive) LockedHeld(ctx context.Context, userID string, ids []string) ([]string, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT id, size FROM nodes WHERE owner_id = ? AND trashed_at = ? AND kind = 'file'`, userID, lockedMark)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sizes := map[string]int64{}
	for rows.Next() {
		var id string
		var size int64
		if err := rows.Scan(&id, &size); err != nil {
			return nil, err
		}
		sizes[id] = size
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	held := []string{}
	for _, id := range ids {
		if size, ok := sizes[id]; ok {
			if on, err := os.Lstat(d.lockedPath(id)); err == nil && on.Mode().IsRegular() && on.Size() == size {
				held = append(held, id)
			}
		}
	}
	return held, nil
}

func (d *Drive) lockedPath(id string) string { return filepath.Join(d.lockedDir, id) }

func (d *Drive) lockedNode(ctx context.Context, q querier, userID, id string) (Node, error) {
	return scanNode(q.QueryRowContext(ctx, `SELECT `+nodeCols+` FROM nodes WHERE id = ? AND owner_id = ? AND trashed_at = ? AND kind = 'file'`, id, userID, lockedMark))
}

func (d *Drive) lockedBytes(ctx context.Context, userID string) (bytes int64, err error) {
	err = d.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(size), 0) FROM nodes WHERE owner_id = ? AND trashed_at = ?`, userID, lockedMark).Scan(&bytes)
	return bytes, err
}

func (d *Drive) lockTx(ctx context.Context, tx *sql.Tx, userID, id string) (func(), string, error) {
	n, anc, err := d.live(ctx, tx, userID, id)
	if err != nil {
		return nil, "", err
	}
	if n.IsDir() {
		return nil, "", ErrIsDir
	}
	if sealed, err := inVault(ctx, tx, n.ID, anc); err != nil {
		return nil, "", err
	} else if sealed { // also one on its way in, that the app has not told of yet
		return nil, "", ErrLockVault
	}
	from, err := d.diskPath(ctx, tx, anc)
	if err != nil {
		return nil, "", err
	}
	if d.onAttachedDisk(from) {
		return nil, "", ErrLockOnDisk
	}
	if err := d.lockRows(ctx, tx, n, anc); err != nil {
		return nil, "", err
	}
	to := d.lockedPath(n.ID)
	if err := d.renameMaybeSync(from, to, false); err != nil {
		return nil, "", err
	}
	if err := d.recordStat(ctx, tx, n.ID, to); err != nil {
		d.renameBack(to, from)
		return nil, "", err
	}
	return func() { d.renameBack(to, from) }, d.lockedDir, nil
}

// lockRows has the database say that a file is in the locked folder.
func (d *Drive) lockRows(ctx context.Context, tx *sql.Tx, n Node, anc []Node) error {
	parent, root := *n.ParentID, anc[len(anc)-1].ID
	if err := d.endShowing(ctx, tx, n.ID); err != nil {
		return err
	}
	// Its revision stays: the content is the same, and what is known of it (its picture, when it was taken) goes
	// by that.
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET trashed_at = ?, parent_id = ? WHERE id = ?`, lockedMark, root, n.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO locked_items (node_id, parent_id, locked_at) VALUES (?, ?, ?)`, n.ID, parent, d.now().UnixMilli()); err != nil {
		return err
	}
	// To every device and list it is gone for good, which has them forget it and offer nothing to bring back.
	return d.logQuietPurge(ctx, tx, n)
}

// endShowing ends what showed a file to others or in an album. It does not come back when the file is taken out:
// nobody would expect a link they forgot to work again.
func (d *Drive) endShowing(ctx context.Context, tx *sql.Tx, id string) error {
	for _, q := range []string{
		`DELETE FROM share_link_items WHERE node_id = ?`,
		// A link to several goes on with the others: it leads to the first of them.
		`UPDATE share_links SET node_id = (SELECT i.node_id FROM share_link_items i WHERE i.link_id = share_links.id ORDER BY i.position LIMIT 1)
			WHERE node_id = ? AND EXISTS (SELECT 1 FROM share_link_items i WHERE i.link_id = share_links.id)`,
		`DELETE FROM share_links WHERE node_id = ?`,
		`UPDATE albums SET cover_id = NULL WHERE cover_id = ?`,
		`DELETE FROM album_items WHERE node_id = ?`,
		`DELETE FROM content_index WHERE node_id = ?`, // its words; read again once it is taken out
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	return nil
}

func (d *Drive) unlockTx(ctx context.Context, tx *sql.Tx, userID, id string) (Node, func(), string, error) {
	fail := func(err error) (Node, func(), string, error) { return Node{}, nil, "", err }
	n, err := d.lockedNode(ctx, tx, userID, id)
	if err != nil {
		return fail(err)
	}
	from := d.lockedPath(n.ID)
	if _, err := d.lstat(from); errors.Is(err, fs.ErrNotExist) {
		return fail(ErrNotFound) // said, rather than a file that opens to nothing
	} else if err != nil {
		return fail(err)
	}
	var was sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT parent_id FROM locked_items WHERE node_id = ?`, n.ID).Scan(&was); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fail(err)
	}
	parentID, parentPath, err := d.homeFor(ctx, tx, userID, was.String)
	if err != nil {
		return fail(err)
	}
	name, err := d.freeName(ctx, tx, parentID, parentPath, n.Name, false)
	if err != nil {
		return fail(err)
	}
	if err := d.endShowing(ctx, tx, n.ID); err != nil { // of a link made in the very moment it was locked
		return fail(err)
	}
	n.Name, n.ParentID, n.TrashedAt, n.Rev = name, &parentID, nil, n.Rev+1
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET trashed_at = NULL, moved_at = ?, parent_id = ?, name = ?, name_key = ?, rev = ? WHERE id = ?`,
		d.now().UnixMilli(), parentID, name, names.Key(name), n.Rev, n.ID); err != nil {
		return fail(err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM locked_items WHERE node_id = ?`, n.ID); err != nil {
		return fail(err)
	}
	if err := d.logChange(ctx, tx, n, "restore"); err != nil {
		return fail(err)
	}
	to := filepath.Join(parentPath, name)
	if err := d.renameMaybeSync(from, to, false); err != nil {
		return fail(err)
	}
	if err := d.recordStat(ctx, tx, n.ID, to); err != nil {
		d.renameBack(to, from)
		return fail(err)
	}
	return n, func() { d.renameBack(to, from) }, parentPath, nil
}

// homeFor is the folder a locked file goes to when it is taken out, and where that is: the one asked for if it is
// theirs, there, and in KeptBox's own storage, or else My files.
func (d *Drive) homeFor(ctx context.Context, q querier, userID, folder string) (string, string, error) {
	if folder != "" {
		_, anc, err := d.liveDir(ctx, q, userID, folder)
		if err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrNotDir) {
			return "", "", err
		}
		if err == nil {
			p, err := d.diskPath(ctx, q, anc)
			if err != nil {
				return "", "", err
			}
			if !d.onAttachedDisk(p) {
				return folder, p, nil
			}
		}
	}
	root, err := d.root(ctx, q, userID)
	if err != nil {
		return "", "", err
	}
	p, err := d.diskPath(ctx, q, []Node{root})
	return root.ID, p, err
}

// CreateLockedUpload is CreateUpload straight into the locked folder: the file is in no list at any moment.
// folder, which may be empty, is where it goes when it is taken out.
func (d *Drive) CreateLockedUpload(ctx context.Context, userID, folder, name string, size int64) (Upload, error) {
	parentID, _, err := d.homeFor(ctx, d.db, userID, folder)
	if err != nil {
		return Upload{}, err
	}
	return d.createUpload(ctx, userID, parentID, name, size, "rename", "", "", 0, true)
}

// addLocked is commitFile's change for such an upload.
func (d *Drive) addLocked(ctx context.Context, tx *sql.Tx, u Upload, tmp, sum, mimeType string, now int64) (Node, func(), error) {
	home, _, err := d.homeFor(ctx, tx, u.UserID, u.ParentID)
	if err != nil {
		return Node{}, nil, err
	}
	root, err := d.root(ctx, tx, u.UserID)
	if err != nil {
		return Node{}, nil, err
	}
	date := now
	if u.Mtime > 0 {
		date = u.Mtime
	}
	n := Node{ID: ids.New(), OwnerID: u.UserID, ParentID: &root.ID, Name: u.Name, Kind: "file", Size: u.Size,
		ContentHash: &sum, Mime: &mimeType, Rev: 1, Mtime: date, CreatedAt: now}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, size, content_hash, mime, rev, mtime, created_at, trashed_at)
		 VALUES (?, ?, ?, ?, ?, 'file', ?, ?, ?, 1, ?, ?, ?)`,
		n.ID, u.UserID, root.ID, n.Name, names.Key(n.Name), u.Size, sum, mimeType, date, now, lockedMark); err != nil {
		return Node{}, nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO locked_items (node_id, parent_id, locked_at) VALUES (?, ?, ?)`, n.ID, home, now); err != nil {
		return Node{}, nil, err
	}
	// What is used changed; the entry names no file (Changes), and the history leaves it out.
	if err := d.logQuietPurge(ctx, tx, n); err != nil {
		return Node{}, nil, err
	}
	dst := d.lockedPath(n.ID)
	if err := d.rename(tmp, dst); err != nil {
		return Node{}, nil, err
	}
	if err := d.recordStat(ctx, tx, n.ID, dst); err != nil {
		d.renameBack(dst, tmp)
		return Node{}, nil, err
	}
	return n, func() { d.renameBack(dst, tmp) }, nil
}

// lockedEntries adds the locked folder to a backup, whichever folders were chosen: losing these because nobody
// thought of them is worse than having them there. They are ordinary files in it, in a folder of their own.
func (s *backupSource) lockedEntries(ctx context.Context, out []backup.Entry) ([]backup.Entry, error) {
	locked, err := scanNodes(s.d.db.QueryContext(ctx, `SELECT `+nodeCols+` FROM nodes WHERE owner_id = ? AND trashed_at = ? ORDER BY created_at, id`, s.userID, lockedMark))
	if err != nil || len(locked) == 0 {
		return out, err
	}
	taken := map[string]bool{}
	for _, e := range out {
		taken[names.Key(e.Path)] = true
	}
	free := func(dir, name string, isDir bool) string {
		p := path.Join(dir, name)
		for i := 2; taken[names.Key(p)]; i++ {
			p = path.Join(dir, names.Numbered(name, i, isDir))
		}
		taken[names.Key(p)] = true
		return p
	}
	folder := free("", LockedBackupFolder, true)
	out = append(out, backup.Entry{Path: folder, Dir: true, Mtime: locked[0].CreatedAt})
	for _, n := range locked {
		e := backup.Entry{Path: free(folder, n.Name, false), Size: n.Size, Mtime: n.Mtime}
		if n.ContentHash != nil {
			e.Hash = *n.ContentHash
		}
		s.disk[e.Path] = s.d.lockedPath(n.ID)
		out = append(out, e)
	}
	return out, nil
}
