// Package dav exposes a user's files over WebDAV, for file managers
// (Windows Explorer, macOS Finder, Nautilus, Dolphin), rclone and mobile
// apps. It is a thin adapter: every operation goes through the drive, so
// name rules, versions, the trash, quotas and the change journal apply as
// they do for the web app. Deleting moves to the trash.
package dav

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/webdav"

	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/names"
)

// FS is one user's view of their files. Create one per request.
type FS struct {
	D      *drive.Drive
	UserID string
	// Method and From are the request's: what it asks for, and of what path.
	Method, From string
	// Mtime, if set, is the modification time the client asked for the file
	// being written (X-OC-Mtime), applied when it is put in place.
	Mtime *time.Time
	// Body, if set, reports whether the request body arrived whole. The
	// webdav package closes a file even when copying the body into it
	// failed, and closing is what puts the file in place, so a body that
	// broke off would replace a file with its first part.
	Body interface{ Err() error }
	// Size, if known, is how much is being written: room for it is kept before it comes. Otherwise, at 0 or
	// less, room is taken as it comes.
	Size int64
	// Full is why what was being written did not fit, when it did not.
	Full error
	// Alone is a COPY of a folder without what is in it (Depth: 0).
	Alone bool
	// Wants is what If-Match and If-None-Match say about the file a PUT writes to. Stale is set when that is not so (any more).
	Wants Wants
	Stale bool

	over *drive.TrashItem // what a MOVE or a COPY goes over: it makes way in the step that puts the other in its place
}

// Wants are the conditions a client writes under: the tags of If-Match, "*" for anything, and If-None-Match: *.
type Wants struct {
	Tags    []string
	Nothing bool
}

// Met says whether what is at a path, or nothing (nil), is what was asked for.
func (w Wants) Met(there os.FileInfo) bool {
	if w.Nothing && there != nil {
		return false
	}
	if w.Tags == nil {
		return true
	}
	i, ok := there.(*fileInfo)
	if !ok || i == nil {
		return false
	}
	tag, _ := i.ETag(context.Background())
	return slices.Contains(w.Tags, "*") || slices.Contains(w.Tags, tag)
}

var errStale = errors.New("it is not what the condition says (any more)")

// room notes err when it is about room, or a disk or database that takes nothing now, for an answer that says so: the
// webdav package has none, and answers 405, which programs take for "never".
func (f *FS) room(err error) error {
	if err == nil {
		return nil
	}
	err = f.D.OrAway(err)
	if errors.Is(err, drive.ErrQuotaExceeded) || errors.Is(err, drive.ErrDiskFull) || errors.Is(err, drive.ErrDiskLimit) || errors.Is(err, drive.ErrBusy) || drive.IsAway(err) {
		f.Full = err
	} else if known := f.D.StorageError(err); errors.Is(known, drive.ErrDiskFull) || errors.Is(known, drive.ErrStorageReadOnly) || errors.Is(known, drive.ErrStorageOffline) {
		f.Full = known
	}
	return err
}

var _ webdav.FileSystem = (*FS)(nil)

// osErr translates drive errors into what the webdav package understands,
// which picks the HTTP status from them.
func osErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, drive.ErrNotFound):
		// A list goes on without a file that went meanwhile only when it is told in this form.
		return &fs.PathError{Op: "find", Err: os.ErrNotExist}
	case errors.Is(err, drive.ErrConflict), errors.Is(err, drive.ErrDiskConflict):
		return os.ErrExist
	case errors.Is(err, names.ErrInvalid), errors.Is(err, drive.ErrRoot), errors.Is(err, drive.ErrCycle), errors.Is(err, drive.ErrTooDeep):
		return os.ErrPermission
	}
	return err
}

func split(name string) (dir, base string) {
	clean := path.Clean("/" + name)
	return path.Dir(clean), path.Base(clean)
}

// inVault says whether a path is the vault's folder or below it. WebDAV never shows it (review D1): an
// app password, say a media player's, must not be able to move or trash the vault, nor write over a
// sealed file, though it could not read one.
func inVault(name string) bool {
	first, _, _ := strings.Cut(strings.Trim(path.Clean("/"+name), "/"), "/")
	return first != "" && names.Key(first) == names.Key(drive.VaultFolder)
}

func (f *FS) resolve(ctx context.Context, name string) (drive.Node, error) {
	if inVault(name) {
		return drive.Node{}, os.ErrNotExist
	}
	n, err := f.D.ResolvePath(ctx, f.UserID, name)
	return n, osErr(err)
}

func (f *FS) parent(ctx context.Context, name string) (drive.Node, string, error) {
	if inVault(name) {
		return drive.Node{}, "", os.ErrPermission // nor made, nor written into
	}
	dir, base := split(name)
	if base == "/" {
		return drive.Node{}, "", os.ErrPermission
	}
	p, err := f.resolve(ctx, dir)
	if err != nil {
		return drive.Node{}, "", err
	}
	if !p.IsDir() {
		return drive.Node{}, "", os.ErrNotExist
	}
	return p, base, nil
}

func (f *FS) Mkdir(ctx context.Context, name string, _ os.FileMode) error {
	p, base, err := f.parent(ctx, name)
	if err != nil {
		return err
	}
	if f.Method == "COPY" {
		return f.copyTo(ctx, p.ID, base)
	}
	_, err = f.D.Mkdir(ctx, f.UserID, p.ID, base, false)
	return osErr(f.room(err))
}

// copyTo is all of a COPY, asked for where the package makes the first thing at the destination: whole or not at all, and only then what was
// there goes. The package would copy a folder file by file, and leave what it had when it stops.
func (f *FS) copyTo(ctx context.Context, parentID, name string) error {
	from, err := f.resolve(ctx, f.From)
	if err != nil {
		return err
	}
	_, err = f.D.CopyOver(ctx, f.UserID, from.ID, parentID, name, f.over, f.Alone)
	return osErr(f.room(err))
}

// CanHold says whether there is something at a path, or could be: os.ErrNotExist without the folder it would be in,
// os.ErrPermission where nothing is made.
func (f *FS) CanHold(ctx context.Context, name string) error {
	if _, err := f.resolve(ctx, name); err == nil {
		return nil
	}
	_, _, err := f.parent(ctx, name)
	return err
}

// RemoveAll moves the item to the trash: a client's delete can be undone.
func (f *FS) RemoveAll(ctx context.Context, name string) error {
	n, err := f.resolve(ctx, name)
	if err != nil {
		return err
	}
	if n.ParentID == nil {
		return os.ErrPermission
	}
	if f.Method == "COPY" || f.Method == "MOVE" {
		f.over = &drive.TrashItem{ID: n.ID, Rev: n.Rev} // not yet: what is to take its place may fail
		return nil
	}
	return osErr(f.room(f.D.Trash(ctx, f.UserID, n.ID, n.Rev)))
}

func (f *FS) Rename(ctx context.Context, oldName, newName string) error {
	n, err := f.resolve(ctx, oldName)
	if err != nil {
		return err
	}
	p, base, err := f.parent(ctx, newName)
	if err != nil {
		return err
	}
	if f.over != nil {
		_, err = f.D.MoveOver(ctx, f.UserID, drive.TrashItem{ID: n.ID, Rev: n.Rev}, p.ID, base, *f.over)
	} else {
		_, err = f.D.Update(ctx, f.UserID, n.ID, n.Rev, drive.Change{Name: &base, ParentID: &p.ID})
	}
	return osErr(f.room(err))
}

func (f *FS) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	if _, base := split(name); drive.Clutter(base) {
		return nil, os.ErrNotExist
	}
	// A MOVE that changes only the case of a name finds itself at the destination, and would remove it.
	if f.Method == "MOVE" && name != f.From && names.Key(name) == names.Key(f.From) {
		return nil, os.ErrNotExist
	}
	n, err := f.resolve(ctx, name)
	if err != nil {
		return nil, err
	}
	return info(n), nil
}

func (f *FS) OpenFile(ctx context.Context, name string, flag int, _ os.FileMode) (webdav.File, error) {
	// Properties are asked to be set by opening a file for writing and closing it, with nothing written: closing
	// would put an empty file in place. None are stored (ADR 0009), so it is only read, and the answer says so.
	write := flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC) != 0 && f.Method != "PROPPATCH"
	if !write {
		n, err := f.resolve(ctx, name)
		if err != nil {
			return nil, err
		}
		if f.Method == "COPY" {
			return &done{n: n}, nil // it is read where it is copied (copyTo)
		}
		if n.IsDir() {
			return &dir{fs: f, ctx: ctx, n: n}, nil
		}
		file, node, err := f.D.Open(ctx, f.UserID, n.ID)
		if err != nil {
			return nil, osErr(f.room(err)) // of a file on a disk that is away "not found" would say that it was deleted
		}
		if node.Unsure {
			node.Mtime = 0 // that one is not its own either
		}
		return &readFile{File: file, n: node}, nil
	}

	p, base, err := f.parent(ctx, name)
	if err != nil {
		return nil, err
	}
	if drive.Clutter(base) {
		// .DS_Store, ._* resource forks, office lock files: accepted and
		// dropped, so they never clutter the drive.
		return &discard{name: base}, nil
	}
	if f.Method == "COPY" {
		return &done{}, f.copyTo(ctx, p.ID, base)
	}
	existing, err := f.D.ResolvePath(ctx, f.UserID, name)
	if err == nil && existing.IsDir() {
		return nil, os.ErrExist
	} else if err == nil && flag&os.O_EXCL != 0 {
		return nil, os.ErrExist
	}
	// What the client expects is asked now, before it sends a film for nothing, and again when the file is put in place.
	exp := drive.Expected{Nothing: f.Wants.Nothing || f.Method == "LOCK"}
	var there os.FileInfo
	if err == nil {
		there = info(existing)
		if f.Wants.Tags != nil {
			exp.Same = &drive.TrashItem{ID: existing.ID, Rev: existing.Rev}
		}
	}
	if !f.Wants.Met(there) {
		f.Stale = true
		return nil, errStale
	}
	var hold *drive.Hold
	if f.Size > 0 {
		hold, err = f.D.HoldIn(ctx, f.UserID, p.ID, f.Size)
	} else {
		hold, err = f.D.HoldAsItComes(ctx, f.UserID, p.ID)
	}
	if err != nil {
		return nil, f.room(err)
	}
	tmp, err := f.D.TempFor(ctx, f.UserID, p.ID)
	if err != nil {
		hold.Release()
		return nil, err
	}
	w := &writeFile{Temp: tmp, hold: hold, fs: f, ctx: drive.WithHold(ctx, hold), parentID: p.ID, name: base, exp: exp}
	if f.Method == "LOCK" { // the package makes an empty file to lock, and does not look whether that went
		if err := w.Close(); err != nil && !f.Stale { // somebody else put one there: that one is locked
			return nil, err
		}
		f.Stale = false
		return &done{}, nil
	}
	return w, nil
}

// done is a file with nothing left to do: what it stands for was done when it was opened.
type done struct{ n drive.Node }

func (d *done) Read([]byte) (int, error)           { return 0, io.EOF }
func (d *done) Write(p []byte) (int, error)        { return len(p), nil }
func (d *done) Seek(int64, int) (int64, error)     { return 0, nil }
func (d *done) Close() error                       { return nil }
func (d *done) Readdir(int) ([]fs.FileInfo, error) { return nil, nil }
func (d *done) Stat() (fs.FileInfo, error)         { return info(d.n), nil }

// --- File infos -------------------------------------------------------------

type fileInfo struct{ n drive.Node }

func info(n drive.Node) *fileInfo { return &fileInfo{n} }

func (i *fileInfo) Name() string {
	if i.n.ParentID == nil {
		return "/"
	}
	return i.n.Name
}
func (i *fileInfo) Size() int64        { return i.n.Size }
func (i *fileInfo) ModTime() time.Time { return time.UnixMilli(i.n.Mtime) }
func (i *fileInfo) IsDir() bool        { return i.n.IsDir() }
func (i *fileInfo) Sys() any           { return nil }
func (i *fileInfo) Mode() fs.FileMode {
	if i.n.IsDir() {
		return fs.ModeDir | 0o755
	}
	return 0o644
}

// ETag changes whenever the content does: the content hash if known,
// otherwise the revision.
func (i *fileInfo) ETag(context.Context) (string, error) {
	if i.n.Unsure {
		return `"` + ids.New() + `"`, nil // another content than the list knows: like nothing a client has
	}
	if i.n.ContentHash != nil {
		return `"` + *i.n.ContentHash + `"`, nil
	}
	return `"` + i.n.ID + "-" + itoa(i.n.Rev) + `"`, nil
}

func (i *fileInfo) ContentType(context.Context) (string, error) {
	if i.n.Mime != nil && *i.n.Mime != "" {
		return *i.n.Mime, nil
	}
	return "application/octet-stream", nil
}

func itoa(n int64) string {
	var b [20]byte
	i := len(b)
	for {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
		if n == 0 {
			break
		}
	}
	return string(b[i:])
}

// --- Open files ---------------------------------------------------------------

type readFile struct {
	*os.File
	n drive.Node
}

func (r *readFile) Stat() (fs.FileInfo, error)         { return info(r.n), nil }
func (r *readFile) Write([]byte) (int, error)          { return 0, os.ErrPermission }
func (r *readFile) Readdir(int) ([]fs.FileInfo, error) { return nil, os.ErrInvalid }

type dir struct {
	fs   *FS
	ctx  context.Context
	n    drive.Node
	list []fs.FileInfo
	pos  int
	once sync.Once
	err  error
}

func (d *dir) Read([]byte) (int, error)       { return 0, os.ErrInvalid }
func (d *dir) Write([]byte) (int, error)      { return 0, os.ErrInvalid }
func (d *dir) Seek(int64, int) (int64, error) { return 0, nil }
func (d *dir) Close() error                   { return nil }
func (d *dir) Stat() (fs.FileInfo, error)     { return info(d.n), nil }
func (d *dir) Readdir(count int) ([]fs.FileInfo, error) {
	d.once.Do(func() {
		children, err := d.fs.D.List(d.ctx, d.fs.UserID, d.n.ID)
		d.err = osErr(err)
		for _, c := range children {
			d.list = append(d.list, info(c))
		}
	})
	if d.err != nil {
		return nil, d.err
	}
	rest := d.list[d.pos:]
	if count <= 0 {
		d.pos = len(d.list)
		return rest, nil
	}
	if len(rest) == 0 {
		return nil, io.EOF
	}
	n := min(count, len(rest))
	d.pos += n
	return rest[:n], nil
}

// writeFile collects the content in a temporary file and puts it in place
// when closed, in one step: other clients never see a half-written file.
type writeFile struct {
	*drive.Temp
	hold     *drive.Hold
	failed   error // a write that did not go: what is here is not the whole file
	fs       *FS
	ctx      context.Context
	parentID string
	name     string
	closed   bool
	exp      drive.Expected
	made     *drive.Node // once it is in place
}

// Stat is asked before the file is in place, and for its tag only after.
func (w *writeFile) Stat() (fs.FileInfo, error) {
	fi, err := w.Temp.Stat()
	return &written{fi, w}, err
}

type written struct {
	fs.FileInfo
	w *writeFile
}

func (i *written) ETag(ctx context.Context) (string, error) {
	if i.w.made == nil {
		return "", os.ErrNotExist
	}
	return info(*i.w.made).ETag(ctx)
}

func (w *writeFile) Readdir(int) ([]fs.FileInfo, error) { return nil, os.ErrInvalid }

// Write keeps to the room there is, also for a COPY within WebDAV, whose size the package does not tell.
func (w *writeFile) Write(p []byte) (int, error) {
	if w.failed != nil {
		return 0, w.failed
	}
	if w.failed = w.fs.room(w.hold.Count(w.ctx, int64(len(p)))); w.failed != nil {
		return 0, w.failed
	}
	n, err := w.Temp.Write(p)
	w.failed = err
	return n, err
}

// ReadFrom is here so that io.Copy goes through Write and not past it, to the file's own.
func (w *writeFile) ReadFrom(r io.Reader) (int64, error) {
	n, err := io.Copy(struct{ io.Writer }{w}, r)
	if err != nil && w.failed == nil {
		w.failed = err
	}
	return n, err
}

func (w *writeFile) Close() error {
	if w.closed {
		return nil
	}
	w.closed = true
	defer w.hold.Release()
	defer w.fs.D.Discard(w.Temp) // does nothing once the file is in place
	if w.fs.Body != nil {
		if err := w.fs.Body.Err(); err != nil {
			return err
		}
	}
	if w.failed != nil {
		return w.failed
	}
	if err := w.Temp.Sync(); err != nil {
		return err
	}
	if err := w.Temp.Close(); err != nil {
		return err
	}
	n, err := w.fs.D.ImportFileIf(w.ctx, w.fs.UserID, w.parentID, w.name, w.Temp.Name(), w.exp)
	if err != nil {
		w.fs.Stale = errors.Is(err, drive.ErrStale)
		return osErr(w.fs.room(err))
	}
	w.made = &n
	if w.fs.Mtime != nil {
		if _, err := w.fs.D.SetMtime(w.ctx, w.fs.UserID, n.ID, *w.fs.Mtime); err != nil {
			return osErr(err)
		}
	}
	return nil
}

// discard accepts writes of OS clutter and keeps nothing.
type discard struct {
	name string
	size int64
}

func (d *discard) Read([]byte) (int, error)           { return 0, io.EOF }
func (d *discard) Seek(int64, int) (int64, error)     { return 0, nil }
func (d *discard) Close() error                       { return nil }
func (d *discard) Readdir(int) ([]fs.FileInfo, error) { return nil, os.ErrInvalid }
func (d *discard) Write(p []byte) (int, error)        { d.size += int64(len(p)); return len(p), nil }
func (d *discard) Stat() (fs.FileInfo, error) {
	return info(drive.Node{Name: d.name, Kind: "file", Size: d.size, ParentID: new(string), Mtime: time.Now().UnixMilli()}), nil
}
