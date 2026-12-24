package drive

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Scanner keeps the database in step with the files folder: it scans at
// startup, on a timer, and shortly after the file system reports a change.
// Network file systems (SMB/NFS mounted from elsewhere) do not report
// changes, which is what the timer is for.
type Scanner struct {
	d        *Drive
	log      *slog.Logger
	Interval time.Duration // full scan period; 0 disables
	Debounce time.Duration // quiet time after a change before scanning
	MostWait time.Duration // how long a scan waits for that quiet, at most
	Watch    bool

	mu    sync.Mutex
	dirty map[string]bool // usernames with pending changes
	kick  chan struct{}
	idle  chan struct{} // closed and replaced after each round; for tests

	warnedLimit bool
}

func (d *Drive) NewScanner(interval time.Duration, watch bool) *Scanner {
	return &Scanner{d: d, log: d.log, Interval: interval, Debounce: 2 * time.Second, MostWait: 5 * time.Minute, Watch: watch,
		dirty: map[string]bool{}, kick: make(chan struct{}, 1), idle: make(chan struct{})}
}

// Run scans until ctx is cancelled.
func (s *Scanner) Run(ctx context.Context) {
	s.ScanAll(ctx)

	if s.Watch {
		if w, err := fsnotify.NewWatcher(); err != nil {
			s.log.Warn("scan: cannot watch for changes; relying on periodic scans", "err", err)
		} else {
			defer w.Close()
			s.addWatches(w, s.d.filesDir)
			go s.watch(ctx, w)
		}
	}

	var tick <-chan time.Time
	if s.Interval > 0 {
		t := time.NewTicker(s.Interval)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
			s.ScanAll(ctx)
		case <-s.kick:
			// Wait until changes settle, so a large copy is scanned once; but not for ever, as a long backup never settles.
			timer := time.NewTimer(s.Debounce)
			enough := time.NewTimer(s.MostWait)
		settle:
			for {
				select {
				case <-ctx.Done():
					timer.Stop()
					enough.Stop()
					return
				case <-s.kick:
					timer.Reset(s.Debounce)
				case <-timer.C:
					break settle
				case <-enough.C:
					break settle
				}
			}
			timer.Stop()
			enough.Stop()
			s.mu.Lock()
			users := s.dirty
			s.dirty = map[string]bool{}
			s.mu.Unlock()
			for username := range users {
				if id, err := s.d.UserByFolder(ctx, username); err == nil {
					s.scanUser(ctx, id)
				}
			}
			s.hash(ctx)
		}
		s.mu.Lock()
		close(s.idle)
		s.idle = make(chan struct{})
		s.mu.Unlock()
	}
}

// ScanAll scans every user's folder, then hashes new files.
func (s *Scanner) ScanAll(ctx context.Context) {
	users, err := s.d.Users(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Error("scan: list users", "err", err)
		}
		return
	}
	for _, id := range users {
		s.scanUser(ctx, id)
	}
	s.hash(ctx)
}

func (s *Scanner) scanUser(ctx context.Context, userID string) {
	start := time.Now()
	res, err := s.d.ScanUser(ctx, userID)
	switch {
	case ctx.Err() != nil:
		return
	case errors.Is(err, ErrStorageUnavailable):
		s.log.Error("scan: skipped", "user", userID, "err", err)
		return
	case err != nil:
		s.log.Error("scan failed", "user", userID, "err", err)
		return
	}
	if res.Changed() || res.Withheld > 0 {
		s.log.Info("scan: picked up changes made outside KeptBox", "user", userID,
			"added", res.Added, "updated", res.Updated, "moved", res.Moved, "removed", res.Removed,
			"withheld", res.Withheld, "took", time.Since(start).Round(time.Millisecond))
	}
	for i, sk := range res.Skipped {
		if i == 20 {
			s.log.Warn("scan: more items skipped", "count", len(res.Skipped)-20)
			break
		}
		s.log.Warn("scan: not indexed", "item", sk)
	}
}

func (s *Scanner) hash(ctx context.Context) {
	if n, err := s.d.HashPending(ctx); err != nil && ctx.Err() == nil {
		s.log.Error("scan: hashing", "err", err)
	} else if n > 0 {
		s.log.Debug("scan: hashed files", "count", n)
	}
	if n, err := s.d.IndexPhotos(ctx); err != nil && ctx.Err() == nil {
		s.d.log.Warn("reading photo facts failed", "err", err)
	} else if n > 0 {
		s.d.WakePreparing() // put on the disk itself: their pictures now, not at the next look in ten minutes
	}
	if n, err := s.d.IndexPending(ctx); err != nil && ctx.Err() == nil {
		s.log.Error("scan: reading text for search", "err", err)
	} else if n > 0 {
		s.log.Debug("scan: read text for search", "count", n)
	}
}

// Idle returns a channel closed after the next scan round finishes.
func (s *Scanner) Idle() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.idle
}

func (s *Scanner) markDirty(path string) {
	rel, err := filepath.Rel(s.d.filesDir, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return
	}
	user, _, _ := strings.Cut(rel, string(filepath.Separator))
	s.mu.Lock()
	s.dirty[user] = true
	s.mu.Unlock()
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Scanner) watch(ctx context.Context, w *fsnotify.Watcher) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			if ignored(filepath.Base(ev.Name)) {
				continue
			}
			if ev.Has(fsnotify.Create) {
				if fi, err := os.Lstat(ev.Name); err == nil && fi.IsDir() {
					s.addWatches(w, ev.Name)
				}
			}
			s.markDirty(ev.Name)
		case err, ok := <-w.Errors:
			if !ok {
				return
			}
			s.log.Warn("scan: watcher error; a full scan will catch up", "err", err)
			s.mu.Lock()
			users, _ := s.d.Users(ctx)
			for _, id := range users {
				var name string
				s.d.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, id).Scan(&name)
				s.dirty[name] = true
			}
			s.mu.Unlock()
			select {
			case s.kick <- struct{}{}:
			default:
			}
		}
	}
}

// addWatches watches root and every directory below it.
func (s *Scanner) addWatches(w *fsnotify.Watcher, root string) {
	filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if err != nil || !de.IsDir() {
			return nil
		}
		if err := w.Add(p); err != nil {
			if !s.warnedLimit {
				s.warnedLimit = true
				s.log.Warn("scan: cannot watch every folder (raise fs.inotify.max_user_watches); "+
					"changes in some folders are picked up by the periodic scan instead", "err", err)
			}
			return filepath.SkipDir
		}
		return nil
	})
}
