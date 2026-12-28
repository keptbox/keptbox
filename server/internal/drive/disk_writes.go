package drive

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
)

// Writing on disks (ADR 0044): where an upload waits, who put a file there, and the limit of each
// person who writes on a disk.

// ErrDiskLimit is an upload that would take someone past their limit on a disk.
var ErrDiskLimit = errors.New("this would go past your limit on this disk")

type actorKey struct{}

// WithActor says who is acting when it is not the person whose files these are: a member of a shared
// folder, for whom the API acts as the folder's owner (ADR 0018).
func WithActor(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, actorKey{}, userID)
}

type withinKey struct{}

// WithinFolder says that what is moved, or brought back from the trash, must land inside this folder, the one shared
// with whoever asks: the way back for a file whose own folder is gone is the top of the owner's files, and
// that would be a move out of it.
func WithinFolder(ctx context.Context, rootID string) context.Context {
	return context.WithValue(ctx, withinKey{}, rootID)
}

// mayLand refuses a place outside the folder of WithinFolder; anc is the place and what is above it.
func mayLand(ctx context.Context, anc []Node) error {
	root, ok := ctx.Value(withinKey{}).(string)
	if !ok || slices.ContainsFunc(anc, func(n Node) bool { return n.ID == root }) {
		return nil
	}
	return ErrRestoreOutside
}

// actorOf is who is acting: the member set with WithActor, or else the owner.
func actorOf(ctx context.Context, owner string) string {
	if a, ok := ctx.Value(actorKey{}).(string); ok && a != "" {
		return a
	}
	return owner
}

// uploadDirFor is where an upload into the folder at dirPath waits: on a disk KeptBox writes to, that
// disk's .keptbox/uploads, so that the finished file is renamed into place and never copied.
func (d *Drive) uploadDirFor(dirPath string) string {
	if kept, ok := d.keptDirFor(dirPath); ok {
		return filepath.Join(kept, "uploads")
	}
	return d.uploadsDir
}

// uploadDirs are every place an upload may wait: the data folder's, and each disk written to.
func (d *Drive) uploadDirs() []string {
	out := []string{d.uploadsDir}
	d.disksMu.RLock()
	defer d.disksMu.RUnlock()
	for _, disks := range d.disks {
		for _, m := range disks {
			if dir := filepath.Join(m.Path, keptOnDisk, "uploads"); m.Writable && !slices.Contains(out, dir) {
				out = append(out, dir)
			}
		}
	}
	return out
}

// uploadPath finds an upload's file: where it was made, which only its folder said.
func (d *Drive) uploadPath(id string) string {
	dirs := d.uploadDirs()
	for _, dir := range dirs {
		if p := filepath.Join(dir, id); exists(p) {
			return p
		}
	}
	return filepath.Join(dirs[0], id)
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// diskTop is the node a disk shows as in its account's files.
func (d *Drive) diskTop(ctx context.Context, q querier, userID, name string) (Node, error) {
	root, err := d.root(ctx, q, userID)
	if err != nil {
		return Node{}, err
	}
	return d.sibling(ctx, q, root.ID, name)
}

// diskLimit is a person's limit on a disk: their own, else the disk's; nil for none.
func (d *Drive) diskLimit(ctx context.Context, diskID, person string) (*int64, error) {
	var own, all sql.NullInt64
	err := d.db.QueryRowContext(ctx, `SELECT a.limit_bytes, k.limit_bytes FROM disks k
		LEFT JOIN disk_access a ON a.disk_id = k.id AND a.user_id = ? WHERE k.id = ?`, person, diskID).Scan(&own, &all)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	switch {
	case own.Valid:
		return &own.Int64, nil
	case all.Valid:
		return &all.Int64, nil
	}
	return nil, nil
}

// diskUsed is what a person put on a disk through KeptBox: the files below its top that they added,
// in the trash too until it is emptied.
func (d *Drive) diskUsed(ctx context.Context, topID, person string) (int64, error) {
	var used int64
	err := d.db.QueryRowContext(ctx, `WITH RECURSIVE t(id) AS (
		SELECT ? UNION ALL SELECT n.id FROM nodes n JOIN t ON n.parent_id = t.id WHERE n.trashed_at IS NULL OR n.trashed_at <> 0
	) SELECT COALESCE(SUM(n.size), 0) FROM t CROSS JOIN nodes n WHERE n.id = t.id AND n.kind = 'file' AND n.added_by = ?`,
		topID, person).Scan(&used)
	return used, err
}

// checkDiskSpace refuses an upload to a disk that would go past the person's limit there, or past
// the disk's free room. KeptBox's quota does not count disks (ADR 0014). Call with d.mu held.
func (d *Drive) checkDiskSpace(ctx context.Context, userID, person string, m mountPoint, name string, size int64) error {
	if m.DiskID != "" {
		limit, err := d.diskLimit(ctx, m.DiskID, person)
		if err != nil {
			return err
		}
		d.sawLimit(diskLimitOf(m.DiskID, person), limit)
		if limit != nil {
			top, err := d.diskTop(ctx, d.db, userID, name)
			if err != nil {
				return err
			}
			used, err := d.diskUsed(ctx, top.ID, person)
			if err != nil {
				return err
			}
			pending, _, err := d.onTheirWay(ctx, m.Path, func(h *Hold) bool { return h.person == person && !h.scratch }, `COALESCE(started_by, user_id) = ?`, person)
			if err != nil {
				return err
			}
			if used+pending+size > *limit {
				return ErrDiskLimit
			}
		}
	}
	return d.checkFree(ctx, m.Path, m.Path, size)
}
