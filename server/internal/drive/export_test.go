package drive

import (
	"context"
	"io"
	"os"
	"slices"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// SetRenumbers says for which folders a moved folder gets another number, as on a pool, for tests.
func (d *Drive) SetRenumbers(f func(dir string) bool) { d.renumbers = f }

// SetStatfs replaces the disk space probe, for tests.
func (d *Drive) SetStatfs(f func(string) (free, total int64, ok bool)) { d.statfs = f }

// SetSyncDir runs f in place of writing a folder's entries out.
func (d *Drive) SetSyncDir(f func(dir string)) { d.syncDir = f }

// SetBeforeRestoreCommit runs f just before a restored version is committed.
func (d *Drive) SetBeforeRestoreCommit(f func()) { d.beforeRestoreCommit = f }

// SetBeforeCommit runs f before each commit; with an error from it nothing is committed and nothing put back,
// as when the process is killed there.
func (d *Drive) SetBeforeCommit(f func() error) { d.beforeCommit = f }

// SetNow replaces the clock, for tests.
func (d *Drive) SetNow(f func() time.Time) { d.now = f }

// ListDisk lists a folder as the scanner sees it, for tests.
func (d *Drive) ListDisk(dirPath string) (int, error) {
	m, err := d.listDisk(dirPath, nil, &plan{})
	return len(m), err
}

// CountIndexing counts what the scans find on the disk at path from now on, as a disk's first listing does,
// for tests; it stays until the test ends.
func (d *Drive) CountIndexing(path string) func() int64 {
	c := new(atomic.Int64)
	d.indexing.Store(path, c)
	return c.Load
}

// SetBeforeInsert runs f as each part of a scan's new entries goes in, for tests.
func (d *Drive) SetBeforeInsert(f func()) { d.beforeInsert = f }

// SetBeforeApply runs f between a scan's look at the disk and what it does about it, for tests.
func (d *Drive) SetBeforeApply(f func()) { d.beforeApply = f }

// SetBeforeCopyList runs f before a copy lists each folder, for tests.
func (d *Drive) SetBeforeCopyList(f func()) { d.beforeCopyList = f }

// StoreText keeps a file's text in the search index, as its reading does, for tests.
func (d *Drive) StoreText(ctx context.Context, n Node, text string) error {
	return d.storeText(ctx, n, text, false)
}

// SetMaxZipDirBytes lowers the bound on a zip's list of contents, for tests; it answers how to put it back.
func SetMaxZipDirBytes(n int64) func() {
	before := maxZipDirBytes
	maxZipDirBytes = n
	return func() { maxZipDirBytes = before }
}

// DocumentText reads an office document's words, for tests.
func DocumentText(r io.ReaderAt, size int64, inner string) (string, error) {
	return documentText(r, size, inner)
}

// InTurns is inTurns with a plain step, for tests.
func (d *Drive) InTurns(ctx context.Context, count int, step func(i int) error) error {
	return d.inTurns(ctx, count, func(_ *turn, i int) error { return step(i) }, nil)
}

// SizeWalks tells how many walks for an owner's folder sizes run or wait, for tests.
func (d *Drive) SizeWalks(owner string) (n int) {
	d.sizeRuns.mu.Lock()
	defer d.sizeRuns.mu.Unlock()
	if d.sizeRuns.walking[owner] {
		n++
	}
	if d.sizeRuns.next[owner] != nil {
		n++
	}
	return n
}

// SetBeforePutBack runs f between a scan's finding where a missing file waits and its putting it back, for tests.
func (d *Drive) SetBeforePutBack(f func()) { d.beforePutBack = f }

// SetZipReads has a zip read each file through f, for tests.
func (d *Drive) SetZipReads(f func(name string, r io.Reader) io.Reader) { d.zipReads = f }

// SetBeforeAlbumAdd runs f between the look at what may go in an album and its going in, for tests.
func (d *Drive) SetBeforeAlbumAdd(f func()) { d.beforeAlbumAdd = f }

// SetBeforeVaultEnd runs f after the files of a deleted vault went, before its folder does, for tests.
func (d *Drive) SetBeforeVaultEnd(f func()) { d.beforeVaultEnd = f }

// SetMaxSameSizeSent makes the limit small for a test, and gives back what puts it right again.
func SetMaxSameSizeSent(n int) func() {
	was := maxSameSizeSent
	maxSameSizeSent = n
	return func() { maxSameSizeSent = was }
}

// FitsEvery has what comes in ask this often whether its room is still given to it, for one test.
func FitsEvery(t *testing.T, d time.Duration) {
	was := fitsEvery
	fitsEvery = d
	t.Cleanup(func() { fitsEvery = was })
}

// LinkFiles is how many files that take no room an upload link takes, for one test.
func LinkFiles(t *testing.T, n int64) {
	was := linkFiles
	linkFiles = n
	t.Cleanup(func() { linkFiles = was })
}

// SearchHits keeps the hits that pass the filters of a search, by the rule SearchInside goes by.
func (d *Drive) SearchHits(ctx context.Context, userID string, sq SearchQuery, hits []ContentHit) []ContentHit {
	return slices.DeleteFunc(slices.Clone(hits), func(h ContentHit) bool { return !d.searchMatch(ctx, userID, sq, h.Node) })
}

// ArrangeLooks is how many folders are gone through to put photos in order, each as often as that happens.
func (d *Drive) ArrangeLooks(ctx context.Context, userID string, in Arrangement) (n int, err error) {
	w, err := d.look(ctx, userID, in)
	if err != nil {
		return 0, err
	}
	for _, went := range w.went {
		n += len(went)
	}
	return n, nil
}

// RenameBack undoes a rename, as a write that did not go through does.
func (d *Drive) RenameBack(from, to string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.renameBack(from, to)
}

// ImagineFree has f asked for the free space at a start, until the answer is called.
func ImagineFree(f func(string) (free, total int64, ok bool)) (stop func()) {
	was := statfsAtStart
	statfsAtStart = f
	return func() { statfsAtStart = was }
}

// TooMuchOpen has every file below dir fail to open as when the server may open no more, until the answer is called.
func TooMuchOpen(dir string) (stop func()) {
	fails := func(p string) error {
		if !inside(p, dir) {
			return nil
		}
		return &os.PathError{Op: "open", Path: p, Err: syscall.EMFILE}
	}
	openFails.Store(&fails)
	return func() { openFails.Store(nil) }
}

// AtOpening has do called before each file is opened to be read, until the answer is called.
func AtOpening(do func(p string)) (stop func()) {
	fails := func(p string) error { do(p); return nil }
	openFails.Store(&fails)
	return func() { openFails.Store(nil) }
}

// ImagineQuota has the data folder take nothing more when full says so, whatever the numbers of the disk are.
func ImagineQuota(t *testing.T, full func() bool) {
	ImagineQuotaAt(t, func(string) bool { return full() })
}

// ImagineQuotaAt is that for one of two folders: full is asked with the path of what is tried.
func ImagineQuotaAt(t *testing.T, full func(at string) bool) {
	room, much := tryRoom, tryMuch
	tryRoom = func(p string) error {
		if full(p) {
			return &os.PathError{Op: "write", Path: "room", Err: syscall.EDQUOT}
		}
		return nil
	}
	tryMuch = tryRoom
	t.Cleanup(func() { tryRoom, tryMuch = room, much })
}
