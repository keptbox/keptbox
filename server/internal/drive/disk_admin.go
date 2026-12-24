package drive

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/names"
)

// Disks as an administrator attaches them (ADR 0044): how a disk shows, who may reach it and how, and
// a limit for those who write. Each account's view of a disk is a row of attached_disks, as in ADR
// 0014: in the shared layout one, its owner's, which the others reach as members of a shared folder;
// in the folder-each layout one per person, on their own folder of the disk.

var (
	ErrBadLayout = errors.New("a disk shows as one shared folder, or as a folder each")
	ErrNoPeople  = errors.New("say who may reach this disk")
)

// The two layouts.
const (
	LayoutShared = "shared"
	LayoutEach   = "each"
)

// eachFolder is where the folder-each layout keeps people's folders on a disk.
const eachFolder = "KeptBox"

// DiskPerson is someone who may reach a disk.
type DiskPerson struct {
	UserID   string `json:"user_id"`
	Username string `json:"username,omitempty"`
	Write    bool   `json:"write"`
	Limit    *int64 `json:"limit"`          // their own limit there; nil: the disk's
	Used     int64  `json:"used,omitempty"` // what they put there through KeptBox
}

// DiskSpec is what is chosen when attaching a disk, or changing who reaches it. The name, the path and
// the layout stay as they were chosen first.
type DiskSpec struct {
	Name     string       `json:"name"`
	Path     string       `json:"path"`
	Layout   string       `json:"layout"`
	InPhotos bool         `json:"in_photos"`
	Limit    *int64       `json:"limit"` // for everyone who writes; nil: none
	People   []DiskPerson `json:"people"`
}

// ManagedDisk is a disk as an administrator sees it.
type ManagedDisk struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Path     string       `json:"path"`
	Layout   string       `json:"layout"`
	OwnerID  string       `json:"owner_id"`
	Owner    string       `json:"owner"`
	InPhotos bool         `json:"in_photos"`
	Limit    *int64       `json:"limit"`
	People   []DiskPerson `json:"people"`
	Online   bool         `json:"online"`
	Free     int64        `json:"free,omitempty"`
	Total    int64        `json:"total,omitempty"`
	Indexing *int64       `json:"indexing,omitempty"` // what its first listing has found so far (K1777)
}

// AttachDisk attaches a folder of the server as a disk (ADR 0044). ownerID is whoever attaches it: in
// the shared layout it lives in their files, and they are among those who reach it.
func (d *Drive) AttachDisk(ctx context.Context, ownerID string, spec DiskSpec) (ManagedDisk, error) {
	name, err := names.Clean(spec.Name)
	if err != nil {
		return ManagedDisk{}, err
	}
	if spec.Layout != LayoutShared && spec.Layout != LayoutEach {
		return ManagedDisk{}, ErrBadLayout
	}
	real, err := d.CheckDiskPlace(spec.Path)
	if err != nil {
		return ManagedDisk{}, err
	}
	people, err := d.diskPeople(ctx, ownerID, spec)
	if err != nil {
		return ManagedDisk{}, err
	}
	// Whoever gets a folder of that name in their own files must not have one already: it would win.
	for _, p := range people {
		if spec.Layout == LayoutShared && p.UserID != ownerID {
			continue // they reach it as members, not in their own files
		}
		if err := d.nameFree(p.Username, name); err != nil {
			return ManagedDisk{}, err
		}
	}
	d.markIfThere(real)
	if spec.Layout == LayoutEach {
		if !diskReady(real) {
			return ManagedDisk{}, ErrDiskAway
		}
		for _, p := range people {
			if err := os.MkdirAll(filepath.Join(real, eachFolder, p.Username), 0o750); err != nil {
				return ManagedDisk{}, noWrite(err)
			}
		}
	}
	id := ids.New()
	err = d.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO disks (id, name, path, layout, owner_id, in_photos, limit_bytes, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, name, real, spec.Layout, ownerID, spec.InPhotos, spec.Limit, time.Now().UnixMilli()); err != nil {
			return err
		}
		return d.writeAccess(ctx, tx, id, name, real, spec.Layout, ownerID, people)
	})
	if err != nil {
		return ManagedDisk{}, fmt.Errorf("attach: %w", err)
	}
	if err := d.LoadDisks(ctx); err != nil {
		return ManagedDisk{}, err
	}
	d.rescanDisk(people, ownerID, spec.Layout, !spec.InPhotos, name)
	return d.managedDisk(ctx, id)
}

// ChangeDisk changes who reaches a disk, their limits and whether its photos show.
func (d *Drive) ChangeDisk(ctx context.Context, id string, spec DiskSpec) (ManagedDisk, error) {
	var name, path, layout, ownerID string
	if err := d.db.QueryRowContext(ctx, `SELECT name, path, layout, owner_id FROM disks WHERE id = ?`, id).Scan(&name, &path, &layout, &ownerID); err != nil {
		return ManagedDisk{}, ErrNotFound
	}
	spec.Layout = layout
	people, err := d.diskPeople(ctx, ownerID, spec)
	if err != nil {
		return ManagedDisk{}, err
	}
	before := d.diskUsers(ctx, id)
	if layout == LayoutEach {
		for _, p := range people {
			if slices.Contains(before, p.UserID) {
				continue
			}
			if err := d.nameFree(p.Username, name); err != nil {
				return ManagedDisk{}, err
			}
			if !diskReady(path) {
				return ManagedDisk{}, ErrDiskAway
			}
			if err := os.MkdirAll(filepath.Join(path, eachFolder, p.Username), 0o750); err != nil {
				return ManagedDisk{}, noWrite(err)
			}
		}
	}
	err = d.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE disks SET in_photos = ?, limit_bytes = ? WHERE id = ?`, spec.InPhotos, spec.Limit, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM disk_access WHERE disk_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM attached_disks WHERE disk_id = ?`, id); err != nil {
			return err
		}
		return d.writeAccess(ctx, tx, id, name, path, layout, ownerID, people)
	})
	if err != nil {
		return ManagedDisk{}, err
	}
	if err := d.LoadDisks(ctx); err != nil {
		return ManagedDisk{}, err
	}
	// Access taken away, or made reading only, holds now, not after the next scan (K1787, audit A9).
	if layout == LayoutShared {
		if err := d.syncDiskMembers(ctx, ownerID); err != nil {
			return ManagedDisk{}, err
		}
	}
	gone := []DiskPerson{}
	for _, u := range before {
		if !slices.ContainsFunc(people, func(p DiskPerson) bool { return p.UserID == u }) {
			gone = append(gone, DiskPerson{UserID: u})
		}
	}
	d.rescanDisk(append(people, gone...), ownerID, layout, false, name)
	return d.managedDisk(ctx, id)
}

// diskPeople checks who was chosen, adds whoever attaches it when the layout is shared, and fills in
// their names.
func (d *Drive) diskPeople(ctx context.Context, ownerID string, spec DiskSpec) ([]DiskPerson, error) {
	var out []DiskPerson
	seen := map[string]bool{}
	for _, p := range spec.People {
		if seen[p.UserID] {
			continue
		}
		seen[p.UserID] = true
		if err := d.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, p.UserID).Scan(&p.Username); err != nil {
			return nil, ErrNotFound
		}
		if p.Limit != nil && *p.Limit < 0 {
			p.Limit = nil
		}
		out = append(out, p)
	}
	if spec.Layout == LayoutShared && !seen[ownerID] {
		p := DiskPerson{UserID: ownerID}
		if err := d.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, ownerID).Scan(&p.Username); err != nil {
			return nil, ErrNotFound
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, ErrNoPeople
	}
	if spec.Layout == LayoutShared {
		// The one it is attached to writes whenever anyone does: it is in their files.
		anyone := slices.ContainsFunc(out, func(p DiskPerson) bool { return p.Write })
		for i := range out {
			if out[i].UserID == ownerID {
				out[i].Write = anyone
			}
		}
	}
	return out, nil
}

// writeAccess writes who reaches a disk, and each account's view of it.
func (d *Drive) writeAccess(ctx context.Context, tx *sql.Tx, id, name, path, layout, ownerID string, people []DiskPerson) error {
	now := time.Now().UnixMilli()
	for _, p := range people {
		if _, err := tx.ExecContext(ctx, `INSERT INTO disk_access (disk_id, user_id, can_write, limit_bytes) VALUES (?, ?, ?, ?)`,
			id, p.UserID, p.Write, p.Limit); err != nil {
			return err
		}
		switch {
		case layout == LayoutEach:
			if _, err := tx.ExecContext(ctx, `INSERT INTO attached_disks (id, user_id, name, path, created_at, disk_id, writable) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				ids.New(), p.UserID, name, filepath.Join(path, eachFolder, p.Username), now, id, p.Write); err != nil {
				return err
			}
		case p.UserID == ownerID:
			if _, err := tx.ExecContext(ctx, `INSERT INTO attached_disks (id, user_id, name, path, created_at, disk_id, writable) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				id, p.UserID, name, path, now, id, p.Write); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *Drive) nameFree(username, name string) error {
	if _, err := os.Lstat(filepath.Join(d.filesDir, username, name)); err == nil {
		return ErrDiskNameTaken
	}
	if _, taken := d.disksOf(username)[name]; taken {
		return ErrDiskNameTaken
	}
	return nil
}

func (d *Drive) diskUsers(ctx context.Context, id string) []string {
	rows, err := d.db.QueryContext(ctx, `SELECT user_id FROM disk_access WHERE disk_id = ?`, id)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var u string
		if rows.Scan(&u) == nil {
			out = append(out, u)
		}
	}
	return out
}

// inTx runs f in the drive's own line of writes, as every other change does: a transaction of its own
// would wait at most the database's busy time behind a scan or the faces, and fail on a busy server.
func (d *Drive) inTx(ctx context.Context, f func(tx *sql.Tx) error) error {
	return d.write(ctx, func(tx *sql.Tx) (func(), error) { return nil, f(tx) })
}

// rescanDisk lists the disk for whoever has it in their own files, then puts the others in as
// members. Everyone's next listing shows it. A new disk whose photos are not to show is put in its
// people's list of folders left out of Photos, where each can take it out.
func (d *Drive) rescanDisk(people []DiskPerson, ownerID, layout string, hidePhotos bool, name string) {
	var scan []string
	if layout == LayoutShared {
		scan = []string{ownerID}
	}
	for _, p := range people {
		if layout == LayoutEach && !slices.Contains(scan, p.UserID) {
			scan = append(scan, p.UserID)
		}
	}
	for _, u := range scan {
		if err := d.showDisk(context.Background(), u, name); err != nil {
			d.log.Warn("a disk is not shown before its scan", "disk", name, "err", err)
		}
	}
	if hidePhotos {
		d.hideDiskPhotos(context.Background(), ownerID, layout, name, people)
	}
	d.diskWork.Add(1)
	// Stopped when the disk is taken away meanwhile (K1776): an 8 TB disk can take hours to list.
	ctx, cancel := context.WithCancel(context.Background())
	key, job := ownerID+"/"+name, &diskScanJob{cancel, make(chan struct{})}
	if old, ok := d.diskScan.Swap(key, job); ok {
		old.(*diskScanJob).cancel()
	}
	go func() {
		defer d.diskWork.Done()
		defer func() {
			d.diskScan.CompareAndDelete(key, job)
			cancel()
			close(job.done)
		}()
		defer func() {
			if hidePhotos && ctx.Err() == nil {
				d.hideDiskPhotos(context.Background(), ownerID, layout, name, people)
			}
		}()
		// What its listing has found so far, for the apps to say (K1777).
		var counting []string
		for _, u := range append([]DiskPerson{{UserID: ownerID}}, people...) {
			var username string
			if d.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, u.UserID).Scan(&username) != nil {
				continue
			}
			if m, ok := d.mountOf(username, name); ok {
				if _, loaded := d.indexing.LoadOrStore(m.Path, new(atomic.Int64)); !loaded {
					counting = append(counting, m.Path)
				}
			}
		}
		defer func() {
			for _, p := range counting {
				d.indexing.Delete(p)
			}
		}()
		for _, u := range scan {
			if _, err := d.ScanUser(ctx, u); err != nil && ctx.Err() == nil {
				d.log.Warn("scan after a disk change failed", "err", err)
			}
		}
	}()
}

// diskScanJob is a scan a disk change started, which taking the disk away stops (K1776).
type diskScanJob struct {
	cancel context.CancelFunc
	done   chan struct{} // closed when it has stopped
}

// indexed is what the first listing of the disk at path has found so far, while it goes on (K1777).
func (d *Drive) indexed(path string) *int64 {
	c, ok := d.indexing.Load(path)
	if !ok {
		return nil
	}
	n := c.(*atomic.Int64).Load()
	return &n
}

// indexedBelow is the same for a disk as the administrator sees it: all its people's folders on it.
func (d *Drive) indexedBelow(root string) *int64 {
	var sum int64
	found := false
	d.indexing.Range(func(k, v any) bool {
		if p := k.(string); p == root || strings.HasPrefix(p, root+string(filepath.Separator)) {
			sum += v.(*atomic.Int64).Load()
			found = true
		}
		return true
	})
	if !found {
		return nil
	}
	return &sum
}

// forgetTree drops a disk's folder and all in it from the database, leaves first, a part to a
// transaction (K1776, ADR 0053): taken away, its files stay on it and are no one's in KeptBox, counted nowhere. The
// scan's guard against a disk that is not mounted would keep them forever otherwise.
func (d *Drive) forgetTree(ctx context.Context, top Node) error {
	rows, err := d.db.QueryContext(ctx, `WITH RECURSIVE sub(id, depth) AS (
			SELECT ?, 0
			UNION ALL
			SELECT c.id, sub.depth + 1 FROM nodes c JOIN sub ON c.parent_id = sub.id
		) SELECT id FROM sub ORDER BY depth DESC`, top.ID)
	if err != nil {
		return err
	}
	var all []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		all = append(all, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	return d.inTurns(ctx, len(all), func(tx *turn, i int) error {
		if _, err := tx.exec(ctx, `DELETE FROM nodes WHERE id = ?`, all[i]); err != nil {
			return err
		}
		if i == len(all)-1 { // the apps hear of it once, as of a folder deleted for good
			gone := top
			gone.Rev++
			return d.logChange(ctx, tx, gone, "purge")
		}
		return nil
	}, nil)
}

// showDisk puts the disk's own folder, still without what is in it, among the person's files at once: the scan that lists it
// looks through the whole account first, minutes on a big one. What the scan would not list, it does not either.
func (d *Drive) showDisk(ctx context.Context, userID, name string) error {
	ctx = Through(ctx, "disk")
	var username string
	if err := d.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, userID).Scan(&username); err != nil {
		return err
	}
	if _, attached := d.mountOf(username, name); !attached {
		return nil // taken away
	}
	root, err := d.Root(ctx, userID)
	if err != nil {
		return err
	}
	if _, err := d.sibling(ctx, d.db, root.ID, name); err == nil {
		return nil // there already
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	rootPath := filepath.Join(d.filesDir, username)
	onDisk := map[string]diskEntry{}
	d.addDisks(username, onDisk, &plan{})
	e, there := onDisk[names.Key(name)]
	if !there {
		return nil // away, or empty: it may not be mounted
	}
	// One of the person's folders, moved out to become this disk, is the same folder still. Only the whole scan can tell.
	was, err := d.lostFolder(ctx, root, e.ino)
	if err != nil || was {
		return err
	}
	if _, _, err := d.insertEntries(ctx, userID, root.ID, rootPath, []diskEntry{e}, &plan{}); err != nil {
		return err
	}
	return d.syncDiskMembers(ctx, userID)
}

// lostFolder says whether a folder of root's owner with this inode is no longer where it was.
func (d *Drive) lostFolder(ctx context.Context, root Node, ino uint64) (bool, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT id FROM nodes WHERE owner_id = ? AND kind = 'dir' AND disk_ino = ? AND trashed_at IS NULL`, root.OwnerID, int64(ino))
	if err != nil {
		return false, err
	}
	var same []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return false, err
		}
		same = append(same, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	for _, id := range same {
		_, anc, err := d.live(ctx, d.db, root.OwnerID, id)
		if err != nil {
			continue // in the trash with its folder, or gone meanwhile
		}
		path, err := d.diskPath(ctx, d.db, anc)
		if err != nil {
			return false, err
		}
		if fi, err := d.lstat(path); err != nil || inode(fi) != ino {
			return true, nil
		}
	}
	return false, nil
}

// syncDiskMembers makes the memberships of the shared-layout disks in ownerID's files what their
// access says: reads is looking only, reads and writes is everything. It runs after each of their
// scans, since a disk's folder is known only once it is listed.
func (d *Drive) syncDiskMembers(ctx context.Context, ownerID string) error {
	// One at a time (K1787): a scan's sync that read the access before a change must not add back, after
	// the change's own sync, someone the change took away.
	d.memberSync.Lock()
	defer d.memberSync.Unlock()
	rows, err := d.db.QueryContext(ctx, `SELECT id, name FROM disks WHERE owner_id = ? AND layout = 'shared'`, ownerID)
	if err != nil {
		return err
	}
	type disk struct{ id, name string }
	var all []disk
	for rows.Next() {
		var k disk
		if err := rows.Scan(&k.id, &k.name); err != nil {
			rows.Close()
			return err
		}
		all = append(all, k)
	}
	rows.Close()
	for _, k := range all {
		top, err := d.diskTop(ctx, d.db, ownerID, k.name)
		if err != nil {
			continue // not listed yet: the disk is away, or the scan has not reached it
		}
		want := map[string]bool{}
		access, err := d.db.QueryContext(ctx, `SELECT user_id, can_write FROM disk_access WHERE disk_id = ? AND user_id <> ?`, k.id, ownerID)
		if err != nil {
			return err
		}
		type member struct {
			id    string
			write bool
		}
		var members []member
		for access.Next() {
			var m member
			if err := access.Scan(&m.id, &m.write); err != nil {
				access.Close()
				return err
			}
			members = append(members, m)
		}
		access.Close()
		var inPhotos bool
		d.db.QueryRowContext(ctx, `SELECT in_photos FROM disks WHERE id = ?`, k.id).Scan(&inPhotos)
		for _, m := range members {
			want[m.id] = true
			var had int
			d.db.QueryRowContext(ctx, `SELECT count(*) FROM shared_folders WHERE node_id = ? AND user_id = ?`, top.ID, m.id).Scan(&had)
			if err := d.AddMember(ctx, ownerID, top.ID, m.id, Rights{Add: m.write, Change: m.write, Delete: m.write}); err != nil {
				return err
			}
			if had == 0 { // the disk's choice to start with; theirs to change after
				d.db.ExecContext(ctx, `UPDATE shared_folders SET in_photos = ? WHERE node_id = ? AND user_id = ?`, inPhotos, top.ID, m.id)
			}
		}
		if _, err := d.db.ExecContext(ctx, `DELETE FROM shared_folders WHERE node_id = ? AND user_id NOT IN (SELECT user_id FROM disk_access WHERE disk_id = ? AND user_id <> ?)`,
			top.ID, k.id, ownerID); err != nil {
			return err
		}
	}
	return nil
}

// RemoveDisk takes a disk away from everyone who reaches it. Nothing on the disk changes: KeptBox
// only forgets what it listed. A disk attached before ADR 0044 is found by the same id.
func (d *Drive) RemoveDisk(ctx context.Context, id string) error {
	var ownerID, name, layout string
	err := d.db.QueryRowContext(ctx, `SELECT owner_id, name, layout FROM disks WHERE id = ?`, id).Scan(&ownerID, &name, &layout)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	people := []DiskPerson{}
	for _, u := range d.diskUsers(ctx, id) {
		people = append(people, DiskPerson{UserID: u})
	}
	// Its listing, if it is still going, stops now (K1776).
	var stopping *diskScanJob
	if job, ok := d.diskScan.LoadAndDelete(ownerID + "/" + name); ok {
		stopping = job.(*diskScanJob)
		stopping.cancel()
	}
	// Its folders in their people's files, found before the disk is forgotten: in the shared layout the
	// owner's, in the other each person's own.
	var tops []Node
	holders := []string{ownerID}
	if layout == LayoutEach {
		holders = nil
		for _, p := range people {
			holders = append(holders, p.UserID)
		}
	}
	for _, u := range holders {
		if top, err := d.diskTop(ctx, d.db, u, name); err == nil {
			tops = append(tops, top)
		}
	}
	if layout == LayoutShared {
		if top, err := d.diskTop(ctx, d.db, ownerID, name); err == nil {
			if _, err := d.db.ExecContext(ctx, `DELETE FROM shared_folders WHERE node_id = ?`, top.ID); err != nil {
				return err
			}
		}
	}
	if err := d.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM attached_disks WHERE disk_id = ? OR id = ?`, id, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM disks WHERE id = ?`, id)
		return err
	}); err != nil {
		return err
	}
	if err := d.LoadDisks(ctx); err != nil {
		return err
	}
	d.diskWork.Add(1)
	go func() {
		defer d.diskWork.Done()
		if stopping != nil {
			<-stopping.done // nothing of it written after it is forgotten
		}
		for _, top := range tops {
			if err := d.forgetTree(context.Background(), top); err != nil {
				d.log.Error("forgetting a disk taken away failed: its folder stays in its people's files", "disk", name, "err", err)
			}
		}
		d.rescanDisk(append(people, DiskPerson{UserID: ownerID}), ownerID, LayoutEach, false, name)
	}()
	return nil
}

// ManagedDisks lists every disk for the administrator, those of the server's settings first.
func (d *Drive) ManagedDisks(ctx context.Context) ([]ManagedDisk, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT id FROM disks ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var idList []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			idList = append(idList, id)
		}
	}
	rows.Close()
	out := []ManagedDisk{}
	for _, id := range idList {
		m, err := d.managedDisk(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (d *Drive) managedDisk(ctx context.Context, id string) (ManagedDisk, error) {
	var m ManagedDisk
	var limit sql.NullInt64
	err := d.db.QueryRowContext(ctx, `SELECT k.id, k.name, k.path, k.layout, k.owner_id, u.username, k.in_photos, k.limit_bytes
		FROM disks k JOIN users u ON u.id = k.owner_id WHERE k.id = ?`, id).
		Scan(&m.ID, &m.Name, &m.Path, &m.Layout, &m.OwnerID, &m.Owner, &m.InPhotos, &limit)
	if err != nil {
		return ManagedDisk{}, ErrNotFound
	}
	if limit.Valid {
		m.Limit = &limit.Int64
	}
	m.Online = diskReady(m.Path)
	m.Indexing = d.indexedBelow(m.Path)
	if free, total, ok := d.statfs(m.Path); ok && m.Online {
		m.Free, m.Total = free, total
	}
	rows, err := d.db.QueryContext(ctx, `SELECT a.user_id, u.username, a.can_write, a.limit_bytes FROM disk_access a
		JOIN users u ON u.id = a.user_id WHERE a.disk_id = ? ORDER BY u.username`, id)
	if err != nil {
		return ManagedDisk{}, err
	}
	defer rows.Close()
	m.People = []DiskPerson{}
	for rows.Next() {
		var p DiskPerson
		var pl sql.NullInt64
		if err := rows.Scan(&p.UserID, &p.Username, &p.Write, &pl); err != nil {
			return ManagedDisk{}, err
		}
		if pl.Valid {
			p.Limit = &pl.Int64
		}
		m.People = append(m.People, p)
	}
	if err := rows.Err(); err != nil {
		return ManagedDisk{}, err
	}
	for i, p := range m.People {
		top := m.OwnerID
		if m.Layout == LayoutEach {
			top = p.UserID
		}
		if n, err := d.diskTop(ctx, d.db, top, m.Name); err == nil {
			m.People[i].Used, _ = d.diskUsed(ctx, n.ID, p.UserID)
		}
	}
	return m, nil
}

// hideDiskPhotos leaves a new disk out of Photos for the people who have it in their own files.
func (d *Drive) hideDiskPhotos(ctx context.Context, ownerID, layout, name string, people []DiskPerson) {
	who := []string{ownerID}
	if layout == LayoutEach {
		who = nil
		for _, p := range people {
			who = append(who, p.UserID)
		}
	}
	for _, u := range who {
		top, err := d.diskTop(ctx, d.db, u, name)
		if err != nil {
			continue // away: shown when it comes, as any folder; the list takes it out then
		}
		for _, kind := range []string{CategoryImages, CategoryVideos} {
			if _, err := d.db.ExecContext(ctx, `INSERT INTO type_exclusions (user_id, category, folder_id) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, u, kind, top.ID); err != nil {
				d.log.Warn("leaving a disk out of Photos", "err", err)
			}
		}
	}
}

// WaitDisks waits for the scans a disk change started: for tests, and for a server that stops.
func (d *Drive) WaitDisks() { d.diskWork.Wait() }
