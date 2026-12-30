package drive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"

	"github.com/keptbox/keptbox/server/internal/names"
)

// The vault (ADR 0017). Everything here is opaque to the server: it keeps what
// the browser sends and gives it back. Sizes are limited, nothing else is
// looked at.

const (
	MaxVaultHeader = 8 << 10
	MaxVaultMeta   = 8 << 10
)

// VaultHeader is the wrapped vault key. Revision 0 means no vault yet.
type VaultHeader struct {
	Header   *string `json:"header"`
	Revision int64   `json:"revision"`
	Began    int64   `json:"began"`    // which vault: another one begun after this was deleted has a higher number
	AppOnly  bool    `json:"app_only"` // opened only in the app: browsers get no header
}

func (d *Drive) VaultHeader(ctx context.Context, userID string) (VaultHeader, error) {
	var v VaultHeader
	err := d.db.QueryRowContext(ctx, `SELECT header, revision, began, app_only FROM vault WHERE user_id = ?`, userID).Scan(&v.Header, &v.Revision, &v.Began, &v.AppOnly)
	if errors.Is(err, sql.ErrNoRows) {
		return VaultHeader{}, nil
	}
	return v, err
}

// SetVaultAppOnly sets whether the vault opens only in the app. ErrNotFound with no vault.
func (d *Drive) SetVaultAppOnly(ctx context.Context, userID string, on bool) error {
	res, err := d.db.ExecContext(ctx, `UPDATE vault SET app_only = ? WHERE user_id = ?`, on, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetVaultHeader stores a header. Losing it would lose the vault, so it only
// replaces the revision the caller has read, and the one before stays stored.
// It returns ErrStale otherwise.
//
// The revisions of a new vault begin at the time it is made, not at 1 again.
func (d *Drive) SetVaultHeader(ctx context.Context, userID, header string, revision int64) (VaultHeader, error) {
	now := d.now().UnixMilli()
	v := VaultHeader{Header: &header, Revision: revision + 1}
	var row *sql.Row
	if revision == 0 {
		// After the last one of the vault before it, also when the clock was put back since.
		const begins = `CASE WHEN vault_last >= CAST(? AS BIGINT) THEN vault_last + 1 ELSE CAST(? AS BIGINT) END`
		row = d.db.QueryRowContext(ctx, `INSERT INTO vault (user_id, header, revision, began, updated_at)
			SELECT id, CAST(? AS TEXT), `+begins+`, `+begins+`, CAST(? AS BIGINT) FROM users WHERE id = ?
			ON CONFLICT DO NOTHING RETURNING began`, header, now, now, now, now, now, userID)
	} else {
		row = d.db.QueryRowContext(ctx, `UPDATE vault SET previous_header = header, header = ?, revision = revision + 1, updated_at = ?
			WHERE user_id = ? AND revision = ? RETURNING began`, header, now, userID, revision)
	}
	err := row.Scan(&v.Began)
	if errors.Is(err, sql.ErrNoRows) {
		return VaultHeader{}, ErrStale
	}
	if revision == 0 {
		v.Revision = v.Began
	}
	return v, err
}

// VaultItem is a file in the vault: the node's numbers and the sealed meta.
type VaultItem struct {
	ID        string `json:"id"`
	Rev       int64  `json:"rev"`
	Size      int64  `json:"size"`
	Meta      string `json:"meta"`
	CreatedAt int64  `json:"created_at"`
}

// VaultFolder is where the vault keeps its sealed files, at the top of My files.
const VaultFolder = "KeptBox Vault"

// ErrVaultFolder: the vault's folder itself is the vault's: not renamed, moved or trashed by hand
// (review D1). Starting the vault over removes it.
var ErrVaultFolder = errors.New("the vault's folder is kept by the vault")

// IsVaultFolder says whether id is the user's vault folder.
func (d *Drive) IsVaultFolder(ctx context.Context, userID, id string) (bool, error) {
	return isVaultFolder(ctx, d.db, userID, id)
}

func isVaultFolder(ctx context.Context, q querier, userID, id string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM nodes WHERE id = ? AND owner_id = ? AND kind = 'dir' AND name_key = ?
		AND parent_id = (SELECT id FROM nodes WHERE owner_id = ? AND parent_id IS NULL AND kind = 'dir')`, id, userID, names.Key(VaultFolder), userID).Scan(&n)
	return n > 0, err
}

// reservedVaultName reports whether name is the vault folder's reserved name inside a user's root.
func (d *Drive) reservedVaultName(ctx context.Context, q querier, parentID, name string) (bool, error) {
	if names.Key(name) != names.Key(VaultFolder) {
		return false, nil
	}
	var isRoot bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM nodes WHERE id = ? AND parent_id IS NULL AND kind = 'dir')`, parentID).Scan(&isRoot)
	return isRoot, err
}

// notVault leaves the vault out of a query on nodes (n is "n." or empty): its
// sealed files mean nothing outside it, and it is the app's to show. They are
// ordinary files for backups, the quota and the trash. Its folder is the one at the top of My files: another
// of that name is a folder like any other.
func notVault(n string) string {
	return ` AND ` + n + `id NOT IN (SELECT node_id FROM vault_items) AND NOT (` + n + `kind = 'dir' AND ` + n + `name_key = '` + names.Key(VaultFolder) + `' AND ` + n + `parent_id IN (SELECT id FROM nodes WHERE parent_id IS NULL AND kind = 'dir' AND trashed_at IS NULL))`
}

// notInTrashedFolder leaves out of a query on files what lies in a folder that is in the trash, however deep (n is "n." or
// empty): only the folder itself is marked, and what is in it cannot be opened until it comes back.
func notInTrashedFolder(n string) string {
	return ` AND ` + n + `parent_id NOT IN (WITH RECURSIVE away(id) AS (
		SELECT top.id FROM nodes top WHERE top.trashed_at IS NOT NULL AND top.kind = 'dir'
		UNION ALL
		SELECT sub.id FROM away CROSS JOIN nodes sub WHERE sub.parent_id = away.id AND sub.kind = 'dir' AND sub.trashed_at IS NULL
	) SELECT id FROM away)`
}

// VaultItems lists the vault's files, without what is in the trash.
func (d *Drive) VaultItems(ctx context.Context, userID string) ([]VaultItem, error) {
	rows, err := d.db.QueryContext(ctx, liveTree+`SELECT n.id, n.rev, n.size, v.meta, v.created_at
		FROM vault_items v CROSS JOIN nodes n
		WHERE n.id = v.node_id AND n.parent_id IN (SELECT id FROM t) AND n.trashed_at IS NULL ORDER BY v.created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VaultItem{}
	for rows.Next() {
		var i VaultItem
		if err := rows.Scan(&i.ID, &i.Rev, &i.Size, &i.Meta, &i.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// ErrNotInVaultFolder: only a file in the vault's folder can be one of its items. Otherwise any file
// could be hidden from My files by marking it (review F7, 2026-11-12).
var ErrNotInVaultFolder = errors.New("only a file in the vault's folder can be a vault item")

// ErrOtherVault: the vault a file was sealed for is not there any more.
var ErrOtherVault = errors.New("the vault was started over since you opened it; open it again")

// SetVaultItem stores the sealed meta of one of the user's files, which must be in the vault's folder. began is the vault it was sealed for
// (VaultHeader); 0 is a program from before there was that number.
func (d *Drive) SetVaultItem(ctx context.Context, userID, nodeID, meta string, began int64) error {
	// In one: a plain file moved out of the folder between the look and the mark would be taken for a sealed one.
	return d.inTx(ctx, func(tx *sql.Tx) error {
		n, _, err := d.live(ctx, tx, userID, nodeID)
		if err != nil {
			return err
		}
		if n.IsDir() {
			return ErrIsDir
		}
		var inFolder bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM nodes p WHERE p.id = ? AND p.kind = 'dir' AND p.name_key = ?
			AND p.parent_id = (SELECT id FROM nodes WHERE owner_id = ? AND parent_id IS NULL AND kind = 'dir'))`, n.ParentID, names.Key(VaultFolder), userID).Scan(&inFolder); err != nil {
			return err
		}
		if !inFolder {
			return ErrNotInVaultFolder
		}
		var now int64
		if err := tx.QueryRowContext(ctx, `SELECT began FROM vault WHERE user_id = ?`, userID).Scan(&now); errors.Is(err, sql.ErrNoRows) {
			return ErrOtherVault
		} else if err != nil {
			return err
		}
		if began != 0 && began != now {
			return ErrOtherVault
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO vault_items (node_id, meta, created_at) VALUES (?, ?, ?)
			ON CONFLICT (node_id) DO UPDATE SET meta = excluded.meta`, nodeID, meta, d.now().UnixMilli())
		return err
	})
}

// TrashVaultItem moves one of the user's sealed files to the trash, only while its sealed name is still the one of this SHA-256 (hex): for a
// computer that backs up into the locked vault, and has put a newer copy beside the one it sent before. The vault gives a file that it takes
// in a name of its own; from then on the file is the vault's, and stays. ErrStale then. Asked and done in one.
func (d *Drive) TrashVaultItem(ctx context.Context, userID, nodeID, sum string) error {
	n, err := d.Get(ctx, userID, nodeID)
	if err != nil {
		return err
	}
	return d.trashIf(ctx, userID, nodeID, n.Rev, func(tx *sql.Tx) (bool, error) {
		var meta string
		err := tx.QueryRowContext(ctx, `SELECT meta FROM vault_items WHERE node_id = ?`, nodeID).Scan(&meta)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil // no sealed file at all
		}
		now := sha256.Sum256([]byte(meta))
		return err == nil && hex.EncodeToString(now[:]) == sum, err
	})
}

// DeleteVault empties the vault for good and forgets its header, for someone who lost both the
// vault password and the recovery key: what was in it can never be opened again anyway. Every
// sealed file and the vault folder go through the trash and are purged at once, as deleting in
// the vault does (ADR 0017); then the header goes, and the next visit offers a new vault.
func (d *Drive) DeleteVault(ctx context.Context, userID string) error {
	var folder string
	err := d.db.QueryRowContext(ctx, `SELECT id FROM nodes WHERE owner_id = ? AND kind = 'dir' AND name_key = ? AND trashed_at IS NULL
		AND parent_id = (SELECT id FROM nodes WHERE owner_id = ? AND parent_id IS NULL AND kind = 'dir')`, userID, names.Key(VaultFolder), userID).Scan(&folder)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	// Sealed files wherever they are (one could have been moved out of the folder by hand).
	loose, err := queryStrings(ctx, d.db, `SELECT v.node_id FROM vault_items v CROSS JOIN nodes n WHERE n.id = v.node_id AND n.owner_id = ?`, userID)
	if err != nil {
		return err
	}
	for _, id := range loose {
		var rev int64
		var trashed sql.NullInt64
		if err := d.db.QueryRowContext(ctx, `SELECT rev, trashed_at FROM nodes WHERE id = ?`, id).Scan(&rev, &trashed); errors.Is(err, sql.ErrNoRows) {
			continue // gone meanwhile
		} else if err != nil {
			return err
		}
		if !trashed.Valid {
			if err := d.Trash(ctx, userID, id, rev); err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
		}
		if err := d.Purge(ctx, userID, id); err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrNotInTrash) {
			return err
		}
	}
	if folder != "" {
		if d.beforeVaultEnd != nil {
			d.beforeVaultEnd()
		}
		if err := d.endVaultFolder(ctx, userID, folder); err != nil {
			return err
		}
	}
	return d.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET vault_last = (SELECT revision FROM vault WHERE user_id = users.id)
			WHERE id = ? AND EXISTS (SELECT 1 FROM vault WHERE user_id = users.id)`, userID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM vault WHERE user_id = ?`, userID)
		return err
	})
}

// endVaultFolder takes the vault's folder away for good once nothing but sealed files is in it: a folder of that name that holds
// anything else is someone's own, and stays with what it holds. That is asked as it goes to the trash, in one with it, because the
// sealed files before it take a while, and what came in meanwhile would go for good too. Into the trash nothing comes. What was deleted for
// good already (trashed_at 0) does not count, though its rows may still be there.
func (d *Drive) endVaultFolder(ctx context.Context, userID, folder string) error {
	n, err := d.Get(ctx, userID, folder)
	if errors.Is(err, ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	err = d.trashIf(ctx, userID, folder, n.Rev, func(tx *sql.Tx) (bool, error) {
		var others bool
		err := tx.QueryRowContext(ctx, `WITH RECURSIVE sub(id) AS (
				SELECT id FROM nodes WHERE parent_id = ? AND COALESCE(trashed_at, 1) <> 0
				UNION ALL
				SELECT c.id FROM nodes c JOIN sub ON c.parent_id = sub.id WHERE COALESCE(c.trashed_at, 1) <> 0
			) SELECT EXISTS (SELECT 1 FROM sub CROSS JOIN nodes n
				WHERE n.id = sub.id AND n.kind = 'file' AND n.id NOT IN (SELECT node_id FROM vault_items))`, folder).Scan(&others)
		if err != nil || others {
			return false, err
		}
		anc, err := d.ancestors(ctx, tx, folder)
		if err != nil {
			return false, err
		}
		dir, err := d.diskPath(ctx, tx, anc)
		if err != nil {
			return false, err
		}
		others, err = d.strangers(ctx, tx, folder, dir) // put there from outside, and not known yet
		return !others, err
	})
	if errors.Is(err, ErrStale) || errors.Is(err, ErrNotFound) {
		return nil // it stays, or is gone
	} else if err != nil {
		return err
	}
	if err := d.Purge(ctx, userID, folder); err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrNotInTrash) {
		return err
	}
	return nil
}

// Sealed reports whether a node is the vault's: in its folder, or one of its items wherever it was moved
// since (they stay the vault's). Its bytes are the vault's to read and write, never a text editor's.
func (d *Drive) Sealed(ctx context.Context, userID, id string) (bool, error) {
	var items int
	if err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM vault_items WHERE node_id = ?`, id).Scan(&items); err != nil {
		return false, err
	}
	if items > 0 {
		return true, nil
	}
	return d.InVault(ctx, userID, id)
}

// InVault reports whether a node is the vault's folder or anything in it: its sealed bytes mean nothing
// outside, so they go out by the vault's own links only (K813).
func (d *Drive) InVault(ctx context.Context, userID, id string) (bool, error) {
	_, anc, err := d.live(ctx, d.db, userID, id)
	if err != nil {
		return false, err
	}
	return inVaultTree(anc), nil
}

// inVaultTree says whether a node, given with its ancestors up to its root (as live answers), is the vault's
// folder or under it.
func inVaultTree(anc []Node) bool {
	if len(anc) == 0 {
		return false
	}
	root := anc[len(anc)-1]
	for _, a := range anc[:len(anc)-1] {
		if a.IsDir() && names.Key(a.Name) == names.Key(VaultFolder) && a.ParentID != nil && *a.ParentID == root.ID {
			return true
		}
	}
	return false
}

// inVault says whether a node is a vault item or anywhere in the vault's folder.
func inVault(ctx context.Context, q querier, id string, anc []Node) (bool, error) {
	if inVaultTree(anc) {
		return true, nil
	}
	var sealed int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM vault_items WHERE node_id = ?`, id).Scan(&sealed)
	return sealed > 0, err
}
