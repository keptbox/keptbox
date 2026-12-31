package drive

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// Hold is room kept for content on its way in that is no upload session: a copy, a zip being unpacked or
// made, a WebDAV PUT, a file from another service. Looking alone is not enough, since several that each fit
// would all find the same room free. It is in memory only: what it is for ends with the server as well.
type Hold struct {
	d              *Drive
	userID, person string
	dirPath        string // where it goes
	disk           string // the attached disk's folder there, "" for KeptBox's own
	scratch        bool   // a working file that is gone again after: it takes room on the disk, and of nobody's quota or limit
	left           atomic.Int64
	written        atomic.Int64 // of left, what is in a file already and so no longer free on the disk
	asked          atomic.Int64 // when stillThere asked last
	began          int64
}

// holdStep is how much a hold grows by at a time when nobody said how much is coming.
const holdStep = 8 << 20

type holdKey struct{}

// WithHold has what is put in place with this context use up h instead of asking for room again.
func WithHold(ctx context.Context, h *Hold) context.Context {
	return context.WithValue(ctx, holdKey{}, h)
}

func holdOf(ctx context.Context) *Hold {
	h, _ := ctx.Value(holdKey{}).(*Hold)
	return h
}

// HoldIn keeps room for size bytes in a folder of the user's: on a disk, of its room and the person's limit
// on it; elsewhere, of the quota and the server's disk. Release it when done, also when all went well.
func (d *Drive) HoldIn(ctx context.Context, userID, parentID string, size int64) (*Hold, error) {
	_, anc, err := d.liveDir(ctx, d.db, userID, parentID)
	if err != nil {
		return nil, err
	}
	dirPath, err := d.diskPath(ctx, d.db, anc)
	if err != nil {
		return nil, err
	}
	return d.holdAt(ctx, userID, dirPath, size)
}

func (d *Drive) holdAt(ctx context.Context, userID, dirPath string, size int64) (*Hold, error) {
	h := d.emptyHold(ctx, userID, dirPath)
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.fitsAt(ctx, h, size); err != nil {
		return nil, err
	}
	h.left.Store(size)
	d.holds[h] = struct{}{}
	return h, nil
}

// HoldAsItComes is HoldIn for content whose size nobody said: it starts with nothing and grows as Count or
// Reader tells it of more.
func (d *Drive) HoldAsItComes(ctx context.Context, userID, parentID string) (*Hold, error) {
	_, anc, err := d.liveDir(ctx, d.db, userID, parentID)
	if err != nil {
		return nil, err
	}
	dirPath, err := d.diskPath(ctx, d.db, anc)
	if err != nil {
		return nil, err
	}
	h := d.emptyHold(ctx, userID, dirPath)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.holds[h] = struct{}{}
	return h, nil
}

// holdScratch keeps room on the disk of dirPath for a working file of size bytes, and more as Count or Writer
// tells of it. It is nobody's: no quota and no person's limit counts it.
func (d *Drive) holdScratch(ctx context.Context, userID, dirPath string, size int64) (*Hold, error) {
	h := d.emptyHold(ctx, userID, dirPath)
	h.scratch = true
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.fitsAt(ctx, h, size); err != nil {
		return nil, err
	}
	h.left.Store(size)
	d.holds[h] = struct{}{}
	return h, nil
}

func (d *Drive) emptyHold(ctx context.Context, userID, dirPath string) *Hold {
	h := &Hold{d: d, userID: userID, person: actorOf(ctx, userID), dirPath: dirPath, disk: d.diskKey(filepath.Join(dirPath, "x"))}
	h.began = d.now().UnixMilli()
	h.asked.Store(d.now().UnixNano())
	return h
}

// Release gives back what was not used. More than once does no harm; nor does a nil one.
func (h *Hold) Release() {
	if h == nil {
		return
	}
	h.d.mu.Lock()
	defer h.d.mu.Unlock()
	delete(h.d.holds, h)
}

// Count says n more bytes were written, or are about to be, and grows the hold when it was not for so much.
func (h *Hold) Count(ctx context.Context, n int64) error {
	if err := h.stillThere(ctx); err != nil {
		return err
	}
	if err := h.atLeast(ctx, h.written.Load()+n); err != nil {
		return err
	}
	h.written.Add(n)
	return nil
}

// atLeast makes the hold cover n bytes.
func (h *Hold) atLeast(ctx context.Context, n int64) error {
	if n <= h.left.Load() {
		return nil
	}
	h.d.mu.Lock()
	defer h.d.mu.Unlock()
	need := n - h.left.Load()
	if need <= 0 {
		return nil
	}
	if step := max(need, holdStep); step > need && h.d.fitsAt(ctx, h, step) == nil {
		need = step
	} else if err := h.d.fitsAt(ctx, h, need); err != nil {
		return err
	}
	h.left.Add(need)
	return nil
}

// landed says a file of n bytes is in place, where it counts by itself from now on. Call with d.mu held.
func (h *Hold) landed(n int64) {
	h.left.Store(max(0, h.left.Load()-n))
	h.written.Store(max(0, h.written.Load()-n))
}

// Reader is r, stopping with the reason once more comes than there is room for.
func (h *Hold) Reader(ctx context.Context, r io.Reader) io.Reader { return &heldReader{ctx, h, r, nil} }

type heldReader struct {
	ctx context.Context
	h   *Hold
	r   io.Reader
	err error
}

func (r *heldReader) Read(p []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	n, err := r.r.Read(p)
	if n > 0 {
		if r.err = r.h.Count(r.ctx, int64(n)); r.err != nil {
			return 0, r.err
		}
	}
	return n, err
}

// Writer is w, stopping with the reason once more goes into it than there is room for.
func (h *Hold) Writer(ctx context.Context, w io.Writer) io.Writer { return &heldWriter{ctx, h, w} }

type heldWriter struct {
	ctx context.Context
	h   *Hold
	w   io.Writer
}

func (w *heldWriter) Write(p []byte) (int, error) {
	if err := w.h.Count(w.ctx, int64(len(p))); err != nil {
		return 0, err
	}
	return w.w.Write(p)
}

// fitsAt checks size more bytes where h goes. Call with d.mu held.
func (d *Drive) fitsAt(ctx context.Context, h *Hold, size int64) error {
	if h.scratch {
		at := d.uploadsDir
		if h.disk != "" {
			at = h.disk
		}
		return d.checkFree(ctx, at, h.disk, size)
	}
	if m, ok := d.diskAt(filepath.Join(h.dirPath, "x")); ok {
		return d.checkDiskSpace(ctx, h.userID, h.person, m, d.diskName(h.dirPath, m), size)
	}
	return d.checkSpace(ctx, h.userID, "", size)
}

// checkFree refuses size more bytes when the disk that at is on has not got them free: what is on its way
// there and the reserve taken off. disk is the attached disk's folder, "" for KeptBox's own. Call with d.mu held.
func (d *Drive) checkFree(ctx context.Context, at, disk string, size int64) error {
	free, _, ok := d.statfs(at)
	if !ok {
		return nil
	}
	if disk == "" && d.isTight() || d.quickFull() {
		return ErrDiskFull
	}
	_, coming, err := d.onTheirWay(ctx, disk, anybodys, `1 = 1`)
	if err != nil {
		return err
	}
	if size > free-coming-DiskReserve {
		return ErrDiskFull
	}
	return nil
}

// diskName is the name a disk shows as in the account dirPath is in.
func (d *Drive) diskName(dirPath string, m mountPoint) string {
	if r, err := filepath.Rel(d.filesDir, dirPath); err == nil {
		if parts := strings.Split(r, string(filepath.Separator)); len(parts) > 1 {
			return parts[1]
		}
	}
	return filepath.Base(m.Path)
}

// onTheirWay is the size of the uploads that match cond and wait on a disk ("" for KeptBox's own), whole and
// what of it is still to come; and the holds that match, the same. A received byte is in no file of anybody's
// yet, so a limit on what people have takes the whole; what is free on a disk has it off already, so that
// takes the rest. Call with d.mu held.
func (d *Drive) onTheirWay(ctx context.Context, disk string, mine func(*Hold) bool, cond string, args ...any) (whole, rest int64, err error) {
	for h := range d.holds {
		if h.disk == disk && mine(h) {
			left := h.left.Load()
			whole += left
			rest += max(0, left-h.written.Load())
		}
	}
	now := d.now().UnixMilli()
	args = append(args, now, now)
	where := ` FROM upload_sessions WHERE ` + cond + ` AND expires_at > ? AND ` + sessionLive
	if d.noDisks() {
		var w, r int64
		err = d.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(size), 0), COALESCE(SUM(size - received), 0)`+where, args...).Scan(&w, &r)
		return whole + w, rest + r, err
	}
	dir := d.uploadsDir
	if disk != "" {
		dir = filepath.Join(disk, keptOnDisk, "uploads")
	}
	rows, err := d.db.QueryContext(ctx, `SELECT id, size, received`+where, args...)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var size, received int64
		if err := rows.Scan(&id, &size, &received); err != nil {
			return 0, 0, err
		}
		if filepath.Dir(d.uploadPath(id)) == dir {
			whole += size
			rest += size - received
		}
	}
	return whole, rest, rows.Err()
}

// anybodys takes every hold, for what is free on a disk.
func anybodys(*Hold) bool { return true }
