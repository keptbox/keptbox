package drive

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Disk access below files/ never follows a symbolic link out of the user's
// own folder.
//
// People can change their folder outside KeptBox (ADR 0004): over SMB,
// rsync, a shell. Whoever can do that can replace a tracked folder with a
// symbolic link to another account's folder, to the database, or to any
// place the server can read or write. Until the scanner notices, every
// operation on an item inside that folder would go through the link: reads
// would serve what it points to, uploads would write there, and trash plus
// purge would delete it. So every path below files/ is resolved inside an
// os.Root opened at files/<username>: a link that leads out of it is an
// error. (A link that stays inside the user's own folder only reaches their
// own files.) The data folder's own paths (.kept/: uploads, versions) are
// written only by KeptBox and are used as they are. The trash and the locked
// folder take in what was in a person's folder as it is, so in there no link
// is followed (inOwn).
//
// On an attached disk no link is followed at all, not even one that stays on
// it: the disk may hold the data folder (ADR 0059), which is refused by name,
// and a link is another name for it. KeptBox's own folder there (.keptbox) is
// as open to outsiders as the rest of the disk, so it is held to the same.

var (
	errOutsideRoot = errors.New("path leaves the user's folder")
	errLinkOnDisk  = errors.New("a symbolic link is on the way, and is not followed")
)

// inUserRoot returns the root of the user's folder that p is in, and p relative
// to it. ok is false if p is not below files/.
func (d *Drive) inUserRoot(p string) (root *os.Root, rel string, ok bool, err error) {
	return d.rootFor(p, false)
}

// rootFor is inUserRoot; with dir, p is a folder to be opened, and on a disk the root is that folder itself.
func (d *Drive) rootFor(p string, dir bool) (root *os.Root, rel string, ok bool, err error) {
	if disk, tail, ok := d.inKeptOnDisk(p); ok {
		root, rel, err = disk.open(tail, dir)
		return root, rel, true, err
	}
	r, err := filepath.Rel(d.filesDir, p)
	if err != nil || r == "." || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return d.inOwn(p, dir)
	}
	user, rest, _ := strings.Cut(r, string(filepath.Separator))
	first, tail, _ := strings.Cut(rest, string(filepath.Separator))
	if disk, ok := d.mountOf(user, first); ok {
		root, rel, err = disk.open(tail, dir)
		return root, rel, true, err
	}
	base := filepath.Join(d.filesDir, user)
	// The user's folder itself is the trusted starting point (it is created by
	// KeptBox and is what an SMB share exposes); it must be a real folder.
	if fi, err := os.Lstat(base); errors.Is(err, fs.ErrNotExist) {
		return nil, "", true, fmt.Errorf("%w: %w", ErrStorageUnavailable, err)
	} else if err != nil {
		return nil, "", true, err
	} else if !fi.IsDir() {
		return nil, "", true, fmt.Errorf("%s: %w", base, errOutsideRoot)
	}
	root, err = os.OpenRoot(base)
	if err != nil {
		return nil, "", true, err
	}
	if rest == "" {
		rest = "."
	}
	return root, rest, true, nil
}

// inOwn is rootFor for what is in the trash or the locked folder of the data folder. A folder in the trash still holds all that was in it,
// and with it a link somebody put there: following it would read, bring back or delete what is somebody else's.
func (d *Drive) inOwn(p string, dir bool) (root *os.Root, rel string, ok bool, err error) {
	for _, own := range []string{d.trashDir, d.lockedDir} {
		r, err := filepath.Rel(own, p)
		if err != nil || r == "." || !inside(p, own) {
			continue
		}
		if _, err := os.Lstat(own); errors.Is(err, fs.ErrNotExist) {
			return nil, "", false, nil // nothing was ever put there
		}
		root, rel, err = openOnDisk(own, r, dir)
		return root, rel, true, err
	}
	return nil, "", false, nil
}

// inKeptOnDisk says whether p is in KeptBox's own folder on an attached disk: the disk, and p on it.
func (d *Drive) inKeptOnDisk(p string) (disk mountPoint, rel string, ok bool) {
	if d.noDisks() || !strings.Contains(p, string(filepath.Separator)+keptOnDisk) {
		return mountPoint{}, "", false
	}
	d.disksMu.RLock()
	defer d.disksMu.RUnlock()
	for _, disks := range d.disks {
		for _, m := range disks {
			if inside(p, filepath.Join(m.Path, keptOnDisk)) {
				rel, err := filepath.Rel(m.Path, p)
				return m, rel, err == nil
			}
		}
	}
	return mountPoint{}, "", false
}

// open is openOnDisk for an attached disk. Whether it is the disk or the empty mount point it left is asked of the folder that was opened,
// and all that follows is done in that one: asked before, by its path, the disk could go in between, and what is written would lie on the
// system's disk, out of sight once the disk is back (ADR 0132).
func (m mountPoint) open(tail string, dir bool) (*os.Root, string, error) {
	root, err := os.OpenRoot(m.Path)
	if err != nil {
		return nil, "", fmt.Errorf("%w (%s): %v", ErrStorageUnavailable, m.Path, err)
	}
	if !m.isPart() && !isDisk(root.FS()) {
		root.Close()
		return nil, "", ErrDiskAway
	}
	return goDown(root, m.Path, tail, dir)
}

// openOnDisk goes from a disk's folder to the one tail is in (with dir, to tail itself), one name at a time
// and through no link, and returns it opened with what is left of tail. Where a folder on the way is not
// there, it stops, and the rest of tail says so to whoever uses it.
func openOnDisk(disk, tail string, dir bool) (*os.Root, string, error) {
	root, err := os.OpenRoot(disk)
	if err != nil {
		return nil, "", fmt.Errorf("%w (%s): %v", ErrStorageUnavailable, disk, err)
	}
	return goDown(root, disk, tail, dir)
}

// goDown is the way from there on.
func goDown(root *os.Root, disk, tail string, dir bool) (*os.Root, string, error) {
	var parts []string
	if tail != "" && tail != "." {
		parts = strings.Split(tail, string(filepath.Separator))
	}
	for len(parts) > 1 || (dir && len(parts) == 1) {
		before, err := root.Lstat(parts[0])
		if errors.Is(err, fs.ErrNotExist) && !dir {
			break
		}
		var next *os.Root
		if err == nil && before.Mode()&fs.ModeSymlink != 0 {
			err = fmt.Errorf("%s: %w", filepath.Join(disk, tail), errLinkOnDisk)
		}
		if err == nil {
			next, err = root.OpenRoot(parts[0])
		}
		if err == nil {
			// Swapped between the two calls: refuse rather than go somewhere else.
			if after, serr := next.Stat("."); serr != nil || !os.SameFile(before, after) {
				next.Close()
				err = fmt.Errorf("%s: changed while opening", filepath.Join(disk, tail))
			}
		}
		root.Close()
		if err != nil {
			return nil, "", err
		}
		root, parts = next, parts[1:]
	}
	if len(parts) == 0 {
		return root, ".", nil
	}
	return root, filepath.Join(parts...), nil
}

// lstat is os.Lstat, refusing links out of the user's folder on the way.
func (d *Drive) lstat(p string) (fs.FileInfo, error) {
	root, rel, ok, err := d.inUserRoot(p)
	if !ok {
		return os.Lstat(p)
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Lstat(rel)
}

func (d *Drive) exists(p string) bool {
	_, err := d.lstat(p)
	return err == nil
}

// openRead opens a regular file for reading. A symbolic link in its place is
// refused, even one that stays inside the user's folder: KeptBox never
// tracks links (ADR 0004).
func (d *Drive) openRead(p string) (*os.File, error) {
	if err := mayOpen(p); err != nil {
		return nil, err
	}
	if d.holdsData(p) {
		return nil, ErrKeptBoxOwn
	}
	root, rel, ok, err := d.inUserRoot(p)
	if !ok {
		return os.Open(p)
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	before, err := root.Lstat(rel)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", p)
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	// Swapped between the two calls: refuse rather than serve something else.
	if after, err := f.Stat(); err != nil || !os.SameFile(before, after) {
		f.Close()
		return nil, fmt.Errorf("%s: changed while opening", p)
	}
	return f, nil
}

// openDir opens a folder, for renames relative to it.
func (d *Drive) openDir(p string) (*os.File, error) {
	root, rel, ok, err := d.rootFor(p, true)
	var f *os.File
	switch {
	case !ok:
		f, err = os.Open(p)
	case err != nil:
		return nil, err
	default:
		defer root.Close()
		f, err = root.Open(rel)
	}
	if err != nil {
		return nil, err
	}
	if fi, err := f.Stat(); err != nil || !fi.IsDir() {
		f.Close()
		return nil, fmt.Errorf("%s: not a folder", p)
	}
	return f, nil
}

func (d *Drive) mkdir(p string) error {
	if err := d.checkWrite(p); err != nil {
		return err
	}
	root, rel, ok, err := d.inUserRoot(p)
	if !ok {
		return os.Mkdir(p, 0o750)
	}
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Mkdir(rel, 0o750)
}

func (d *Drive) mkdirAll(p string) error {
	if err := d.checkWrite(p); err != nil {
		return err
	}
	root, rel, ok, err := d.inUserRoot(p)
	if !ok {
		return d.ownFolder(p)
	}
	if err != nil {
		return err
	}
	defer root.Close()
	return root.MkdirAll(rel, 0o750)
}

func (d *Drive) remove(p string) error {
	if err := d.checkWrite(p); err != nil {
		return err
	}
	if d.isDiskItself(p) {
		return ErrDiskItself
	}
	root, rel, ok, err := d.inUserRoot(p)
	if !ok {
		return os.Remove(p)
	}
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Remove(rel)
}

func (d *Drive) chtimes(p string, t time.Time) error {
	if err := d.checkWrite(p); err != nil {
		return err
	}
	root, rel, ok, err := d.inUserRoot(p)
	if !ok {
		return os.Chtimes(p, t, t)
	}
	if err != nil {
		return err
	}
	defer root.Close()
	if fi, err := root.Lstat(rel); err != nil {
		return err
	} else if fi.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s: %w", p, errLinkOnDisk)
	}
	return root.Chtimes(rel, t, t)
}

// rename moves from to to without ever replacing anything at to, resolving
// both parent folders safely. The destination's parent is created if needed.
// A case-only rename of the same entry is allowed.
func (d *Drive) rename(from, to string) error { return d.renameMaybeSync(from, to, true) }

// renameMaybeSync is rename; without sync the folder it went to is not flushed, for many renames into one
// folder that is flushed once after them all (TrashMany).
func (d *Drive) renameMaybeSync(from, to string, sync bool) error {
	if err := d.checkWrite(from); err != nil {
		return err
	}
	if err := d.checkWrite(to); err != nil {
		return err
	}
	if d.isDiskItself(from) || d.isDiskItself(to) {
		return ErrDiskItself
	}
	if err := d.mkdirAll(filepath.Dir(to)); err != nil {
		return err
	}
	src, err := d.openDir(filepath.Dir(from))
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := d.openDir(filepath.Dir(to))
	if err != nil {
		return err
	}
	defer dst.Close()
	if err := renameAt(src, filepath.Base(from), dst, filepath.Base(to)); err != nil {
		return err
	}
	if sync {
		dst.Sync() // make the rename durable across power loss
	}
	d.noteMoved(to)
	return nil
}

// noteMoved remembers what a rename on an attached disk put at p, for as long as the write goes on: should it have to be taken back later, once
// the disk is there again, that is how it is known (lateBack).
func (d *Drive) noteMoved(p string) {
	if d.attachedDiskOf(p) == "" {
		return
	}
	fi, err := d.lstat(p)
	d.movedMu.Lock()
	defer d.movedMu.Unlock()
	if err != nil {
		delete(d.moved, p)
		return
	}
	if d.moved == nil {
		d.moved = map[string]fs.FileInfo{}
	}
	d.moved[p] = fi
}

// sameAfterwards says whether two looks, with the disk away in between, were at the same thing. Not every file system gives a file the same number
// again, nor its time to the last digit.
func sameAfterwards(was, now fs.FileInfo) bool {
	if was.Mode().Type() != now.Mode().Type() || was.Mode().IsRegular() && was.Size() != now.Size() {
		return false
	}
	apart := was.ModTime().Sub(now.ModTime()).Abs()
	return apart <= 2*time.Second || inode(was) != 0 && inode(was) == inode(now)
}

// Temp is a file KeptBox made for content on its way in. Its name is its whole path, which a file opened in
// a root does not know.
type Temp struct {
	*os.File
	path string
}

func (t *Temp) Name() string { return t.path }

// create makes a new file of KeptBox's own at p, where nothing is yet.
func (d *Drive) create(p string) (*Temp, error) {
	d.reachesDisks()
	root, rel, ok, err := d.inUserRoot(p)
	if err != nil {
		return nil, err
	}
	const flags = os.O_RDWR | os.O_CREATE | os.O_EXCL
	var f *os.File
	if ok {
		defer root.Close()
		f, err = root.OpenFile(rel, flags, 0o640)
	} else {
		f, err = os.OpenFile(p, flags, 0o640)
	}
	if err != nil {
		return nil, err
	}
	return &Temp{f, p}, nil
}

// openAppend opens a file of KeptBox's own to write on at its end: the regular file that is there, no link.
func (d *Drive) openAppend(p string) (*os.File, error) {
	d.reachesDisks()
	root, rel, ok, err := d.inUserRoot(p)
	if !ok {
		return os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0)
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	before, err := root.Lstat(rel)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", p)
	}
	f, err := root.OpenFile(rel, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return nil, err
	}
	if after, err := f.Stat(); err != nil || !os.SameFile(before, after) {
		f.Close()
		return nil, fmt.Errorf("%s: changed while opening", p)
	}
	return f, nil
}
