package drive

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

// Shared folders (ADR 0018). A shared folder stays where it is in its owner's
// tree. Members act inside it as if they were the owner: the API looks up the
// scope, and every node a request names must be inside it.

// SharedScope says whether userID is a member of a shared folder that holds
// nodeID, also if it is in the trash. It returns the folder and its owner.
// Nothing is shared while the folder, or one above it, is in the trash or its owner disabled. And nothing that
// went to the trash before they were in the folder, or before it came into the folder with what it was in.
func (d *Drive) SharedScope(ctx context.Context, userID, nodeID string) (ownerID, rootID string, ok bool, err error) {
	ownerID, rootID, _, ok, err = d.SharedScopeRole(ctx, userID, nodeID)
	return
}

// Rights are what a member may do in a shared folder besides looking (K712).
type Rights struct {
	Add    bool `json:"can_add"`    // new files and folders
	Change bool `json:"can_change"` // rename, move, replace, an older version back
	Delete bool `json:"can_delete"` // to the trash, and back from it
	// Root, as SharedScopeRole says it: the item is itself a folder shared with them, whichever others it is in.
	// Only its owner renames, moves or deletes it.
	Root bool `json:"-"`
}

// AllRights is what a member had before there was a choice.
var AllRights = Rights{Add: true, Change: true, Delete: true}

// SharedScopeRole is SharedScope, saying also what the member may do there. With shares of nested
// folders to one person, the scope is the outermost and the rights are what any of them allows: the
// outer one covers what is below it anyway (review S2).
func (d *Drive) SharedScopeRole(ctx context.Context, userID, nodeID string) (ownerID, rootID string, rights Rights, ok bool, err error) {
	return d.sharedScopeRole(ctx, d.db, userID, nodeID)
}

// sharedScopeRole is SharedScopeRole on q: within a transaction that one, as a second connection asked for
// meanwhile can be one nobody gives back (PostgreSQL has twenty).
func (d *Drive) sharedScopeRole(ctx context.Context, q querier, userID, nodeID string) (ownerID, rootID string, rights Rights, ok bool, err error) {
	rows, err := q.QueryContext(ctx, `WITH RECURSIVE up(id, parent_id, depth) AS (
			SELECT id, parent_id, 0 FROM nodes WHERE id = ?
			UNION ALL
			SELECT n.id, n.parent_id, up.depth + 1 FROM nodes n JOIN up ON n.id = up.parent_id
		)
		SELECT r.owner_id, r.id, s.can_add, s.can_change, s.can_delete FROM shared_folders s
		JOIN up ON up.id = s.node_id
		JOIN nodes r ON r.id = s.node_id
		JOIN users o ON o.id = r.owner_id
		WHERE s.user_id = ? AND r.trashed_at IS NULL AND o.disabled_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM up above CROSS JOIN nodes t WHERE t.id = above.id AND above.depth > up.depth AND t.trashed_at IS NOT NULL)
		AND NOT EXISTS (SELECT 1 FROM up gone CROSS JOIN nodes g WHERE g.id = gone.id AND gone.depth < up.depth AND g.trashed_at IS NOT NULL
			AND (g.trashed_at < s.created_at OR EXISTS (SELECT 1 FROM up way CROSS JOIN nodes w
				WHERE w.id = way.id AND way.depth > gone.depth AND way.depth < up.depth AND w.moved_at > g.trashed_at)))
		ORDER BY up.depth DESC`, nodeID, userID)
	if err != nil {
		return "", "", Rights{}, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var owner, root string
		var r Rights
		if err := rows.Scan(&owner, &root, &r.Add, &r.Change, &r.Delete); err != nil {
			return "", "", Rights{}, false, err
		}
		if !ok {
			ownerID, rootID, ok = owner, root, true
		}
		rights = Rights{Add: rights.Add || r.Add, Change: rights.Change || r.Change, Delete: rights.Delete || r.Delete, Root: rights.Root || root == nodeID}
	}
	return ownerID, rootID, rights, ok, rows.Err()
}

// AddMember lets memberID work in a folder of ownerID's, with these rights. For someone already in, it
// changes what they may do.
func (d *Drive) AddMember(ctx context.Context, ownerID, nodeID, memberID string, rights Rights) error {
	n, err := d.Get(ctx, ownerID, nodeID)
	if err != nil {
		return err
	}
	if !n.IsDir() {
		return ErrNotDir
	}
	if n.ParentID == nil {
		return ErrRoot
	}
	_, err = d.db.ExecContext(ctx, `INSERT INTO shared_folders (node_id, user_id, created_at, can_add, can_change, can_delete) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (node_id, user_id) DO UPDATE SET can_add = excluded.can_add, can_change = excluded.can_change, can_delete = excluded.can_delete`,
		nodeID, memberID, d.now().UnixMilli(), rights.Add, rights.Change, rights.Delete)
	return err
}

// SetInMyFiles keeps a folder shared with the user among their own files, or not (K603). Only the
// member chooses this, for themselves: an owner cannot put anything into another's My files.
func (d *Drive) SetInMyFiles(ctx context.Context, userID, nodeID string, on bool) error {
	return d.choose(ctx, userID, nodeID, `UPDATE shared_folders SET in_my_files = ? WHERE node_id = ? AND user_id = ?`, on)
}

// choose keeps what a member chose about a folder shared with them. One that is in its owner's trash is shared
// with nobody meanwhile, and answers as one that never was.
func (d *Drive) choose(ctx context.Context, userID, nodeID, update string, on bool) error {
	if _, _, ok, err := d.SharedScope(ctx, userID, nodeID); err != nil {
		return err
	} else if !ok {
		return ErrNotFound
	}
	res, err := d.db.ExecContext(ctx, update, on, nodeID, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetInPhotos shows the photos and videos of a folder shared with the user in their Photos, or not
// (K718). Theirs alone to choose.
func (d *Drive) SetInPhotos(ctx context.Context, userID, nodeID string, on bool) error {
	return d.choose(ctx, userID, nodeID, `UPDATE shared_folders SET in_photos = ? WHERE node_id = ? AND user_id = ?`, on)
}

// RemoveMember ends a membership. The caller has checked who may do that.
func (d *Drive) RemoveMember(ctx context.Context, nodeID, memberID string) error {
	res, err := d.db.ExecContext(ctx, `DELETE FROM shared_folders WHERE node_id = ? AND user_id = ?`, nodeID, memberID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Member is someone in a shared folder.
type Member struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Rights
}

// Members lists who is in a folder of ownerID's.
func (d *Drive) Members(ctx context.Context, ownerID, nodeID string) ([]Member, error) {
	if _, err := d.Get(ctx, ownerID, nodeID); err != nil {
		return nil, err
	}
	rows, err := d.db.QueryContext(ctx, `SELECT u.id, u.username, u.display_name, s.can_add, s.can_change, s.can_delete FROM shared_folders s JOIN users u ON u.id = s.user_id
		WHERE s.node_id = ? ORDER BY u.username`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Member{}
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.ID, &m.Username, &m.DisplayName, &m.Add, &m.Change, &m.Delete); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SharedFolder is a folder someone else shared with the user.
type SharedFolder struct {
	Node      Node   `json:"node"`
	SharedBy  string `json:"shared_by"`
	Rights           // what the member may do there
	InMyFiles bool   `json:"in_my_files"` // the member keeps it among their own files
	InPhotos  bool   `json:"in_photos"`   // its photos and videos show in the member's Photos (K718)
}

// notDiskShare leaves out the memberships a shared-layout disk is reached by (ADR 0044): the apps show
// those as disks, not as folders shared with someone.
func notDiskShare(n string) string {
	return `NOT EXISTS (SELECT 1 FROM disks k JOIN nodes dr ON dr.id = ` + n + `.parent_id
		WHERE k.layout = 'shared' AND k.owner_id = ` + n + `.owner_id AND dr.parent_id IS NULL AND k.name = ` + n + `.name)`
}

// SharedFolders lists the folders the user is a member of, and can reach.
func (d *Drive) SharedFolders(ctx context.Context, userID string) ([]SharedFolder, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT s.node_id, n.owner_id, o.display_name, s.can_add, s.can_change, s.can_delete, s.in_my_files, s.in_photos FROM shared_folders s
		JOIN nodes n ON n.id = s.node_id JOIN users o ON o.id = n.owner_id
		WHERE s.user_id = ? AND o.disabled_at IS NULL AND `+notDiskShare("n")+` ORDER BY n.name_key`, userID)
	if err != nil {
		return nil, err
	}
	type row struct {
		id, owner, name string
		rights          Rights
		myFiles, photos bool
	}
	var found []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.owner, &r.name, &r.rights.Add, &r.rights.Change, &r.rights.Delete, &r.myFiles, &r.photos); err != nil {
			rows.Close()
			return nil, err
		}
		found = append(found, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []SharedFolder{}
	for _, r := range found {
		n, _, err := d.live(ctx, d.db, r.owner, r.id)
		if errors.Is(err, ErrNotFound) {
			continue // in the owner's trash
		}
		if err != nil {
			return nil, err
		}
		out = append(out, SharedFolder{Node: n, SharedBy: r.name, Rights: r.rights, InMyFiles: r.myFiles, InPhotos: r.photos})
	}
	return out, nil
}

// SharedOwners lists the accounts whose folders the user works in: not those whose shared folder is in the
// trash, which is shared with nobody meanwhile.
func (d *Drive) SharedOwners(ctx context.Context, userID string) ([]string, error) {
	folders, err := d.SharedFolders(ctx, userID)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range folders {
		if !slices.Contains(out, f.Node.OwnerID) {
			out = append(out, f.Node.OwnerID)
		}
	}
	return out, nil
}

// TrashWithin lists what was deleted from a folder: the part of the owner's
// trash that everyone in the folder can bring back. For one of those, memberID, it is what SharedScope
// lets them see of it; empty, it is the owner who asks, and all.
func (d *Drive) TrashWithin(ctx context.Context, ownerID, rootID, memberID string) ([]Node, error) {
	all, err := d.ListTrash(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	out := []Node{}
	for _, n := range all {
		anc, err := d.ancestors(ctx, d.db, n.ID)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(anc[1:], func(a Node) bool { return a.ID == rootID }) {
			continue
		}
		if memberID != "" {
			if _, _, ok, err := d.SharedScope(ctx, memberID, n.ID); err != nil {
				return nil, err
			} else if !ok {
				continue
			}
		}
		out = append(out, n)
	}
	return out, nil
}

// UploadParent says where an upload in progress is going.
func (d *Drive) UploadParent(ctx context.Context, id string) (string, error) {
	var parent string
	err := d.db.QueryRowContext(ctx, `SELECT parent_id FROM upload_sessions WHERE id = ?`, id).Scan(&parent)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return parent, err
}

// MyShare is a folder of mine that people are in, and who (K715).
type MyShare struct {
	Node    Node     `json:"node"`
	Members []Member `json:"members"`
}

// SharedByMe lists ownerID's folders that have members, live ones only, by name.
func (d *Drive) SharedByMe(ctx context.Context, ownerID string) ([]MyShare, error) {
	ids, err := queryStrings(ctx, d.db, `SELECT s.node_id FROM shared_folders s CROSS JOIN nodes n
		WHERE n.id = s.node_id AND n.owner_id = ? AND `+notDiskShare("n")+` GROUP BY s.node_id, n.name_key ORDER BY n.name_key`, ownerID)
	if err != nil {
		return nil, err
	}
	out := []MyShare{}
	for _, id := range ids {
		n, _, err := d.live(ctx, d.db, ownerID, id)
		if errors.Is(err, ErrNotFound) {
			continue // in the trash: nobody reaches it now
		}
		if err != nil {
			return nil, err
		}
		members, err := d.Members(ctx, ownerID, id)
		if err != nil {
			return nil, err
		}
		out = append(out, MyShare{Node: n, Members: members})
	}
	return out, nil
}
