package drive

import (
	"context"
	"database/sql"
	"errors"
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
	AppOnly  bool    `json:"app_only"` // opened only in the app: browsers get no header
}

func (d *Drive) VaultHeader(ctx context.Context, userID string) (VaultHeader, error) {
	var v VaultHeader
	err := d.db.QueryRowContext(ctx, `SELECT header, revision, app_only FROM vault WHERE user_id = ?`, userID).Scan(&v.Header, &v.Revision, &v.AppOnly)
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
func (d *Drive) SetVaultHeader(ctx context.Context, userID, header string, revision int64) (int64, error) {
	now := d.now().UnixMilli()
	var res sql.Result
	var err error
	if revision == 0 {
		res, err = d.db.ExecContext(ctx, `INSERT INTO vault (user_id, header, revision, updated_at) VALUES (?, ?, 1, ?) ON CONFLICT DO NOTHING`, userID, header, now)
	} else {
		res, err = d.db.ExecContext(ctx, `UPDATE vault SET previous_header = header, header = ?, revision = revision + 1, updated_at = ?
			WHERE user_id = ? AND revision = ?`, header, now, userID, revision)
	}
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return 0, err
	} else if n == 0 {
		return 0, ErrStale
	}
	return revision + 1, nil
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
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM nodes WHERE id = ? AND owner_id = ? AND kind = 'dir' AND name = ?
		AND parent_id = (SELECT id FROM nodes WHERE owner_id = ? AND parent_id IS NULL AND kind = 'dir')`, id, userID, VaultFolder, userID).Scan(&n)
	return n > 0, err
}

// notVault leaves the vault out of a query on nodes (n is "n." or empty): its
// sealed files mean nothing outside it, and it is the app's to show. They are
// ordinary files for backups, the quota and the trash. Its folder is the one at the top of My files: another
// of that name is a folder like any other.
func notVault(n string) string {
	return ` AND ` + n + `id NOT IN (SELECT node_id FROM vault_items) AND NOT (` + n + `kind = 'dir' AND ` + n + `name = '` + VaultFolder + `' AND ` + n + `parent_id IN (SELECT id FROM nodes WHERE parent_id IS NULL AND kind = 'dir' AND trashed_at IS NULL))`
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

// SetVaultItem stores the sealed meta of one of the user's files, which must be in the vault's folder.
func (d *Drive) SetVaultItem(ctx context.Context, userID, nodeID, meta string) error {
	n, _, err := d.live(ctx, d.db, userID, nodeID)
	if err != nil {
		return err
	}
	if n.IsDir() {
		return ErrIsDir
	}
	var inFolder bool
	if err := d.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM nodes p WHERE p.id = ? AND p.kind = 'dir' AND p.name = ?
		AND p.parent_id = (SELECT id FROM nodes WHERE owner_id = ? AND parent_id IS NULL AND kind = 'dir'))`, n.ParentID, VaultFolder, userID).Scan(&inFolder); err != nil {
		return err
	}
	if !inFolder {
		return ErrNotInVaultFolder
	}
	_, err = d.db.ExecContext(ctx, `INSERT INTO vault_items (node_id, meta, created_at) VALUES (?, ?, ?)
		ON CONFLICT (node_id) DO UPDATE SET meta = excluded.meta`, nodeID, meta, d.now().UnixMilli())
	return err
}

// DeleteVault empties the vault for good and forgets its header, for someone who lost both the
// vault password and the recovery key: what was in it can never be opened again anyway. Every
// sealed file and the vault folder go through the trash and are purged at once, as deleting in
// the vault does (ADR 0017); then the header goes, and the next visit offers a new vault.
func (d *Drive) DeleteVault(ctx context.Context, userID string) error {
	var folder string
	err := d.db.QueryRowContext(ctx, `SELECT id FROM nodes WHERE owner_id = ? AND kind = 'dir' AND name = ? AND trashed_at IS NULL
		AND parent_id = (SELECT id FROM nodes WHERE owner_id = ? AND parent_id IS NULL AND kind = 'dir')`, userID, VaultFolder, userID).Scan(&folder)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	// Sealed files wherever they are (one could have been moved out of the folder by hand).
	loose, err := queryStrings(ctx, d.db, `SELECT v.node_id FROM vault_items v JOIN nodes n ON n.id = v.node_id WHERE n.owner_id = ?`, userID)
	if err != nil {
		return err
	}
	if folder != "" {
		loose = append(loose, folder)
	}
	for _, id := range loose {
		var rev int64
		var trashed sql.NullInt64
		if err := d.db.QueryRowContext(ctx, `SELECT rev, trashed_at FROM nodes WHERE id = ?`, id).Scan(&rev, &trashed); errors.Is(err, sql.ErrNoRows) {
			continue // went with the folder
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
	_, err = d.db.ExecContext(ctx, `DELETE FROM vault WHERE user_id = ?`, userID)
	return err
}

// InVault reports whether a node is the vault's folder or anything in it: its sealed bytes mean nothing
// outside, so they go out by the vault's own links only (K813).
func (d *Drive) InVault(ctx context.Context, userID, id string) (bool, error) {
	_, anc, err := d.live(ctx, d.db, userID, id)
	if err != nil {
		return false, err
	}
	root := anc[len(anc)-1]
	for _, a := range anc[:len(anc)-1] {
		if a.IsDir() && a.Name == VaultFolder && a.ParentID != nil && *a.ParentID == root.ID {
			return true, nil
		}
	}
	return false, nil
}
