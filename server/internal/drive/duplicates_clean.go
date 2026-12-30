package drive

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// DuplicateGroupPlan is one content the user has more than once: its size and the IDs of all its
// live copies, before loading full node rows or comparing bytes.
type DuplicateGroupPlan struct {
	Hash string
	Size int64
	IDs  []string
}

// FileProof is one file as a byte comparison read it: its node at the revision compared, and the disk file
// that was read (its identity, size and time). Only SameGroup makes one: a copy goes to the trash only while
// it and the kept file are still exactly the files compared.
type FileProof struct {
	Node Node
	fi   fs.FileInfo
}

// DuplicateTrashGroup is one group's verified extra copies to move to the trash, together with the
// copy that must stay live in the same write transaction.
type DuplicateTrashGroup struct {
	Keep  FileProof
	Items []FileProof
}

// sameDisk says whether now is still the file a proof read: the same file, size and time, and a regular file.
func sameDisk(read, now fs.FileInfo) bool {
	return read != nil && now != nil && now.Mode().IsRegular() && os.SameFile(read, now) &&
		read.Size() == now.Size() && read.ModTime().Equal(now.ModTime())
}

// maxOpenCopies bounds how many copy files are open alongside the kept copy at once during
// SameGroup. Almost every group has far fewer copies, so the kept file is read once per group.
const maxOpenCopies = 32

// duplicatePlans lists every duplicate group the user can reach (no 200 cap), sorted by wasted
// bytes descending, together with the total wasted bytes and the shown-folder map.
func (d *Drive) duplicatePlans(ctx context.Context, userID string) ([]DuplicateGroupPlan, int64, shownFolders, error) {
	shown, err := d.shownFor(ctx, userID, "", true)
	if err != nil {
		return nil, 0, nil, err
	}
	const live = ` n.owner_id = ? AND n.kind = 'file' AND n.trashed_at IS NULL AND n.content_hash IS NOT NULL`
	rows, err := d.db.QueryContext(ctx, `SELECT n.content_hash, n.size, n.id, n.parent_id FROM
		(SELECT n.content_hash, n.size FROM nodes n WHERE`+live+` GROUP BY n.content_hash, n.size HAVING count(*) > 1) same
		JOIN nodes n ON n.content_hash = same.content_hash AND n.size = same.size
		WHERE`+live+` AND n.size > 0 AND n.id NOT IN (SELECT node_id FROM vault_items)
		ORDER BY n.content_hash, n.size`, userID, userID)
	if err != nil {
		return nil, 0, nil, err
	}
	defer rows.Close()
	// The vault's folder and all under it: nothing there is anyone's duplicate (K813).
	vaultDirs, err := queryStrings(ctx, d.db, `WITH RECURSIVE v(id) AS (
		SELECT n.id FROM nodes n JOIN nodes r ON r.id = n.parent_id
			WHERE r.owner_id = ? AND r.parent_id IS NULL AND n.kind = 'dir' AND lower(n.name) = lower(?)
		UNION
		SELECT c.id FROM nodes c JOIN v ON c.parent_id = v.id WHERE c.kind = 'dir'
	) SELECT id FROM v`, userID, VaultFolder)
	if err != nil {
		return nil, 0, nil, err
	}
	inVaultDir := make(map[string]bool, len(vaultDirs))
	for _, id := range vaultDirs {
		inVaultDir[id] = true
	}
	var groups []DuplicateGroupPlan
	for rows.Next() {
		var hash, id, folder string
		var size int64
		if err := rows.Scan(&hash, &size, &id, &folder); err != nil {
			return nil, 0, nil, err
		}
		if _, ok := shown[folder]; !ok || inVaultDir[folder] {
			continue
		}
		if last := len(groups) - 1; last < 0 || groups[last].Hash != hash || groups[last].Size != size {
			groups = append(groups, DuplicateGroupPlan{Hash: hash, Size: size})
		}
		g := &groups[len(groups)-1]
		g.IDs = append(g.IDs, id)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, nil, err
	}
	groups = slices.DeleteFunc(groups, func(g DuplicateGroupPlan) bool { return len(g.IDs) < 2 })
	wasted := func(g DuplicateGroupPlan) int64 { return g.Size * int64(len(g.IDs)-1) }
	var totalWasted int64
	for _, g := range groups {
		totalWasted += wasted(g)
	}
	slices.SortStableFunc(groups, func(a, b DuplicateGroupPlan) int { return cmp.Compare(wasted(b), wasted(a)) })
	return groups, totalWasted, shown, nil
}

// AllDuplicateGroups finds every group of identical files the user can reach, most wasteful first.
func (d *Drive) AllDuplicateGroups(ctx context.Context, userID string) ([]DuplicateGroupPlan, int64, error) {
	groups, wasted, _, err := d.duplicatePlans(ctx, userID)
	return groups, wasted, err
}

// DuplicatesPage returns a slice of the user's duplicate groups (offset..offset+limit), while
// TotalGroups and WastedBytes always reflect every duplicate group.
func (d *Drive) DuplicatesPage(ctx context.Context, userID string, offset, limit int) (Duplicates, error) {
	groups, totalWasted, shown, err := d.duplicatePlans(ctx, userID)
	if err != nil {
		return Duplicates{}, err
	}
	out := Duplicates{
		Groups:      []DuplicateGroup{},
		TotalGroups: len(groups),
		WastedBytes: totalWasted,
	}
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || offset >= len(groups) {
		return out, nil
	}
	end := min(offset+limit, len(groups))
	for _, g := range groups[offset:end] {
		copies, err := d.DuplicateCopies(ctx, userID, g.IDs) // the live ones: one put in the trash meanwhile is not offered
		if err != nil {
			return Duplicates{}, err
		}
		if gone := len(g.IDs) - max(len(copies), 1); gone > 0 {
			// Gone since it was planned (rev-dupes 14, rev-dupes2 3): the totals say so too, so the page never
			// promises a group it cannot show.
			out.WastedBytes -= g.Size * int64(gone)
		}
		if len(copies) < 2 {
			out.TotalGroups--
			continue
		}
		slices.SortFunc(copies, func(a, b Node) int { return cmp.Or(cmp.Compare(a.CreatedAt, b.CreatedAt), cmp.Compare(a.ID, b.ID)) })
		one := DuplicateGroup{Size: g.Size, WastedBytes: g.Size * int64(len(copies)-1)}
		for _, n := range copies {
			one.Copies = append(one.Copies, DuplicateCopy{Node: n, Folder: shown.path(*n.ParentID)})
		}
		out.Groups = append(out.Groups, one)
	}
	return out, nil
}

// DuplicateCopies loads the live copies among ids for userID, oldest arrival first.
func (d *Drive) DuplicateCopies(ctx context.Context, userID string, ids []string) ([]Node, error) {
	nodes, err := d.nodesInOrder(ctx, ids)
	if err != nil {
		return nil, err
	}
	live := make([]Node, 0, len(nodes))
	for _, n := range nodes {
		if n.OwnerID == userID && n.TrashedAt == nil && !n.IsDir() {
			live = append(live, n)
		}
	}
	slices.SortFunc(live, func(a, b Node) int { return cmp.Or(cmp.Compare(a.CreatedAt, b.CreatedAt), cmp.Compare(a.ID, b.ID)) })
	return live, nil
}

type sameCandidate struct {
	node Node
	path string
}

// SameGroup checks every copy in copyIDs against keepID byte for byte, reading the kept file and
// each candidate copy once per group (up to maxOpenCopies open at a time). It stops promptly if
// ctx is cancelled. Matched copies are returned at their current revisions; any copy that differs
// or cannot be verified is returned in refused.
func (d *Drive) SameGroup(ctx context.Context, userID, keepID string, copyIDs []string) (group DuplicateTrashGroup, refused []TrashRefusal, err error) {
	if err := ctx.Err(); err != nil {
		return group, nil, err
	}
	seen := make(map[string]bool, len(copyIDs))
	unique := make([]string, 0, len(copyIDs))
	for _, id := range copyIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return group, nil, nil
	}
	keep, keepPath, err := d.fileAt(ctx, userID, keepID)
	if err != nil {
		if ctx.Err() != nil {
			return group, nil, ctx.Err()
		}
		for _, id := range unique {
			refused = append(refused, TrashRefusal{ID: id, Err: err})
		}
		return group, refused, nil
	}
	candidates := make([]sameCandidate, 0, len(unique))
	for _, id := range unique {
		if id == keepID {
			refused = append(refused, TrashRefusal{ID: id, Err: ErrNotSame})
			continue
		}
		other, otherPath, err := d.fileAt(ctx, userID, id)
		if err != nil {
			if ctx.Err() != nil {
				return group, nil, ctx.Err()
			}
			refused = append(refused, TrashRefusal{ID: id, Err: err})
			continue
		}
		if keep.Size != other.Size || keep.ContentHash == nil || other.ContentHash == nil || *keep.ContentHash != *other.ContentHash {
			refused = append(refused, TrashRefusal{ID: id, Err: ErrNotSame})
			continue
		}
		candidates = append(candidates, sameCandidate{node: other, path: otherPath})
	}
	group.Keep.Node = keep
	for part := range slices.Chunk(candidates, maxOpenCopies) {
		ok, keepRead, no, err := d.sameGroupBytes(ctx, keepPath, keep.Size, part)
		if err != nil {
			return DuplicateTrashGroup{}, refused, err
		}
		refused = append(refused, no...)
		if keepRead == nil {
			continue
		}
		// Every part must have read the same kept file: else none of its copies is proved.
		if group.Keep.fi != nil && !sameDisk(group.Keep.fi, keepRead) {
			for _, c := range ok {
				refused = append(refused, TrashRefusal{ID: c.Node.ID, Err: ErrNotSame})
			}
			continue
		}
		group.Keep.fi = keepRead
		group.Items = append(group.Items, ok...)
	}
	return group, refused, nil
}

// sameGroupBytes reads keepPath once and compares it chunk by chunk against every file in part.
// Only two 1 MiB buffers are allocated regardless of how many copies are checked at once. It answers the
// matched copies with what was read of each, and what was read of the kept file (nil when it could not be).
// A copy that is the kept file itself (a link to it, or through a linked folder) is never a copy.
func (d *Drive) sameGroupBytes(ctx context.Context, keepPath string, size int64, part []sameCandidate) ([]FileProof, fs.FileInfo, []TrashRefusal, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, err
	}
	var refused []TrashRefusal
	refuseAll := func(why error) {
		for _, c := range part {
			refused = append(refused, TrashRefusal{ID: c.node.ID, Err: why})
		}
	}
	fk, err := d.openRead(keepPath)
	if err != nil {
		refuseAll(err)
		return nil, nil, refused, nil
	}
	defer fk.Close()
	keepBefore, err := fk.Stat()
	if err != nil || !keepBefore.Mode().IsRegular() {
		refuseAll(ErrNotSame)
		return nil, nil, refused, nil
	}

	type openCopy struct {
		node   Node
		f      *os.File
		before fs.FileInfo
		dead   bool
	}
	var open []*openCopy
	defer func() {
		for _, c := range open {
			if c.f != nil {
				c.f.Close()
			}
		}
	}()
	for _, c := range part {
		f, err := d.openRead(c.path)
		if err != nil {
			refused = append(refused, TrashRefusal{ID: c.node.ID, Err: err})
			continue
		}
		before, err := f.Stat()
		if err != nil || !before.Mode().IsRegular() || os.SameFile(before, keepBefore) {
			f.Close()
			refused = append(refused, TrashRefusal{ID: c.node.ID, Err: ErrNotSame})
			continue
		}
		open = append(open, &openCopy{node: c.node, f: f, before: before})
	}
	if len(open) == 0 {
		return nil, nil, refused, nil
	}

	const chunk = 1 << 20
	keepBuf := make([]byte, chunk)
	copyBuf := make([]byte, chunk)
	active := len(open)
	fail := func(c *openCopy, why error) {
		c.dead = true
		active--
		c.f.Close()
		c.f = nil
		refused = append(refused, TrashRefusal{ID: c.node.ID, Err: why})
	}
	failAll := func(why error) {
		for _, c := range open {
			if !c.dead {
				fail(c, why)
			}
		}
	}

	var read int64
	for active > 0 {
		if err := ctx.Err(); err != nil {
			return nil, nil, nil, err
		}
		nk, ek := io.ReadFull(fk, keepBuf)
		endK := errors.Is(ek, io.EOF) || errors.Is(ek, io.ErrUnexpectedEOF)
		if ek != nil && !endK {
			failAll(ek)
			return nil, nil, refused, nil
		}
		read += int64(nk)
		if read > size {
			// The kept file grew on disk behind KeptBox's back.
			failAll(ErrNotSame)
			return nil, nil, refused, nil
		}
		for _, c := range open {
			if c.dead {
				continue
			}
			nc, ec := io.ReadFull(c.f, copyBuf)
			endC := errors.Is(ec, io.EOF) || errors.Is(ec, io.ErrUnexpectedEOF)
			if ec != nil && !endC {
				fail(c, ec)
				continue
			}
			if nc != nk || endC != endK || !bytes.Equal(keepBuf[:nk], copyBuf[:nc]) {
				fail(c, ErrNotSame)
				continue
			}
		}
		if endK {
			if read != size {
				// The kept file shrank on disk behind KeptBox's back.
				failAll(ErrNotSame)
				return nil, nil, refused, nil
			}
			break
		}
	}
	// What was read is what the proofs say only if no file changed while it was read.
	keepAfter, err := fk.Stat()
	if err != nil || !sameDisk(keepBefore, keepAfter) {
		failAll(ErrNotSame)
		return nil, nil, refused, nil
	}
	var matched []FileProof
	for _, c := range open {
		if c.dead {
			continue
		}
		after, err := c.f.Stat()
		if err != nil || !sameDisk(c.before, after) {
			fail(c, ErrNotSame)
			continue
		}
		matched = append(matched, FileProof{Node: c.node, fi: after})
	}
	return matched, keepAfter, refused, nil
}

// TrashDuplicateGroups moves verified extra copies to the trash while guaranteeing inside the same
// write transaction that each group's kept copy is still live on disk and is never trashed in the
// same call. That prevents both cross-group keep/remove swaps and concurrent deletes of the kept
// copy from ever removing the last copy.
func (d *Drive) TrashDuplicateGroups(ctx context.Context, userID string, groups []DuplicateTrashGroup) (trashed []Node, refused []TrashRefusal, err error) {
	type pair struct {
		keep FileProof
		item FileProof
	}
	kept := map[string]bool{}
	var pairs []pair
	for _, g := range groups {
		if g.Keep.Node.ID != "" {
			kept[g.Keep.Node.ID] = true
		}
		for _, it := range g.Items {
			pairs = append(pairs, pair{keep: g.Keep, item: it})
		}
	}
	if len(pairs) == 0 {
		return nil, nil, nil
	}

	gone := map[string]bool{}
	for part := range slices.Chunk(pairs, trashChunk) {
		var went []Node
		var said []TrashRefusal
		err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
			went, said = nil, nil
			var undo []func()
			rollback := func() {
				for i := len(undo) - 1; i >= 0; i-- {
					undo[i]()
				}
			}
			flush := map[string]bool{}
			wentIDs := map[string]bool{}
			type keepState struct {
				fi  fs.FileInfo
				err error
			}
			keepChecked := map[string]keepState{}

			// The kept file must be, inside this write, the very file compared: same revision (no upload
			// replaced it), out of the vault, and the same file on disk, unchanged.
			checkKeep := func(keep FileProof) (fs.FileInfo, error) {
				keepID := keep.Node.ID
				if k, ok := keepChecked[keepID]; ok {
					return k.fi, k.err
				}
				var now fs.FileInfo
				checkErr := func() error {
					if keepID == "" || gone[keepID] || wentIDs[keepID] {
						return ErrNotSame
					}
					kn, kanc, err := d.live(ctx, tx, userID, keepID)
					if err != nil {
						return err
					}
					if kn.IsDir() {
						return ErrNotSame
					}
					if kn.Rev != keep.Node.Rev {
						return ErrStale
					}
					if sealed, err := inVault(ctx, tx, keepID, kanc); err != nil || sealed {
						return cmp.Or(err, ErrNotFound)
					}
					kp, err := d.diskPath(ctx, tx, kanc)
					if err != nil {
						return err
					}
					if now, err = d.lstat(kp); err != nil || !sameDisk(keep.fi, now) {
						// Not the file compared anymore (or gone): never trash its copy.
						return ErrNotSame
					}
					return nil
				}()
				keepChecked[keepID] = keepState{now, checkErr}
				return now, checkErr
			}

			for _, p := range part {
				it := TrashItem{ID: p.item.Node.ID, Rev: p.item.Node.Rev}
				if it.ID == p.keep.Node.ID || kept[it.ID] {
					said = append(said, TrashRefusal{ID: it.ID, Err: ErrNotSame})
					continue
				}
				keepNow, kerr := checkKeep(p.keep)
				if kerr != nil {
					said = append(said, TrashRefusal{ID: it.ID, Err: kerr})
					continue
				}
				n, anc, err := d.live(ctx, tx, userID, it.ID)
				if err == nil && n.ParentID == nil {
					err = ErrRoot
				}
				if err == nil && n.IsDir() {
					err = ErrNotSame
				}
				if err == nil && n.Rev != it.Rev {
					err = ErrStale
				}
				if err == nil {
					if sealed, verr := inVault(ctx, tx, it.ID, anc); verr != nil || sealed {
						err = cmp.Or(verr, ErrNotFound)
					}
				}
				var from string
				if err == nil {
					from, err = d.diskPath(ctx, tx, anc)
				}
				if err == nil {
					// The copy must still be the file compared, and never the kept file under another name.
					if now, serr := d.lstat(from); serr != nil || !sameDisk(p.item.fi, now) || os.SameFile(now, keepNow) {
						err = ErrNotSame
					}
				}
				if err == nil && d.throughLink(from) {
					// Reached through a linked folder it is the same entry as a file elsewhere, maybe another
					// group's kept copy: moving it would move that one.
					err = ErrNotSame
				}
				if err == nil {
					err = d.checkWrite(from)
				}
				if err == nil && d.isDiskItself(from) {
					err = ErrDiskItself
				}
				if err != nil {
					said = append(said, TrashRefusal{ID: it.ID, Err: err})
					continue
				}
				trash, err := d.trashOf(ctx, tx, anc)
				if err != nil {
					rollback()
					return nil, err
				}
				if !flush[trash] {
					if err := d.makeTrash(trash); err != nil {
						rollback()
						return nil, err
					}
				}
				// The disk first: what it does not allow (another user's folder, made by another program) is said of
				// this one alone, with nothing changed. It took all of the part with it, up to 250.
				to, there := filepath.Join(trash, n.ID), !d.goneFromDisk(from)
				if there {
					if err := d.renameMaybeSync(from, to, false); errors.Is(err, fs.ErrPermission) {
						said = append(said, TrashRefusal{ID: it.ID, Err: err})
						continue
					} else if err != nil {
						rollback()
						return nil, err
					}
					undo = append(undo, func() { d.renameBack(to, from) })
					flush[trash] = true
				}
				n.Rev++
				if _, err := tx.ExecContext(ctx, `UPDATE nodes SET trashed_at = ?, rev = ? WHERE id = ?`, d.now().UnixMilli(), n.Rev, n.ID); err != nil {
					rollback()
					return nil, err
				}
				if err := d.logChange(ctx, tx, n, "trash"); err != nil {
					rollback()
					return nil, err
				}
				if err := d.standsIn(ctx, tx, userID, p.keep.Node.ID, n.ID); err != nil {
					rollback()
					return nil, err
				}
				if !there {
					wentIDs[n.ID] = true
					went = append(went, n)
					continue
				}
				if err := d.recordStat(ctx, tx, n.ID, to); err != nil {
					rollback()
					return nil, err
				}
				wentIDs[n.ID] = true
				went = append(went, n)
			}
			for dir := range flush {
				if f, err := os.Open(dir); err == nil {
					f.Sync()
					f.Close()
				}
			}
			return rollback, nil
		})
		if err != nil {
			return trashed, refused, err
		}
		for _, n := range went {
			gone[n.ID] = true
		}
		trashed = append(trashed, went...)
		refused = append(refused, said...)
	}
	return trashed, refused, nil
}

// standsIn puts the kept file where the copy that goes was: in its albums, as their cover, and with its heart.
// Without that, cleaning up took photos out of albums that only had the copy (2026-12-22). The copy's own places stay
// as they are, for when it is taken back out of the trash.
func (d *Drive) standsIn(ctx context.Context, tx *sql.Tx, userID, keepID, goneID string) error {
	now := d.now().UnixMilli()
	if _, err := tx.ExecContext(ctx, `UPDATE albums SET updated_at = ? WHERE id IN (SELECT album_id FROM album_items WHERE node_id = ?)
		AND EXISTS (SELECT 1 FROM nodes WHERE id = ? AND category IN ('images', 'videos'))`, now, goneID, keepID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO album_items (album_id, node_id, added_by, added_at)
		SELECT i.album_id, k.id, i.added_by, i.added_at FROM album_items i JOIN nodes k ON k.id = ?
		WHERE i.node_id = ? AND i.added_by = ? AND k.category IN ('images', 'videos') ON CONFLICT DO NOTHING`, keepID, goneID, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE albums SET cover_id = ? WHERE cover_id = ?
		AND EXISTS (SELECT 1 FROM album_items i WHERE i.album_id = albums.id AND i.node_id = ?)`, keepID, goneID, keepID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO favorites (user_id, node_id, created_at)
		SELECT user_id, ?, created_at FROM favorites WHERE node_id = ? AND user_id = ? ON CONFLICT DO NOTHING`, keepID, goneID, userID)
	return err
}

// throughLink says whether a folder on the way from the data's files folder to p is a link (or cannot be
// looked at): the file there is also somewhere else.
func (d *Drive) throughLink(p string) bool {
	root := filepath.Clean(d.filesDir)
	for dir := filepath.Dir(filepath.Clean(p)); dir != root; dir = filepath.Dir(dir) {
		if !strings.HasPrefix(dir, root+string(filepath.Separator)) {
			return true // not below the files folder: not a path this can vouch for
		}
		fi, err := os.Lstat(dir)
		if err != nil || fi.Mode()&os.ModeSymlink != 0 {
			return true
		}
	}
	return false
}
