package preview

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var rename = os.Rename // tests have the folders on two disks

// From has pictures that are not here looked for in the folders they were in before (ADR 0139).
func (s *Service) From(dirs []string) { s.from.Store(&dirs) }

// has says whether a picture is there, and fetches it if it still is where the pictures were before.
func (s *Service) has(path string) bool {
	if isFile(path) {
		return true
	}
	from := s.from.Load()
	if from == nil || len(*from) == 0 {
		return false
	}
	s.fetching.Lock()
	defer s.fetching.Unlock()
	for _, dir := range *from {
		if s.fetch(dir, filepath.Base(path)) == nil {
			return true
		}
	}
	return isFile(path)
}

// read is a picture's content, wherever it still is.
func (s *Service) read(path string) ([]byte, error) {
	s.has(path)
	return os.ReadFile(path)
}

// fetch takes one picture from dir. Call it with fetching held.
func (s *Service) fetch(dir, name string) error {
	old, path := filepath.Join(dir, name), filepath.Join(s.dir, name)
	if isFile(path) { // made anew since
		return os.Remove(old)
	}
	fi, err := os.Lstat(old)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fs.ErrInvalid
	}
	if rename(old, path) == nil { // the same disk
		return nil
	}
	in, err := os.Open(old)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(s.dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync() // the other one is deleted after this
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chtimes(out.Name(), fi.ModTime(), fi.ModTime())
	}
	if err == nil {
		err = os.Rename(out.Name(), path)
	}
	if err != nil {
		return err
	}
	return os.Remove(old)
}

// Fetch takes all the pictures there are in the folders they were in before. It answers how many came, and the folders that still have some: those
// that are away, and all of them once the disk here is full.
func (s *Service) Fetch(ctx context.Context, dirs []string) (count int, left []string) {
	s.From(dirs)
	for _, dir := range dirs {
		n, done := s.fetchAll(ctx, dir)
		if count += n; !done {
			left = append(left, dir)
		}
	}
	s.From(left)
	return count, left
}

func (s *Service) fetchAll(ctx context.Context, dir string) (count int, done bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, errors.Is(err, fs.ErrNotExist) && isDir(filepath.Dir(dir)) // else its disk is away
	}
	done = true
	for i, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".tmp-") {
			os.Remove(filepath.Join(dir, name))
			continue
		}
		if !e.Type().IsRegular() {
			continue // nothing of KeptBox's
		}
		if ctx.Err() != nil || i%64 == 0 && s.Full != nil && s.Full() != nil {
			return count, false
		}
		s.fetching.Lock()
		err := s.fetch(dir, name)
		s.fetching.Unlock()
		if err == nil {
			count++
		} else if !errors.Is(err, fs.ErrNotExist) { // a request took it, or its file was deleted
			done = false
		}
		if s.at.busy() { // people go first
			select {
			case <-ctx.Done():
			case <-time.After(20 * time.Millisecond):
			}
		}
	}
	if done {
		os.Remove(dir) // only if nothing is in it
	}
	return count, done
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}
