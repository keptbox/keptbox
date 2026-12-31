package drive

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/disks"
	"github.com/keptbox/keptbox/server/internal/watch"
)

// Which folders the scanner watches: files/ and every attached disk that is there (ADR 0096).

// beingListed reports whether a disk that was just attached is still being gone through (rescanDisk).
func (d *Drive) beingListed(userID, disk string) bool {
	_, ok := d.diskScan.Load(userID + "/" + disk)
	return ok
}

// listed says whether a scan has put someone's disk into their files.
func (d *Drive) listed(ctx context.Context, userID, disk string) bool {
	root, err := d.Root(ctx, userID)
	if err == nil {
		_, err = d.sibling(ctx, d.db, root.ID, disk)
	}
	return !errors.Is(err, ErrNotFound)
}

// Used is told when somebody uses KeptBox. What came to a disk while nobody did is scanned now.
func (d *Drive) Used() {
	d.lastUse.Store(time.Now().UnixNano())
	if d.waits.CompareAndSwap(true, false) || d.quickDir == d.stateDir && d.pools.CompareAndSwap(true, false) {
		d.tellUsed()
	}
}

func (d *Drive) tellUsed() {
	select {
	case d.used <- struct{}{}:
	default:
	}
}

// reachesDisks is told when a file is opened or written for somebody: the disks with the files are awake then. With the database on a disk of its
// own (ADR 0139), using KeptBox does not say that: lists and small pictures come from there.
func (d *Drive) reachesDisks() {
	d.reached.Store(time.Now().UnixNano())
	if d.quickDir != d.stateDir && d.pools.CompareAndSwap(true, false) {
		d.tellUsed()
	}
}

// DisksUsed is when the disks with the files were last used, as far as KeptBox knows.
func (d *Drive) DisksUsed() time.Time {
	if d.quickDir == d.stateDir {
		return d.LastUse()
	}
	return time.Unix(0, d.reached.Load())
}

// LastUse is when somebody last used KeptBox.
func (d *Drive) LastUse() time.Time { return time.Unix(0, d.lastUse.Load()) }

// wanted gives the folders to watch: whose they are, and for a disk what it is.
func (s *Scanner) wanted() (map[string][]part, map[string]mountPoint) {
	parts, points := map[string][]part{s.d.filesDir: nil}, map[string]mountPoint{}
	s.d.disksMu.RLock()
	defer s.d.disksMu.RUnlock()
	for user, all := range s.d.disks {
		for name, m := range all {
			parts[m.Path] = append(parts[m.Path], part{user, name})
			points[m.Path] = m
		}
	}
	return parts, points
}

// follow makes what is watched match the disks that are attached and there now. It asks the kernel what is mounted,
// not the disks, which would wake them up.
func (s *Scanner) follow(ctx context.Context, start bool) {
	if !s.Watch || ctx.Err() != nil {
		return
	}
	mounts := s.tells()
	parts, points := s.wanted()
	now := time.Now()
	for path, r := range s.roots {
		p, still := parts[path]
		key, _, _ := mounts.Under(r.real)
		if !still || key != r.key || s.stale(r, now) {
			s.letGo(path)
			continue
		}
		s.mu.Lock()
		r.parts = p
		s.mu.Unlock()
	}
	for path := range s.away {
		if _, still := parts[path]; !still {
			delete(s.away, path)
		}
	}
	for path, p := range parts {
		if s.roots[path] != nil {
			continue
		}
		key, _, waits := mounts.Under(path)
		if m, disk := points[path]; disk {
			// Asked again when something was mounted, and now and then, as for a plain folder that is made anew.
			if was, ok := s.away[path]; ok && was.key == key && (waits || now.Sub(was.when) < s.Often) {
				continue
			}
			if waits || !m.ready() {
				s.away[path] = away{key, now}
				continue
			}
			delete(s.away, path)
		}
		s.open(ctx, path, p, mounts, start)
	}
}

// stale says whether a folder has to be watched anew: changes were lost, or some folders could not be watched.
func (s *Scanner) stale(r *root, now time.Time) bool {
	if r.tree == nil {
		return false
	}
	select {
	case <-r.walked:
	default:
		return false // still at it
	}
	s.mu.Lock()
	broken, took := r.broken, r.took
	s.mu.Unlock()
	age := now.Sub(r.since)
	return broken && age >= took*restFactor || !r.tree.Whole() && age >= max(s.Often, took*restFactor)
}

func (s *Scanner) letGo(path string) {
	if r := s.roots[path]; r.tree != nil {
		r.tree.Close()
	}
	delete(s.roots, path)
}

func (s *Scanner) open(ctx context.Context, path string, parts []part, mounts disks.Mounts, start bool) {
	r := &root{real: path, parts: parts, since: time.Now(), files: path == s.d.filesDir, first: start, walked: make(chan struct{})}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		r.real = real
	}
	r.key, r.tells, _ = mounts.Under(r.real)
	r.pool = mounts.Pooled(r.real)
	s.roots[path] = r
	var own []string // on a disk that holds the data folder, or that of the database: the folders on the way to them, passed over (listDisk)
	if !r.files {
		for _, name := range s.d.ownIn(r.real) {
			own = append(own, filepath.Join(r.real, name))
		}
	}
	tree, err := watch.Watch(r.real, func(p string) bool {
		// A database is written to all the time, another server's as well: its disk would be scanned again and again.
		return slices.Contains(own, p) || ignored(filepath.Base(p)) || !r.files && filepath.Base(p) == stateFolder && config.HasData(filepath.Dir(p))
	})
	if err != nil {
		if !errors.Is(err, watch.ErrUnsupported) {
			s.once(path, "scan: cannot watch for changes; relying on periodic scans", "folder", path, "err", err)
		}
		close(r.walked)
		if !start {
			s.mark(ctx, r)
		}
		return
	}
	r.tree = tree
	go s.listen(ctx, r)
}

// listen takes in what the kernel says of one folder.
func (s *Scanner) listen(ctx context.Context, r *root) {
	walked := false
	defer func() {
		if !walked {
			close(r.walked)
		}
	}()
	for e := range r.tree.Events() {
		switch e.Kind {
		case watch.Changed:
			s.changed(r, e.Path)
		case watch.Walked:
			s.mu.Lock()
			r.took = time.Since(r.since)
			s.mu.Unlock()
			walked = true
			close(r.walked)
			if !r.first {
				s.mark(ctx, r) // whatever changed before it was watched
			}
		case watch.Lost, watch.Gone:
			s.mu.Lock()
			r.broken = true
			s.mu.Unlock()
			if e.Kind == watch.Lost {
				s.log.Warn("scan: more changes than could be followed; looking for oneself", "folder", r.real)
				s.mark(ctx, r)
			}
		}
	}
}

// changed marks what a path belongs to.
func (s *Scanner) changed(r *root, path string) {
	s.mu.Lock()
	if !r.files {
		for _, p := range r.parts {
			s.dirty[p] = true
		}
	} else if rel, err := filepath.Rel(r.real, path); err == nil && rel != "." {
		user, _, _ := strings.Cut(rel, string(filepath.Separator))
		s.dirty[part{user: user}] = true
	}
	s.mu.Unlock()
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// mark has everything in a folder scanned.
func (s *Scanner) mark(ctx context.Context, r *root) {
	if !r.files {
		s.changed(r, r.real)
		return
	}
	rows, err := s.d.db.QueryContext(ctx, `SELECT username FROM users`)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Error("scan: list users", "err", err)
		}
		return
	}
	defer rows.Close()
	for rows.Next() {
		var user string
		if rows.Scan(&user) == nil {
			s.changed(r, filepath.Join(r.real, user))
		}
	}
}

// whole reports whether no change made in the folder can be missed.
func (s *Scanner) whole(r *root) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return r.tree != nil && r.tells && !r.broken && r.tree.Whole()
}

// surely reports whether a disk is watched so well that it need not be looked at.
func (s *Scanner) surely(path string) bool {
	r := s.roots[path]
	return r != nil && s.whole(r)
}

// markUnsure has what may have changed without a word scanned, and reports whether there is any.
func (s *Scanner) markUnsure(ctx context.Context) bool {
	s.sayHow()
	any, waits := false, false
	awake := s.d.DisksUsed().After(s.pooled)
	for _, r := range s.roots {
		switch {
		case s.whole(r):
		case r.pool && !awake:
			waits = true
		default:
			s.mark(ctx, r)
			any = true
			if r.pool {
				s.pooled = time.Now()
			}
		}
	}
	if waits {
		s.d.pools.Store(true)
		if s.d.DisksUsed().After(s.pooled) && s.d.pools.CompareAndSwap(true, false) { // somebody came just now
			s.d.tellUsed()
		}
	}
	return any
}

// markPools has the pools looked at that waited for somebody to use their disks.
func (s *Scanner) markPools(ctx context.Context) {
	if s.Interval >= 0 || !s.d.DisksUsed().After(s.pooled) {
		return
	}
	for _, r := range s.roots {
		if r.pool && !s.whole(r) {
			s.mark(ctx, r)
			s.pooled = time.Now()
		}
	}
}

func (s *Scanner) once(about, msg string, args ...any) {
	if !s.said[about+msg] {
		s.said[about+msg] = true
		s.log.Warn(msg, args...)
	}
}

// sayHow logs, once, what has to be looked through often and why.
func (s *Scanner) sayHow() {
	for path, r := range s.roots {
		switch {
		case r.tree == nil: // said when it failed
		case !r.tells:
			s.once(path, "scan: this folder is on a network share or another file system that does not report every change; it is looked through by the periodic scan",
				"folder", path)
		case !s.whole(r):
			s.once(path, "scan: cannot watch every folder (raise fs.inotify.max_user_watches); "+
				"changes in some folders are picked up by the periodic scan instead", "folder", path, "watched", r.tree.Folders())
		}
	}
}
