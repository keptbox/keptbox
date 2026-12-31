package drive

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zeebo/blake3"

	"github.com/keptbox/keptbox/server/internal/filetypes"
	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/names"
)

var (
	ErrOffsetMismatch = errors.New("upload offset does not match")
	ErrUploadBusy     = errors.New("another request is writing to this upload")
	ErrTooLarge       = errors.New("file is too large")
	ErrQuotaExceeded  = errors.New("there is not enough space left in your storage quota")
	ErrLinkFull       = errors.New("this upload link has no space left; ask the person who shared it")
	ErrDiskFull       = errors.New("the server is running out of disk space")
	// The two reasons for which a link that takes some kinds of files only refuses one (ADR 0112).
	ErrFileKind       = errors.New("this link does not take files of this kind")
	ErrFileFalse      = errors.New("this file is not what its name says, so this link does not take it")
	ErrTooManyUploads = errors.New("too many unfinished uploads through this link; finish or cancel some first")
)

// UploadTTL is how long an unfinished upload can be resumed.
const UploadTTL = 7 * 24 * time.Hour

const MaxUploadSize = 1 << 50 // 1 PiB: effectively unlimited, but bounded

// MaxLinkUploads is how many unfinished uploads one share link may have at a
// time: each is a row and a file, and strangers start them.
const MaxLinkUploads = 50

// An upload link takes this many files, and one more for each 64 KB that came through it. Guests who send their photos never meet that. Files
// that take no room are held back by no other limit: somebody with the link could have sent millions a day.
var linkFiles int64 = 10_000 // a variable for tests

const linkFileBytes = 64 << 10

// sessionLive is true for an upload session that did not come through a
// link, or whose link still works (not revoked, not expired, owner not
// disabled, uploads still allowed). Sessions of a link that stopped working reserve nothing and
// cannot be continued, so turning a link off frees what it held at once.
// Takes the current time (Unix ms) as its one argument.
const sessionLive = `(link_id IS NULL OR link_id IN (
	SELECT l.id FROM share_links l JOIN users lu ON lu.id = l.created_by
	WHERE l.revoked_at IS NULL AND l.allow_upload = 1 AND (l.expires_at IS NULL OR l.expires_at > ?) AND lu.disabled_at IS NULL))`

type Upload struct {
	ID         string `json:"id"`
	UserID     string `json:"-"`
	ParentID   string `json:"parent_id"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	Received   int64  `json:"received"`
	OnConflict string `json:"on_conflict"`
	ExpiresAt  int64  `json:"expires_at"`
	// LinkID is set for uploads made through an upload link; only that link
	// may resume or cancel them.
	LinkID string `json:"-"`
	// Mtime, if set, is the date a new file keeps instead of now.
	Mtime int64 `json:"-"`
	// StartedBy is the member of a shared folder who started it; empty for the owner's own.
	StartedBy string `json:"-"`

	// replaces, if set, is the node this content must replace, at revision
	// replacesRev: checked under the write lock, so a change that landed in
	// the meantime, or another file that took the name, is left alone.
	replaces    string
	replacesRev int64

	// asNamed: for an upload through a link, that the finished file can be what its name says (ADR 0112).
	asNamed bool

	// locked is an upload that goes straight into the locked folder (ADR 0064); ParentID is where it goes when
	// it is taken out.
	locked bool

	// once is an upload that makes no second file when the very same one is there under its name already
	// (SetUploadOnce).
	once bool
	// album is the album of a phone its photo is of
	album string

	fromSession bool // it has a row in upload_sessions, which must still be good when it is put in place
}

// uploadState tracks per-upload locks and in-progress hashes, so content is
// hashed while it arrives instead of re-read at the end. After a restart the
// hash state is gone and the file is hashed once when it completes.
type uploadState struct {
	mu      sync.Mutex
	busy    map[string]*uploadHolder
	hashers map[string]*runningHash
	turn    int64 // goes up with each use of a hash
}

type runningHash struct {
	h      hash.Hash
	offset int64
	used   int64 // uploadState.turn when it was last asked for
}

// mostHashes is how many uploads are hashed as they come: each keeps some 11 KB, and one that is given up waits a week.
// Beyond, the one longest unused is let go, and that file is read once more when it is complete.
const mostHashes = 256

func newUploadState() uploadState {
	return uploadState{busy: map[string]*uploadHolder{}, hashers: map[string]*runningHash{}}
}

// uploadHolder is the request that has an upload now.
type uploadHolder struct {
	body    io.Reader
	waiting atomic.Int64 // since when it waits for the next bytes (Unix ns), 0 while it does something with them
	ended   bool         // told to end, for a newer one; guarded by uploadState.mu
	done    chan struct{}
}

// Interrupter is a body whose reading can be ended from outside. Interrupt is only called while WriteUpload
// is still at it.
type Interrupter interface{ Interrupt() }

func (h *uploadHolder) Read(p []byte) (int, error) {
	h.waiting.Store(time.Now().UnixNano())
	defer h.waiting.Store(0)
	return h.body.Read(p)
}

func (h *uploadHolder) quietFor() time.Duration {
	since := h.waiting.Load()
	if since == 0 {
		return 0
	}
	return time.Since(time.Unix(0, since))
}

// acquire gives the upload to one request at a time. One whose connection died without a word is not heard
// of again, and behind a proxy that connection can stand for hours: when it has brought nothing for quiet, it
// is ended and the newer request has the upload. Only once it has let go, so two never write at once.
func (s *uploadState) acquire(ctx context.Context, id string, body io.Reader, quiet time.Duration) (*uploadHolder, bool) {
	me := &uploadHolder{body: body, done: make(chan struct{})}
	for {
		s.mu.Lock()
		h := s.busy[id]
		if h == nil {
			s.busy[id] = me
			s.mu.Unlock()
			return me, true
		}
		if !h.ended {
			end, can := h.body.(Interrupter)
			if !can || h.quietFor() < quiet {
				s.mu.Unlock()
				return nil, false
			}
			h.ended = true
			end.Interrupt() // under the lock: after release the connection may be at its next request
		}
		s.mu.Unlock()
		select {
		case <-h.done:
		case <-ctx.Done():
			return nil, false
		case <-time.After(10 * time.Second):
			return nil, false
		}
	}
}

func (s *uploadState) release(id string, h *uploadHolder) {
	s.mu.Lock()
	delete(s.busy, id)
	s.mu.Unlock()
	close(h.done)
}

func (s *uploadState) wasEnded(h *uploadHolder) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return h.ended
}

func (s *uploadState) hasher(id string, offset int64) *runningHash {
	s.mu.Lock()
	defer s.mu.Unlock()
	rh := s.hashers[id]
	if rh == nil || rh.offset != offset {
		if offset != 0 {
			delete(s.hashers, id)
			return nil // state lost; hash the whole file at the end
		}
		if len(s.hashers) >= mostHashes {
			s.letGo()
		}
		rh = &runningHash{h: blake3.New()}
		s.hashers[id] = rh
	}
	s.turn++
	rh.used = s.turn
	return rh
}

// letGo forgets the hash longest unused of an upload nobody is sending now. s.mu is held.
func (s *uploadState) letGo() {
	oldest := ""
	for id, rh := range s.hashers {
		if s.busy[id] == nil && (oldest == "" || rh.used < s.hashers[oldest].used) {
			oldest = id
		}
	}
	delete(s.hashers, oldest)
}

func (s *uploadState) take(id string) *runningHash {
	s.mu.Lock()
	defer s.mu.Unlock()
	rh := s.hashers[id]
	delete(s.hashers, id)
	return rh
}

// CreateUpload starts a resumable upload of a new file into parentID.
// onConflict decides what happens if a file of that name exists when the
// upload completes: "rename" (keep both), "replace" (new version), "fail".
func (d *Drive) CreateUpload(ctx context.Context, userID, parentID, name string, size int64, onConflict string) (Upload, error) {
	return d.CreateUploadVia(ctx, userID, parentID, name, size, onConflict, "")
}

// CreateUploadVia is CreateUpload on behalf of a share link (linkID), whose
// owner is userID. What the link may receive in all is asked of it here.
func (d *Drive) CreateUploadVia(ctx context.Context, userID, parentID, name string, size int64, onConflict, linkID string) (Upload, error) {
	return d.createUpload(ctx, userID, parentID, name, size, onConflict, linkID, "", 0, false)
}

// ReplaceUpload binds an upload to a specific file before accepting bytes.
func (d *Drive) ReplaceUpload(ctx context.Context, userID, parentID, name string, size int64, target string, rev int64) (Upload, error) {
	if rev <= 0 {
		return Upload{}, ErrStale
	}
	return d.createUpload(ctx, userID, parentID, name, size, "replace", "", target, rev, false)
}

func (d *Drive) createUpload(ctx context.Context, userID, parentID, name string, size int64, onConflict, linkID, target string, rev int64, locked bool) (Upload, error) {
	name, err := names.Clean(name)
	if err != nil {
		return Upload{}, err
	}
	if size < 0 || size > MaxUploadSize {
		return Upload{}, ErrTooLarge
	}
	switch onConflict {
	case "":
		onConflict = "rename"
	case "rename", "replace", "fail":
	default:
		return Upload{}, fmt.Errorf("%w: on_conflict must be rename, replace or fail", names.ErrInvalid)
	}
	_, anc, err := d.liveDir(ctx, d.db, userID, parentID)
	if err != nil {
		return Upload{}, err
	}
	dirPath, err := d.diskPath(ctx, d.db, anc)
	if err != nil {
		return Upload{}, err
	}
	if err := d.checkWrite(filepath.Join(dirPath, name)); err != nil {
		return Upload{}, err // before the file is sent, not after
	}
	if linkID != "" {
		if kinds, err := linkKinds(ctx, d.db, linkID); err != nil {
			return Upload{}, err
		} else if !filetypes.Allows(kinds, name) {
			return Upload{}, ErrFileKind
		}
	}
	if onConflict == "fail" {
		if _, err := d.sibling(ctx, d.db, parentID, name); err == nil {
			return Upload{}, ErrConflict
		}
	}
	waitDir := d.uploadDirFor(dirPath)
	if err := d.mkdirAll(waitDir); err != nil {
		return Upload{}, err
	}
	// Space checks and the new session are atomic with respect to other
	// uploads starting: concurrent uploads cannot together exceed a limit.
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := allowedNow(ctx); err != nil { // as every write (Drive.write)
		return Upload{}, err
	}
	if rev > 0 {
		n, err := d.sibling(ctx, d.db, parentID, name)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return Upload{}, err
		}
		if err != nil || n.Rev != rev || target != "" && n.ID != target {
			return Upload{}, ErrStale
		}
		target = n.ID
	}
	now := d.now()
	if linkID != "" {
		var open int
		if err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM upload_sessions WHERE link_id = ? AND expires_at > ?`,
			linkID, now.UnixMilli()).Scan(&open); err != nil {
			return Upload{}, err
		}
		if open >= MaxLinkUploads {
			return Upload{}, ErrTooManyUploads
		}
		var full bool
		if err := d.db.QueryRowContext(ctx, `SELECT uploaded_files >= ? + uploaded_bytes / ? FROM share_links WHERE id = ?`, linkFiles, linkFileBytes, linkID).Scan(&full); err != nil {
			return Upload{}, err
		} else if full {
			return Upload{}, ErrLinkFull
		}
	}
	if m, onDisk := d.diskAt(filepath.Join(dirPath, name)); onDisk {
		// A disk has its own room, and a limit per person (ADR 0044); KeptBox's quota does not count it.
		if err := d.checkDiskSpace(ctx, userID, actorOf(ctx, userID), m, d.diskName(dirPath, m), size); err != nil {
			return Upload{}, err
		}
		// A link's own limit holds wherever its folder is (K1782, audit A5).
		if left, ok, err := d.linkLeft(ctx, linkID); err != nil {
			return Upload{}, err
		} else if ok && size > left {
			return Upload{}, ErrLinkFull
		}
	} else if err := d.checkSpace(ctx, userID, linkID, size); err != nil {
		return Upload{}, err
	}
	u := Upload{ID: ids.New(), UserID: userID, ParentID: parentID, Name: name, Size: size, OnConflict: onConflict,
		ExpiresAt: now.Add(UploadTTL).UnixMilli(), LinkID: linkID, replaces: target, replacesRev: rev, locked: locked}
	if who := actorOf(ctx, userID); who != userID {
		u.StartedBy = who // the member of a shared folder who started it: theirs to go on with (review S3), and their limit
	}
	f, err := d.create(filepath.Join(waitDir, u.ID))
	if err != nil {
		return Upload{}, err
	}
	f.Close()
	if _, err := d.db.ExecContext(ctx,
		`INSERT INTO upload_sessions (id, user_id, parent_id, name, size, received, on_conflict, created_at, expires_at, link_id, started_by, replaces, replaces_rev, locked)
		 VALUES (?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, userID, parentID, name, size, onConflict, now.UnixMilli(), u.ExpiresAt, nullable(linkID), nullable(u.StartedBy), nullable(target), rev, locked); err != nil {
		d.remove(d.uploadPath(u.ID))
		return Upload{}, err
	}
	return u, nil
}

type sameThing struct{}

const edited, broughtBack = "edited", "brought back"

// AsEdit is for replacing a photo by itself, edited. It keeps its date, where any other new content has the date it came: a
// photo would go to today in the timeline because it was turned. And it is remembered how long the photo was as it came: a
// phone knows its own copy by that.
func AsEdit(ctx context.Context) context.Context {
	return context.WithValue(ctx, sameThing{}, edited)
}

// SetUploadDate gives a new upload the date its file should keep.
func (d *Drive) SetUploadDate(ctx context.Context, u Upload, mtime int64) (Upload, error) {
	if _, err := d.db.ExecContext(ctx, `UPDATE upload_sessions SET mtime = ? WHERE id = ? AND user_id = ?`, mtime, u.ID, u.UserID); err != nil {
		return Upload{}, err
	}
	u.Mtime = mtime
	return u, nil
}

// SetUploadOnce is for a program that sends a file again after it was cut off: the server may still be finishing
// the first. Whichever ends last finds the same bytes under the name and is that file, instead of one more beside it.
func (d *Drive) SetUploadOnce(ctx context.Context, u Upload) (Upload, error) {
	if _, err := d.db.ExecContext(ctx, `UPDATE upload_sessions SET once = 1 WHERE id = ? AND user_id = ?`, u.ID, u.UserID); err != nil {
		return Upload{}, err
	}
	u.once = true
	return u, nil
}

// SetUploadAlbum says which album of a phone a photo is of, where the folder it goes to does not (ADR 0107).
func (d *Drive) SetUploadAlbum(ctx context.Context, u Upload, album string) (Upload, error) {
	if _, err := d.db.ExecContext(ctx, `UPDATE upload_sessions SET album = ? WHERE id = ? AND user_id = ?`, album, u.ID, u.UserID); err != nil {
		return Upload{}, err
	}
	u.album = album
	return u, nil
}

// GetUpload returns an upload. Received is taken from the file on disk, which
// is the truth even if the server stopped in the middle of a write.
func (d *Drive) GetUpload(ctx context.Context, userID, id string) (Upload, error) {
	var u Upload
	var link, starter sql.NullString
	var date sql.NullInt64
	err := d.db.QueryRowContext(ctx,
		`SELECT id, user_id, parent_id, name, size, on_conflict, expires_at, link_id, mtime, started_by, COALESCE(replaces,''), COALESCE(replaces_rev,0), locked, once, album FROM upload_sessions WHERE id = ? AND user_id = ? AND `+sessionLive,
		id, userID, d.now().UnixMilli()).Scan(&u.ID, &u.UserID, &u.ParentID, &u.Name, &u.Size, &u.OnConflict, &u.ExpiresAt, &link, &date, &starter, &u.replaces, &u.replacesRev, &u.locked, &u.once, &u.album)
	u.LinkID, u.StartedBy = link.String, starter.String
	u.Mtime = date.Int64
	if errors.Is(err, sql.ErrNoRows) || (err == nil && u.ExpiresAt <= d.now().UnixMilli()) {
		return Upload{}, ErrNotFound
	}
	if err != nil {
		return Upload{}, err
	}
	st, err := d.lstat(d.uploadPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		if d.waitsOnDiskAway(ctx, u) {
			return Upload{}, ErrDiskAway // told that it is gone, whoever sends it would begin again
		}
		return Upload{}, d.OrAway(ErrNotFound)
	}
	if err != nil {
		return Upload{}, err
	}
	u.Received = min(st.Size(), u.Size)
	return u, nil
}

// waitsOnDiskAway says whether what has come of an upload is on an attached disk that is not there now.
func (d *Drive) waitsOnDiskAway(ctx context.Context, u Upload) bool {
	_, anc, err := d.liveDir(ctx, d.db, u.UserID, u.ParentID)
	if err != nil {
		return false
	}
	dir, err := d.diskPath(ctx, d.db, anc)
	if err != nil || d.uploadDirFor(dir) == d.uploadsDir {
		return false
	}
	m, on := d.diskAt(dir)
	return on && !m.ready()
}

// WriteUpload appends body at offset. When the last byte arrives, the file is
// committed into the tree and its node is returned. If the connection drops,
// whatever arrived is kept and the client resumes from the new offset.
func (d *Drive) WriteUpload(ctx context.Context, userID, id string, offset int64, body io.Reader) (Upload, *Node, error) {
	h, ok := d.uploads.acquire(ctx, id, body, d.UploadQuiet)
	if !ok {
		return Upload{}, nil, ErrUploadBusy
	}
	defer d.uploads.release(id, h)

	u, err := d.GetUpload(ctx, userID, id)
	if err != nil {
		return Upload{}, nil, err
	}
	if offset != u.Received {
		return u, nil, ErrOffsetMismatch
	}

	refused := func(err error) (Upload, *Node, error) {
		if errors.Is(err, ErrStale) || errors.Is(err, ErrFileKind) || errors.Is(err, ErrFileFalse) || noRoom(err) {
			d.dropUpload(ctx, id) // it can never finish: release its quota
			// What is still on its way of this part is read and thrown away: a sender cut off in the middle does not hear why.
			io.CopyN(io.Discard, h, 32<<20)
		}
		return u, nil, err
	}
	fits := d.uploadFits(ctx, u)
	if err := fits(); err != nil {
		return refused(err)
	}
	// Through a link, the beginning says whether the file can be what its name says: that is asked before the rest is taken,
	// not only after gigabytes. A short file is asked as it is finished.
	ask := u.LinkID != "" && u.Size > filetypes.HeadLen
	if ask && u.Received >= filetypes.HeadLen {
		if err := d.linkTakesBeginning(ctx, u); err != nil {
			return refused(err)
		}
		ask = false
	}

	var copyErr, notTaken error
	if u.Received < u.Size {
		f, err := d.openAppend(d.uploadPath(id))
		if err != nil {
			return u, nil, err
		}
		rh := d.uploads.hasher(id, offset)
		var w io.Writer = f
		if rh != nil {
			w = io.MultiWriter(f, rh.h)
		}
		first, body := int64(0), fitting{h, fits}
		if ask {
			first, copyErr = io.Copy(w, io.LimitReader(body, filetypes.HeadLen-u.Received))
			if copyErr == nil && u.Received+first == filetypes.HeadLen {
				notTaken = d.linkTakesBeginning(ctx, u)
			}
		}
		n := first
		if copyErr == nil && notTaken == nil {
			var rest int64
			rest, copyErr = io.Copy(w, io.LimitReader(body, u.Size-u.Received-first))
			n += rest
		}
		if serr := f.Sync(); serr != nil && copyErr == nil {
			copyErr = serr
		}
		f.Close()
		u.Received += n
		if rh != nil {
			rh.offset = u.Received
		}
		d.db.ExecContext(ctx, `UPDATE upload_sessions SET received = ? WHERE id = ?`, u.Received, id)
	}
	if notTaken != nil {
		return refused(notTaken)
	}
	if noRoom(copyErr) {
		return refused(copyErr)
	}
	if copyErr != nil {
		if d.uploads.wasEnded(h) {
			return u, nil, ErrUploadBusy
		}
		return u, nil, copyErr
	}
	if u.Received < u.Size {
		return u, nil, nil
	}
	if err := fits(); err != nil {
		return refused(err)
	}
	n, err := d.finishUpload(ctx, u)
	if err != nil {
		return refused(err)
	}
	d.WakePreparing()
	return u, &n, nil
}

func (d *Drive) dropUpload(ctx context.Context, id string) {
	path := d.uploadPath(id)
	if _, err := d.db.ExecContext(context.WithoutCancel(ctx), "DELETE FROM upload_sessions WHERE id = ?", id); err == nil {
		d.remove(path)
	}
}

// linkKinds are the kinds of files a link takes now, none for every kind.
func linkKinds(ctx context.Context, q querier, linkID string) ([]string, error) {
	var kept sql.NullString
	err := q.QueryRowContext(ctx, `SELECT upload_types FROM share_links WHERE id = ?`, linkID).Scan(&kept)
	return filetypes.Split(kept.String), err
}

// linkTakesBeginning asks of an upload on its way whether its link takes it, as far as its beginning tells.
func (d *Drive) linkTakesBeginning(ctx context.Context, u Upload) error {
	kinds, err := linkKinds(ctx, d.db, u.LinkID)
	if err != nil || len(kinds) == 0 {
		return err
	}
	if !filetypes.Allows(kinds, u.Name) {
		return ErrFileKind
	}
	f, head, err := d.beginning(d.uploadPath(u.ID))
	if err != nil {
		return err
	}
	defer f.Close()
	if !filetypes.Fits(u.Name, head) {
		return ErrFileFalse
	}
	return nil
}

// beginning opens a file and reads what filetypes.Fits looks at.
func (d *Drive) beginning(p string) (*os.File, []byte, error) {
	f, err := d.openRead(p)
	if err != nil {
		return nil, nil, err
	}
	head := make([]byte, filetypes.HeadLen)
	n, err := f.ReadAt(head, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		f.Close()
		return nil, nil, err
	}
	return f, head[:n], nil
}

// asNamed says whether a whole file can be what its name says: by its beginning, and for a kind that is a zip with certain
// things in it (a .docx) by what is in it.
func (d *Drive) asNamed(p, name string) (bool, error) {
	f, head, err := d.beginning(p)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if !filetypes.Fits(name, head) {
		return false, nil
	}
	fi, err := f.Stat()
	if err != nil {
		return false, err
	}
	tail := make([]byte, min(fi.Size(), filetypes.TailLen))
	if n, err := f.ReadAt(tail, fi.Size()-int64(len(tail))); n < len(tail) {
		return false, err
	}
	if !filetypes.Ends(name, head, tail) {
		return false, nil
	}
	if !filetypes.NeedsDirectory(name, head) {
		return true, nil
	}
	z, err := openZipCapped(f, fi.Size())
	if err != nil {
		return false, nil // no zip, or one with a list no document has
	}
	return filetypes.Holds(name, func(yield func(string) bool) {
		for _, e := range z.File {
			if !yield(e.Name) {
				return
			}
		}
	}), nil
}

// CancelUpload discards an unfinished upload.
func (d *Drive) CancelUpload(ctx context.Context, userID, id string) error {
	if _, err := d.GetUpload(ctx, userID, id); err != nil {
		return err
	}
	h, ok := d.uploads.acquire(ctx, id, nil, d.UploadQuiet)
	if !ok {
		return ErrUploadBusy
	}
	defer d.uploads.release(id, h)
	d.uploads.take(id)
	if _, err := d.db.ExecContext(ctx, `DELETE FROM upload_sessions WHERE id = ?`, id); err != nil {
		return err
	}
	return d.remove(d.uploadPath(id))
}

// CleanupUploads removes expired uploads and stray partial files.
func (d *Drive) CleanupUploads(ctx context.Context) error {
	now := d.now()
	rows, err := d.db.QueryContext(ctx, `SELECT id FROM upload_sessions WHERE expires_at <= ? OR NOT `+sessionLive,
		now.UnixMilli(), now.UnixMilli())
	if err != nil {
		return err
	}
	var expired []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		expired = append(expired, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range expired {
		d.uploads.take(id)
		if _, err := d.db.ExecContext(ctx, `DELETE FROM upload_sessions WHERE id = ?`, id); err != nil {
			return err
		}
		d.remove(d.uploadPath(id))
	}
	if err := d.dropFinished(ctx); err != nil {
		return err
	}
	for _, dir := range d.uploadDirs() { // the data folder's, and each disk's (ADR 0044)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			var n int
			if err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM upload_sessions WHERE id = ?`, e.Name()).Scan(&n); err != nil {
				return err // not known is not "nobody's": the server may be stopping
			}
			if info, err := e.Info(); n == 0 && err == nil && now.Sub(info.ModTime()) > 24*time.Hour {
				d.remove(filepath.Join(dir, e.Name()))
			}
		}
	}
	return nil
}

// dropFinished ends the uploads whose file is in its place already: the server stopped right after it was put there. Nobody can go on with
// one, and it would hold its room for a week. One on another disk is left alone: the disk may only be unplugged.
func (d *Drive) dropFinished(ctx context.Context) error {
	rows, err := d.db.QueryContext(ctx, `SELECT id, user_id, parent_id FROM upload_sessions`)
	if err != nil {
		return err
	}
	var gone [][3]string
	for rows.Next() {
		var u [3]string
		if err := rows.Scan(&u[0], &u[1], &u[2]); err != nil {
			rows.Close()
			return err
		}
		if _, err := d.lstat(d.uploadPath(u[0])); errors.Is(err, fs.ErrNotExist) {
			gone = append(gone, u)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, u := range gone {
		_, anc, err := d.liveDir(ctx, d.db, u[1], u[2])
		if err != nil {
			continue
		}
		dir, err := d.diskPath(ctx, d.db, anc)
		if err != nil || d.uploadDirFor(dir) != d.uploadsDir {
			continue
		}
		h, free := d.uploads.acquire(ctx, u[0], nil, math.MaxInt64)
		if !free {
			continue // it is being put in its place right now
		}
		if !exists(d.uploadPath(u[0])) { // it was, and may be back: what could not be put in its place
			_, err = d.db.ExecContext(ctx, `DELETE FROM upload_sessions WHERE id = ?`, u[0])
			d.uploads.take(u[0])
		}
		d.uploads.release(u[0], h)
		if err != nil {
			return err
		}
	}
	return nil
}

type allowedKey struct{}

// allowance is what says whether a request may go on, and whether a write has asked it.
type allowance struct {
	signedIn func(context.Context) error // whether whoever asked is still signed in
	may      func(context.Context) error // whether they may still do this here
	asked    *atomic.Bool
	again    bool
}

// WhileAllowed has what is done with this context ask once more whether it may be done, after what can take long: the bytes of a big file
// come in for hours, a few lines of JSON as slowly as their sender likes, and who sends them may have been signed out meanwhile, or taken
// out of the folder. What was to be asked already still is, before still.
func WhileAllowed(ctx context.Context, still func(context.Context) error) context.Context {
	before, a := allowanceOf(ctx)
	a.may = func(ctx context.Context) error {
		ctx = context.WithValue(ctx, allowedKey{}, before) // still may ask that itself, and must not find itself there
		if before.may != nil {
			if err := before.may(ctx); err != nil {
				return err
			}
		}
		return still(ctx)
	}
	return context.WithValue(ctx, allowedKey{}, a)
}

// WhileSignedIn is the same for the sign-in. It is asked as long as nothing has been written: what was begun by then goes on to its end,
// whoever signs out (ADR 0104).
func WhileSignedIn(ctx context.Context, still func(context.Context) error) context.Context {
	_, a := allowanceOf(ctx)
	a.signedIn = still
	return context.WithValue(ctx, allowedKey{}, a)
}

func allowanceOf(ctx context.Context) (before, next allowance) {
	before, _ = ctx.Value(allowedKey{}).(allowance)
	if before.asked == nil {
		before.asked = new(atomic.Bool)
	}
	return before, before
}

// StillAllowed is nil while everything WhileSignedIn and WhileAllowed were given still says so.
func StillAllowed(ctx context.Context) error {
	a, _ := ctx.Value(allowedKey{}).(allowance)
	for _, still := range []func(context.Context) error{a.signedIn, a.may} {
		if still != nil {
			if err := still(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

// allowedNow is asked by a write whose turn it is, before it begins. The first
// write of a request asks. Those after it finish what it began, or put it right again, and that has to be done whatever has ended. For a
// file (askAgain) it is asked each time whether it may still go there, as one can come long after the other.
func allowedNow(ctx context.Context) error {
	a, ok := ctx.Value(allowedKey{}).(allowance)
	switch {
	case !ok:
		return nil
	case !a.asked.Load():
		if err := StillAllowed(ctx); err != nil {
			return err
		}
		a.asked.Store(true)
	case a.again && a.may != nil:
		return a.may(ctx)
	}
	return nil
}

func askAgain(ctx context.Context) context.Context {
	a, ok := ctx.Value(allowedKey{}).(allowance)
	if !ok {
		return ctx
	}
	a.again = true
	return context.WithValue(ctx, allowedKey{}, a)
}

func (d *Drive) finishUpload(ctx context.Context, u Upload) (Node, error) {
	if err := StillAllowed(ctx); err != nil {
		return Node{}, err
	}
	tmp := d.uploadPath(u.ID)
	u.fromSession = true
	var sum string
	if rh := d.uploads.take(u.ID); rh != nil && rh.offset == u.Size {
		sum = hex.EncodeToString(rh.h.Sum(nil))
	} else {
		var err error
		if sum, err = d.hashFile(tmp); err != nil {
			return Node{}, err
		}
	}
	if u.LinkID != "" {
		var err error
		if u.asNamed, err = d.asNamed(tmp, u.Name); err != nil {
			return Node{}, err
		}
	}
	return d.commitFile(ctx, u, tmp, sum, d.detectMime(tmp, u.Name))
}

// hashFile hashes a file, safely where others can write too (see safefs.go).
func (d *Drive) hashFile(p string) (string, error) {
	f, err := d.openRead(p)
	if err != nil {
		return "", err
	}
	return hashOpen(f)
}

func hashOpen(f *os.File) (string, error) {
	defer f.Close()
	h := blake3.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// detectMime is a file's type by its name or else its first bytes, opened safely.
func (d *Drive) detectMime(p, name string) string { return detectMimeWith(d.openRead, p, name) }

func detectMimeWith(open func(string) (*os.File, error), p, name string) string {
	if t := filetypes.TypeOf(name); t != "" {
		return t
	}
	f, err := open(p)
	if err != nil {
		return "application/octet-stream"
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, _ := io.ReadFull(f, buf)
	return http.DetectContentType(buf[:n])
}

// hashBefore gives the file an upload will replace its hash when a scan found it and nobody read it yet: what
// it held is stored and found again by that, also when the server stops in the middle (interrupted.go).
func (d *Drive) hashBefore(ctx context.Context, u Upload) {
	n, err := d.sibling(ctx, d.db, u.ParentID, u.Name)
	if err != nil || n.IsDir() || n.ContentHash != nil {
		return
	}
	t := tracked{Node: n}
	if err := d.db.QueryRowContext(ctx, `SELECT disk_ino, disk_mtime FROM nodes WHERE id = ?`, n.ID).Scan(&t.ino, &t.mtime); err != nil || !t.ino.Valid {
		return
	}
	if _, err := d.hashOne(ctx, t); err != nil {
		d.log.Warn("hashing a file before it is replaced", "node", n.ID, "err", err)
	}
}

// commitFile moves a completed upload into place as a new file, or as a new
// version of an existing one, and removes the upload session.
func (d *Drive) commitFile(ctx context.Context, u Upload, tmp, sum, mimeType string) (Node, error) {
	var out Node
	if u.OnConflict == "replace" || u.once {
		d.settleBefore(ctx, u)
		d.hashBefore(ctx, u)
	}
	err := d.write(askAgain(ctx), func(tx *sql.Tx) (func(), error) {
		if h := holdOf(ctx); h != nil {
			d.after = append(d.after, func() { h.landed(u.Size) })
		}
		_, parentAnc, err := d.liveDir(ctx, tx, u.UserID, u.ParentID)
		if err != nil && !u.locked { // the locked folder needs none
			return nil, err
		}
		var parentPath string
		if !u.locked {
			if parentPath, err = d.diskPath(ctx, tx, parentAnc); err != nil {
				return nil, err
			}
		}
		if u.fromSession {
			// As at its start: while the bytes came in, its link may have been turned off or its time have run
			// out, and from then on its room was no longer kept for it.
			now := d.now().UnixMilli()
			res, err := tx.ExecContext(ctx, `DELETE FROM upload_sessions WHERE id = ? AND expires_at > ? AND `+sessionLive, u.ID, now, now)
			if err != nil {
				return nil, err
			}
			if gone, err := res.RowsAffected(); err != nil || gone == 0 {
				return nil, cmp.Or(err, ErrNotFound)
			}
		}
		if u.LinkID != "" {
			// What the link may take is asked again: it may have been lowered meanwhile.
			res, err := tx.ExecContext(ctx, `UPDATE share_links SET uploaded_bytes = uploaded_bytes + ?, uploaded_files = uploaded_files + 1
				WHERE id = ? AND (max_upload_bytes IS NULL OR uploaded_bytes + ? <= max_upload_bytes) AND uploaded_files < ? + uploaded_bytes / ?`,
				u.Size, u.LinkID, u.Size, linkFiles, linkFileBytes)
			if err != nil {
				return nil, err
			}
			if n, err := res.RowsAffected(); err != nil || n == 0 {
				return nil, cmp.Or(err, ErrLinkFull)
			}
			// So are the kinds of files it takes, and now the file is there to be looked at.
			switch kinds, err := linkKinds(ctx, tx, u.LinkID); {
			case err != nil:
				return nil, err
			case !filetypes.Allows(kinds, u.Name):
				return nil, ErrFileKind
			case len(kinds) > 0 && !u.asNamed:
				return nil, ErrFileFalse
			}
		}
		if err := d.roomAtLast(ctx, u, parentPath); err != nil {
			return nil, err
		}
		now := d.now().UnixMilli()
		if u.locked {
			n, undo, err := d.addLocked(ctx, tx, u, tmp, sum, mimeType, now)
			out = n
			return undo, err
		}

		existing, err := d.sibling(ctx, tx, u.ParentID, u.Name)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		found := err == nil
		if u.replaces != "" && (!found || existing.ID != u.replaces || existing.Rev != u.replacesRev) {
			return nil, ErrStale
		}

		if found && u.OnConflict == "replace" {
			if existing.IsDir() {
				return nil, ErrIsDir
			}
			return d.replaceContent(ctx, tx, existing, parentPath, tmp, sum, mimeType, u.Size, now, &out)
		}
		if found && u.once && !existing.IsDir() && existing.ContentHash != nil && *existing.ContentHash == sum {
			return d.replaceContent(ctx, tx, existing, parentPath, tmp, sum, mimeType, u.Size, now, &out) // changes nothing, if it is on the disk
		}
		if found && u.OnConflict == "fail" {
			return nil, ErrConflict
		}

		name, err := d.freeName(ctx, tx, u.ParentID, parentPath, u.Name, false)
		if err != nil {
			return nil, err
		}
		parentID := u.ParentID
		date := now
		if u.Mtime > 0 {
			date = u.Mtime
		}
		out = Node{ID: ids.New(), OwnerID: u.UserID, ParentID: &parentID, Name: name, Kind: "file", Size: u.Size,
			ContentHash: &sum, Mime: &mimeType, Rev: 1, Mtime: date, CreatedAt: now}
		// On a disk, who put it there counts it towards their limit (ADR 0044); elsewhere nobody's.
		var addedBy *string
		if d.onAttachedDisk(parentPath) {
			who := u.StartedBy
			if who == "" {
				who = actorOf(ctx, u.UserID)
			}
			addedBy = &who
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, size, content_hash, mime, rev, mtime, created_at, added_by)
			 VALUES (?, ?, ?, ?, ?, 'file', ?, ?, ?, 1, ?, ?, ?)`,
			out.ID, u.UserID, parentID, name, names.Key(name), u.Size, sum, mimeType, date, now, addedBy); err != nil {
			return nil, err
		}
		if err := d.ofAlbum(ctx, tx, out.ID, u.album); err != nil {
			return nil, err
		}
		if err := d.logChange(ctx, tx, out, "create"); err != nil {
			return nil, err
		}
		dst := filepath.Join(parentPath, name)
		if err := d.rename(tmp, dst); err != nil {
			return nil, err
		}
		if err := d.recordStat(ctx, tx, out.ID, dst); err != nil {
			d.renameBack(dst, tmp)
			return nil, err
		}
		return func() { d.renameBack(dst, tmp) }, nil
	})
	return out, err
}

// replacedToTrash gives what a file on a disk held before a replace, which lies in the disk's trash at aside, a row of its own there.
func (d *Drive) replacedToTrash(ctx context.Context, tx *sql.Tx, n Node, id, aside string, now int64) error {
	old := Node{ID: id, OwnerID: n.OwnerID, ParentID: n.ParentID, Name: n.Name, Kind: "file", Size: n.Size,
		ContentHash: n.ContentHash, Mime: n.Mime, Rev: 1, Mtime: n.Mtime, CreatedAt: n.CreatedAt, TrashedAt: &now}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, size, content_hash, mime, rev, mtime, created_at, trashed_at, added_by)
		 SELECT ?, owner_id, parent_id, name, name_key, 'file', size, content_hash, mime, 1, mtime, created_at, ?, added_by FROM nodes WHERE id = ?`,
		old.ID, now, n.ID); err != nil {
		return err
	}
	if err := d.recordStat(ctx, tx, old.ID, aside); err != nil {
		return err
	}
	return d.logChange(ctx, tx, old, "trash")
}

// replaceContent keeps the current content as a version and puts the new
// content in its place.
func (d *Drive) replaceContent(ctx context.Context, tx *sql.Tx, n Node, parentPath, tmp, sum, mimeType string, size, now int64, out *Node) (func(), error) {
	path := filepath.Join(parentPath, n.Name)
	t, err := trackedNode(ctx, tx, n.ID)
	if err != nil {
		return nil, err
	}
	same := d.isStill(path, t)
	if same && n.ContentHash != nil && *n.ContentHash == sum {
		d.afterCommit(func() { d.remove(tmp) }) // identical content: nothing changes
		*out = n
		return nil, nil
	}
	gone := !same && d.takenAway(ctx, tx, t, path)
	var undo []func()
	rollback := func() {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
	}

	kept, onDisk := d.keptDirFor(path)
	if !same && !gone { // changed since settleBefore looked, or it could not look: what the file held before may still wait to be put back
		if err := d.keepReplaced(ctx, tx, t, path, orphans{}); err != nil {
			return nil, err
		}
		n.Rev++
	}
	if gone {
		// Somebody took it off the disk, and no look at the disk has seen that yet: there is nothing to keep, and what came takes its place. Moved
		// elsewhere on the disk, it is a file of its own from the next look on.
		if onDisk {
			if err := d.checkWrite(path); err != nil {
				return nil, err
			}
		}
	} else if onDisk {
		// No versions on a disk (ADR 0044): the file replaced goes to the disk's trash, as an item of
		// its own under its name, for as long as anything stays there.
		old := ids.New()
		if err := d.checkWrite(path); err != nil {
			return nil, err
		}
		trash := filepath.Join(kept, "trash")
		if err := d.makeTrash(trash); err != nil {
			return nil, err
		}
		aside := filepath.Join(trash, old)
		if err := d.rename(path, aside); err != nil {
			return nil, err
		}
		undo = append(undo, func() { d.renameBack(aside, path) })
		if err := d.replacedToTrash(ctx, tx, n, old, aside, now); err != nil {
			rollback()
			return nil, err
		}
	} else {
		if n.ContentHash == nil || !same {
			// Added outside KeptBox and not hashed yet, or changed there this very moment (settleBefore looked):
			// hash it now, so the current content can be kept as a version.
			fi, err := d.lstat(path)
			if err != nil {
				return nil, err
			}
			sum, err := d.hashFile(path)
			if err != nil {
				return nil, err
			}
			n.ContentHash, n.Size = &sum, fi.Size()
		}
		if aside := asideOf(path, n.ID); same && d.exists(aside) {
			if err := d.remove(aside); err != nil { // of a replace before this one (dropAsides)
				return nil, err
			}
		}
	}
	if !gone && !onDisk {
		blob := d.versionBlob(*n.ContentHash)
		if d.exists(blob) {
			// Same content is already stored as a version; keep the current
			// file aside so it can be restored if the commit fails.
			aside := asideOf(path, n.ID)
			if err := d.rename(path, aside); err != nil {
				return nil, err
			}
			undo = append(undo, func() { d.renameBack(aside, path) })
			d.afterCommit(func() { d.remove(aside) })
		} else {
			if err := d.ownFolder(filepath.Dir(blob)); err != nil {
				return nil, err
			}
			if err := d.rename(path, blob); err != nil {
				return nil, err
			}
			undo = append(undo, func() { d.renameBack(blob, path) })
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO node_versions (id, node_id, rev, size, content_hash, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			ids.New(), n.ID, n.Rev, n.Size, *n.ContentHash, now); err != nil {
			rollback()
			return nil, err
		}
	}
	if err := d.rename(tmp, path); err != nil {
		rollback()
		return nil, err
	}
	undo = append(undo, func() { d.renameBack(path, tmp) })
	if err := d.recordStat(ctx, tx, n.ID, path); err != nil {
		rollback()
		return nil, err
	}

	date, from := now, (*int64)(nil)
	if how := ctx.Value(sameThing{}); how != nil {
		date, from = n.Mtime, n.EditedFrom
		if from == nil && how == edited {
			was := n.Size
			from = &was
		}
		if from != nil && *from == size {
			from = nil // as it came, again
		}
	}
	n.EditedFrom = from
	n.Size, n.ContentHash, n.Mime, n.Rev, n.Mtime = size, &sum, &mimeType, n.Rev+1, date
	if _, err := tx.ExecContext(ctx,
		`UPDATE nodes SET size = ?, content_hash = ?, mime = ?, rev = ?, mtime = ?, edited_from = ? WHERE id = ?`,
		size, sum, mimeType, n.Rev, date, from, n.ID); err != nil {
		rollback()
		return nil, err
	}
	if d.onAttachedDisk(path) { // the new content is the replacer's, towards their limit there
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET added_by = ? WHERE id = ?`, actorOf(ctx, n.OwnerID), n.ID); err != nil {
			rollback()
			return nil, err
		}
	}
	if err := d.logChange(ctx, tx, n, "update"); err != nil {
		rollback()
		return nil, err
	}
	*out = n
	return rollback, nil
}

// versionBlob is where content with this hash is kept as an old version.
func (d *Drive) versionBlob(sum string) string {
	return filepath.Join(d.versionsDir, sum[:2], sum)
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// checkSpace refuses an upload of size bytes that would exceed the user's
// quota, the link's cap, or the disk (keeping DiskReserve free). What is on its
// way in counts too (onTheirWay). Call with d.mu held.
func (d *Drive) checkSpace(ctx context.Context, userID, linkID string, size int64) error {
	limits, err := d.spaceLeft(ctx, userID, linkID)
	if err != nil {
		return err
	}
	for _, l := range limits {
		if size > l.left {
			return l.err
		}
	}
	return nil
}

type spaceLimit struct {
	left int64 // bytes that still fit
	err  error // what to say when they do not
}

// linkLeft is what still fits under an upload link's byte limit, when it has one now. Call with d.mu held.
func (d *Drive) linkLeft(ctx context.Context, linkID string) (int64, bool, error) {
	if linkID == "" {
		return 0, false, nil
	}
	var most *int64
	var received, pending int64
	if err := d.db.QueryRowContext(ctx, `SELECT max_upload_bytes, uploaded_bytes FROM share_links WHERE id = ?`, linkID).Scan(&most, &received); err != nil || most == nil {
		return 0, false, err
	}
	if err := d.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(size), 0) FROM upload_sessions WHERE link_id = ? AND expires_at > ?`,
		linkID, d.now().UnixMilli()).Scan(&pending); err != nil {
		return 0, false, err
	}
	return *most - received - pending, true, nil
}

// spaceLeft returns what still fits under each limit that applies, in the
// order they are reported: the quota, the link's cap, the disk. Call with
// d.mu held.
func (d *Drive) spaceLeft(ctx context.Context, userID, linkID string) ([]spaceLimit, error) {
	var out []spaceLimit
	var quota *int64
	if err := d.db.QueryRowContext(ctx, `SELECT quota_bytes FROM users WHERE id = ?`, userID).Scan(&quota); err != nil {
		return nil, err
	}
	d.sawLimit(quotaOf(userID), quota)
	if quota != nil {
		used, err := d.Usage(ctx, userID)
		if err != nil {
			return nil, err
		}
		pending, _, err := d.onTheirWay(ctx, "", func(h *Hold) bool { return h.userID == userID && !h.scratch }, `user_id = ?`, userID)
		if err != nil {
			return nil, err
		}
		out = append(out, spaceLimit{*quota - used - pending, ErrQuotaExceeded})
	}
	if left, ok, err := d.linkLeft(ctx, linkID); err != nil {
		return nil, err
	} else if ok {
		out = append(out, spaceLimit{left, ErrLinkFull})
	}
	if free, _, ok := d.statfs(d.uploadsDir); ok {
		if d.isTight() || d.quickFull() {
			free = 0
		}
		_, coming, err := d.onTheirWay(ctx, "", anybodys, `1 = 1`)
		if err != nil {
			return nil, err
		}
		out = append(out, spaceLimit{free - coming - DiskReserve, ErrDiskFull})
	}
	return out, nil
}

// SpaceLeft returns how many more bytes the user can store now, and the
// error that explains why once more than that arrives: for uploads whose
// size is not known in advance (WebDAV PUT without Content-Length).
// ok is false if no limit applies.
func (d *Drive) SpaceLeft(ctx context.Context, userID string) (left int64, full error, ok bool, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	limits, err := d.spaceLeft(ctx, userID, "")
	if err != nil || len(limits) == 0 {
		return 0, nil, false, err
	}
	best := limits[0]
	for _, l := range limits[1:] {
		if l.left < best.left {
			best = l
		}
	}
	return max(best.left, 0), best.err, true, nil
}
