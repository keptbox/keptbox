package desktop

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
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
	n := &diskNode{e: e, changed: func() {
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
	changed func()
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
		if !known || b.Dir || out.Mode&syscall.S_IFMT != syscall.S_IFREG || b.Ino != 0 && b.Ino != out.Ino {
			return 0
		}
	} else {
		if err != syscall.ENOENT || !b.Online {
			return fs.ToErrno(err)
		}
		out.Mode, out.Size, out.Nlink = syscall.S_IFREG|0600, uint64(b.Size), 1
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
	child := &diskNode{e: n.e, changed: n.changed}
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
	for _, name := range n.e.seen.Load().online[p] {
		if !seen[name] {
			var a fuse.Attr
			if n.attr(path.Join(p, name), &a) == 0 {
				list = append(list, fuse.DirEntry{Name: name, Mode: a.Mode, Ino: a.Ino})
			}
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return fs.NewListDirStream(list), 0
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
	return &diskFile{fs.NewLoopbackFile(fd).(*fs.LoopbackFile), n, ino, flags&syscall.O_ACCMODE != syscall.O_RDONLY}, 0
}

func (n *diskNode) Open(ctx context.Context, flags uint32) (fs.FileHandle, uint32, syscall.Errno) {
	e := n.e
	e.mu.Lock()
	defer e.mu.Unlock()
	p := n.rel()
	if e.base[p].Online {
		defer n.changed()
	}
	if err := e.fetch(ctx, p); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, syscall.ENOENT
		}
		return nil, 0, syscall.EIO
	}
	f, errno := n.handle(p, flags, 0)
	return f, 0, errno
}

func (n *diskNode) Create(ctx context.Context, name string, flags, mode uint32, out *fuse.EntryOut) (*fs.Inode, fs.FileHandle, uint32, syscall.Errno) {
	e := n.e
	e.mu.Lock()
	defer e.mu.Unlock()
	p := path.Join(n.rel(), name)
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
	e.mu.Lock()
	defer e.mu.Unlock()
	p := n.rel()
	flags := syscall.O_RDONLY
	if _, ok := in.GetSize(); ok {
		if err := e.fetch(ctx, p); err != nil {
			return syscall.EIO
		}
		flags = syscall.O_WRONLY
	}
	fd, err := syscall.Open(e.abs(p), flags|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return fs.ToErrno(err)
	}
	file := fs.NewLoopbackFile(fd).(*fs.LoopbackFile)
	defer file.Release(ctx)
	defer n.changed()
	return file.Setattr(ctx, in, out)
}

func (n *diskNode) Mkdir(ctx context.Context, name string, mode uint32, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	n.e.mu.Lock()
	defer n.e.mu.Unlock()
	p := path.Join(n.rel(), name)
	if name == Kept || n.e.base[p].Online {
		return nil, syscall.EEXIST
	}
	if err := syscall.Mkdir(n.e.abs(p), mode); err != nil {
		return nil, fs.ToErrno(err)
	}
	n.changed()
	return n.Lookup(ctx, name, out)
}

func (n *diskNode) Rmdir(ctx context.Context, name string) syscall.Errno {
	n.e.mu.Lock()
	defer n.e.mu.Unlock()
	p := path.Join(n.rel(), name)
	if name == Kept || n.e.seen.Load().clouds[p] {
		return syscall.ENOTEMPTY
	}
	if err := syscall.Rmdir(n.e.abs(p)); err != nil {
		return fs.ToErrno(err)
	}
	n.changed()
	return 0
}

func (n *diskNode) Unlink(ctx context.Context, name string) syscall.Errno {
	e := n.e
	e.mu.Lock()
	defer e.mu.Unlock()
	p := path.Join(n.rel(), name)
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
		e.base[p] = gone
		if err := e.save(); err != nil {
			e.base[p] = b
			return syscall.EIO
		}
		e.publish(false)
	}
	n.changed()
	return 0
}

func (n *diskNode) Rename(ctx context.Context, name string, parent fs.InodeEmbedder, newName string, flags uint32) syscall.Errno {
	e := n.e
	e.mu.Lock()
	defer e.mu.Unlock()
	from, to := path.Join(n.rel(), name), path.Join(parent.EmbeddedInode().Path(n.Root()), newName)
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
		if !validPath(to) || fileID(e.abs(to)) != 0 || e.base[to].Online {
			return syscall.EEXIST
		}
		id := e.F.RemoteID
		if dir := path.Dir(to); dir != "." {
			if !e.base[dir].Dir {
				return syscall.EAGAIN
			}
			id = e.base[dir].NodeID
		}
		moved, err := e.R.Move(ctx, b.NodeID, id, newName, b.Rev)
		if err != nil {
			return syscall.EIO
		}
		e.rekey(from, to)
		e.base[to] = online(moved)
		e.remoteCache = nil
		e.publish(false)
		n.changed()
		if e.save() != nil {
			return syscall.EIO
		}
		return 0
	}
	// Editors often save by renaming a temporary file over the old
	// one. Keep the old inode in the trash before that atomic rename.
	if flags == 0 && from != to {
		if fi, err := os.Lstat(e.abs(to)); err == nil && fi.Mode().IsRegular() {
			if err := e.toTrash(to, os.Link); err != nil {
				return fs.ToErrno(err)
			}
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fs.ToErrno(err)
		}
	}
	if err := unix.Renameat2(unix.AT_FDCWD, e.abs(from), unix.AT_FDCWD, e.abs(to), uint(flags)); err != nil {
		return fs.ToErrno(err)
	}
	n.changed()
	return 0
}

func (n *diskNode) Readlink(ctx context.Context) ([]byte, syscall.Errno) {
	target, err := os.Readlink(n.e.abs(n.rel()))
	return []byte(target), fs.ToErrno(err)
}
