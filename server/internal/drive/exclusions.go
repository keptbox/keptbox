package drive

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/keptbox/keptbox/server/internal/names"
)

// ErrUnknownCategory: a kind of file there is no list of.
var ErrUnknownCategory = errors.New("unknown kind of file")

// CategoryMedia is the Photos page's one list (K1704): All, Photos, Videos, the map and On this day. A folder
// left out of it is left out of both images and videos; read, it is a folder left out of either.
const CategoryMedia = "media"

// TypeExclusions lists the folders left out of a kind's list (Audio without the voice recordings,
// say), those still there and not in the trash.
// A folder inside a folder or disk shared with the user is theirs to leave out too (2026-11-24): their
// own lists only, never the owner's.
func (d *Drive) TypeExclusions(ctx context.Context, userID, category string) ([]Node, error) {
	return d.typeFolders(ctx, excludedList, userID, category)
}

// TypeInclusions lists the folders a kind's list is kept to (2026-12-05): with any, the list shows only
// what is inside them, less what is left out. None: the whole tree.
func (d *Drive) TypeInclusions(ctx context.Context, userID, category string) ([]Node, error) {
	return d.typeFolders(ctx, includedList, userID, category)
}

// The two lists of folders a person keeps for a kind: the table each is in, never from a request.
const (
	excludedList = "type_exclusions"
	includedList = "type_inclusions"
)

// listKinds is the kinds a list of category is kept for: Photos' one list is both images and videos.
func listKinds(category string) ([]string, error) {
	if category == CategoryMedia {
		return []string{CategoryImages, CategoryVideos}, nil // one list for the Photos page (K1704)
	}
	if !slices.Contains(Categories, category) {
		return nil, ErrUnknownCategory
	}
	return []string{category}, nil
}

func (d *Drive) typeFolders(ctx context.Context, table, userID, category string) ([]Node, error) {
	kinds, err := listKinds(category)
	if err != nil {
		return nil, err
	}
	args := []any{userID}
	for _, k := range kinds {
		args = append(args, k)
	}
	marks := "?" + strings.Repeat(", ?", len(kinds)-1)
	listed, err := scanNodes(d.db.QueryContext(ctx, `SELECT `+prefixed("n.", nodeCols)+` FROM nodes n
		WHERE n.id IN (SELECT folder_id FROM `+table+` WHERE user_id = ? AND category IN (`+marks+`)) AND n.kind = 'dir'`+notVault("n.")+`
		ORDER BY n.name_key`, args...))
	if err != nil {
		return nil, err
	}
	out := []Node{}
	for _, n := range listed {
		if d.reaches(ctx, userID, n.ID) {
			out = append(out, n)
		}
	}
	return out, nil
}

// reaches reports whether a folder is alive and the user's: their own, or inside a folder shared with
// them (a shared disk among those).
func (d *Drive) reaches(ctx context.Context, userID, id string) bool {
	if _, _, err := d.live(ctx, d.db, userID, id); err == nil {
		return true
	}
	owner, _, _, ok, err := d.SharedScopeRole(ctx, userID, id)
	if err != nil || !ok {
		return false
	}
	_, _, err = d.live(ctx, d.db, owner, id)
	return err == nil
}

// WithinDisk says, of these folders, which disk each is on: folder ID → the disk's folder ID, as Disks
// lists it. Those on no disk of the user's are not in it.
func (d *Drive) WithinDisk(ctx context.Context, userID string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	disks, err := d.Disks(ctx, userID)
	if err != nil || len(disks) == 0 {
		return out, err
	}
	tops := map[string]bool{}
	for _, k := range disks {
		tops[k.NodeID] = true
	}
	for _, id := range ids {
		anc, err := d.ancestors(ctx, d.db, id)
		if err != nil {
			continue
		}
		for _, a := range anc {
			if tops[a.ID] {
				out[id] = a.ID
				break
			}
		}
	}
	return out, nil
}

// SetTypeExclusions replaces the folders left out of a kind's list. Each must be one of the user's own
// folders, alive: another's, a file or the vault's are refused, and nothing changes then.
func (d *Drive) SetTypeExclusions(ctx context.Context, userID, category string, folderIDs []string) ([]Node, error) {
	return d.setTypeFolders(ctx, excludedList, userID, category, folderIDs)
}

// SetTypeInclusions replaces the folders a kind's list is kept to, as SetTypeExclusions; none puts the
// whole tree back.
func (d *Drive) SetTypeInclusions(ctx context.Context, userID, category string, folderIDs []string) ([]Node, error) {
	return d.setTypeFolders(ctx, includedList, userID, category, folderIDs)
}

func (d *Drive) setTypeFolders(ctx context.Context, table, userID, category string, folderIDs []string) ([]Node, error) {
	kinds, err := listKinds(category)
	if err != nil {
		return nil, err
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, id := range folderIDs {
		n, _, err := d.live(ctx, tx, userID, id)
		if errors.Is(err, ErrNotFound) {
			// One inside a folder or disk shared with them: their own lists only (2026-11-24).
			if owner, _, _, ok, e := d.sharedScopeRole(ctx, tx, userID, id); e == nil && ok {
				n, _, err = d.live(ctx, tx, owner, id)
			}
		}
		if err != nil {
			return nil, err
		}
		if !n.IsDir() {
			return nil, ErrNotDir
		}
		if vault, err := isVaultFolder(ctx, tx, n.OwnerID, id); err != nil {
			return nil, err
		} else if vault {
			return nil, ErrNotFound
		}
	}
	for _, kind := range kinds {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE user_id = ? AND category = ?`, userID, kind); err != nil {
			return nil, err
		}
		for _, id := range folderIDs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO `+table+` (user_id, category, folder_id) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, userID, kind, id); err != nil {
				return nil, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.typeFolders(ctx, table, userID, category)
}

// ShownFolders are the folders a kind's list has something from now: the highest ones, just below the user's own top
// folder (a disk's is one of them), and the top folder first when files lie in no folder. "Only these" begins with them,
// so that choosing it takes nothing away (the owner, 2026-12-24).
func (d *Drive) ShownFolders(ctx context.Context, userID, category string) ([]Node, error) {
	kinds, err := listKinds(category)
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, kind := range kinds {
		shown, err := d.shownFor(ctx, userID, kind, false)
		if err != nil {
			return nil, err
		}
		where, args := BrowseQuery{Category: kind}.where(userID, kind)
		rows, err := d.db.QueryContext(ctx, `SELECT DISTINCT n.parent_id FROM nodes n`+where, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			f, ok := shown[id]
			for up := 0; ok && f.parent != "" && up < 4096; up++ {
				over, there := shown[f.parent]
				if !there || over.parent == "" {
					break
				}
				id, f = f.parent, over
			}
			if ok && f.owner == userID {
				found[id] = true
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
	}
	out := []Node{}
	for id := range found {
		n, err := d.Get(ctx, userID, id)
		if errors.Is(err, ErrNotFound) {
			continue // gone meanwhile
		}
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	below := func(n Node) int {
		if n.ParentID == nil {
			return 0
		}
		return 1
	}
	slices.SortFunc(out, func(a, b Node) int {
		return cmp.Or(cmp.Compare(below(a), below(b)), cmp.Compare(names.Key(a.Name), names.Key(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// The trees below are of folders only (ADR 0052): a file shows when its parent is in t and it is not in the
// trash itself. They walk with a flag, inn: whether the walk is inside a folder the person keeps the list to
// (type_inclusions). With none such for the kind, everything is in from the top. A folder kept to that is
// not on the walk (another's, no longer shared) adds nothing: the flag only ever narrows the walk, so that
// keeping to a folder can never show more than the whole tree would. The user's own top folder kept to is 2: the
// files directly in it, not every folder below it, which would be the whole tree again (2026-12-24).

// treeWithShared is treeFor for Photos and Videos: also the folders shared with the user that they chose
// to see there (K718), each node once. Only the user's own lists count, one member's choice is not the
// others'. A shared folder switched on is in whole, as its own switch says (it is not the person's tree to
// keep to). It takes the user's ID and the category: treeArgs.
func treeWithShared() string {
	return `WITH RECURSIVE w(id, inn) AS (
	SELECT r.id, CASE WHEN r.id IN (SELECT folder_id FROM type_inclusions WHERE user_id = ? AND category = ?) THEN 2
		WHEN EXISTS (SELECT 1 FROM type_inclusions WHERE user_id = ? AND category = ?) THEN 0 ELSE 1 END
		FROM nodes r WHERE owner_id = ? AND parent_id IS NULL
	UNION
	SELECT s.node_id, 1 FROM shared_folders s JOIN nodes r ON r.id = s.node_id JOIN users o ON o.id = r.owner_id
		WHERE s.user_id = ? AND s.in_photos = 1 AND r.trashed_at IS NULL AND o.disabled_at IS NULL
		AND NOT EXISTS (WITH RECURSIVE above(id) AS (SELECT r.parent_id UNION ALL SELECT n.parent_id FROM nodes n JOIN above ON n.id = above.id)
			SELECT 1 FROM nodes x JOIN above ON x.id = above.id WHERE x.trashed_at IS NOT NULL)
	UNION
	SELECT n.id, CASE WHEN w.inn = 1 OR n.id IN (SELECT folder_id FROM type_inclusions WHERE user_id = ? AND category = ?) THEN 1 ELSE 0 END
		FROM nodes n JOIN w ON n.parent_id = w.id WHERE n.kind = 'dir' AND n.trashed_at IS NULL
		AND n.id NOT IN (SELECT folder_id FROM type_exclusions WHERE user_id = ? AND category = ?)
), t(id) AS (SELECT DISTINCT id FROM w WHERE inn > 0)
`
}

// sharedTreeArgs are treeWithShared's.
func sharedTreeArgs(userID, category string) []any {
	return []any{userID, category, userID, category, userID, userID, userID, category, userID, category}
}

// treeFor walks the user's live tree, kept to the folders the kind's list is kept to and without those left
// out of it. It takes treeArgs.
func treeFor(category string) string {
	if category == "" {
		return liveTree
	}
	return `WITH RECURSIVE w(id, inn) AS (
	SELECT r.id, CASE WHEN r.id IN (SELECT folder_id FROM type_inclusions i WHERE i.user_id = ? AND i.category = ?) THEN 2
		WHEN EXISTS (SELECT 1 FROM type_inclusions i WHERE i.user_id = ? AND i.category = ?) THEN 0 ELSE 1 END
		FROM nodes r WHERE owner_id = ? AND parent_id IS NULL
	UNION ALL
	SELECT n.id, CASE WHEN w.inn = 1 OR n.id IN (SELECT folder_id FROM type_inclusions i WHERE i.category = ? AND i.user_id = n.owner_id) THEN 1 ELSE 0 END
		FROM nodes n JOIN w ON n.parent_id = w.id WHERE n.kind = 'dir' AND n.trashed_at IS NULL
		AND n.id NOT IN (SELECT folder_id FROM type_exclusions x WHERE x.category = ? AND x.user_id = n.owner_id)
), t(id) AS (SELECT id FROM w WHERE inn > 0)
`
}

// treeArgs are treeFor's.
func treeArgs(userID, category string) []any {
	if category == "" {
		return []any{userID}
	}
	return []any{userID, category, userID, category, userID, category, category}
}

// mediaTree walks the user's live tree as Photos shows it: kept to the folders Photos is kept to, without
// those left out of it nor the vault's folder; the map and On this day show the same (K1704). It takes the
// user's ID.
var mediaTree = `WITH RECURSIVE w(id, inn) AS (
	SELECT r.id, CASE WHEN r.id IN (SELECT folder_id FROM type_inclusions i WHERE i.user_id = r.owner_id AND i.category IN ('images', 'videos')) THEN 2
		WHEN EXISTS (SELECT 1 FROM type_inclusions i WHERE i.user_id = r.owner_id AND i.category IN ('images', 'videos')) THEN 0 ELSE 1 END
		FROM nodes r WHERE r.owner_id = ? AND r.parent_id IS NULL
	UNION ALL
	SELECT n.id, CASE WHEN w.inn = 1 OR n.id IN (SELECT folder_id FROM type_inclusions i WHERE i.category IN ('images', 'videos') AND i.user_id = n.owner_id) THEN 1 ELSE 0 END
		FROM nodes n JOIN w ON n.parent_id = w.id WHERE n.kind = 'dir' AND n.trashed_at IS NULL
		AND n.id NOT IN (SELECT folder_id FROM type_exclusions x WHERE x.category IN ('images', 'videos') AND x.user_id = n.owner_id)` + notVault("n.") + `
), t(id) AS (SELECT id FROM w WHERE inn > 0)
`

// leftOut is the folders Photos does not show of a user's (K1726): those under the folders they left out of
// it, and, once they keep it to some folders, all not under those. Albums and people leave it out
// too, as the map and On this day do (mediaTree). It starts a query and takes the user's ID three times;
// outOfPhotos says whether a node is left out. Folders in the trash are left out with all that is in them.
// The vault's folders (each user's, at the top of My files) are always left out (K813).
var leftOut = `WITH RECURSIVE left_out(id) AS (
	SELECT folder_id FROM type_exclusions WHERE user_id = ? AND category IN ('images', 'videos')
	UNION
	SELECT top.id FROM nodes top WHERE top.owner_id = ? AND top.trashed_at IS NOT NULL AND top.kind = 'dir'
	UNION
	SELECT v.id FROM nodes v JOIN nodes r ON r.id = v.parent_id
		WHERE r.parent_id IS NULL AND r.kind = 'dir' AND v.kind = 'dir' AND v.name_key = '` + names.Key(VaultFolder) + `'
	UNION
	SELECT n.id FROM nodes n JOIN left_out l ON n.parent_id = l.id WHERE n.kind = 'dir'
), kept_to(id) AS (
	SELECT folder_id FROM type_inclusions WHERE user_id = ? AND category IN ('images', 'videos')
	UNION
	SELECT n.id FROM nodes n JOIN kept_to k ON n.parent_id = k.id JOIN nodes p ON p.id = k.id WHERE n.kind = 'dir' AND p.parent_id IS NOT NULL
)
`

// outOfPhotos is the condition, after leftOut, that what is in the folder col names is not on Photos.
func outOfPhotos(col string) string {
	return `(` + col + ` IN (SELECT id FROM left_out) OR (EXISTS (SELECT 1 FROM kept_to) AND ` + col + ` NOT IN (SELECT id FROM kept_to)))`
}
