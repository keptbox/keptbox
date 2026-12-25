package drive

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"

	"github.com/zeebo/blake3"

	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/names"
)

// Copy makes a copy of a file, or of a folder and all it holds, inside parentID,
// under a free name. Files are written like new uploads, so they count for the
// quota and keep their date. A folder that cannot be finished keeps what was made.
func (d *Drive) Copy(ctx context.Context, userID, id, parentID string) (Node, error) {
	return d.CopyAcross(ctx, userID, userID, id, parentID)
}

// CopyAcross copies fromUser's node id into toUser's folder parentID: one account's own, or across a
// shared folder (K713), out of it into one's own files or into it from them. The copy is toUser's and
// counts towards their storage. The caller has checked that the person may see the one and add to the
// other.
func (d *Drive) CopyAcross(ctx context.Context, fromUser, toUser, id, parentID string) (Node, error) {
	userID := toUser
	src, _, err := d.live(ctx, d.db, fromUser, id)
	if err != nil {
		return Node{}, err
	}
	if src.ParentID == nil {
		return Node{}, ErrNotFound // the root is not an item
	}
	_, anc, err := d.liveDir(ctx, d.db, userID, parentID)
	if err != nil {
		return Node{}, err
	}
	if slices.ContainsFunc(anc, func(n Node) bool { return n.ID == id }) {
		return Node{}, ErrCycle
	}
	dirPath, err := d.diskPath(ctx, d.db, anc)
	if err != nil {
		return Node{}, err
	}
	h, err := d.roomFor(ctx, fromUser, userID, id, dirPath)
	if err != nil {
		return Node{}, err
	}
	defer h.Release()
	return d.copyNode(WithHold(ctx, h), fromUser, userID, src, parentID, map[string]string{})
}

// copyNode copies src and what it holds into parentID. made is what was made so far, each with what it is a copy of: the
// folder the copy goes to can be moved into what is copied while that goes on, and the copy would then be copied without end.
func (d *Drive) copyNode(ctx context.Context, fromUser, userID string, src Node, parentID string, made map[string]string) (Node, error) {
	if !src.IsDir() {
		n, err := d.copyFile(ctx, fromUser, userID, src, parentID)
		if err == nil {
			made[n.ID] = src.ID
		}
		return n, err
	}
	dir, err := d.freeFolder(ctx, userID, parentID, src.Name)
	if err != nil {
		return Node{}, err
	}
	made[dir.ID] = src.ID
	if d.beforeCopyList != nil {
		d.beforeCopyList()
	}
	children, err := d.List(ctx, fromUser, src.ID)
	if err != nil {
		return dir, err
	}
	for _, c := range children {
		if made[c.ID] != "" {
			continue
		}
		if _, err := d.copyNode(ctx, fromUser, userID, c, dir.ID, made); err != nil {
			return dir, err // what was made, for a move to take back
		}
	}
	return dir, nil
}

func (d *Drive) freeFolder(ctx context.Context, userID, parentID, name string) (Node, error) {
	for i := 1; i < 10_000; i++ {
		candidate := name
		if i > 1 {
			candidate = names.Numbered(name, i, true)
		}
		if reserved, err := d.reservedVaultName(ctx, d.db, parentID, candidate); err != nil {
			return Node{}, err
		} else if reserved {
			continue
		}
		n, err := d.Mkdir(ctx, userID, parentID, candidate, false)
		if !errors.Is(err, ErrConflict) {
			return n, err
		}
	}
	return Node{}, ErrConflict
}

func (d *Drive) copyFile(ctx context.Context, fromUser, userID string, src Node, parentID string) (Node, error) {
	in, _, err := d.Open(ctx, fromUser, src.ID)
	if err != nil {
		return Node{}, err
	}
	defer in.Close()
	tmp, err := d.tempFor(ctx, userID, parentID)
	if err != nil {
		return Node{}, err
	}
	defer d.remove(tmp.Name()) // does nothing once the file is in place
	var from io.Reader = in
	if h := holdOf(ctx); h != nil {
		from = h.Reader(ctx, in) // the room was kept for what was there at the start; more can have come since
	}
	p := progressOf(ctx)
	p.name.Store(&src.Name)
	read := blake3.New()
	size, err := io.Copy(tmp, io.TeeReader(going{ctx, p, from}, read))
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return Node{}, err
	}
	// The copy is read back and compared with what was read, and with what the original is known to
	// hold: a move across disks removes the original only after this (ADR 0044).
	sum, err := d.readBack(ctx, tmp.Name())
	if err != nil {
		return Node{}, err
	}
	if sum != hex.EncodeToString(read.Sum(nil)) || (src.ContentHash != nil && *src.ContentHash != sum) {
		return Node{}, ErrCopyDiffers
	}
	u := Upload{ID: ids.New(), UserID: userID, ParentID: parentID, Name: src.Name, Size: size, OnConflict: "rename", Mtime: src.Mtime}
	n, err := d.commitFile(ctx, u, tmp.Name(), sum, nodeMime(src))
	if err == nil {
		p.doneFiles.Add(1)
	}
	return n, err
}

// ErrCopyDiffers is a copy that does not read back as what was read: nothing is removed then.
var ErrCopyDiffers = errors.New("the copy is not the same as the original; nothing was removed")

// tempFor makes a file for content that will go into parentID: on a disk KeptBox writes to, on that
// disk, so that putting it in place is a rename there and never a second copy.
func (d *Drive) tempFor(ctx context.Context, userID, parentID string) (*Temp, error) {
	_, anc, err := d.liveDir(ctx, d.db, userID, parentID)
	if err != nil {
		return nil, err
	}
	dirPath, err := d.diskPath(ctx, d.db, anc)
	if err != nil {
		return nil, err
	}
	dir := d.uploadDirFor(dirPath)
	if err := d.mkdirAll(dir); err != nil {
		return nil, err
	}
	return d.create(filepath.Join(dir, "copy-"+ids.New()))
}

// diskKey says which disk a path is on: the folder an attached disk shows from, or "" for KeptBox's own.
func (d *Drive) diskKey(p string) string {
	if m, ok := d.diskAt(p); ok {
		return m.Path
	}
	return ""
}

// acrossDisks says whether moving id into parentID goes from one disk to another (KeptBox's own
// counting as one): such a move cannot be a rename.
func (d *Drive) acrossDisks(ctx context.Context, userID, id, parentID string) (bool, error) {
	if d.noDisks() {
		return false, nil
	}
	_, anc, err := d.live(ctx, d.db, userID, id)
	if err != nil {
		return false, err
	}
	from, err := d.diskPath(ctx, d.db, anc)
	if err != nil {
		return false, err
	}
	_, panc, err := d.liveDir(ctx, d.db, userID, parentID)
	if err != nil {
		return false, err
	}
	to, err := d.diskPath(ctx, d.db, panc)
	if err != nil {
		return false, err
	}
	return d.diskKey(from) != d.diskKey(filepath.Join(to, "x")), nil
}

// moveAcross moves an item to another disk (ADR 0044): it is copied, each file read back and compared,
// and only then does the original go to its own trash, from where it can still come back. Shares and
// links of the original stay with it there; hearts and albums have the new one too.
func (d *Drive) moveAcross(ctx context.Context, userID, id string, baseRev int64, parentID string, newName *string) (Node, error) {
	n, anc, err := d.live(ctx, d.db, userID, id)
	if err != nil {
		return Node{}, err
	}
	if n.ParentID == nil {
		return Node{}, ErrRoot
	}
	if n.Rev != baseRev {
		return Node{}, ErrStale
	}
	from, err := d.diskPath(ctx, d.db, anc)
	if err != nil {
		return Node{}, err
	}
	if err := d.checkWrite(from); err != nil {
		return Node{}, err
	}
	if d.isDiskItself(from) {
		return Node{}, ErrDiskItself
	}
	_, panc, err := d.liveDir(ctx, d.db, userID, parentID)
	if err != nil {
		return Node{}, err
	}
	for _, a := range panc {
		if a.ID == n.ID {
			return Node{}, ErrCycle
		}
	}
	to, err := d.diskPath(ctx, d.db, panc)
	if err != nil {
		return Node{}, err
	}
	name := n.Name
	if newName != nil {
		if name, err = names.Clean(*newName); err != nil {
			return Node{}, err
		}
	}
	if err := d.checkWrite(filepath.Join(to, name)); err != nil {
		return Node{}, err
	}
	if reserved, err := d.reservedVaultName(ctx, d.db, parentID, name); err != nil {
		return Node{}, err
	} else if reserved {
		return Node{}, ErrVaultFolder
	}
	if _, err := d.sibling(ctx, d.db, parentID, name); err == nil {
		return Node{}, ErrConflict
	}
	h, err := d.roomFor(ctx, userID, userID, id, to)
	if err != nil {
		return Node{}, err
	}
	defer h.Release()
	src := n
	src.Name = name
	made := map[string]string{}
	copied, err := d.copyNode(WithHold(ctx, h), userID, userID, src, parentID, made)
	if err == nil {
		err = d.follows(ctx, made)
	}
	if err != nil {
		if copied.ID != "" { // a folder half made: to the trash, the original untouched; also when the person left
			ctx := context.WithoutCancel(ctx)
			if fresh, gerr := d.Get(ctx, userID, copied.ID); gerr == nil {
				if terr := d.Trash(ctx, userID, fresh.ID, fresh.Rev); terr != nil {
					d.log.Warn("a folder half moved to another disk could not go to the trash", "node", fresh.ID, "err", terr)
				}
			}
		}
		return Node{}, err
	}
	if err := d.Trash(context.WithoutCancel(ctx), userID, n.ID, n.Rev); err != nil {
		return copied, fmt.Errorf("copied, but the original stayed where it was: %w", err)
	}
	return copied, nil
}

// roomFor keeps the room that what fromUser's id holds takes in the folder at dirPath of userID's: the
// disk's limit and free room there (ADR 0044), or else KeptBox's quota.
func (d *Drive) roomFor(ctx context.Context, fromUser, userID, id, dirPath string) (*Hold, error) {
	entries, err := d.ZipEntries(ctx, fromUser, []string{id})
	if err != nil {
		return nil, err
	}
	var total int64
	for _, e := range entries {
		total += e.Size
	}
	return d.holdAt(ctx, userID, dirPath, total)
}

// follows puts the copies where their originals were (each by its new ID, with the old one): into the same albums, as their
// picture, and with the hearts. The originals keep their places, for when they are taken back out of the trash.
func (d *Drive) follows(ctx context.Context, made map[string]string) error {
	now, fresh := d.now().UnixMilli(), slices.Sorted(maps.Keys(made))
	return d.write(ctx, func(tx *sql.Tx) (func(), error) {
		for _, id := range fresh {
			was := made[id]
			for _, q := range []struct {
				sql  string
				args []any
			}{
				{`INSERT INTO album_items (album_id, node_id, added_by, added_at, place) SELECT album_id, ?, added_by, added_at, place FROM album_items WHERE node_id = ? ON CONFLICT DO NOTHING`, []any{id, was}},
				{`UPDATE albums SET updated_at = ? WHERE id IN (SELECT album_id FROM album_items WHERE node_id = ?)`, []any{now, id}},
				{`UPDATE albums SET cover_id = ? WHERE cover_id = ?`, []any{id, was}},
				{`INSERT INTO favorites (user_id, node_id, created_at) SELECT user_id, ?, created_at FROM favorites WHERE node_id = ? ON CONFLICT DO NOTHING`, []any{id, was}},
				{`INSERT INTO photo_albums (node_id, album) SELECT ?, album FROM photo_albums WHERE node_id = ? ON CONFLICT DO NOTHING`, []any{id, was}},
			} {
				if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
					return nil, err
				}
			}
		}
		return nil, nil
	})
}
