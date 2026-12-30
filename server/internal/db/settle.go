package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
)

// --- What was said yes to stays -----------------------------------------------------
//
// SQLite's journal is written, and the disk is not waited for: what was committed lies in the machine's memory for up to
// half a minute. A server that is killed loses nothing by that, a power cut takes all of it. Waiting at
// every commit (synchronous=FULL) would have the work in the background wait as well, thousands of times on a slow disk.
// Instead the server waits once, before it tells somebody that something is done (ADR 0134).

// Settle returns once all that was committed until now is on the disk. PostgreSQL has waited for that already.
func Settle(d *sql.DB) error {
	if r, ok := d.Driver().(ready); ok && r.settler != nil {
		return r.settler.settle()
	}
	return nil
}

// connector opens connections to one database, and knows where it lies.
type connector struct {
	r   ready
	dsn string
}

func (c connector) Connect(context.Context) (driver.Conn, error) { return c.r.Open(c.dsn) }
func (c connector) Driver() driver.Driver                        { return c.r }

type settler struct {
	path string
	turn sync.Mutex // one at a time goes to the disk

	mu      sync.Mutex
	waiting *settling   // has not begun yet, and takes along whoever comes
	seen    fs.FileInfo // the journal whose name in its folder is on the disk too; under turn
}

type settling struct {
	done chan struct{}
	err  error
}

func (s *settler) settle() error {
	s.mu.Lock()
	if run := s.waiting; run != nil {
		s.mu.Unlock()
		<-run.done
		return run.err
	}
	run := &settling{done: make(chan struct{})}
	s.waiting = run
	s.mu.Unlock()

	s.turn.Lock()
	s.mu.Lock()
	s.waiting = nil // whoever comes now may have written something this one does not see
	s.mu.Unlock()
	run.err = s.sync()
	s.turn.Unlock()
	close(run.done)
	return run.err
}

var imagined atomic.Pointer[func(f *os.File) error]

// ImagineDisk has f asked in place of the disk, until the answer is called: it sees what is waited for, and may fail. For tests only.
func ImagineDisk(f func(f *os.File) error) (stop func()) {
	imagined.Store(&f)
	return func() { imagined.Store(nil) }
}

func syncFile(f *os.File) error {
	if disk := imagined.Load(); disk != nil {
		return (*disk)(f)
	}
	return f.Sync()
}

// sync writes out the journal, whichever there is. Never the database's own file: closing it would let go of the locks SQLite
// holds on it in this process. A commit that is no longer in the journal is in the database, and SQLite waited for that.
func (s *settler) sync() error {
	how := os.O_RDONLY
	if runtime.GOOS == "windows" {
		how = os.O_RDWR
	}
	for _, end := range []string{"-wal", "-journal"} {
		f, err := os.OpenFile(s.path+end, how, 0)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		st, err := f.Stat()
		if err == nil {
			err = syncFile(f)
		}
		f.Close()
		if err != nil {
			return err
		}
		if s.seen != nil && os.SameFile(s.seen, st) {
			continue
		}
		if runtime.GOOS != "windows" {
			if err := syncDir(filepath.Dir(s.path)); err != nil {
				return err
			}
		}
		s.seen = st
	}
	_, err := os.Stat(s.path) // on a disk that went, neither is there
	return err
}

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syncFile(f); err != nil && !errors.Is(err, errors.ErrUnsupported) && !errors.Is(err, syscall.EINVAL) {
		return err
	}
	return nil
}
