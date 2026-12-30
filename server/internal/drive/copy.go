package drive

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/zeebo/blake3"

	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/names"
)

// Copy makes a copy of a file, or of a folder and all it holds, inside parentID,
// under a free name. Files are written like new uploads, so they count for the
// quota and keep their date. A folder that cannot be finished is taken back.
func (d *Drive) Copy(ctx context.Context, userID, id, parentID string) (Node, error) {
	return d.CopyAcross(ctx, userID, userID, id, parentID)
}

// CopyAcross copies fromUser's node id into toUser's folder parentID: one account's own, or across a
// shared folder (K713), out of it into one's own files or into it from them. The copy is toUser's and
// counts towards their storage. The caller has checked that the person may see the one and add to the
// other.
func (d *Drive) CopyAcross(ctx context.Context, fromUser, toUser, id, parentID string) (Node, error) {
	return d.copyTo(ctx, fromUser, toUser, id, parentID, copyAs{})
}

// copyAs is what a copy asked for by its path (WebDAV) has besides: the one name it is to have, what has that name now and makes way for it,
// and whether it is the folder alone, without what is in it.
type copyAs struct {
	name  string
	over  *TrashItem
	alone bool
}

func (d *Drive) copyTo(ctx context.Context, fromUser, toUser, id, parentID string, as copyAs) (Node, error) {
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
	alone := as.alone && src.IsDir()
	if !alone {
		h, err := d.roomFor(ctx, fromUser, userID, id, dirPath)
		if err != nil {
			return Node{}, err
		}
		defer h.Release()
		ctx = context.WithValue(WithHold(ctx, h), copyTopKey{}, id)
	}
	made := map[string]madeOf{}
	if as.name != "" {
		if src.Name, err = names.Clean(as.name); err != nil {
			return Node{}, err
		}
	}
	var n Node
	if alone {
		if n, err = d.freeFolder(ctx, userID, parentID, src.Name); err == nil {
			made[n.ID] = madeOf{src.ID, src.Rev, n.Rev}
		}
	} else {
		n, err = d.copyNode(ctx, fromUser, userID, src, parentID, made)
	}
	if err == nil && as.name != "" {
		copied := n
		if as.over != nil { // whole, beside what is there: now it takes its place
			n, err = d.takePlace(ctx, userID, TrashItem{ID: n.ID, Rev: n.Rev}, parentID, src.Name, *as.over)
		} else if n.Name != src.Name {
			err = ErrConflict // somebody put something there meanwhile
		}
		if err != nil {
			n = copied
		}
	}
	if err != nil {
		if n.ID != "" { // a folder by half looks like the whole one
			d.takeBack(ctx, userID, n.ID, made)
		}
		return Node{}, err
	}
	return n, nil
}

type copyKey struct{}

type copyTopKey struct{} // the item a copy is made of

// CopyWhile has a copy made with this context ask before each item, and once more when the bytes of a file are there, whether it may go
// on: a folder takes long, and who copies it may have been put out of it meanwhile. Else what was made is taken back. That is not what
// WhileAllowed asks: a copy goes on to its end when its person signs out.
func CopyWhile(ctx context.Context, still func(context.Context) error) context.Context {
	return context.WithValue(ctx, copyKey{}, still)
}

// mayCopy asks that, and whether fromUser's id is still inside what is being copied: a folder that is taken out of a shared one meanwhile
// is known from the list, and is not followed to where it is now.
func (d *Drive) mayCopy(ctx context.Context, fromUser, id string) error {
	if still, ok := ctx.Value(copyKey{}).(func(context.Context) error); ok {
		if err := still(ctx); err != nil {
			return err
		}
	}
	top, ok := ctx.Value(copyTopKey{}).(string)
	if !ok {
		return nil
	}
	_, anc, err := d.live(ctx, d.db, fromUser, id)
	if err == nil && !slices.ContainsFunc(anc, func(n Node) bool { return n.ID == top }) {
		err = ErrNotFound
	}
	return err
}

// madeOf is what a copy was made of: its ID, its revision when it was copied, and the revision of the copy then.
type madeOf struct {
	src      string
	was, rev int64
}

// takeBack takes away what a copy or an unpacking that was not finished had made. It goes for good: all of it is still where it came
// from, and in the trash it would only take room. If there is anything else in it, put there or changed meanwhile, all of it
// stays in the trash.
func (d *Drive) takeBack(ctx context.Context, userID, id string, made map[string]madeOf) {
	ctx = context.WithoutCancel(ctx) // also when the person left
	n, err := d.Get(ctx, userID, id)
	if err == nil {
		err = d.Trash(ctx, userID, id, n.Rev) // from here on nobody can put anything into it
	}
	if err != nil {
		d.log.Warn("what was made by half could not go to the trash", "node", id, "err", err)
		return
	}
	if !n.IsDir() && n.Rev != made[id].rev {
		return
	}
	err = d.write(ctx, func(tx *sql.Tx) (func(), error) {
		if only, err := d.holdsOnly(ctx, tx, userID, id, made); err != nil || !only {
			return nil, err
		}
		return nil, d.purgeTx(ctx, tx, userID, id)
	})
	if err != nil {
		d.log.Warn("what was made by half stays in the trash", "node", id, "err", err)
	}
}

// holdsOnly says whether a folder in the trash has nothing in it but what made names, as it was made, on the disk too: a file that was put
// there from outside KeptBox may not be known yet.
func (d *Drive) holdsOnly(ctx context.Context, tx *sql.Tx, userID, id string, made map[string]madeOf) (bool, error) {
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE t(id, kind, rev, trashed_at) AS (
		SELECT id, kind, rev, trashed_at FROM nodes WHERE id = ?
		UNION ALL SELECT n.id, n.kind, n.rev, n.trashed_at FROM nodes n JOIN t ON n.parent_id = t.id)
		SELECT id, kind, rev, trashed_at IS NOT NULL FROM t`, id)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var n Node
		var trashed bool
		if err := rows.Scan(&n.ID, &n.Kind, &n.Rev, &trashed); err != nil {
			return false, err
		}
		was, ours := made[n.ID]
		if !ours || n.ID != id && (trashed || !n.IsDir() && n.Rev != was.rev) {
			return false, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	if top, err := d.node(ctx, tx, userID, id); err != nil || !top.IsDir() {
		return err == nil, err // in a file is nothing else
	}
	anc, err := d.ancestors(ctx, tx, id)
	if err != nil {
		return false, err
	}
	trash, err := d.trashOf(ctx, tx, anc)
	if err != nil {
		return false, err
	}
	others, err := d.strangers(ctx, tx, id, filepath.Join(trash, id))
	return !others && err == nil, err
}

// strangers says whether there is anything in folder id, which is at dir, that KeptBox does not know of: put there from outside, it is
// somebody's all the same. What a computer leaves in every folder does not count.
func (d *Drive) strangers(ctx context.Context, tx *sql.Tx, id, dir string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE t(id, parent_id, name) AS (
		SELECT id, parent_id, name FROM nodes WHERE parent_id = ? AND trashed_at IS NULL
		UNION ALL SELECT n.id, n.parent_id, n.name FROM nodes n JOIN t ON n.parent_id = t.id WHERE n.trashed_at IS NULL)
		SELECT id, parent_id, name FROM t`, id)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	type place struct{ parent, name string }
	known := map[place]string{}
	for rows.Next() {
		var id string
		var p place
		if err := rows.Scan(&id, &p.parent, &p.name); err != nil {
			return false, err
		}
		known[p] = id
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	var look func(id, dir string) (bool, error)
	look = func(id, dir string) (bool, error) {
		list, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		for _, e := range list {
			kid, ok := known[place{id, e.Name()}]
			if !ok && (e.IsDir() || !ignored(e.Name())) {
				return true, nil
			}
			if e.IsDir() {
				if found, err := look(kid, filepath.Join(dir, e.Name())); found || err != nil {
					return found, err
				}
			}
		}
		return false, err
	}
	return look(id, dir)
}

// copyNode copies src and what it holds into parentID. made is what was made so far, each with what it is a copy of: the
// folder the copy goes to can be moved into what is copied while that goes on, and the copy would then be copied without end.
func (d *Drive) copyNode(ctx context.Context, fromUser, userID string, src Node, parentID string, made map[string]madeOf) (Node, error) {
	if err := d.mayCopy(ctx, fromUser, src.ID); err != nil {
		return Node{}, err
	}
	if !src.IsDir() {
		n, err := d.copyFile(ctx, fromUser, userID, src, parentID)
		for tries := 0; errors.Is(err, ErrCopyDiffers); tries++ {
			now, gone := d.Get(ctx, fromUser, src.ID)
			if gone != nil || now.Rev == src.Rev {
				break
			}
			if tries == 3 {
				err = ErrStale
				break
			}
			now.Name = src.Name // the one the copy is to have, which can be another
			src = now           // it was saved anew since it was listed: what it holds now, then
			n, err = d.copyFile(ctx, fromUser, userID, src, parentID)
		}
		if err == nil {
			made[n.ID] = madeOf{src.ID, src.Rev, n.Rev}
		}
		return n, err
	}
	dir, err := d.freeFolder(ctx, userID, parentID, src.Name)
	if err != nil {
		return Node{}, err
	}
	made[dir.ID] = madeOf{src.ID, src.Rev, dir.Rev}
	if d.beforeCopyList != nil {
		d.beforeCopyList()
	}
	children, err := d.List(ctx, fromUser, src.ID)
	if err != nil {
		return dir, err
	}
	for _, c := range children {
		if _, ours := made[c.ID]; ours {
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
	// Asked as its turn comes to be put in its place: reading it, and waiting, can have taken long.
	ctx = WhileAllowed(ctx, func(ctx context.Context) error { return d.mayCopy(ctx, fromUser, src.ID) })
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
	if err := d.checkWrite(filepath.Join(dirPath, "x")); err != nil {
		return nil, err // before anything is made on a disk that is away: it would lie on the empty mount point, and pass for the disk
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
// and only then does the original go to its own trash, from where it can still come back. What comes into a folder meanwhile is copied too; when
// something in it was changed, the original stays, beside the copy. Shares and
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
	made := map[string]madeOf{}
	copied, err := d.copyNode(WithHold(ctx, h), userID, userID, src, parentID, made)
	for round := 0; err == nil; round++ {
		if err = d.follows(ctx, made); err != nil {
			break
		}
		var came []cameSince
		same := true
		stays := d.trashIf(context.WithoutCancel(ctx), userID, n.ID, n.Rev, func(tx *sql.Tx) (ok bool, err error) {
			came, same, err = d.notCopied(context.WithoutCancel(ctx), tx, n.ID, made)
			return same && len(came) == 0, err
		})
		if stays == nil {
			return copied, nil
		}
		if !same || len(came) == 0 || round == catchUps {
			return copied, fmt.Errorf("copied, but the original stayed where it was: %w", stays)
		}
		err = d.copyRest(WithHold(ctx, h), userID, came, made)
	}
	if copied.ID != "" { // a folder by half; the original is untouched
		d.takeBack(ctx, userID, copied.ID, made)
	}
	return Node{}, err
}

// catchUps is how often a move goes back for what came into the folder while it was copied: a phone may be sending its photos there. After
// that the original stays.
const catchUps = 20

// cameSince is something in a folder that is not in its copy yet, and the folder of the copy it belongs in.
type cameSince struct{ id, into string }

// notCopied looks at what a folder holds now, against what was copied of it: what has come since (a folder without naming what is in it),
// and whether all that was copied is still as it was then. What was deleted meanwhile does not count: it is in the trash already.
func (d *Drive) notCopied(ctx context.Context, tx *sql.Tx, id string, made map[string]madeOf) (came []cameSince, same bool, err error) {
	type copyOf struct {
		id  string
		was int64
	}
	copies := make(map[string]copyOf, len(made))
	for c, m := range made {
		copies[m.src] = copyOf{c, m.was}
	}
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE t(id, parent_id, rev) AS (
		SELECT id, parent_id, rev FROM nodes WHERE id = ?
		UNION ALL SELECT n.id, n.parent_id, n.rev FROM nodes n JOIN t ON n.parent_id = t.id WHERE n.trashed_at IS NULL)
		SELECT id, parent_id, rev FROM t`, id)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var node, parent string
		var rev int64
		if err := rows.Scan(&node, &parent, &rev); err != nil {
			return nil, false, err
		}
		if _, ours := made[node]; ours {
			return nil, false, nil // the copy itself was moved in here: it would go to the trash with the original
		}
		if c, ok := copies[node]; ok {
			if c.was != rev {
				return nil, false, nil
			}
		} else if into, ok := copies[parent]; ok {
			came = append(came, cameSince{node, into.id})
		}
	}
	return came, true, rows.Err()
}

// copyRest copies what came into a folder since it was copied.
func (d *Drive) copyRest(ctx context.Context, userID string, came []cameSince, made map[string]madeOf) error {
	for _, c := range came {
		n, _, err := d.live(ctx, d.db, userID, c.id)
		if errors.Is(err, ErrNotFound) {
			continue // gone again
		}
		if err != nil {
			return err
		}
		if _, err := d.copyNode(ctx, userID, userID, n, c.into, made); err != nil {
			return err
		}
	}
	return nil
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
func (d *Drive) follows(ctx context.Context, made map[string]madeOf) error {
	now, fresh := d.now().UnixMilli(), slices.Sorted(maps.Keys(made))
	return d.write(ctx, func(tx *sql.Tx) (func(), error) {
		for _, id := range fresh {
			was := made[id].src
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
