package drive

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Attached disks (ADR 0014, ADR 0044): a folder elsewhere on the server, for example
// /mnt/d/Photos, shown as a top-level folder of one user. To everything else
// it looks like a path below files/<username>/; inUserRoot alone knows the
// difference. A disk is read-only unless it was attached in the web app for
// someone who writes there (ADR 0044). One that may be written keeps KeptBox's
// own folder, .keptbox, at its root: the uploads on their way and the trash,
// so that nothing on it has to be copied to another disk to be renamed.

// ErrReadOnlyDisk is returned for any change to something on a disk that is not written to.
var ErrReadOnlyDisk = errors.New("this folder is on a read-only disk")

// ErrDiskAway is returned for a change to a disk that is not there now: unplugged, or not mounted.
var ErrDiskAway = errors.New("this disk is not connected now")

// keptOnDisk is KeptBox's own folder at the root of a disk it writes to. The scanner and the
// listings pass over it.
const keptOnDisk = ".keptbox"

// onDiskAway is what is said of a file on such a disk: nothing can be had of it now, as of one that is gone, but it is not gone.
type onDiskAway struct{}

func (onDiskAway) Error() string { return ErrDiskAway.Error() }

func (onDiskAway) Is(target error) bool { return target == ErrDiskAway || target == ErrNotFound }

// diskMark is a file in keptOnDisk that says: this empty folder is the disk itself. It is written once,
// when an empty folder is attached that is surely there (ADR 0054), or when the first thing on a disk goes to
// its trash. An unmounted disk takes it along.
const diskMark = "disk"

// mountPoint is one account's view of a disk: where it is, and whether they write there.
type mountPoint struct {
	Path     string
	Writable bool
	DiskID   string // the disk in the web app's list; "" for one from the server's settings
	Root     string // the disk itself, when Path is a person's folder on it (ADR 0044); else ""
}

// ready reports whether the disk is there now. A person's own folder on a disk may well be empty; the
// disk it is on may not, so that is what tells whether it is mounted.
func (m mountPoint) ready() bool {
	if !m.isPart() {
		return diskReady(m.Path)
	}
	fi, err := os.Stat(m.Path)
	return err == nil && fi.IsDir() && diskReady(m.Root)
}

// isPart says whether it is a folder on the disk, which an empty mount point has not got.
func (m mountPoint) isPart() bool { return m.Root != "" && m.Root != m.Path }

// attached returns where a disk of this user with this name is. A real folder
// of the same name wins: attaching a disk must not hide anyone's files.
func (d *Drive) attached(user, name string) (string, bool) {
	m, ok := d.mountOf(user, name)
	return m.Path, ok
}

func (d *Drive) mountOf(user, name string) (mountPoint, bool) {
	m, ok := d.disksOf(user)[name]
	if !ok {
		return mountPoint{}, false
	}
	if _, err := os.Lstat(filepath.Join(d.filesDir, user, name)); err == nil {
		return mountPoint{}, false
	}
	return m, true
}

// diskAt returns the disk a path below files/ is on, if it is on one.
func (d *Drive) diskAt(p string) (mountPoint, bool) {
	if d.noDisks() {
		return mountPoint{}, false
	}
	r, err := filepath.Rel(d.filesDir, p)
	if err != nil {
		return mountPoint{}, false
	}
	parts := strings.Split(r, string(filepath.Separator))
	if len(parts) < 2 || parts[0] == ".." {
		return mountPoint{}, false
	}
	return d.mountOf(parts[0], parts[1])
}

// keptDirFor is where KeptBox keeps its own things for a path: the uploads on their way and the trash.
// On a disk it writes to, that is the disk's .keptbox, so that moving there is a rename on one file
// system; everywhere else the data folder's .kept.
func (d *Drive) keptDirFor(p string) (string, bool) {
	if m, ok := d.diskAt(p); ok && m.Writable {
		return filepath.Join(m.Path, keptOnDisk), true
	}
	return "", false
}

// ErrDiskItself is a change to the folder a disk shows as: it is the disk, not a folder of the account.
var ErrDiskItself = errors.New("a disk is taken away by whoever runs the server, not renamed, moved or deleted")

// isDiskItself reports whether p is the folder a disk shows as.
func (d *Drive) isDiskItself(p string) bool {
	if _, ok := d.diskAt(p); !ok {
		return false
	}
	r, err := filepath.Rel(d.filesDir, p)
	return err == nil && strings.Count(r, string(filepath.Separator)) == 1
}

// checkWrite says whether something may change at p: not on a disk that is read, nor one that is away.
func (d *Drive) checkWrite(p string) error {
	m, ok := d.diskAt(p)
	if !ok {
		return nil
	}
	if !m.Writable {
		return ErrReadOnlyDisk
	}
	if !m.ready() {
		return ErrDiskAway
	}
	if d.holdsData(p) {
		return ErrKeptBoxOwn
	}
	return nil
}

// disksOf returns the user's disks. The map is never changed once it is in use, only replaced.
func (d *Drive) disksOf(user string) map[string]mountPoint {
	d.disksMu.RLock()
	defer d.disksMu.RUnlock()
	return d.disks[user]
}

func (d *Drive) noDisks() bool {
	d.disksMu.RLock()
	defer d.disksMu.RUnlock()
	return len(d.disks) == 0
}

// OnDisk reports whether a path as a user sees it, like /Photos/a.jpg, is on one
// of their attached disks.
func (d *Drive) OnDisk(username, p string) bool {
	first, _, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
	_, ok := d.attached(username, first)
	return ok
}

// DiskRefuses says why nothing may change at a path as a user sees it (/Photos/a.jpg), or nil: a
// disk they only read, or one that is away. For WebDAV, which must refuse before the body is sent.
func (d *Drive) DiskRefuses(ctx context.Context, userID, username, p string) error {
	first, _, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
	if first == "" {
		return nil
	}
	if n, err := d.ResolvePath(ctx, userID, first); err == nil {
		first = n.Name // in capitals or not, it is the same disk
	}
	return d.checkWrite(filepath.Join(d.filesDir, username, first))
}

// onAttachedDisk reports whether p is on an attached disk.
func (d *Drive) onAttachedDisk(p string) bool {
	_, ok := d.diskAt(p)
	return ok
}

// diskReady reports whether a disk can be trusted to show what is on it. An
// unmounted disk leaves an empty folder, or none: that must never look like
// all its files having been deleted.
func diskReady(path string) bool {
	root, err := os.OpenRoot(path)
	if err != nil {
		return false
	}
	defer root.Close()
	return isDisk(root.FS())
}

// makeEachFolder makes the folder of a person on a disk where each has their own, on the disk itself or not at all.
func makeEachFolder(disk, username string) error {
	root, err := os.OpenRoot(disk)
	if err != nil {
		return ErrDiskAway
	}
	defer root.Close()
	if !isDisk(root.FS()) {
		return ErrDiskAway
	}
	return noWrite(root.MkdirAll(filepath.Join(eachFolder, username), 0o750))
}

// isDisk is the same of a folder that is open.
func isDisk(top fs.FS) bool {
	// The mark first: every way to a file on a disk comes by here, and most disks have it.
	if fi, err := fs.Lstat(top, path.Join(keptOnDisk, diskMark)); err == nil && fi.Mode().IsRegular() {
		return true
	}
	dir, err := top.Open(".")
	if err != nil {
		return false
	}
	defer dir.Close()
	// KeptBox's own folder does not count: on an empty mount point it would make a disk that is away
	// look as if it were there (ADR 0044).
	list, ok := dir.(fs.ReadDirFile)
	if !ok {
		return false
	}
	names, err := list.ReadDir(2)
	if err != nil {
		return false
	}
	if slices.ContainsFunc(names, func(n fs.DirEntry) bool { return n.Name() != keptOnDisk }) {
		return true
	}
	// Something in the trash there: this is the disk, with everything on it deleted (by a version that left no mark then). An upload on its
	// way says nothing: older versions could leave one on the mount point of a disk that went in that very moment (ADR 0132).
	in, err := fs.ReadDir(top, path.Join(keptOnDisk, "trash"))
	return err == nil && len(in) > 0
}

// makeTrash makes the folder things wait in before they are deleted. On a disk it also leaves the mark that
// says the disk is there: everything on it may go to the trash, and then nothing else would say so.
func (d *Drive) makeTrash(trash string) error {
	if err := d.mkdirAll(trash); err != nil {
		return err
	}
	if trash == d.trashDir {
		return nil
	}
	f, err := d.create(filepath.Join(filepath.Dir(trash), diskMark))
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(diskMarkText)
	return errors.Join(err, f.Close())
}

const diskMarkText = "KeptBox: this folder is attached as a disk.\n"

// MarkDisk writes the mark of an empty folder that is the disk itself. Where the server may not write
// there is none, and the folder counts as away until something is in it.
func (d *Drive) MarkDisk(path string) error {
	dir := filepath.Join(path, keptOnDisk)
	if err := os.Mkdir(dir, 0o750); err != nil && !errors.Is(err, os.ErrExist) {
		return noWrite(err)
	}
	return os.WriteFile(filepath.Join(dir, diskMark), []byte(diskMarkText), 0o640)
}

// systemDisk is a variable so tests can have one.
var systemDisk = "/"

// markIfThere marks an empty folder that was chosen, if it cannot be the empty mount point of a disk that
// is away: it is in the home folder, or on another disk than the system.
func (d *Drive) markIfThere(real string) {
	names, err := os.ReadDir(real)
	if err != nil || len(names) > 0 || (!d.inHome(real) && sameDevice(real, systemDisk)) {
		return
	}
	if err := d.MarkDisk(real); err != nil {
		d.log.Warn("an empty folder attached as a disk cannot be marked", "err", err)
	}
}

// attachedBytes is what the user's attached disks hold: it is not in KeptBox's
// storage, so it does not count towards the quota.
func (d *Drive) attachedBytes(ctx context.Context, userID string) (int64, error) {
	if d.noDisks() {
		return 0, nil
	}
	var username string
	if err := d.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, userID).Scan(&username); err != nil {
		return 0, err
	}
	disks := d.disksOf(username)
	if len(disks) == 0 {
		return 0, nil
	}
	args := []any{userID}
	marks := make([]string, 0, len(disks))
	for name := range disks {
		args = append(args, name)
		marks = append(marks, "?")
	}
	var total int64
	err := d.db.QueryRowContext(ctx, fmt.Sprintf(`WITH RECURSIVE t(id) AS (
		SELECT n.id FROM nodes n JOIN nodes r ON n.parent_id = r.id
		WHERE r.owner_id = ? AND r.parent_id IS NULL AND n.name IN (%s)
		UNION ALL
		SELECT n.id FROM nodes n JOIN t ON n.parent_id = t.id
	) SELECT COALESCE(SUM(n.size), 0) FROM t CROSS JOIN nodes n WHERE n.id = t.id AND n.kind = 'file'`, strings.Join(marks, ", ")), args...).Scan(&total)
	return total, err
}

// notOnDisk is what to add to a query over "n" to leave out what is on the user's attached disks: they
// are read-only, so nothing on them can be cleaned up, and they are not to be suggested.
func (d *Drive) notOnDisk(ctx context.Context, userID string) (string, []any, error) {
	if d.noDisks() {
		return "", nil, nil
	}
	var username string
	if err := d.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, userID).Scan(&username); err != nil {
		return "", nil, err
	}
	disks := d.disksOf(username)
	if len(disks) == 0 {
		return "", nil, nil
	}
	args := []any{userID}
	marks := make([]string, 0, len(disks))
	for name := range disks {
		args = append(args, name)
		marks = append(marks, "?")
	}
	return fmt.Sprintf(` AND n.id NOT IN (WITH RECURSIVE a(id) AS (
		SELECT c.id FROM nodes c JOIN nodes r ON c.parent_id = r.id
		WHERE r.owner_id = ? AND r.parent_id IS NULL AND c.name IN (%s)
		UNION ALL
		SELECT k.id FROM nodes k JOIN a ON k.parent_id = a.id
	) SELECT id FROM a)`, strings.Join(marks, ", ")), args, nil
}

// DiskInfo is a disk as someone who reaches it sees it: one of their own files' top folders, or a disk
// whose owner let them in (ADR 0044). NodeID is the folder it shows as; for one they were let into, it
// is inside its owner's files, and they reach it as a member.
type DiskInfo struct {
	NodeID string `json:"node_id"`
	Name   string `json:"name"`
	Online bool   `json:"online"`
	Free   int64  `json:"free"`
	Total  int64  `json:"total"`
	Write  bool   `json:"write"`           // they may put files there
	Limit  *int64 `json:"limit,omitempty"` // what they may put there through KeptBox; none if absent
	Used   int64  `json:"used"`            // what they put there through KeptBox
	Owner  string `json:"owner,omitempty"` // whose files it is in, when not theirs
	Backup bool   `json:"backup"`          // always false: a disk is not in KeptBox's nightly backup
	Photos bool   `json:"photos"`          // its photos show in this person's Photos (their own choice)
	// Indexing is what its first listing has found so far, while it goes on (K1777).
	Indexing *int64 `json:"indexing,omitempty"`
}

// Disks lists the disks someone reaches: their own that the scanner has picked up, and the shared
// disks they were let into.
func (d *Drive) Disks(ctx context.Context, userID string) ([]DiskInfo, error) {
	out := []DiskInfo{}
	if d.noDisks() {
		return out, nil
	}
	var username string
	if err := d.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, userID).Scan(&username); err != nil {
		return nil, err
	}
	root, err := d.Root(ctx, userID)
	if err != nil {
		return nil, err
	}
	for name := range d.disksOf(username) {
		m, ok := d.mountOf(username, name)
		if !ok {
			continue
		}
		n, err := d.sibling(ctx, d.db, root.ID, name)
		if err != nil {
			continue // not scanned yet
		}
		info := DiskInfo{NodeID: n.ID, Name: name, Online: m.ready(), Write: m.Writable}
		d.fillDisk(ctx, &info, m, userID, n.ID)
		out = append(out, info)
	}
	// Shared-layout disks of others that this person may reach.
	rows, err := d.db.QueryContext(ctx, `SELECT k.name, k.owner_id, u.username, a.can_write FROM disk_access a
		JOIN disks k ON k.id = a.disk_id JOIN users u ON u.id = k.owner_id
		WHERE a.user_id = ? AND k.layout = 'shared' AND k.owner_id <> ? AND u.disabled_at IS NULL`, userID, userID)
	if err != nil {
		return nil, err
	}
	type theirs struct {
		name, ownerID, owner string
		write                bool
	}
	var others []theirs
	for rows.Next() {
		var t theirs
		if err := rows.Scan(&t.name, &t.ownerID, &t.owner, &t.write); err != nil {
			rows.Close()
			return nil, err
		}
		others = append(others, t)
	}
	rows.Close()
	for _, t := range others {
		m, ok := d.mountOf(t.owner, t.name)
		if !ok {
			continue
		}
		n, err := d.diskTop(ctx, d.db, t.ownerID, t.name)
		if err != nil {
			continue
		}
		if _, _, ok, err := d.SharedScope(ctx, userID, n.ID); err != nil || !ok {
			continue // not let in yet: the owner's next scan does it
		}
		info := DiskInfo{NodeID: n.ID, Name: t.name, Online: m.ready(), Write: t.write, Owner: t.owner}
		d.fillDisk(ctx, &info, m, userID, n.ID)
		out = append(out, info)
	}
	slices.SortFunc(out, func(a, b DiskInfo) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (d *Drive) fillDisk(ctx context.Context, info *DiskInfo, m mountPoint, userID, topID string) {
	info.Indexing = d.indexed(m.Path)
	// In Photos: one's own disk unless left out of Photos; another's when switched on as a member.
	if info.Owner == "" {
		var out int
		d.db.QueryRowContext(ctx, `SELECT count(*) FROM type_exclusions WHERE user_id = ? AND folder_id = ? AND category IN ('images', 'videos')`, userID, topID).Scan(&out)
		info.Photos = out == 0
	} else {
		d.db.QueryRowContext(ctx, `SELECT in_photos FROM shared_folders WHERE node_id = ? AND user_id = ?`, topID, userID).Scan(&info.Photos)
	}
	where := m.Path
	if m.Root != "" {
		where = m.Root
	}
	if free, total, ok := d.statfs(where); ok && info.Online {
		info.Free, info.Total = free, total
	}
	if m.DiskID == "" {
		return
	}
	if limit, err := d.diskLimit(ctx, m.DiskID, userID); err == nil {
		info.Limit = limit
	}
	info.Used, _ = d.diskUsed(ctx, topID, userID)
}
