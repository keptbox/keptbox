package disks

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// Size adds up what would be copied.
func Size(root string, skip func(rel string) bool) (int64, error) {
	var total int64
	err := walk(root, skip, func(_ string, d fs.DirEntry) error {
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			total += info.Size()
		}
		return nil
	})
	return total, err
}

func walk(root string, skip func(string) bool, visit func(rel string, d fs.DirEntry) error) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if skip != nil && skip(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		return visit(rel, d)
	})
}

// Copy puts a tree in to, which must exist, keeping modes and times: the scanner goes by times, and
// would otherwise take every file for changed. Files reach the disk before Copy returns. It says
// which links it could not make: a file system without them cannot have them.
func Copy(from, to string, skip func(rel string) bool, done func(bytes int64)) (lost []string, err error) {
	type dir struct {
		path string
		info fs.FileInfo
	}
	var dirs []dir
	err = walk(from, skip, func(rel string, d fs.DirEntry) error {
		src, dst := filepath.Join(from, rel), filepath.Join(to, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			dirs = append(dirs, dir{dst, info})
			return os.Mkdir(dst, info.Mode().Perm()|0o700)
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(src)
			if err != nil {
				return err
			}
			if os.Symlink(link, dst) != nil {
				lost = append(lost, rel)
			}
			return nil
		case d.Type().IsRegular():
			if err := copyFile(src, dst, info); err != nil {
				return err
			}
			if done != nil {
				done(info.Size())
			}
		}
		return nil
	})
	if err != nil {
		return lost, err
	}
	slices.Reverse(dirs) // a folder's time changes as things are put in it
	for _, d := range dirs {
		if err := os.Chtimes(d.path, d.info.ModTime(), d.info.ModTime()); err != nil {
			return lost, err
		}
	}
	return lost, nil
}

func copyFile(src, dst string, info fs.FileInfo) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("copy %s: %w", src, err)
	}
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}

// ErrDifferent means a copy does not match what it was made from.
var ErrDifferent = errors.New("the copy differs")

// Same reads both sides of every file and compares them byte by byte.
func Same(from, to string, skip func(rel string) bool, done func(bytes int64)) error {
	return walk(from, skip, func(rel string, d fs.DirEntry) error {
		if !d.Type().IsRegular() {
			return nil
		}
		n, err := sameFile(filepath.Join(from, rel), filepath.Join(to, rel))
		if err != nil {
			return fmt.Errorf("%w: %s: %v", ErrDifferent, rel, err)
		}
		if done != nil {
			done(n)
		}
		return nil
	})
}

func sameFile(a, b string) (int64, error) {
	x, err := os.Open(a)
	if err != nil {
		return 0, err
	}
	defer x.Close()
	y, err := os.Open(b)
	if err != nil {
		return 0, err
	}
	defer y.Close()
	bufA, bufB := make([]byte, 1<<20), make([]byte, 1<<20)
	var total int64
	for {
		n, errA := io.ReadFull(x, bufA)
		m, errB := io.ReadFull(y, bufB)
		if n != m || !bytes.Equal(bufA[:n], bufB[:m]) {
			return total, errors.New("the contents are not the same")
		}
		total += int64(n)
		endA := errors.Is(errA, io.EOF) || errors.Is(errA, io.ErrUnexpectedEOF)
		endB := errors.Is(errB, io.EOF) || errors.Is(errB, io.ErrUnexpectedEOF)
		switch {
		case endA && endB:
			return total, nil
		case errA != nil && !endA:
			return total, errA
		case errB != nil && !endB:
			return total, errB
		case endA != endB:
			return total, errors.New("the sizes are not the same")
		}
	}
}
