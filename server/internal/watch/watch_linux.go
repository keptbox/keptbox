package watch

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// What is asked for each folder. A file counts as written when whoever writes it closes it, not at each piece:
// a film being downloaded for an hour is one change, not thousands.
const mask = unix.IN_CREATE | unix.IN_DELETE | unix.IN_MOVED_FROM | unix.IN_MOVED_TO | unix.IN_CLOSE_WRITE | unix.IN_ATTRIB |
	unix.IN_DELETE_SELF | unix.IN_MOVE_SELF | unix.IN_ONLYDIR | unix.IN_DONT_FOLLOW | unix.IN_EXCL_UNLINK

// addWatch is a variable so a test can reach the kernel's limit.
var addWatch = unix.InotifyAddWatch

// dir is a watched folder. Its path follows from where it hangs, so a folder that is renamed takes along
// everything below it at once.
type dir struct {
	wd     int32
	name   string
	parent *dir
	kids   map[string]*dir
	locked map[string]bool // folders here that may not be read
}

// All of it belongs to the one goroutine that reads.
type system struct {
	fd     int
	f      *os.File
	byWd   map[int32]*dir
	top    *dir
	full   bool // the kernel's limit is reached
	moved  *dir // taken from its place, and not put anywhere yet
	cookie uint32
}

// Watch begins to watch root and everything below it but what pass names. The folders are gone through in the
// background, which ends with a Walked event.
func Watch(root string, pass func(path string) bool) (*Tree, error) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, os.NewSyscallError("inotify_init1", err)
	}
	t := newTree(root, pass)
	t.fd, t.f, t.byWd = fd, os.NewFile(uintptr(fd), "inotify"), map[int32]*dir{}
	wd, err := addWatch(fd, t.root, mask)
	if err != nil {
		t.f.Close()
		return nil, &fs.PathError{Op: "watch", Path: t.root, Err: err}
	}
	t.top = &dir{wd: int32(wd), name: t.root}
	t.byWd[t.top.wd] = t.top
	t.count.Store(1)
	go t.run()
	return t, nil
}

// Close ends it. What was watched is let go of at once.
func (t *Tree) Close() {
	if !t.closed.Swap(true) {
		close(t.quit)
		t.f.Close()
	}
}

func (t *Tree) run() {
	defer close(t.events)
	t.walk(t.top, t.root)
	t.walked.Store(true)
	t.send(Event{Kind: Walked})
	buf := make([]byte, 64<<10)
	for {
		n, err := t.f.Read(buf)
		if t.closed.Load() {
			return
		}
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil || n < unix.SizeofInotifyEvent {
			t.holes.Store(true)
			t.send(Event{Kind: Lost})
			return
		}
		for b := buf[:n]; len(b) >= unix.SizeofInotifyEvent; {
			wd := int32(binary.NativeEndian.Uint32(b[0:]))
			what, cookie, size := binary.NativeEndian.Uint32(b[4:]), binary.NativeEndian.Uint32(b[8:]), int(binary.NativeEndian.Uint32(b[12:]))
			b = b[unix.SizeofInotifyEvent:]
			if size > len(b) {
				break
			}
			name := strings.TrimRight(string(b[:size]), "\x00")
			b = b[size:]
			if !t.event(wd, what, cookie, name) {
				return
			}
		}
	}
}

// event takes one of the kernel's in. It returns false when there is nothing more to come.
func (t *Tree) event(wd int32, what, cookie uint32, name string) bool {
	if t.moved != nil && (what&unix.IN_MOVED_TO == 0 || cookie != t.cookie) {
		t.forget(t.moved) // it left the folder; or its arrival comes later, and it is gone through again then
		t.moved = nil
	}
	if what&unix.IN_Q_OVERFLOW != 0 {
		t.holes.Store(true)
		t.send(Event{Kind: Lost})
		return true
	}
	d := t.byWd[wd]
	if d == nil {
		return true
	}
	if d == t.top && what&(unix.IN_UNMOUNT|unix.IN_DELETE_SELF|unix.IN_MOVE_SELF|unix.IN_IGNORED) != 0 {
		t.holes.Store(true)
		t.send(Event{Kind: Gone})
		return false
	}
	path := t.path(d)
	if what&unix.IN_UNMOUNT != 0 { // another disk mounted somewhere below
		t.holes.Store(true)
		t.send(Event{Kind: Changed, Path: path})
	}
	if what&unix.IN_IGNORED != 0 {
		t.drop(d)
		return true
	}
	if name == "" {
		return true // about the folder itself: the one above says the same, with its name
	}
	path = filepath.Join(path, name)
	skip := t.skips(path)
	if !skip { // after what is below: a new folder is watched when it is told of, and what is looked at then is followed
		defer func() { t.send(Event{Kind: Changed, Path: path}) }()
	}
	if what&unix.IN_ISDIR == 0 {
		return true
	}
	switch {
	case what&unix.IN_MOVED_FROM != 0:
		if k := d.kids[name]; k != nil {
			delete(d.kids, name)
			k.parent = nil
			t.moved, t.cookie = k, cookie
		}
		delete(d.locked, name)
	case what&(unix.IN_MOVED_TO|unix.IN_CREATE) != 0:
		k := t.moved
		t.moved = nil
		if old := d.kids[name]; old != nil && (k != nil || what&unix.IN_MOVED_TO != 0) {
			// Two folders changed places, or one took the place of another: which is which is no longer certain.
			t.holes.Store(true)
			t.forget(old)
		}
		switch {
		case skip && k != nil:
			t.forget(k)
		case skip:
		case k != nil:
			k.name, k.parent = name, d
			d.put(k)
		default:
			t.add(d, name, path)
		}
	case what&unix.IN_ATTRIB != 0 && !skip:
		if d.locked[name] {
			t.add(d, name, path) // it may be readable now
		} else if k := d.kids[name]; k != nil && len(k.locked) > 0 {
			t.walk(k, path)
		}
	}
	return true
}

func (d *dir) put(k *dir) {
	if d.kids == nil {
		d.kids = map[string]*dir{}
	}
	d.kids[k.name] = k
}

func (t *Tree) path(d *dir) string {
	if d.parent == nil {
		return d.name
	}
	return filepath.Join(t.path(d.parent), d.name)
}

// drop takes one folder out, which the kernel no longer watches.
func (t *Tree) drop(d *dir) {
	delete(t.byWd, d.wd)
	t.count.Store(int64(len(t.byWd)))
	if d.parent != nil && d.parent.kids[d.name] == d {
		delete(d.parent.kids, d.name)
	}
}

// forget ends the watching of a folder and everything below it.
func (t *Tree) forget(d *dir) {
	for _, k := range d.kids {
		t.forget(k)
	}
	unix.InotifyRmWatch(t.fd, uint32(d.wd))
	t.drop(d)
}

// add watches a folder found in d, and what is below it. It is watched before it is read, so nothing falls between.
func (t *Tree) add(d *dir, name, path string) {
	if t.full || t.closed.Load() {
		return
	}
	n, err := addWatch(t.fd, path, mask)
	switch wd := int32(n); {
	case errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR):
		return // gone again
	case errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM):
		d.lock(name)
		return
	case errors.Is(err, unix.ENOSPC):
		t.full = true
		t.holes.Store(true)
		return
	case err != nil:
		t.holes.Store(true)
		return
	default:
		delete(d.locked, name)
		k := t.byWd[wd]
		if k != nil && (k.parent != d || k.name != name) {
			// The same folder at two places (a bind mount), or one that moved on meanwhile: only one path can be told.
			t.holes.Store(true)
			return
		}
		if k == nil {
			if old := d.kids[name]; old != nil {
				t.forget(old)
			}
			k = &dir{wd: wd, name: name, parent: d}
			t.byWd[wd] = k
			d.put(k)
			t.count.Store(int64(len(t.byWd)))
		}
		t.walk(k, path)
	}
}

func (d *dir) lock(name string) {
	if d.locked == nil {
		d.locked = map[string]bool{}
	}
	d.locked[name] = true
}

func (t *Tree) walk(d *dir, path string) {
	if t.full || t.closed.Load() {
		return
	}
	entries, err := os.ReadDir(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) {
		t.holes.Store(true)
	}
	for _, e := range entries {
		if p := filepath.Join(path, e.Name()); e.IsDir() && !t.skips(p) {
			t.add(d, e.Name(), p)
		}
	}
}
