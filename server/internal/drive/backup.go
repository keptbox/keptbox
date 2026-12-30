package drive

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"slices"

	"github.com/keptbox/keptbox/server/internal/backup"
	"github.com/keptbox/keptbox/server/internal/names"
)

// BackupSource is a user's files, as the backup engine sees them. Attached disks
// are left out: they are not in KeptBox's care (ADR 0014).
//
// folders, if any, are the top-level folders to take. Files directly in My files
// always go in: they are few, and easy to forget.
func (d *Drive) BackupSource(userID string, folders []string) backup.Source {
	return &backupSource{d: d, userID: userID, disk: map[string]string{}, only: folders}
}

type backupSource struct {
	d      *Drive
	userID string
	disk   map[string]string
	only   []string
}

func (s *backupSource) Entries(ctx context.Context) ([]backup.Entry, error) {
	d := s.d
	root, err := d.Root(ctx, s.userID)
	if err != nil {
		return nil, err
	}
	_, anc, err := d.live(ctx, d.db, s.userID, root.ID)
	if err != nil {
		return nil, err
	}
	base, err := d.diskPath(ctx, d.db, anc)
	if err != nil {
		return nil, err
	}
	var out []backup.Entry
	var walk func(dirID, rel, dir string) error
	walk = func(dirID, rel, dir string) error {
		children, err := scanNodes(d.db.QueryContext(ctx,
			`SELECT `+nodeCols+` FROM nodes WHERE parent_id = ? AND trashed_at IS NULL ORDER BY kind, name_key`, dirID))
		if err != nil {
			return err
		}
		for _, c := range children {
			p, name := filepath.Join(dir, c.Name), path.Join(rel, c.Name)
			if d.onAttachedDisk(p) {
				continue
			}
			if c.IsDir() {
				if dirID == root.ID && len(s.only) > 0 && !slices.Contains(s.only, c.ID) {
					continue
				}
				out = append(out, backup.Entry{Path: name, Dir: true, Mtime: c.Mtime})
				if err := walk(c.ID, name, p); err != nil {
					return err
				}
				continue
			}
			e := backup.Entry{Path: name, Size: c.Size, Mtime: c.Mtime}
			if c.ContentHash != nil {
				e.Hash = *c.ContentHash
			}
			s.disk[name] = p
			out = append(out, e)
		}
		return nil
	}
	if err := walk(root.ID, "", base); err != nil {
		return nil, err
	}
	return s.lockedEntries(ctx, out)
}

func (s *backupSource) Open(ctx context.Context, e backup.Entry) (io.ReadCloser, error) {
	return s.d.openRead(s.disk[e.Path])
}

// Extra holds the vault's header and sealed names: without them its files
// cannot be opened. They stay as sealed as they are here.
func (s *backupSource) Extra(ctx context.Context) (json.RawMessage, error) {
	header, err := s.d.VaultHeader(ctx, s.userID)
	if err != nil || header.Header == nil {
		return nil, err
	}
	rows, err := s.d.db.QueryContext(ctx, `SELECT n.name, v.meta FROM vault_items v CROSS JOIN nodes n WHERE n.id = v.node_id AND n.owner_id = ?`, s.userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type item struct {
		File string `json:"file"`
		Meta string `json:"meta"`
	}
	items := []item{}
	for rows.Next() {
		var i item
		if err := rows.Scan(&i.File, &i.Meta); err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"vault_header": *header.Header, "vault_items": items})
}

// RestoreFolder makes a new folder for what comes back from a backup. Nothing that exists is
// touched: bringing files back must never replace what is there now.
func (d *Drive) RestoreFolder(ctx context.Context, userID, name string) (path, shown string, err error) {
	clean, err := names.Clean(name)
	if err != nil {
		return "", "", err
	}
	// In a write's turn, as the folder goes by the person's name.
	err = d.write(ctx, func(tx *sql.Tx) (func(), error) {
		var username string
		if err := tx.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ? AND disabled_at IS NULL`, userID).Scan(&username); err != nil {
			return nil, err
		}
		shown = clean
		for i := 2; ; i++ {
			path = filepath.Join(d.filesDir, username, shown)
			if !d.exists(path) {
				return nil, d.mkdir(path)
			}
			shown = fmt.Sprintf("%s (%d)", clean, i)
		}
	})
	return path, shown, err
}

// Rescan brings what appeared in the folders into the list.
func (d *Drive) Rescan(userID string) { d.rescan(userID) }

// RoomFor says whether that many bytes more fit into a person's files: under their limit, and on the disk with its reserve kept free.
func (d *Drive) RoomFor(ctx context.Context, userID string, need int64) error {
	root, err := d.Root(ctx, userID)
	if err != nil {
		return err
	}
	h, err := d.HoldIn(ctx, userID, root.ID, need)
	h.Release()
	return err
}
