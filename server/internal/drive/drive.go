// Package drive is the file engine: the node tree in the database, the plain
// files on disk, and the change journal that clients sync from.
//
// Invariants:
//   - Every change to a node updates its row, bumps its rev and appends a
//     change_log entry in one transaction.
//   - The disk operation runs inside that transaction and is undone if the
//     transaction fails, so the database and the disk never disagree.
//   - Nothing is deleted except by Purge, which removes files from disk only
//     after the database change has committed.
//   - Existing files on disk are never overwritten by a rename; the target
//     is checked first.
//
// Write operations are serialised by a mutex. SQLite allows one writer at a
// time anyway, and this keeps the disk and the database in lockstep.
package drive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	dbpkg "github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/names"
)

var (
	ErrNotFound   = errors.New("not found")
	ErrBusy       = errors.New("the server has too much open at once") // for now: whoever asks later gets it
	ErrConflict   = errors.New("an item with this name already exists")
	ErrStale      = errors.New("the item was changed by someone else; reload and try again")
	ErrNotDir     = errors.New("not a folder")
	ErrIsDir      = errors.New("is a folder")
	ErrCycle      = errors.New("a folder cannot be moved into itself")
	ErrTooDeep    = errors.New("the folders would lie too deep in each other")
	ErrRoot       = errors.New("the root folder cannot be changed")
	ErrNotInTrash = errors.New("the item is not in the trash")
	// ErrRestoreOutside: a member may bring back into the shared folder only (WithinFolder).
	ErrRestoreOutside = errors.New("the folder this was in is gone; bring that back first, or ask the person who shared this")
	ErrDiskConflict   = errors.New("a file not managed by KeptBox is in the way on disk")
)

type Node struct {
	ID          string  `json:"id"`
	OwnerID     string  `json:"-"`
	ParentID    *string `json:"parent_id"`
	Name        string  `json:"name"`
	Kind        string  `json:"kind"` // "file" or "dir"
	Size        int64   `json:"size"`
	SizeOld     bool    `json:"size_old,omitempty"` // a folder's size of before the last change; the new one is being worked out
	ContentHash *string `json:"content_hash"`
	Mime        *string `json:"mime"`
	Rev         int64   `json:"rev"`
	Mtime       int64   `json:"mtime"`
	EditedFrom  *int64  `json:"edited_from,omitempty"` // a photo edited here: how long it was as it came (ADR 0066)
	CreatedAt   int64   `json:"created_at"`
	TrashedAt   *int64  `json:"trashed_at"`
	DurationMs  *int64  `json:"duration_ms,omitempty"` // videos, where lists fill it in (WithDurations)
	TakenAt     *int64  `json:"taken_at,omitempty"`    // when it was taken, as the file says, likewise
	Thumbhash   *string `json:"thumbhash,omitempty"`   // a very small picture of it, in base64, likewise
	Song        *Song   `json:"song,omitempty"`        // what a music file says about itself, likewise (WithSongs)
	Favorite    bool    `json:"favorite,omitempty"`    // for the person asking, where lists fill it in
	Was         string  `json:"was,omitempty"`         // the ID it had before it was moved to another disk, in that move's answer
	Unsure      bool    `json:"-"`                     // opened, and the file is not the one the list knows: nothing the list says of its content holds
}

func (n Node) IsDir() bool { return n.Kind == "dir" }

type Drive struct {
	sizes       sizeCache // folder sizes until the owner's next change (K728)
	cleanMu     sync.Mutex
	cleanFound  map[string]*cleanFound // per owner, the photos to clean up, while the list is read in parts
	facesCount  sync.Map               // per owner, how far the faces are, where counting takes long
	summaries   sync.Map               // per owner, the home's totals until their next change (K1733)
	reports     sync.Map               // per owner, the storage page's
	sizeRuns    sizeRuns               // one walk for them an owner at a time
	sizing      sync.WaitGroup         // folder sizes being worked out after a listing went without them (K902)
	db          *sql.DB
	filesDir    string
	trashDir    string
	lockedDir   string // the locked folder's files, each under its ID (ADR 0064)
	versionsDir string
	uploadsDir  string
	log         *slog.Logger
	now         func() time.Time
	bringing    atomic.Int32 // files an import is writing now
	broughtAt   atomic.Int64 // when the last of them ended, in Unix nanoseconds

	mu             sync.Mutex             // serialises writes
	after          []func()               // run after the current write commits; guarded by mu
	changed        map[string]bool        // owners whose journal grew in the current write; guarded by mu
	late           []lateBack             // what could not be taken back yet; guarded by mu
	moved          map[string]fs.FileInfo // what the renames of this write put where, on attached disks (noteMoved)
	movedMu        sync.Mutex
	uploads        uploadState
	holds          map[*Hold]struct{}   // room kept for what is on its way in; guarded by mu
	limits         map[string]limitSeen // see sawLimit; guarded by mu
	marker         string               // a file that is only there when the disk is
	fastMarker     string               // the same for the disk of the database, "" where that is in the data folder
	events         *Hub
	statfs         func(path string) (free, total int64, ok bool)
	renumbers      func(dir string) bool                    // whether a folder below dir gets another number when it is moved (onPool)
	tight          atomic.Int64                             // how often something did not fit since there was much room; see isTight
	syncDir        func(dir string)                         // tests watch it
	disks          map[string]map[string]mountPoint         // attached disks: username, name, where and how
	disksMu        sync.RWMutex                             // changes when a disk is added in the web app
	disksChanged   chan struct{}                            // the disks were read again
	diskWork       sync.WaitGroup                           // scans a disk change started (ADR 0044)
	diskScan       sync.Map                                 // owner/name → the cancel of the scan a disk change started (K1776)
	indexing       sync.Map                                 // a disk's folder → *atomic.Int64, what its first listing found so far (K1777)
	beforeInsert   func()                                   // tests: runs as each part of a listing goes in
	beforeScan     func(user string, leave map[string]bool) // tests: whose folder is scanned, and which disks are left
	beforeApply    func()                                   // tests: runs between a scan's look at the disk and what it does about it
	zipReads       func(name string, r io.Reader) io.Reader // tests: what a zip reads of a file
	beforeAlbumAdd func()                                   // tests: runs between what may go in an album and its going in
	beforeVaultEnd func()                                   // tests: runs after the vault's files went, before its folder does
	beforePutBack  func()
	beforeCopyList func()     // tests: runs before a copy lists each folder
	memberSync     sync.Mutex // the disks' memberships made to match their access, one at a time (K1787)

	fixedDisks map[string]map[string]mountPoint // those from the server's settings, read-only
	diskRoots  []string                         // where a disk can be chosen in the web app
	home       string                           // the home folder, when the main disk may be chosen from (ADR 0054); else ""
	program    string                           // the running program, whose folder is not to be chosen
	dataDir    string
	stateDir   string     // in the data folder: the trash, the versions and what is on its way in
	quickDir   string     // with the database and the small pictures: stateDir, or on a fast disk (ADR 0139)
	faceMu     sync.Mutex // who is in a photo, changed by one at a time: people carry sums that are read, added to and written
	// Deleting for good, in the background (ADR 0053).
	deleting   chan struct{}      // something was marked
	deleteMu   sync.Mutex         // one at a time deletes what is marked
	use        use                // who is asking something now
	progressMu sync.Mutex         // guards the two below
	progress   map[string]*halves // per owner, how far it is
	awaited    map[string]int     // per owner, how many wait for a disk that is not there
	// OnDeleted hears which files' rows went, for what is kept of them elsewhere: their previews.
	OnDeleted func(ids []string)

	prepare   chan struct{} // something new may want its previews made
	faces     chan struct{} // previews were made: their faces may be read (ADR 0039)
	texts     chan struct{} // and the text in them (ADR 0071)
	faceMatch atomic.Uint64 // the models' own FaceMatch as float64 bits, 0 for FaceMatch (K1715)
	faceSize  atomic.Int64  // how many numbers a face is with the models in use, 0 for FaceSize (K1716)
	postgres  bool          // on PostgreSQL, for the few queries written for each (ADR 0040)
	// PDFText is poppler's pdftotext, for searching inside PDFs; empty where it is not installed (ADR 0016).
	PDFText string
	// UploadQuiet is how long a write to an upload may bring nothing before a newer one takes its place.
	UploadQuiet time.Duration

	lastUse atomic.Int64  // when somebody last used KeptBox (Used)
	waits   atomic.Bool   // something on a disk waits for that
	reached atomic.Int64  // when a file was last opened or written for somebody (reachesDisks)
	pools   atomic.Bool   // a pool waits for its disks to be used
	used    chan struct{} // it need not wait any more

	beforeRestoreCommit func()       // for tests
	beforeCommit        func() error // for tests: the process ends here
}

func New(db *sql.DB, cfg config.Config, log *slog.Logger) *Drive {
	disks := map[string]map[string]mountPoint{}
	for _, k := range cfg.Disks {
		if disks[k.User] == nil {
			disks[k.User] = map[string]mountPoint{}
		}
		disks[k.User][k.Name] = mountPoint{Path: k.Path}
	}
	roots, home := homeIn(cfg.DiskRoots)
	return &Drive{
		used:         make(chan struct{}, 1),
		prepare:      make(chan struct{}, 1),
		disksChanged: make(chan struct{}, 1),
		deleting:     make(chan struct{}, 1),
		progress:     map[string]*halves{},
		faces:        make(chan struct{}, 1),
		texts:        make(chan struct{}, 1),
		disks:        disks,
		fixedDisks:   disks,
		diskRoots:    roots,
		home:         home,
		program:      programPath(),
		dataDir:      cfg.DataDir,
		stateDir:     cfg.StateDir(),
		quickDir:     cfg.FastState(),
		db:           db,
		filesDir:     cfg.FilesDir(),
		trashDir:     filepath.Join(cfg.StateDir(), "trash"),
		lockedDir:    filepath.Join(cfg.StateDir(), "locked"),
		versionsDir:  filepath.Join(cfg.StateDir(), "versions"),
		uploadsDir:   filepath.Join(cfg.StateDir(), "uploads"),
		holds:        map[*Hold]struct{}{},
		limits:       map[string]limitSeen{},
		log:          log,
		now:          time.Now,
		uploads:      newUploadState(),
		UploadQuiet:  10 * time.Second,
		events:       newHub(),
		statfs:       statfs,
		renumbers:    onPool,
		syncDir:      syncDir,
		marker:       markerOf(cfg.DataMark(), cfg.StateDir()),
		fastMarker:   cfg.FastMark(),
		postgres:     dbpkg.DialectOf(db) == dbpkg.Postgres,
	}
}

// markerOf is what says the data disk is there: the mark a server leaves in its state folder at each start, or that folder where it could
// not be written, gone with the disk. Not the folder alone: whatever writes just when the disk goes could make that one anew. It was the
// SQLite file, which a server on PostgreSQL does not have (ADR 0040): it never noticed a disk gone, nor gave up its reserve on a full one.
// Empty when neither is there at the start.
func markerOf(paths ...string) string {
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// DiskReserve is space kept free on the data disk: uploads that would eat
// into it are refused, so the database can always be written.
const DiskReserve = 512 << 20

// DiskSpace reports free and total bytes on the disk holding the files.
func (d *Drive) DiskSpace() (free, total int64, ok bool) { return d.statfs(d.filesDir) }

// Full is ErrDiskFull once only the reserve is left on the data disk.
func (d *Drive) Full() error {
	if free, _, ok := d.DiskSpace(); ok && free < DiskReserve || d.quickFull() {
		return ErrDiskFull
	}
	return nil
}

// Usage is the storage a user's files take, including the trash, and not
// counting attached disks.
func (d *Drive) Usage(ctx context.Context, userID string) (int64, error) {
	var n int64
	err := d.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(size), 0) FROM nodes WHERE owner_id = ? AND kind = 'file'`, userID).Scan(&n)
	if err != nil {
		return 0, err
	}
	left, err := d.notCounted(ctx, userID)
	return max(0, n-left), err
}

// notCounted is what of a person's files is not in their usage: what is on attached disks, and what is being
// deleted for good, whose room is theirs again from the moment they asked (ADR 0053).
func (d *Drive) notCounted(ctx context.Context, userID string) (int64, error) {
	attached, err := d.attachedBytes(ctx, userID)
	if err != nil {
		return 0, err
	}
	var going int64
	err = d.db.QueryRowContext(ctx, `WITH RECURSIVE gone(id, size) AS (
			SELECT n.id, n.size FROM deletions x JOIN nodes n ON n.id = x.node_id WHERE x.owner_id = ? AND x.path IN (x.node_id, 'locked/' || x.node_id) AND n.trashed_at = 0
			UNION ALL
			SELECT c.id, c.size FROM nodes c JOIN gone ON c.parent_id = gone.id WHERE c.trashed_at IS NULL
		) SELECT COALESCE(SUM(size), 0) FROM gone`, userID).Scan(&going)
	return attached + going, err
}

// UsageByUser returns Usage for every user.
func (d *Drive) UsageByUser(ctx context.Context) (map[string]int64, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT owner_id, COALESCE(SUM(size), 0) FROM nodes WHERE kind = 'file' GROUP BY owner_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id string
		var n int64
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for id := range out {
		left, err := d.notCounted(ctx, id)
		if err != nil {
			return nil, err
		}
		out[id] = max(0, out[id]-left)
	}
	return out, nil
}

// Totals counts all files and their size, for the admin overview.
func (d *Drive) Totals(ctx context.Context) (files, bytes int64, err error) {
	err = d.db.QueryRowContext(ctx, `SELECT count(*), COALESCE(SUM(size), 0) FROM nodes WHERE kind = 'file'`).Scan(&files, &bytes)
	return
}

// Events lets callers wait for changes to a user's files.
func (d *Drive) Events() *Hub { return d.events }

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

const nodeCols = `id, owner_id, parent_id, name, kind, size, content_hash, mime, rev, mtime, created_at, trashed_at, edited_from`

func scanNode(row interface{ Scan(...any) error }) (Node, error) {
	var n Node
	err := row.Scan(&n.ID, &n.OwnerID, &n.ParentID, &n.Name, &n.Kind, &n.Size, &n.ContentHash, &n.Mime,
		&n.Rev, &n.Mtime, &n.CreatedAt, &n.TrashedAt, &n.EditedFrom)
	if errors.Is(err, sql.ErrNoRows) {
		return Node{}, ErrNotFound
	}
	return n, err
}

func scanNodes(rows *sql.Rows, err error) ([]Node, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Node{}
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// node is one of userID's, live or in the trash. What is being deleted for good and what is in the locked folder
// is not there for anyone who asks this way.
func (d *Drive) node(ctx context.Context, q querier, userID, id string) (Node, error) {
	return scanNode(q.QueryRowContext(ctx, `SELECT `+nodeCols+` FROM nodes WHERE id = ? AND owner_id = ? AND (trashed_at IS NULL OR trashed_at > 0)`, id, userID))
}

// LongestPath is how long the path of a folder may get inside a person's files, in bytes. No program opens a path of more than 4096, and whatever
// lists a whole folder holds the path of each one in it: folders in each other without end would fill the memory.
const LongestPath = 3500

func pathLen(anc []Node) (n int) {
	for _, a := range anc {
		if a.ParentID != nil {
			n += len(a.Name) + 1
		}
	}
	return n
}

// fits says whether a folder may have this name below the folder of these ancestors; was is the one that is moved or renamed there with all that is
// in it, nil if it is new. What lies too deep already, laid there by another program, may always be moved up.
func (d *Drive) fits(ctx context.Context, q querier, parent []Node, name string, was []Node) error {
	n := pathLen(parent) + len(name) + 1
	if was == nil {
		if n > LongestPath {
			return ErrTooDeep
		}
		return nil
	}
	if !was[0].IsDir() || n <= pathLen(was) {
		return nil
	}
	var below int
	if err := q.QueryRowContext(ctx, `
		WITH RECURSIVE t(id, len) AS (
			SELECT id, 0 FROM nodes WHERE id = ?
			UNION ALL
			SELECT n.id, t.len + 1 + octet_length(n.name) FROM nodes n JOIN t ON n.parent_id = t.id WHERE n.kind = 'dir'
		) SELECT max(len) FROM t`, was[0].ID).Scan(&below); err != nil {
		return err
	}
	if n+below > LongestPath {
		return ErrTooDeep
	}
	return nil
}

// ancestors returns the node and its ancestors, from the node up to the root. What is being deleted for good,
// or inside something that is, is not there any more (ADR 0053), and what is in the locked folder is reached
// through locked.go only (ADR 0064).
func (d *Drive) ancestors(ctx context.Context, q querier, id string) ([]Node, error) {
	nodes, err := d.chain(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if i := trashedAt(nodes); i >= 0 && *nodes[i].TrashedAt <= 0 {
		return nil, ErrNotFound
	}
	return nodes, nil
}

// chain is ancestors, of what is being deleted too.
func (d *Drive) chain(ctx context.Context, q querier, id string) ([]Node, error) {
	nodes, err := scanNodes(q.QueryContext(ctx, `
		WITH RECURSIVE anc(id, depth) AS (
			SELECT id, 0 FROM nodes WHERE id = ?
			UNION ALL
			SELECT n.parent_id, anc.depth + 1 FROM nodes n JOIN anc ON n.id = anc.id WHERE n.parent_id IS NOT NULL
		)
		SELECT `+prefixed("n.", nodeCols)+` FROM anc CROSS JOIN nodes n WHERE n.id = anc.id ORDER BY anc.depth`, id))
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, ErrNotFound
	}
	return nodes, nil
}

// live returns the node if it is owned by userID and neither it nor any
// ancestor is in the trash.
func (d *Drive) live(ctx context.Context, q querier, userID, id string) (Node, []Node, error) {
	anc, err := d.ancestors(ctx, q, id)
	if err != nil {
		return Node{}, nil, err
	}
	if anc[0].OwnerID != userID {
		return Node{}, nil, ErrNotFound
	}
	for _, a := range anc {
		if a.TrashedAt != nil {
			return Node{}, nil, ErrNotFound
		}
	}
	return anc[0], anc, nil
}

func (d *Drive) liveDir(ctx context.Context, q querier, userID, id string) (Node, []Node, error) {
	n, anc, err := d.live(ctx, q, userID, id)
	if err == nil && !n.IsDir() {
		err = ErrNotDir
	}
	return n, anc, err
}

// diskPath maps a node to its location on disk, given its ancestors (from
// ancestors). Items in the trash live under .kept/trash/<id of trashed item>,
// or on a disk KeptBox writes to, under that disk's .keptbox/trash (ADR 0044).
func (d *Drive) diskPath(ctx context.Context, q querier, anc []Node) (string, error) {
	var parts []string
	for _, a := range anc {
		if a.TrashedAt != nil {
			trash, err := d.trashOf(ctx, q, anc)
			if err != nil {
				return "", err
			}
			slices.Reverse(parts)
			return filepath.Join(append([]string{trash, a.ID}, parts...)...), nil
		}
		if a.ParentID == nil {
			var username string
			if err := q.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, a.OwnerID).Scan(&username); err != nil {
				return "", fmt.Errorf("owner of root %s: %w", a.ID, err)
			}
			slices.Reverse(parts)
			return filepath.Join(append([]string{d.filesDir, username}, parts...)...), nil
		}
		parts = append(parts, a.Name)
	}
	return "", fmt.Errorf("node %s has no root", anc[0].ID)
}

// trashOf is the trash a node goes to, or is in, given its ancestors: the data folder's, or that of
// the disk it is on when KeptBox writes there (ADR 0044). The ancestors end at the root, and the one
// below the root says which disk.
func (d *Drive) trashOf(ctx context.Context, q querier, anc []Node) (string, error) {
	if d.noDisks() || len(anc) < 2 {
		return d.trashDir, nil
	}
	root, top := anc[len(anc)-1], anc[len(anc)-2]
	var username string
	if err := q.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, root.OwnerID).Scan(&username); err != nil {
		return "", fmt.Errorf("owner of root %s: %w", root.ID, err)
	}
	if m, ok := d.mountOf(username, top.Name); ok && m.Writable {
		return filepath.Join(m.Path, keptOnDisk, "trash"), nil
	}
	return d.trashDir, nil
}

// logChange appends to the journal. Only call it inside write: subscribers
// are notified once the write commits.
func (d *Drive) logChange(ctx context.Context, q querier, n Node, op string) error {
	if err := d.insertChange(ctx, q, n, op, 0); err != nil {
		return err
	}
	d.changed[n.OwnerID] = true
	return nil
}

// logQuietPurge says "gone for good" to the person's devices, and nothing in the history (ADR 0064).
func (d *Drive) logQuietPurge(ctx context.Context, q querier, n Node) error {
	if err := d.insertChange(ctx, q, n, "purge", 1); err != nil {
		return err
	}
	d.changed[n.OwnerID] = true
	return nil
}

func (d *Drive) insertChange(ctx context.Context, q querier, n Node, op string, quiet int) error {
	via, files := viaOf(ctx, n.OwnerID), int64(1)
	if via != "" {
		var err error
		if files, err = filesIn(ctx, q, n, op); err != nil {
			return err
		}
	}
	_, err := q.ExecContext(ctx,
		`INSERT INTO change_log (owner_id, node_id, op, rev, at, quiet, via, files) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		n.OwnerID, n.ID, op, n.Rev, d.now().UnixMilli(), quiet, via, files)
	return err
}

// recordStat remembers what a node looks like on disk after KeptBox wrote
// it, so the scanner does not mistake KeptBox's own changes for outside ones.
func (d *Drive) recordStat(ctx context.Context, q querier, id, path string) error {
	fi, err := d.lstat(path)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `UPDATE nodes SET disk_ino = ?, disk_mtime = ? WHERE id = ?`,
		int64(inode(fi)), fi.ModTime().UnixNano(), id)
	return err
}

// sibling returns the live child of parentID whose name has the same key.
func (d *Drive) sibling(ctx context.Context, q querier, parentID, name string) (Node, error) {
	return scanNode(q.QueryRowContext(ctx,
		`SELECT `+nodeCols+` FROM nodes WHERE parent_id = ? AND name_key = ? AND trashed_at IS NULL`,
		parentID, names.Key(name)))
}

// freeName returns name, or "name (2)", "name (3)", ... whichever is free
// both in the database and on disk.
func (d *Drive) freeName(ctx context.Context, q querier, parentID, parentPath, name string, isDir bool) (string, error) {
	for i := 1; i < 10_000; i++ {
		candidate := name
		if i > 1 {
			candidate = names.Numbered(name, i, isDir)
		}
		if reserved, err := d.reservedVaultName(ctx, q, parentID, candidate); err != nil {
			return "", err
		} else if reserved {
			continue
		}
		if _, err := d.sibling(ctx, q, parentID, candidate); err == nil {
			continue
		} else if !errors.Is(err, ErrNotFound) {
			return "", err
		}
		if d.exists(filepath.Join(parentPath, candidate)) {
			continue
		}
		return candidate, nil
	}
	return "", ErrConflict
}

// --- Roots -------------------------------------------------------------------

// CreateRoot creates a user's root folder, in the transaction that creates the user.
func (d *Drive) CreateRoot(ctx context.Context, tx *sql.Tx, userID, username string) (Node, error) {
	now := d.now().UnixMilli()
	n := Node{ID: ids.New(), OwnerID: userID, Kind: "dir", Rev: 1, Mtime: now, CreatedAt: now}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, rev, mtime, created_at) VALUES (?, ?, NULL, '', '', 'dir', 1, ?, ?)`,
		n.ID, userID, now, now); err != nil {
		return Node{}, err
	}
	if err := d.insertChange(ctx, tx, n, "create", 0); err != nil {
		return Node{}, err
	}
	p := filepath.Join(d.filesDir, username)
	if err := d.ownFolder(p); err != nil {
		return Node{}, err
	}
	return n, d.recordStat(ctx, tx, n.ID, p)
}

func (d *Drive) Root(ctx context.Context, userID string) (Node, error) {
	return d.root(ctx, d.db, userID)
}

func (d *Drive) root(ctx context.Context, q querier, userID string) (Node, error) {
	return scanNode(q.QueryRowContext(ctx, `SELECT `+nodeCols+` FROM nodes WHERE owner_id = ? AND parent_id IS NULL`, userID))
}

// --- Reads -------------------------------------------------------------------

func (d *Drive) Get(ctx context.Context, userID, id string) (Node, error) {
	n, _, err := d.live(ctx, d.db, userID, id)
	return n, err
}

// Search finds the user's files and folders whose name contains q, ignoring
// case (in any script). Items in the trash, or inside trashed folders, are
// left out. At most limit results, folders first.
func (d *Drive) Search(ctx context.Context, userID, q string, limit int) ([]Node, error) {
	return d.SearchWith(ctx, userID, SearchQuery{Q: q}, limit)
}

// SearchFolders is the kind a search may be narrowed to besides the file Categories: folders only.
const SearchFolders = "folders"

// SearchQuery is what a search asks for (the owner, 2026-12-12): letters of the name and filters. Empty fields
// do not filter. With a filter set the name may be empty: all files over 1 GB, say.
type SearchQuery struct {
	Q             string
	Category      string   // SearchFolders, or one of Categories (files only)
	Ext           []string // endings without the dot, any case: "pdf"
	MinSize       int64    // bytes, files only
	ModifiedSince int64    // Unix milliseconds
	NoHidden      bool     // leave out a name beginning with a dot, or anything in a folder that has one
}

// Filtered says whether anything besides the name is asked for.
func (q SearchQuery) Filtered() bool {
	return q.Category != "" || len(q.Ext) > 0 || q.MinSize > 0 || q.ModifiedSince > 0
}

// SearchWith finds the user's items by letters of their name and the filters, outside the trash and the vault:
// folders first, then by name.
func (d *Drive) SearchWith(ctx context.Context, userID string, sq SearchQuery, limit int) ([]Node, error) {
	key := names.Key(strings.TrimSpace(typed(sq.Q)))
	out := []Node{}
	if key == "" && !sq.Filtered() {
		return out, nil
	}
	// The folders that show are walked once, and the rows gone through once, the database passing over what does not
	// fit: a search that finds little used to be asked for in pages, each of them sorting every file anew.
	tree, where, args := liveTree, `owner_id = ? AND trashed_at IS NULL AND parent_id IN (SELECT id FROM t)`+notVault(""), []any{userID, userID}
	if sq.NoHidden {
		tree = strings.Replace(liveTree, `n.trashed_at IS NULL`, `n.trashed_at IS NULL AND n.name NOT LIKE '.%'`, 1)
		where += ` AND name NOT LIKE '.%'`
	}
	like := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace
	if key != "" {
		where, args = where+` AND name_key LIKE ? ESCAPE '\'`, append(args, "%"+like(key)+"%")
	}
	switch {
	case sq.Category == SearchFolders:
		where += ` AND kind = 'dir'`
	case sq.Category != "":
		where, args = where+` AND kind = 'file' AND category = ?`, append(args, sq.Category)
	case len(sq.Ext) > 0 || sq.MinSize > 0:
		where += ` AND kind = 'file'`
	}
	if len(sq.Ext) > 0 {
		where += ` AND (` + strings.Repeat(`name_key LIKE ? ESCAPE '\' OR `, len(sq.Ext)-1) + `name_key LIKE ? ESCAPE '\')`
		for _, x := range sq.Ext {
			args = append(args, "%."+like(names.Key(strings.TrimPrefix(strings.TrimSpace(x), "."))))
		}
	}
	if sq.MinSize > 0 {
		where, args = where+` AND size >= ?`, append(args, sq.MinSize)
	}
	if sq.ModifiedSince > 0 {
		where, args = where+` AND mtime >= ?`, append(args, sq.ModifiedSince)
	}
	// A few more than asked for: each is looked at once again, by the rules the hits inside files go by.
	candidates, err := scanNodes(d.db.QueryContext(ctx, tree+`SELECT `+nodeCols+` FROM nodes WHERE `+where+` ORDER BY kind, name_key, id LIMIT ?`, append(args, limit+20)...))
	if err != nil {
		return nil, err
	}
	for _, n := range candidates {
		if len(out) < limit && d.searchMatch(ctx, userID, sq, n) {
			out = append(out, n)
		}
	}
	return out, nil
}

// searchMatch says whether n passes the query's filters (the name aside), and is live: no trashed folder above
// it.
func (d *Drive) searchMatch(ctx context.Context, userID string, sq SearchQuery, n Node) bool {
	if sq.Category == SearchFolders && !n.IsDir() || (sq.Category != "" && sq.Category != SearchFolders || len(sq.Ext) > 0 || sq.MinSize > 0) && n.IsDir() {
		return false
	}
	if sq.MinSize > 0 && n.Size < sq.MinSize || sq.ModifiedSince > 0 && n.Mtime < sq.ModifiedSince {
		return false
	}
	if len(sq.Ext) > 0 {
		ext := strings.TrimPrefix(strings.ToLower(path.Ext(n.Name)), ".")
		if !slices.ContainsFunc(sq.Ext, func(x string) bool { return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(x), ".")) == ext }) {
			return false
		}
	}
	if sq.Category != "" && sq.Category != SearchFolders && Category(nodeMime(n), n.Name) != sq.Category {
		return false
	}
	_, anc, err := d.live(ctx, d.db, userID, n.ID)
	return err == nil && !(sq.NoHidden && hiddenIn(n, anc))
}

// hiddenIn says whether n is hidden: its name or a folder's above it begins with a dot.
func hiddenIn(n Node, above []Node) bool {
	if strings.HasPrefix(n.Name, ".") {
		return true
	}
	for _, a := range above {
		if a.ParentID != nil && strings.HasPrefix(a.Name, ".") {
			return true
		}
	}
	return false
}

// NodeRev returns a node's current revision; ok is false if it no longer exists.
func (d *Drive) NodeRev(ctx context.Context, id string) (rev int64, ok bool) {
	err := d.db.QueryRowContext(ctx, `SELECT rev FROM nodes WHERE id = ?`, id).Scan(&rev)
	return rev, err == nil
}

// Path returns the folders from the root down to and including the node.
func (d *Drive) Path(ctx context.Context, userID, id string) ([]Node, error) {
	_, anc, err := d.live(ctx, d.db, userID, id)
	if err != nil {
		return nil, err
	}
	slices.Reverse(anc)
	return anc, nil
}

// List returns a folder's children: folders first, then by name.
func (d *Drive) List(ctx context.Context, userID, parentID string) ([]Node, error) {
	if _, _, err := d.liveDir(ctx, d.db, userID, parentID); err != nil {
		return nil, err
	}
	return scanNodes(d.db.QueryContext(ctx,
		`SELECT `+nodeCols+` FROM nodes WHERE parent_id = ? AND trashed_at IS NULL`+notVault("")+` ORDER BY kind, name_key`, parentID))
}

// ListPage is a part of a folder, in List's order (K819): limit items from offset, and how many it holds in
// all. A folder of tens of thousands shows its first part at once while the rest comes.
func (d *Drive) ListPage(ctx context.Context, userID, parentID string, offset, limit int) ([]Node, int, error) {
	if _, _, err := d.liveDir(ctx, d.db, userID, parentID); err != nil {
		return nil, 0, err
	}
	var total int
	if err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM nodes WHERE parent_id = ? AND trashed_at IS NULL`+notVault(""), parentID).Scan(&total); err != nil {
		return nil, 0, err
	}
	items, err := scanNodes(d.db.QueryContext(ctx,
		`SELECT `+nodeCols+` FROM nodes WHERE parent_id = ? AND trashed_at IS NULL`+notVault("")+` ORDER BY kind, name_key, id LIMIT ? OFFSET ?`, parentID, limit, offset))
	return items, total, err
}

// ListTrash returns items the user moved to the trash, newest first.
func (d *Drive) ListTrash(ctx context.Context, userID string) ([]Node, error) {
	return scanNodes(d.db.QueryContext(ctx,
		`SELECT `+nodeCols+` FROM nodes WHERE owner_id = ? AND trashed_at > 0 ORDER BY trashed_at DESC`, userID))
}

// Open opens a file's current content for reading.
func (d *Drive) Open(ctx context.Context, userID, id string) (*os.File, Node, error) {
	for tries := 0; ; tries++ {
		f, n, err := d.open(ctx, func() (Node, []Node, error) { return d.live(ctx, d.db, userID, id) })
		if err != nil {
			return nil, Node{}, err
		}
		// It may have been replaced between the look at the list and the opening, before the list says so or after. What was opened
		// then is whole, and another content than n's: a download that goes on from there would be made of two (2026-12-31).
		var rev int64
		var at sql.NullInt64
		fi, err := f.Stat()
		if err == nil {
			err = d.db.QueryRowContext(ctx, `SELECT rev, disk_mtime FROM nodes WHERE id = ?`, id).Scan(&rev, &at)
		}
		if err == nil && rev != n.Rev && tries < 3 {
			f.Close()
			continue
		}
		if err != nil || rev != n.Rev || fi.Size() != n.Size || at.Valid && fi.ModTime().UnixNano() != at.Int64 {
			n.Unsure, n.ContentHash = true, nil
		}
		return f, n, nil
	}
}

var openFails atomic.Pointer[func(p string) error] // tests imagine a server that has too much open

func mayOpen(p string) error {
	if fails := openFails.Load(); fails != nil {
		return (*fails)(p)
	}
	return nil
}

// IsBusy says whether err is of a moment in which the server, or the whole machine, had no more files to open or no memory.
func IsBusy(err error) bool {
	return errors.Is(err, ErrBusy) || errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) || errors.Is(err, syscall.ENOMEM)
}

// open opens the file that find names, with its ancestors. A folder on the way may be getting another name at this very moment, and the disk
// has it a little before the list does: what is not where the list says is looked up once more while nothing is being changed.
func (d *Drive) open(ctx context.Context, find func() (Node, []Node, error)) (*os.File, Node, error) {
	d.reachesDisks()
	for again := false; ; again = true {
		n, anc, err := find()
		if err != nil {
			return nil, Node{}, err
		}
		if n.IsDir() {
			return nil, Node{}, ErrIsDir
		}
		p, err := d.diskPath(ctx, d.db, anc)
		if err != nil {
			return nil, Node{}, err
		}
		// Never follow a symlink someone put in place of the file or of a folder
		// on the way: it could point anywhere on the server (see safefs.go).
		f, err := d.openRead(p)
		if err == nil {
			return f, n, nil
		}
		// The file is there, and nothing may be concluded from this about it.
		if IsBusy(err) {
			return nil, Node{}, fmt.Errorf("%w: %w", ErrBusy, err)
		}
		if !again && errors.Is(err, fs.ErrNotExist) {
			d.mu.Lock()
			defer d.mu.Unlock()
			continue
		}
		if m, on := d.diskAt(p); on && !m.ready() {
			return nil, Node{}, onDiskAway{}
		}
		if err := d.StorageProblem(); err != nil {
			return nil, Node{}, err
		}
		d.log.Warn("file missing, not a regular file, or reached through a link on disk", "node", n.ID, "path", p, "err", err)
		return nil, Node{}, ErrNotFound
	}
}

// Trashed is a file in the trash, or inside a folder there; for its picture, which needs no file.
func (d *Drive) Trashed(ctx context.Context, userID, id string) (Node, error) {
	n, err := d.node(ctx, d.db, userID, id)
	if err != nil {
		return Node{}, err
	}
	anc, err := d.ancestors(ctx, d.db, id)
	if err != nil {
		return Node{}, err
	}
	if trashedAt(anc) < 0 {
		return Node{}, ErrNotInTrash
	}
	return n, nil
}

// OpenTrashed opens a file that was moved to the trash itself, for its
// thumbnail. Items inside a trashed folder are not listed, so not reachable.
func (d *Drive) OpenTrashed(ctx context.Context, userID, id string) (*os.File, Node, error) {
	return d.open(ctx, func() (Node, []Node, error) {
		n, err := d.node(ctx, d.db, userID, id)
		if err != nil {
			return Node{}, nil, err
		}
		anc, err := d.ancestors(ctx, d.db, id)
		if err == nil && trashedAt(anc) < 0 { // in the trash, or inside a folder there (K815)
			err = ErrNotInTrash
		}
		return n, anc, err
	})
}

// --- Access below a shared folder ---------------------------------------------
//
// Share links reach nodes only inside the shared node. Every request checks
// the full chain of ancestors: the node must be the shared node or below it,
// owned by the same user, and nothing on the way may be in the trash.

// within returns the node, its ancestors up to the root, and how many of
// them (counting the node) lie inside rootID.
func (d *Drive) within(ctx context.Context, ownerID, rootID, id string) (Node, []Node, int, error) {
	n, anc, err := d.live(ctx, d.db, ownerID, id)
	if err != nil {
		return Node{}, nil, 0, err
	}
	for i, a := range anc {
		if a.ID == rootID {
			return n, anc, i + 1, nil
		}
	}
	return Node{}, nil, 0, ErrNotFound
}

// GetWithin returns a node inside the shared node rootID.
func (d *Drive) GetWithin(ctx context.Context, ownerID, rootID, id string) (Node, error) {
	n, _, _, err := d.within(ctx, ownerID, rootID, id)
	return n, err
}

// GetWithinAny is GetWithin for a link for several items (K813): the node, and which of roots holds it.
// One look at the node's ancestors, however many roots.
func (d *Drive) GetWithinAny(ctx context.Context, ownerID string, roots []string, id string) (Node, string, error) {
	n, anc, err := d.live(ctx, d.db, ownerID, id)
	if err != nil {
		return Node{}, "", err
	}
	in := make(map[string]bool, len(roots))
	for _, r := range roots {
		in[r] = true
	}
	for _, a := range anc {
		if in[a.ID] {
			return n, a.ID, nil
		}
	}
	return Node{}, "", ErrNotFound
}

// ListWithin lists a folder inside the shared node rootID.
func (d *Drive) ListWithin(ctx context.Context, ownerID, rootID, id string) ([]Node, error) {
	n, _, _, err := d.within(ctx, ownerID, rootID, id)
	if err != nil {
		return nil, err
	}
	if !n.IsDir() {
		return nil, ErrNotDir
	}
	return scanNodes(d.db.QueryContext(ctx,
		`SELECT `+nodeCols+` FROM nodes WHERE parent_id = ? AND trashed_at IS NULL ORDER BY kind, name_key`, id))
}

// PathWithin returns the folders from the shared node down to the node.
func (d *Drive) PathWithin(ctx context.Context, ownerID, rootID, id string) ([]Node, error) {
	_, anc, inside, err := d.within(ctx, ownerID, rootID, id)
	if err != nil {
		return nil, err
	}
	path := slices.Clone(anc[:inside])
	slices.Reverse(path)
	return path, nil
}

// OpenWithin opens a file inside the shared node rootID.
func (d *Drive) OpenWithin(ctx context.Context, ownerID, rootID, id string) (*os.File, Node, error) {
	return d.open(ctx, func() (Node, []Node, error) {
		n, anc, _, err := d.within(ctx, ownerID, rootID, id)
		return n, anc, err
	})
}

// --- Writes ------------------------------------------------------------------

// afterCommit registers f to run after the current write commits. Only call
// it from inside a write function.
func (d *Drive) afterCommit(f func()) { d.after = append(d.after, f) }

// write runs fn in a transaction while holding the write lock. fn returns an
// undo function for its disk changes, which runs if the commit fails. Cleanup
// that must only happen once the change is durable goes in afterCommit.
// Its turn come, it asks allowedNow first.
func (d *Drive) write(ctx context.Context, fn func(tx *sql.Tx) (undo func(), err error)) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.renameBackLate()
	if err := allowedNow(ctx); err != nil {
		return err
	}
	d.after = nil
	d.movedMu.Lock()
	d.moved = nil
	d.movedMu.Unlock()
	d.changed = map[string]bool{}
	// The one who asked may go at any moment; the transaction does not end with them. Cut while it is being
	// committed, PostgreSQL may have kept it and the driver says it failed: the disk would be put back and the
	// database not.
	tx, err := d.db.BeginTx(context.WithoutCancel(ctx), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	undo, err := fn(tx)
	if err == nil && ctx.Err() != nil { // gone before the commit: nothing happened
		if undo != nil {
			undo()
		}
		return ctx.Err()
	}
	if err != nil {
		return d.OrAway(err)
	}
	if d.beforeCommit != nil {
		if err := d.beforeCommit(); err != nil {
			return err
		}
	}
	// A file that was not there may be missing, or its disk: what was done about it holds only for the first. On PostgreSQL nothing else would say so.
	if err := d.StorageProblem(); err != nil {
		if undo != nil {
			undo()
		}
		return err
	}
	if err := tx.Commit(); err != nil {
		if undo != nil {
			undo()
		}
		return err
	}
	for _, f := range d.after {
		f()
	}
	d.after = nil
	for owner := range d.changed {
		d.events.publish(owner)
	}
	return nil
}

// lateBack is a rename that has still to be undone, on a disk that went in the middle of it, or with no to, a folder made there.
type lateBack struct {
	disk, from, to string
	was            fs.FileInfo // what the rename had put at from, where that is known: another disk may be in the place of this one by then
}

// renameBack undoes a rename of a write that did not go through. The disk may have gone just then: what cannot be taken back now is before the
// next write (renameBackLate). Only call it from inside a write function or as what it returned.
func (d *Drive) renameBack(from, to string) {
	d.undoOrLate(lateBack{disk: d.attachedDiskOf(from, to), from: from, to: to})
}

// removeBack is renameBack for a folder that was made: it goes again, unless something is in it by now.
func (d *Drive) removeBack(p string) { d.undoOrLate(lateBack{disk: d.attachedDiskOf(p), from: p}) }

// undoOrLate does it now, or notes it for when the disk is there again.
func (d *Drive) undoOrLate(l lateBack) {
	d.movedMu.Lock()
	l.was = d.moved[l.from]
	d.movedMu.Unlock()
	// What is of the same disk goes in its order: a place may be free only once the one before is back.
	if !slices.ContainsFunc(d.late, func(o lateBack) bool { return o.disk == l.disk }) && !IsAway(d.undoStep(l)) {
		return
	}
	d.late = append(d.late, l)
}

var errOther = errors.New("another disk is in its place, or the file was changed there")

// undoStep does it, and answers that the disk is away wherever it may be that: a step left out for "nothing is there" lets the next one find its
// place taken, and what was replaced has no place to go back to.
func (d *Drive) undoStep(l lateBack) error {
	for tries := 1; ; tries++ {
		var err error
		if l.was != nil {
			if now, lerr := d.lstat(l.from); lerr == nil && !sameAfterwards(l.was, now) {
				return errOther
			}
		}
		if l.to == "" {
			err = d.remove(l.from)
		} else {
			err = d.rename(l.from, l.to)
		}
		if err = d.OrAway(err); !errors.Is(err, fs.ErrNotExist) || tries == 5 || !d.exists(l.from) {
			return err
		} // it was away for a moment, and what is to go back is there
	}
}

// attachedDiskOf is the attached disk one of these is on, or "".
func (d *Drive) attachedDiskOf(paths ...string) string {
	for _, p := range paths {
		if m, _, ok := d.inKeptOnDisk(p); ok {
			return m.Path
		}
		if m, ok := d.diskAt(p); ok {
			return m.Path
		}
	}
	return ""
}

// IsAway says that something failed because the disk it is on is not there.
func IsAway(err error) bool {
	return errors.Is(err, ErrDiskAway) || errors.Is(err, ErrStorageUnavailable) || errors.Is(err, ErrStorageOffline)
}

// renameBackLate takes back what renameBack could not, once the disk is there again, before anything else is changed: what comes next goes by
// what is where, and a scan does not look for what is missing in a folder that has gone to the trash since. After a stop of the server the
// first scan puts it back instead (interrupted.go).
func (d *Drive) renameBackLate() {
	if len(d.late) == 0 {
		return
	}
	var still []lateBack
	away := map[string]bool{}
	for _, l := range d.late {
		if !away[l.disk] {
			var err error
			if l.to != "" {
				_, err = d.lstat(filepath.Dir(l.to)) // never made: a disk that is attached no more has no place to go back to
			}
			if err = d.OrAway(err); err == nil {
				err = d.undoStep(l)
			}
			if err != nil && !IsAway(err) && !errors.Is(err, fs.ErrNotExist) {
				d.log.Warn("a change that did not go through could not be taken back; the next scan looks for it", "from", l.from, "to", l.to, "err", err)
			}
			away[l.disk] = IsAway(err)
		}
		if away[l.disk] {
			still = append(still, l)
		}
	}
	d.late = still
}

// Mkdir creates a folder. With existOK, an existing folder of the same name
// is returned instead of an error (used when uploading folder trees).
func (d *Drive) Mkdir(ctx context.Context, userID, parentID, name string, existOK bool) (Node, error) {
	name, err := names.Clean(name)
	if err != nil {
		return Node{}, err
	}
	var out Node
	err = d.write(ctx, func(tx *sql.Tx) (func(), error) {
		_, anc, err := d.liveDir(ctx, tx, userID, parentID)
		if err != nil {
			return nil, err
		}
		if existing, err := d.sibling(ctx, tx, parentID, name); err == nil {
			if existOK && existing.IsDir() {
				out = existing
				return nil, nil
			}
			return nil, ErrConflict
		} else if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		if err := d.fits(ctx, tx, anc, name, nil); err != nil {
			return nil, err
		}
		parentPath, err := d.diskPath(ctx, tx, anc)
		if err != nil {
			return nil, err
		}
		now := d.now().UnixMilli()
		out = Node{ID: ids.New(), OwnerID: userID, ParentID: &parentID, Name: name, Kind: "dir", Rev: 1, Mtime: now, CreatedAt: now}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, rev, mtime, created_at) VALUES (?, ?, ?, ?, ?, 'dir', 1, ?, ?)`,
			out.ID, userID, parentID, name, names.Key(name), now, now); err != nil {
			return nil, err
		}
		if err := d.logChange(ctx, tx, out, "create"); err != nil {
			return nil, err
		}
		p := filepath.Join(parentPath, name)
		if err := d.mkdir(p); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return nil, ErrDiskConflict
			}
			return nil, err
		}
		if err := d.recordStat(ctx, tx, out.ID, p); err != nil {
			d.remove(p)
			return nil, err
		}
		return func() { d.removeBack(p) }, nil
	})
	return out, err
}

// Change describes a rename and/or move. Nil fields stay as they are.
type Change struct {
	Name     *string `json:"name"`
	ParentID *string `json:"parent_id"`
}

// Update renames and/or moves a node. baseRev must be the node's current
// revision, so a client never overwrites a change it has not seen.
func (d *Drive) Update(ctx context.Context, userID, id string, baseRev int64, c Change) (Node, error) {
	if c.ParentID != nil {
		// To another disk: copied, compared, then the original to its trash (ADR 0044).
		if across, err := d.acrossDisks(ctx, userID, id, *c.ParentID); err != nil {
			return Node{}, err
		} else if across {
			return d.moveAcross(ctx, userID, id, baseRev, *c.ParentID, c.Name)
		}
	}
	var out Node
	err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
		n, undo, _, err := d.updateTx(ctx, tx, userID, id, baseRev, c, true)
		out = n
		return undo, err
	})
	return out, err
}

// updateTx is Update's change, in a transaction under way: the node, how to put the file back, and the
// folder it went into, to be flushed by the caller when [sync] is false (many at once flush each folder once).
func (d *Drive) updateTx(ctx context.Context, tx *sql.Tx, userID, id string, baseRev int64, c Change, sync bool) (Node, func(), string, error) {
	n, anc, err := d.live(ctx, tx, userID, id)
	if err != nil {
		return Node{}, nil, "", err
	}
	if n.ParentID == nil {
		return Node{}, nil, "", ErrRoot
	}
	if n.Rev != baseRev {
		return Node{}, nil, "", ErrStale
	}
	name, parentID := n.Name, *n.ParentID
	if c.Name != nil {
		if name, err = names.Clean(*c.Name); err != nil {
			return Node{}, nil, "", err
		}
	}
	newParentAnc := anc[1:]
	if c.ParentID != nil && *c.ParentID != parentID {
		parentID = *c.ParentID
		if _, newParentAnc, err = d.liveDir(ctx, tx, userID, parentID); err != nil {
			return Node{}, nil, "", err
		}
		if mayLand(ctx, newParentAnc) != nil { // a member's: the owner took that folder out of the shared one just now
			return Node{}, nil, "", ErrNotFound
		}
		for _, a := range newParentAnc {
			if a.ID == n.ID {
				return Node{}, nil, "", ErrCycle
			}
		}
	}
	if name == n.Name && parentID == *n.ParentID {
		return n, nil, "", nil
	}
	if reserved, err := d.reservedVaultName(ctx, tx, parentID, name); err != nil {
		return Node{}, nil, "", err
	} else if reserved {
		return Node{}, nil, "", ErrVaultFolder
	}
	if s, err := d.sibling(ctx, tx, parentID, name); err == nil && s.ID != n.ID {
		return Node{}, nil, "", ErrConflict
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		return Node{}, nil, "", err
	}

	if err := d.fits(ctx, tx, newParentAnc, name, anc); err != nil {
		return Node{}, nil, "", err
	}

	oldPath, err := d.diskPath(ctx, tx, anc)
	if err != nil {
		return Node{}, nil, "", err
	}
	parentPath, err := d.diskPath(ctx, tx, newParentAnc)
	if err != nil {
		return Node{}, nil, "", err
	}
	newPath := filepath.Join(parentPath, name)

	// It keeps its date, as on any disk: for a photo that says nothing of itself that is all there is of when it was taken.
	n.Name, n.ParentID, n.Rev = name, &parentID, n.Rev+1
	if _, err := tx.ExecContext(ctx,
		`UPDATE nodes SET name = ?, name_key = ?, moved_at = CASE WHEN parent_id = ? THEN moved_at ELSE ? END, parent_id = ?, rev = ? WHERE id = ?`,
		n.Name, names.Key(n.Name), parentID, d.now().UnixMilli(), parentID, n.Rev, n.ID); err != nil {
		return Node{}, nil, "", err
	}
	if err := d.logChange(ctx, tx, n, "move"); err != nil {
		return Node{}, nil, "", err
	}
	if err := d.renameMaybeSync(oldPath, newPath, sync); err != nil {
		return Node{}, nil, "", err
	}
	if err := d.recordStat(ctx, tx, n.ID, newPath); err != nil {
		d.renameBack(newPath, oldPath)
		return Node{}, nil, "", err
	}
	return n, func() { d.renameBack(newPath, oldPath) }, parentPath, nil
}

// Trash moves a node (and everything inside it) to the trash.
func (d *Drive) Trash(ctx context.Context, userID, id string, baseRev int64) error {
	return d.TrashChecked(ctx, userID, id, baseRev, false)
}

// TrashChecked can require a folder to be empty under the same lock.
func (d *Drive) TrashChecked(ctx context.Context, userID, id string, baseRev int64, emptyOnly bool) error {
	return d.trashIf(ctx, userID, id, baseRev, func(tx *sql.Tx) (bool, error) {
		if !emptyOnly {
			return true, nil
		}
		var held bool // a file holds nothing
		err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM nodes WHERE parent_id = ? AND trashed_at IS NULL)", id).Scan(&held)
		return !held, err
	})
}

// trashIf moves an item to the trash if may says so, asked under the same lock; else it answers ErrStale.
func (d *Drive) trashIf(ctx context.Context, userID, id string, baseRev int64, may func(tx *sql.Tx) (bool, error)) error {
	return d.write(ctx, func(tx *sql.Tx) (func(), error) { return d.trashTx(ctx, tx, userID, id, baseRev, may) })
}

// trashTx is trashIf's change, in a transaction under way: how to put the file back.
func (d *Drive) trashTx(ctx context.Context, tx *sql.Tx, userID, id string, baseRev int64, may func(tx *sql.Tx) (bool, error)) (func(), error) {
	n, anc, err := d.live(ctx, tx, userID, id)
	if err != nil {
		return nil, err
	}
	if n.ParentID == nil {
		return nil, ErrRoot
	}
	if n.Rev != baseRev {
		return nil, ErrStale
	}
	if may != nil {
		if ok, err := may(tx); err != nil {
			return nil, err
		} else if !ok {
			return nil, ErrStale
		}
	}
	from, err := d.diskPath(ctx, tx, anc)
	if err != nil {
		return nil, err
	}
	if err := d.checkWrite(from); err != nil {
		return nil, err // before anything is made on a disk that is away
	}
	if from, err = d.liesAt(ctx, tx, n.ID, from, orphans{}); err != nil {
		return nil, err
	}
	now := d.now().UnixMilli()
	n.Rev++
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET trashed_at = ?, rev = ? WHERE id = ?`, now, n.Rev, n.ID); err != nil {
		return nil, err
	}
	if err := d.logChange(ctx, tx, n, "trash"); err != nil {
		return nil, err
	}
	trash, err := d.trashOf(ctx, tx, anc)
	if err != nil {
		return nil, err
	}
	if err := d.makeTrash(trash); err != nil {
		return nil, err
	}
	if from == "" {
		return nil, nil // nothing on the disk to move: its rows alone go to the trash (K1792)
	}
	to := filepath.Join(trash, n.ID)
	if err := d.rename(from, to); from != to && err != nil {
		return nil, err
	}
	if err := d.recordStat(ctx, tx, n.ID, to); err != nil {
		d.renameBack(to, from)
		return nil, err
	}
	return func() { d.renameBack(to, from) }, nil
}

// goneFromDisk reports whether what is at p is gone from the disk while the folder that held it is there
// (K1792: the rows left of a disk taken away by an older version could not be deleted, the move to the
// trash failing on nothing to move). Such an item's rows go to the trash alone. A storage that is not
// mounted has its folders missing too, the person's own first, so it is never taken for it; nor is anything
// that is there.
func (d *Drive) goneFromDisk(p string) bool {
	if _, err := d.lstat(p); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	fi, err := d.lstat(filepath.Dir(p))
	return err == nil && fi.IsDir()
}

// Restore moves an item out of the trash, back to its folder if that still
// exists, otherwise to the root. A name clash is resolved by numbering.
func (d *Drive) Restore(ctx context.Context, userID, id string) (Node, error) {
	var out Node
	err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
		n, undo, _, err := d.restoreTx(ctx, tx, userID, id, true)
		out = n
		return undo, err
	})
	return out, err
}

// topFor is where an item in the trash goes when the folder it was in is gone, given its ancestors: the top of
// the disk it was on, if it was on one, so that it stays there (ADR 0044); else My files.
func (d *Drive) topFor(ctx context.Context, tx *sql.Tx, userID string, anc []Node) (Node, []Node, error) {
	trash, err := d.trashOf(ctx, tx, anc)
	if err != nil {
		return Node{}, nil, err
	}
	if trash != d.trashDir && len(anc) >= 2 {
		if top, topAnc, err := d.liveDir(ctx, tx, userID, anc[len(anc)-2].ID); err == nil {
			return top, topAnc, nil
		}
	}
	root, err := d.root(ctx, tx, userID)
	return root, []Node{root}, err
}

// restoreTx is Restore's change, in a transaction under way: the node, how to put the file back, and the
// folder it went into, to be flushed by the caller when [sync] is false.
func (d *Drive) restoreTx(ctx context.Context, tx *sql.Tx, userID, id string, sync bool) (Node, func(), string, error) {
	n, err := d.node(ctx, tx, userID, id)
	if err != nil {
		return Node{}, nil, "", err
	}
	if n.TrashedAt == nil {
		// Inside a folder in the trash (K815): back to its place, its folders made again there.
		anc, err := d.ancestors(ctx, tx, id)
		if err != nil {
			return Node{}, nil, "", err
		}
		top := trashedAt(anc)
		if top < 0 {
			return Node{}, nil, "", ErrNotInTrash
		}
		back, undo, err := d.restoreFrom(ctx, tx, userID, anc, top)
		return back, undo, "", err
	}
	parentID := *n.ParentID
	anc, err := d.ancestors(ctx, tx, n.ID)
	if err != nil {
		return Node{}, nil, "", err
	}
	trash, err := d.trashOf(ctx, tx, anc)
	if err != nil {
		return Node{}, nil, "", err
	}
	_, parentAnc, err := d.liveDir(ctx, tx, userID, parentID)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNotDir) {
		var top Node
		if top, parentAnc, err = d.topFor(ctx, tx, userID, anc); err != nil {
			return Node{}, nil, "", err
		}
		parentID = top.ID
	} else if err != nil {
		return Node{}, nil, "", err
	}
	if err := mayLand(ctx, parentAnc); err != nil {
		return Node{}, nil, "", err
	}
	parentPath, err := d.diskPath(ctx, tx, parentAnc)
	if err != nil {
		return Node{}, nil, "", err
	}
	name, err := d.freeName(ctx, tx, parentID, parentPath, n.Name, n.IsDir())
	if err != nil {
		return Node{}, nil, "", err
	}
	n.Name, n.ParentID, n.TrashedAt, n.Rev = name, &parentID, nil, n.Rev+1
	if _, err := tx.ExecContext(ctx,
		`UPDATE nodes SET trashed_at = NULL, moved_at = CASE WHEN parent_id = ? THEN moved_at ELSE ? END, parent_id = ?, name = ?, name_key = ?, rev = ? WHERE id = ?`,
		parentID, d.now().UnixMilli(), parentID, name, names.Key(name), n.Rev, n.ID); err != nil {
		return Node{}, nil, "", err
	}
	if err := d.logChange(ctx, tx, n, "restore"); err != nil {
		return Node{}, nil, "", err
	}
	from, to := filepath.Join(trash, n.ID), filepath.Join(parentPath, name)
	if err := d.checkWrite(to); err != nil {
		return Node{}, nil, "", err // a disk that is away has nothing in its trash either
	}
	if _, err := d.lstat(from); errors.Is(err, fs.ErrNotExist) {
		return n, nil, "", nil // went to the trash with nothing on the disk (K1792): its rows alone come back
	}
	if err := d.renameMaybeSync(from, to, sync); err != nil {
		return Node{}, nil, "", err
	}
	if err := d.recordStat(ctx, tx, n.ID, to); err != nil {
		d.renameBack(to, from)
		return Node{}, nil, "", err
	}
	return n, func() { d.renameBack(to, from) }, parentPath, nil
}

// Purge deletes an item in the trash for good: it is gone for everyone at once, and its rows and files go in
// the background (ADR 0053).
func (d *Drive) Purge(ctx context.Context, userID, id string) error {
	return d.write(ctx, func(tx *sql.Tx) (func(), error) { return nil, d.purgeTx(ctx, tx, userID, id) })
}

// Scrub empties the write-ahead log. The database overwrites what is deleted from
// it, but the log holds the old pages until they are written back, and a file
// deleted for good must not stay readable there by its name or the text the search
// index keeps of it. A long read can hold this up: then the next housekeeping does it.
func (d *Drive) Scrub(ctx context.Context) {
	if d.postgres {
		return // PostgreSQL's own (VACUUM): ADR 0040
	}
	c, err := d.db.Conn(ctx)
	if err != nil {
		return
	}
	defer c.Close()
	// Most of it is written back without holding anyone up. Emptying the log then keeps every writer waiting
	// for as long as someone still reads an older state: a moment is given for that, not the ten seconds a
	// write waits for its turn, and it is tried a few times.
	var busy, pages, moved int
	checkpoint := func(how string) error {
		return c.QueryRowContext(ctx, `PRAGMA wal_checkpoint(`+how+`)`).Scan(&busy, &pages, &moved)
	}
	var usual int
	if err = c.QueryRowContext(ctx, `PRAGMA busy_timeout`).Scan(&usual); err == nil {
		_, err = c.ExecContext(ctx, `PRAGMA busy_timeout = 100`)
		defer c.ExecContext(context.WithoutCancel(ctx), fmt.Sprintf(`PRAGMA busy_timeout = %d`, usual))
	}
	for try := 0; err == nil && try < 5; try++ {
		if try > 0 {
			if rest(ctx, 300*time.Millisecond) != nil {
				return
			}
		}
		if err = checkpoint("PASSIVE"); err != nil {
			break
		}
		if err = checkpoint("TRUNCATE"); err == nil && busy == 0 {
			return
		}
	}
	if err != nil && ctx.Err() == nil {
		d.log.Warn("emptying the write-ahead log failed", "err", err)
	}
}

// purgeTx marks a node in the trash as being deleted for good, in a transaction under way.
func (d *Drive) purgeTx(ctx context.Context, tx *sql.Tx, userID, id string) error {
	n, err := d.node(ctx, tx, userID, id)
	if err != nil {
		return err
	}
	anc, err := d.ancestors(ctx, tx, n.ID) // they say which trash it is in
	if err != nil {
		return err
	}
	if n.TrashedAt == nil {
		return ErrNotInTrash
	}
	trash, err := d.trashOf(ctx, tx, anc)
	if err != nil {
		return err
	}
	path := n.ID // in the data folder's own trash, wherever that is by then
	if trash != d.trashDir {
		path = filepath.Join(trash, n.ID)
	}
	return d.markDeleted(ctx, tx, n, path)
}

func scanSums(rows *sql.Rows, err error) ([]string, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var sum string
		if err := rows.Scan(&sum); err != nil {
			return nil, err
		}
		out = append(out, sum)
	}
	return out, rows.Err()
}

// removeUnreferenced deletes the stored contents of these versions that no version refers to any
// more, each checked under the write lock as CollectVersionBlobs does.
func (d *Drive) removeUnreferenced(ctx context.Context, sums []string) {
	for _, sum := range sums {
		if len(sum) < 3 || strings.ContainsAny(sum, `/\.`) {
			continue
		}
		d.mu.Lock()
		var refs int
		if err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM node_versions WHERE content_hash = ?`, sum).Scan(&refs); err == nil && refs == 0 {
			if err := os.Remove(d.versionBlob(sum)); err != nil && !errors.Is(err, os.ErrNotExist) {
				d.log.Warn("purge: an old version stays until the next collection", "err", err)
			}
		}
		d.mu.Unlock()
	}
}

// EmptyTrash deletes everything in the user's trash for good, as Purge does one. It answers how many.
func (d *Drive) EmptyTrash(ctx context.Context, userID string) (int, error) {
	items, err := d.ListTrash(ctx, userID)
	if err != nil {
		return 0, err
	}
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	purged, refused, err := d.PurgeMany(ctx, userID, ids)
	for _, r := range refused {
		if !errors.Is(r.Err, ErrNotFound) && !errors.Is(r.Err, ErrNotInTrash) { // gone meanwhile: nothing to do
			return len(purged), r.Err
		}
	}
	return len(purged), err
}

// --- Change journal ----------------------------------------------------------

type ChangeEntry struct {
	Seq    int64  `json:"seq"`
	NodeID string `json:"node_id"`
	Op     string `json:"op"`
	Rev    int64  `json:"rev"`
	Node   *Node  `json:"node,omitempty"`
}

// Changes returns journal entries after cursor and the new cursor.
func (d *Drive) Changes(ctx context.Context, userID string, cursor int64, limit int) ([]ChangeEntry, int64, bool, error) {
	rows, err := d.db.QueryContext(ctx, `
		SELECT c.seq, c.node_id, c.op, c.rev, `+prefixed("n.", nodeCols)+`
		FROM change_log c LEFT JOIN nodes n ON n.id = c.node_id
		WHERE c.owner_id = ? AND c.seq > ? ORDER BY c.seq LIMIT ?`, userID, cursor, limit+1)
	if err != nil {
		return nil, 0, false, err
	}
	defer rows.Close()
	out := []ChangeEntry{}
	for rows.Next() {
		var e ChangeEntry
		var n nullableNode
		if err := rows.Scan(append([]any{&e.Seq, &e.NodeID, &e.Op, &e.Rev}, n.dest()...)...); err != nil {
			return nil, 0, false, err
		}
		if e.Node = n.node(); e.Node != nil && e.Node.TrashedAt != nil && *e.Node.TrashedAt <= 0 {
			e.Node = nil // being deleted for good, or locked: gone for everyone (ADR 0053, 0064)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, false, err
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	next := cursor
	if len(out) > 0 {
		next = out[len(out)-1].Seq
	}
	return out, next, more, nil
}

// Mark stands for the newest entry of the journal, whoever's it is. known is one given before, and cursor how far somebody read: when
// the journal never got there, or has another entry in the place of known, the server is as it was some time ago (a backup put back),
// and has lost what came after. Entries go with their account, so one that is missing says nothing, and the numbers that were given
// are counted by the database, not by what is left of them.
func (d *Drive) Mark(ctx context.Context, known string, cursor int64) (now string, wentBack bool, err error) {
	entry := func(where string, args ...any) (mark string, err error) {
		var node, op string
		var seq, rev, at int64
		err = d.db.QueryRowContext(ctx, `SELECT seq, node_id, op, rev, at FROM change_log `+where, args...).Scan(&seq, &node, &op, &rev, &at)
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		sum := sha256.Sum256(fmt.Appendf(nil, "%s %s %d %d", node, op, rev, at)) // not whose it is, nor what
		return fmt.Sprintf("%d-%x", seq, sum[:8]), err
	}
	if now, err = entry(`ORDER BY seq DESC LIMIT 1`); err != nil {
		return "", false, err
	}
	n, _, _ := strings.Cut(known, "-")
	seq, err := strconv.ParseInt(n, 10, 64)
	if err != nil {
		seq = 0 // none, or not one of ours
	}
	given := `SELECT COALESCE(max(seq), 0) FROM sqlite_sequence WHERE name = 'change_log'`
	if dbpkg.DialectOf(d.db) == dbpkg.Postgres {
		given = `SELECT COALESCE(pg_sequence_last_value(pg_get_serial_sequence('change_log', 'seq')::regclass), 0)`
	}
	var last int64
	if err := d.db.QueryRowContext(ctx, given).Scan(&last); err != nil {
		return "", false, err
	}
	if max(seq, cursor) > last {
		return now, true, nil
	}
	if seq == 0 {
		return now, false, nil
	}
	there, err := entry(`WHERE seq = ?`, seq)
	return now, there != "" && there != known, err
}

type nullableNode struct {
	id, owner, name, kind     sql.NullString
	parent, hash, mime        sql.NullString
	size, rev, mtime, created sql.NullInt64
	trashed, edited           sql.NullInt64
}

func (n *nullableNode) dest() []any {
	return []any{&n.id, &n.owner, &n.parent, &n.name, &n.kind, &n.size, &n.hash, &n.mime, &n.rev, &n.mtime, &n.created, &n.trashed, &n.edited}
}

func (n *nullableNode) node() *Node {
	if !n.id.Valid {
		return nil
	}
	str := func(s sql.NullString) *string {
		if !s.Valid {
			return nil
		}
		return &s.String
	}
	var trashed, edited *int64
	if n.trashed.Valid {
		trashed = &n.trashed.Int64
	}
	if n.edited.Valid {
		edited = &n.edited.Int64
	}
	return &Node{ID: n.id.String, OwnerID: n.owner.String, ParentID: str(n.parent), Name: n.name.String, Kind: n.kind.String,
		Size: n.size.Int64, ContentHash: str(n.hash), Mime: str(n.mime), Rev: n.rev.Int64, Mtime: n.mtime.Int64,
		CreatedAt: n.created.Int64, TrashedAt: trashed, EditedFrom: edited}
}
