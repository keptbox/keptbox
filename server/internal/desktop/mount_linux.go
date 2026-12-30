package desktop

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/url"
	"os"
	"path"
	"sort"
	"syscall"
	"time"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"golang.org/x/sys/unix"
)

func renameNew(from, to string) error {
	return unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
}

// Hold the original directory open. Even after the mount, this path goes
// straight to disk. The dot lets WalkDir see a directory at the root.
func (e *Engine) backingDir() (*os.File, error) {
	dir, err := os.Open(e.F.Local)
	if err != nil {
		return nil, err
	}
	e.F.Local = fmt.Sprintf("/proc/self/fd/%d/.", dir.Fd())
	if fi, err := os.Stat(e.F.Local); err != nil || !fi.IsDir() {
		dir.Close()
		return nil, ErrNoFolder
	}
	return dir, nil
}

func (c *Client) mountFolder(e *Engine) error {
	root := e.F.Local
	dir, err := e.backingDir()
	if err != nil {
		return err
	}
	n := &diskNode{e: e, link: os.Link, dev: device(e.F.Local), changed: func() {
		c.marksChanged(root)
		select {
		case c.heard <- struct{}{}:
		default:
		}
	}}
	server, err := fs.Mount(root, n, &fs.Options{MountOptions: fuse.MountOptions{
		Name: "keptbox", FsName: "KeptBox", Options: []string{"default_permissions"},
	}, NullPermissions: true})
	if err != nil {
		dir.Close()
		return fmt.Errorf("cannot show files on demand in %s. Check fuse3 and /dev/fuse: %w", root, err)
	}
	e.unmount = func() error {
		if err := server.Unmount(); err != nil {
			return err
		}
		return dir.Close()
	}
	return nil
}

// A directory is the union of the disk and the last listing. Looking at a
// name, including asking for its size, never opens the file.
type diskNode struct {
	fs.Inode
	e       *Engine
	link    func(string, string) error
	changed func()
	dev     uint64 // the disk the folder itself is on
}

// device is the disk that path is on, or 0.
func device(path string) uint64 {
	var st syscall.Stat_t
	if syscall.Stat(path, &st) != nil {
		return 0
	}
	return uint64(st.Dev)
}

// number tells the files here apart. Another disk inside the folder, mounted there or a subvolume, numbers its own from the
// start again: two files of one number were one file to those who used them, and what was written to the first
// went into the second.
func (n *diskNode) number(st *syscall.Stat_t) uint64 {
	if uint64(st.Dev) == n.dev {
		return st.Ino
	}
	h := fnv.New64a()
	fmt.Fprintf(h, "%d/%d", uint64(st.Dev), st.Ino)
	return h.Sum64() | (1 << 63)
}

func (n *diskNode) rel() string { return n.Path(n.Root()) }

func (n *diskNode) Statfs(ctx context.Context, out *fuse.StatfsOut) syscall.Errno {
	var st syscall.Statfs_t
	if err := syscall.Statfs(n.e.F.Local, &st); err != nil {
		return fs.ToErrno(err)
	}
	out.FromStatfsT(&st)
	return 0
}

func (n *diskNode) attr(p string, out *fuse.Attr) syscall.Errno {
	b, known := n.e.node(p)
	var st syscall.Stat_t
	if err := syscall.Lstat(n.e.abs(p), &st); err == nil {
		out.FromStat(&st)
		if !known || b.Dir || out.Mode&syscall.S_IFMT != syscall.S_IFREG || !b.Online && (!b.Virtual || b.Ino != out.Ino) {
			out.Ino = n.number(&st)
			return 0
		}
	} else {
		if err != syscall.ENOENT || !b.Online {
			return fs.ToErrno(err)
		}
		out.Mode, out.Size, out.Nlink = syscall.S_IFREG|0600, uint64(b.Size), 1
		if b.LocalMode != nil {
			out.Mode = syscall.S_IFREG | uint32(b.LocalMode.Perm())
		}
		out.Owner = *fuse.CurrentOwner()
		t := time.Unix(0, b.Mtime)
		out.SetTimes(&t, &t, &t)
	}
	// Keep the inode stable across the first open. An editor may compare
	// the file it opened with the name it looked up a moment earlier.
	h := fnv.New64a()
	h.Write([]byte(b.NodeID))
	out.Ino = h.Sum64() | (1 << 63)
	return 0
}

func (n *diskNode) Getattr(ctx context.Context, f fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	var errno syscall.Errno
	if file, ok := f.(fs.FileGetattrer); ok {
		errno = file.Getattr(ctx, out)
	} else {
		errno = n.attr(n.rel(), &out.Attr)
	}
	out.Ino = n.StableAttr().Ino
	return errno
}

func (n *diskNode) Lookup(ctx context.Context, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	if name == Kept {
		return nil, syscall.ENOENT
	}
	if errno := n.attr(path.Join(n.rel(), name), &out.Attr); errno != 0 {
		return nil, errno
	}
	child := &diskNode{e: n.e, link: n.link, changed: n.changed, dev: n.dev}
	return n.NewInode(ctx, child, fs.StableAttr{Mode: out.Mode, Ino: out.Ino}), 0
}

func (n *diskNode) Readdir(ctx context.Context) (fs.DirStream, syscall.Errno) {
	p := n.rel()
	entries, err := os.ReadDir(n.e.abs(p))
	if err != nil {
		return nil, fs.ToErrno(err)
	}
	list := make([]fuse.DirEntry, 0, len(entries))
	seen := map[string]bool{}
	for _, d := range entries {
		if d.Name() == Kept {
			continue
		}
		var a fuse.Attr
		if n.attr(path.Join(p, d.Name()), &a) != 0 {
			continue
		}
		list = append(list, fuse.DirEntry{Name: d.Name(), Mode: a.Mode, Ino: a.Ino})
		seen[d.Name()] = true
	}
	// The overlay first, then the look: publish stores the new look before it clears the overlay, so a name
	// is in one or the other. The look's slice is shared: never append to it.
	var names []string
	n.e.fresh.Range(func(k, v any) bool {
		q := k.(string)
		if dir := path.Dir(q); v.(Entry).Online && (dir == p || dir == "." && p == "") {
			names = append(names, path.Base(q))
		}
		return true
	})
	names = append(names, n.e.seen.Load().online[p]...)
	for _, name := range names {
		if !seen[name] {
			var a fuse.Attr
			if n.attr(path.Join(p, name), &a) == 0 {
				list = append(list, fuse.DirEntry{Name: name, Mode: a.Mode, Ino: a.Ino})
				seen[name] = true
			}
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	// Itself and the one above, as every folder on a disk lists them, and nobody adds them here. File managers go by
	// ".": Dolphin found nothing in a new folder, took it for one that may not be written to and refused to paste.
	itself := n.StableAttr().Ino
	above := itself // of the folder at the top, the one above is outside
	if _, up := n.Parent(); up != nil {
		above = up.StableAttr().Ino
	}
	dots := []fuse.DirEntry{{Name: ".", Mode: syscall.S_IFDIR, Ino: itself}, {Name: "..", Mode: syscall.S_IFDIR, Ino: above}}
	return fs.NewListDirStream(append(dots, list...)), 0
}

type diskFile struct {
	*fs.LoopbackFile
	node  *diskNode
	ino   uint64
	write bool
}

func (f *diskFile) Release(ctx context.Context) syscall.Errno {
	errno := f.LoopbackFile.Release(ctx)
	e := f.node.e
	e.mu.Lock()
	e.open[f.ino]--
	if e.open[f.ino] == 0 {
		delete(e.open, f.ino)
	}
	e.mu.Unlock()
	if f.write {
		f.node.changed()
	}
	return errno
}

func (n *diskNode) handle(p string, flags, mode uint32) (fs.FileHandle, syscall.Errno) {
	// The kernel supplies the offset of each write, including appends.
	fd, err := syscall.Open(n.e.abs(p), int(flags&^(syscall.O_APPEND|fuse.FMODE_EXEC))|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, mode)
	if err != nil {
		return nil, fs.ToErrno(err)
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		syscall.Close(fd)
		return nil, fs.ToErrno(err)
	}
	ino := uint64(st.Ino)
	n.e.open[ino]++
	if flags&(syscall.O_ACCMODE|syscall.O_TRUNC|syscall.O_CREAT) != 0 {
		n.e.edited(p)
	}
	return &diskFile{fs.NewLoopbackFile(fd).(*fs.LoopbackFile), n, ino, flags&syscall.O_ACCMODE != syscall.O_RDONLY}, 0
}

// Wait for an overlapping transfer or a change to online state. Recheck
// the paths after waiting, since a directory may have moved.
func (n *diskNode) lockPaths(name string, parent *fs.Inode, newName string) (string, string) {
	e := n.e
	e.mu.Lock()
	for {
		p := n.rel()
		if name != "" {
			p = path.Join(p, name)
		}
		var to string
		if parent != nil {
			to = path.Join(parent.Path(n.Root()), newName)
		}
		done := e.busy(p, to)
		if done == nil {
			return p, to
		}
		e.mu.Unlock()
		<-done
		e.mu.Lock()
	}
}

func (n *diskNode) lockPath(name string) string {
	p, _ := n.lockPaths(name, nil, "")
	return p
}

// A complete overwrite needs no old bytes. Keep the original revision
// for conflict detection and never truncate a file that arrived meanwhile.
func (e *Engine) materialize(ctx context.Context, p string, truncate bool) error {
	b := e.base[p]
	if b.Online && e.workContext != nil {
		var done func()
		ctx, done = e.workContext(ctx)
		defer done()
	}
	if !truncate || !b.Online {
		return e.fetch(ctx, p)
	}
	if err := e.plain(path.Dir(p)); err != nil {
		return err
	}
	if fi, err := os.Lstat(e.abs(p)); err == nil {
		if !fi.Mode().IsRegular() {
			return syscall.EINVAL
		}
		return nil // A real file from an interrupted Free wins. The caller truncates it.
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(e.abs(p), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if b.LocalMode != nil {
		if err := restoreMode(f, *b.LocalMode); err != nil {
			created, statErr := f.Stat()
			f.Close()
			if now, lerr := os.Lstat(e.abs(p)); statErr == nil && lerr == nil && unchanged(created, now) && now.Size() == 0 {
				os.Remove(e.abs(p))
			}
			return err
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	b.Online = false
	b.Virtual = true
	b.LocalMode = nil
	b.Ino, b.Born = fileID(e.abs(p)), bornAt(e.abs(p))
	e.base[p] = b
	e.publish(false)
	e.edited(p)
	return e.save(p)
}

func demandErrno(err error) syscall.Errno {
	var request *url.Error
	var errno syscall.Errno
	switch {
	case errors.Is(err, context.Canceled):
		return syscall.EINTR
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, errStill):
		return syscall.ETIMEDOUT
	case errors.Is(err, errReserve):
		return syscall.ENOSPC
	case errors.As(err, &request):
		return syscall.EHOSTUNREACH
	case errors.As(err, &errno):
		return errno
	case errors.Is(err, os.ErrNotExist), IsStatus(err, 404):
		return syscall.ENOENT
	case IsStatus(err, 401), IsStatus(err, 403):
		return syscall.EACCES
	default:
		return syscall.EIO
	}
}

func (n *diskNode) Open(ctx context.Context, flags uint32) (fs.FileHandle, uint32, syscall.Errno) {
	e := n.e
	p := n.lockPath("")
	defer e.mu.Unlock()
	if e.base[p].Online {
		defer n.changed()
	}
	if err := e.materialize(ctx, p, flags&syscall.O_TRUNC != 0); err != nil {
		return nil, 0, demandErrno(err)
	}
	f, errno := n.handle(p, flags, 0)
	return f, 0, errno
}

func (n *diskNode) Create(ctx context.Context, name string, flags, mode uint32, out *fuse.EntryOut) (*fs.Inode, fs.FileHandle, uint32, syscall.Errno) {
	e := n.e
	p := n.lockPath(name)
	defer e.mu.Unlock()
	if name == Kept || e.base[p].Online {
		return nil, nil, 0, syscall.EEXIST
	}
	f, errno := n.handle(p, flags|syscall.O_CREAT|syscall.O_EXCL, mode)
	if errno != 0 {
		return nil, nil, 0, errno
	}
	child, errno := n.Lookup(ctx, name, out)
	if errno != 0 {
		file := f.(*diskFile)
		e.open[file.ino]--
		file.LoopbackFile.Release(ctx)
		return nil, nil, 0, errno
	}
	return child, f, 0, 0
}

func (n *diskNode) Setattr(ctx context.Context, f fs.FileHandle, in *fuse.SetAttrIn, out *fuse.AttrOut) syscall.Errno {
	if file, ok := f.(fs.FileSetattrer); ok {
		return file.Setattr(ctx, in, out)
	}
	e := n.e
	p := n.lockPath("")
	defer e.mu.Unlock()
	flags := syscall.O_RDONLY
	size, resize := in.GetSize()
	if resize || e.base[p].Online {
		if err := e.materialize(ctx, p, resize && size == 0); err != nil {
			return demandErrno(err)
		}
	}
	if resize {
		flags = syscall.O_WRONLY
	}
	fd, err := syscall.Open(e.abs(p), flags|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return fs.ToErrno(err)
	}
	file := fs.NewLoopbackFile(fd).(*fs.LoopbackFile)
	defer file.Release(ctx)
	defer n.changed()
	e.edited(p)
	return file.Setattr(ctx, in, out)
}

func (n *diskNode) Mkdir(ctx context.Context, name string, mode uint32, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	p := n.lockPath(name)
	defer n.e.mu.Unlock()
	if name == Kept || n.e.base[p].Online {
		return nil, syscall.EEXIST
	}
	if err := syscall.Mkdir(n.e.abs(p), mode); err != nil {
		return nil, fs.ToErrno(err)
	}
	n.e.edited(p)
	n.changed()
	return n.Lookup(ctx, name, out)
}

func (n *diskNode) Rmdir(ctx context.Context, name string) syscall.Errno {
	p := n.lockPath(name)
	defer n.e.mu.Unlock()
	if name == Kept || n.e.holdsOnline(p) {
		return syscall.ENOTEMPTY
	}
	if err := syscall.Rmdir(n.e.abs(p)); err != nil {
		return fs.ToErrno(err)
	}
	n.e.edited(p)
	n.changed()
	return 0
}

// holdsOnline tells whether a file under dir is only on the server: dir is not empty though its disk folder
// is. It reads the base itself, not what the view was last shown. The caller holds mu.
func (e *Engine) holdsOnline(dir string) bool {
	for p, b := range e.base {
		if b.Online && p != dir && under(p, dir) {
			return true
		}
	}
	return false
}

func (n *diskNode) Unlink(ctx context.Context, name string) syscall.Errno {
	e := n.e
	p := n.lockPath(name)
	defer e.mu.Unlock()
	if name == Kept {
		return syscall.EPERM
	}
	b := e.base[p]
	// A file may still be waiting for its first upload.
	if fi, err := os.Lstat(e.abs(p)); err == nil {
		if fi.IsDir() {
			return syscall.EISDIR
		}
		if err := e.trash(p); err != nil {
			return fs.ToErrno(err)
		}
	} else if !errors.Is(err, os.ErrNotExist) || !b.Online {
		return fs.ToErrno(err)
	}
	if b.Online {
		// This absence is deliberate. The usual guard and revision check
		// apply when the next pass sends the deletion.
		gone := b
		gone.Online = false
		e.edited(p)
		if err := e.setEntries(map[string]*Entry{p: &gone}, p); err != nil {
			return syscall.EIO
		}
		e.publish(false)
	}
	n.e.edited(p)
	n.changed()
	return 0
}

func (n *diskNode) Rename(ctx context.Context, name string, parent fs.InodeEmbedder, newName string, flags uint32) syscall.Errno {
	e := n.e
	from, to := n.lockPaths(name, parent.EmbeddedInode(), newName)
	defer e.mu.Unlock()
	if name == Kept || newName == Kept {
		return syscall.EPERM
	}
	if flags&^unix.RENAME_NOREPLACE != 0 {
		return syscall.EINVAL
	}
	if e.base[to].Online && flags != 0 {
		return syscall.EEXIST
	}
	b := e.base[from]
	if b.Online && fileID(e.abs(from)) == 0 {
		// A name alone can move on the server without fetching the file.
		if !validPath(to) {
			return syscall.EINVAL
		}
		if fileID(e.abs(to)) != 0 || e.base[to].Online {
			return syscall.EEXIST
		}
		id := e.F.RemoteID
		if dir := path.Dir(to); dir != "." {
			if !e.base[dir].Dir {
				return syscall.EAGAIN
			}
			id = e.base[dir].NodeID
		}
		e.edited(from)
		e.edited(to)
		if e.workContext != nil {
			var done func()
			ctx, done = e.workContext(ctx)
			defer done()
		}
		var moved Node
		err := e.unlocked(func() error {
			var err error
			moved, err = e.R.Move(ctx, b.NodeID, id, newName, b.Rev)
			return err
		}, from, to)
		if err != nil {
			return demandErrno(err)
		}
		if e.base[from] != b || e.base[to].Online || fileID(e.abs(from)) != 0 || fileID(e.abs(to)) != 0 || moved.ID != b.NodeID {
			e.remoteCache = nil
			return syscall.EAGAIN
		}
		e.rekey(from, to)
		e.base[to] = b.online(moved)
		e.remoteCache = nil
		e.publish(false)
		n.changed()
		if e.save(from, to) != nil {
			return syscall.EIO
		}
		return 0
	}
	// Editors often save by renaming a temporary file over the old
	// one. Keep the old inode in the trash before that atomic rename.
	var linked, kept string // kept: the link or copy of the old file made for this rename
	if flags == 0 && from != to {
		if fi, err := os.Lstat(e.abs(to)); err == nil && fi.Mode().IsRegular() {
			if err := e.toTrash(to, func(src, dst string) error {
				err := n.link(src, dst)
				if err == nil {
					linked, kept = dst, dst
				}
				if !errors.Is(err, syscall.EPERM) && !errors.Is(err, syscall.EOPNOTSUPP) && !errors.Is(err, syscall.ENOSYS) {
					return err
				}
				if e.open[inode(fi)] != 0 {
					return syscall.EBUSY
				}
				before, err := os.Lstat(e.abs(from))
				if err != nil {
					return err
				}
				e.edited(from)
				e.edited(to)
				if err := e.unlocked(func() error { return e.copyToTrash(src, dst, fi) }, from, to); err != nil {
					return err
				}
				changed := false
				if now, err := os.Lstat(src); err != nil || e.open[inode(fi)] != 0 || !unchanged(fi, now) {
					changed = true
				}
				if now, err := os.Lstat(e.abs(from)); err != nil || !unchanged(before, now) {
					changed = true
				}
				if changed {
					os.Remove(dst) // the copy is of a file that is no longer the one replaced
					return syscall.EBUSY
				}
				kept = dst
				return nil
			}); err != nil {
				return fs.ToErrno(err)
			}
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fs.ToErrno(err)
		}
	}
	if err := unix.Renameat2(unix.AT_FDCWD, e.abs(from), unix.AT_FDCWD, e.abs(to), uint(flags)); err != nil {
		if kept != "" {
			// The old file stays where it was: its extra link or copy must not show as a safety copy.
			if os.Remove(kept) == nil {
				e.setCopy(relOf(e.F.Local, kept), nil)
			}
		}
		return fs.ToErrno(err)
	}
	if linked != "" {
		e.rememberCopy(to, linked)
	}
	e.edited(from)
	e.edited(to)
	n.changed()
	return 0
}

func (n *diskNode) Readlink(ctx context.Context) ([]byte, syscall.Errno) {
	target, err := os.Readlink(n.e.abs(n.rel()))
	return []byte(target), fs.ToErrno(err)
}

// FAT and exFAT cannot keep a hard link. A copy cannot follow writes
// through an open handle, so leave both names alone in that case.
func (e *Engine) copyToTrash(src, dst string, before os.FileInfo) error {
	in, err := os.OpenFile(src, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	if fi, err := in.Stat(); err != nil || !unchanged(before, fi) {
		return syscall.EBUSY
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	size, err := io.Copy(struct{ io.Writer }{e.tempWriter(out)}, in)
	if err == nil && size != before.Size() {
		err = io.ErrShortWrite
	}
	if err == nil && before.Mode().Perm() != 0600 {
		// The copy is for recovery: the bytes are what matter. A disk mounted with another group, or one
		// that refuses fchmod (FAT, exFAT), keeps it at 0600 rather than failing the save.
		_ = restoreMode(out, before.Mode())
	}
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = syncDir(path.Dir(dst))
	}
	if err != nil {
		os.Remove(dst)
		return err
	}
	return nil
}

// Creating a new inode cannot preserve another owner's permissions,
// special bits or access lists. Keep such files on disk.
func canRestoreMode(p string, fi os.FileInfo) error {
	st := fi.Sys().(*syscall.Stat_t)
	_, err := unix.Lgetxattr(p, "system.posix_acl_access", nil)
	own := int(st.Uid) == os.Geteuid() && int(st.Gid) == os.Getegid()
	noACL := errors.Is(err, unix.ENODATA) || errors.Is(err, unix.EOPNOTSUPP)
	if !own || !noACL || fi.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return errors.New("Keep this file here to preserve its ownership and permissions")
	}
	return nil
}

func restoreMode(f *os.File, mode os.FileMode) error {
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if err := canRestoreMode(f.Name(), fi); err != nil {
		return err
	}
	return f.Chmod(mode.Perm())
}
