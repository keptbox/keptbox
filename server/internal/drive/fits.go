package drive

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"io"
	"math"
	"path/filepath"
	"time"
)

// Whether a file fits is asked before its first byte. A big one is on its way for hours, days with a phone, and an administrator may
// make the person's quota smaller meanwhile, or their limit on a disk, or somebody that of a link. So it is asked again on the way: what
// has no room any more ends then, and not after the last byte, and no half of it is kept.

// fitsEvery is how often. A variable for the tests.
var fitsEvery = 5 * time.Second

// What sawLimit knows the limits by.
func quotaOf(userID string) string             { return "quota " + userID }
func diskLimitOf(diskID, person string) string { return "disk " + diskID + " " + person }

// noRoom says whether err is of a limit somebody set.
func noRoom(err error) bool {
	return errors.Is(err, ErrQuotaExceeded) || errors.Is(err, ErrDiskLimit) || errors.Is(err, ErrLinkFull)
}

// roomStill refuses size bytes on their way to dirPath, all of a file, when they no longer fit beside what is there. Others on their way
// are not counted: as many get there as fit.
func (d *Drive) roomStill(ctx context.Context, userID, person, linkID, dirPath string, size int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.room(ctx, userID, person, linkID, dirPath, size, 0)
}

// roomAtLast asks it once more as u is put in its place in dirPath, when nothing else can come between: a short file is over before it was
// asked the first time, and of several on their way each fits by itself. Call with d.mu held.
func (d *Drive) roomAtLast(ctx context.Context, u Upload, dirPath string) error {
	if u.fromSession { // of a link it is asked as its bytes are counted
		return d.room(ctx, u.UserID, cmp.Or(u.StartedBy, u.UserID), "", dirPath, u.Size, u.ExpiresAt-UploadTTL.Milliseconds())
	}
	if h := holdOf(ctx); h != nil && !h.scratch {
		return d.room(ctx, h.userID, h.person, "", h.dirPath, u.Size, h.began)
	}
	return nil
}

// limitSeen is a limit as it was when it was asked last, and since when it has not been made smaller.
type limitSeen struct{ bytes, since int64 }

// sawLimit notes what a limit is now, nil where there is none, and says since when it has not been made smaller, as far as this server
// has seen: since it started, at most. Call with d.mu held.
func (d *Drive) sawLimit(of string, limit *int64) int64 {
	is := int64(math.MaxInt64)
	if limit != nil {
		is = *limit
	}
	seen, ok := d.limits[of]
	if !ok || is < seen.bytes {
		seen.since = d.now().UnixMilli()
	}
	seen.bytes = is
	d.limits[of] = seen
	return seen.since
}

// room is roomStill with d.mu held. What began after the limit was last made smaller has its room, which was kept for it: adding up all
// that a person has takes a while with a hundred thousand files, and a phone sends as many.
func (d *Drive) room(ctx context.Context, userID, person, linkID, dirPath string, size, began int64) error {
	if linkID != "" {
		var most sql.NullInt64
		var received int64
		err := d.db.QueryRowContext(ctx, `SELECT max_upload_bytes, uploaded_bytes FROM share_links WHERE id = ?`, linkID).Scan(&most, &received)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if most.Valid && received+size > most.Int64 {
			return ErrLinkFull
		}
	}
	if m, onDisk := d.diskAt(filepath.Join(dirPath, "x")); onDisk {
		if m.DiskID == "" {
			return nil
		}
		limit, err := d.diskLimit(ctx, m.DiskID, person)
		if err != nil || d.sawLimit(diskLimitOf(m.DiskID, person), limit) < began || limit == nil {
			return err
		}
		top, err := d.diskTop(ctx, d.db, userID, d.diskName(dirPath, m))
		if err != nil {
			return err
		}
		if used, err := d.diskUsed(ctx, top.ID, person); err != nil || used+size > *limit {
			return cmp.Or(err, ErrDiskLimit)
		}
		return nil
	}
	var quota *int64
	if err := d.db.QueryRowContext(ctx, `SELECT quota_bytes FROM users WHERE id = ?`, userID).Scan(&quota); err != nil || d.sawLimit(quotaOf(userID), quota) < began || quota == nil {
		return err
	}
	if used, err := d.Usage(ctx, userID); err != nil || used+size > *quota {
		return cmp.Or(err, ErrQuotaExceeded)
	}
	return nil
}

// uploadFits is what asks for an upload, when fitsEvery is over since it was asked last: at first, since the upload began.
func (d *Drive) uploadFits(ctx context.Context, u Upload) func() error {
	asked := time.UnixMilli(u.ExpiresAt).Add(-UploadTTL)
	return func() error {
		if d.isTight() {
			return ErrDiskFull
		}
		now := d.now()
		if now.Sub(asked) < fitsEvery {
			return nil
		}
		asked = now
		dirPath := ""
		if !u.locked {
			_, anc, err := d.liveDir(ctx, d.db, u.UserID, u.ParentID)
			if errors.Is(err, ErrNotFound) {
				return nil // its folder is gone, which is said when it is put in its place
			}
			if err != nil {
				return err
			}
			if dirPath, err = d.diskPath(ctx, d.db, anc); err != nil {
				return err
			}
		}
		return d.roomStill(ctx, u.UserID, cmp.Or(u.StartedBy, u.UserID), u.LinkID, dirPath, u.Size)
	}
}

// fitting is r, ending with the reason once what comes has no room any more.
type fitting struct {
	io.Reader
	fits func() error
}

func (r fitting) Read(p []byte) (int, error) {
	if err := r.fits(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

// stillThere asks the same for room that was kept.
func (h *Hold) stillThere(ctx context.Context) error {
	now := h.d.now().UnixNano()
	asked := h.asked.Load()
	if h.scratch || now-asked < int64(fitsEvery) || !h.asked.CompareAndSwap(asked, now) {
		return nil
	}
	return h.d.roomStill(ctx, h.userID, h.person, "", h.dirPath, h.left.Load())
}
