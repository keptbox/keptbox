package drive

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/disks"
	"github.com/keptbox/keptbox/server/internal/watch"
)

// ScanAuto as the interval lets the scanner choose: everything is looked through once a day, and only what cannot
// be watched every 15 minutes (ADR 0096).
const ScanAuto = config.ScanAuto

// Scanner keeps the database in step with the files folder and the attached disks: it scans at startup, shortly
// after the kernel reports a change, and on a timer. What does not report its changes (a network share, a pool,
// more folders than the kernel watches) is looked through often; the rest is left in peace, so that a disk with
// nothing to do can sleep. A pool of this machine's own disks tells nearly everything, and looking through it wakes all of them: that is done
// while they are used, and once a day (ADR 0139).
type Scanner struct {
	d        *Drive
	log      *slog.Logger
	Interval time.Duration // everything is scanned this often; 0 never, ScanAuto as Rarely and Often say
	Rarely   time.Duration // with ScanAuto: everything is scanned at least this often, and after half of it when somebody just used KeptBox
	Often    time.Duration // with ScanAuto: how often what is not surely watched is
	Look     time.Duration // how often to see whether a disk came or went; it reads no disk
	Debounce time.Duration // quiet time after a change before scanning
	MostWait time.Duration // how long a scan waits for that quiet, at most
	Unused   time.Duration // when nobody used KeptBox for this long, what changed on a disk waits until somebody does
	Watch    bool

	mu    sync.Mutex
	dirty map[part]bool // with pending changes
	kick  chan struct{}
	idle  chan struct{} // closed and replaced after each round; for tests

	// Only Run's goroutine uses these.
	roots  map[string]*root    // by folder
	away   map[string]away     // disks that were not there
	rest   map[part]time.Time  // a disk is not looked through again before this
	said   map[string]bool     // logged once
	pooled time.Time           // when the pools were last looked at
	tells  func() disks.Mounts // what is mounted; tests describe it
}

// part is what is scanned or left: a user's own folder, or one of their disks.
type part struct{ user, disk string }

// away is a disk that was not there when it was looked for.
type away struct {
	key  string // what was mounted then
	when time.Time
}

// root is a folder that is watched: files/, or a disk.
type root struct {
	real   string // with links followed
	files  bool   // it is files/, not a disk
	key    string // what was mounted there
	tells  bool   // the file system reports its changes
	pool   bool   // it reports those made through it, and not those made on one of its disks (disks.Pooled)
	tree   *watch.Tree
	since  time.Time
	first  bool          // the scan at the start follows
	walked chan struct{} // closed when every folder was gone through

	// Guarded by Scanner.mu.
	parts  []part // whose it is; nil for files/, where the path says it
	broken bool   // it went away, or changes were lost: watch it anew
	took   time.Duration
}

// restFactor: a disk where something is written all the time is scanned again after this many times what its last scan
// took, so that scanning never takes more than a twentieth of the time.
const restFactor = 20

func (d *Drive) NewScanner(interval time.Duration, watching bool) *Scanner {
	return &Scanner{d: d, log: d.log, Interval: interval, Rarely: 24 * time.Hour, Often: 15 * time.Minute, Look: 30 * time.Second,
		Debounce: 2 * time.Second, MostWait: 5 * time.Minute, Unused: 10 * time.Minute, Watch: watching,
		dirty: map[part]bool{}, kick: make(chan struct{}, 1), idle: make(chan struct{}),
		roots: map[string]*root{}, away: map[string]away{}, rest: map[part]time.Time{}, said: map[string]bool{}, tells: disks.Now}
}

// every is a ticker's channel, or one that never ticks.
func every(d time.Duration) (<-chan time.Time, func()) {
	if d <= 0 {
		return nil, func() {}
	}
	t := time.NewTicker(d)
	return t.C, t.Stop
}

// Run scans until ctx is cancelled.
func (s *Scanner) Run(ctx context.Context) {
	defer func() {
		for path := range s.roots {
			s.letGo(path)
		}
	}()
	// Watched first and scanned then: what changes in between is told.
	s.follow(ctx, true)
	for _, r := range s.roots {
		select {
		case <-r.walked:
		case <-ctx.Done():
			return
		}
	}
	all, often := s.Interval, time.Duration(0)
	if s.Interval < 0 {
		if all, often = s.Rarely, s.Often; !s.Watch {
			all, often = s.Often, 0
		}
	}
	allDue := time.NewTimer(time.Hour)
	allDue.Stop()
	defer allDue.Stop()
	oftenTick, stop := every(often)
	defer stop()
	look := s.Look
	if !s.Watch {
		look = 0
	}
	lookTick, stop := every(look)
	defer stop()
	later := time.NewTimer(time.Hour) // when a disk that rests may be scanned again
	later.Stop()
	defer later.Stop()
	again := time.NewTimer(time.Hour) // after a scan that failed: what changed is not told twice
	again.Stop()
	defer again.Stop()
	made := func(ok bool) {
		if !ok {
			again.Reset(s.Often)
		}
	}
	s.d.lastUse.CompareAndSwap(0, time.Now().UnixNano()) // whoever starts it is about to use it
	var scanned time.Time                                // everything, the last time
	scanAll := func() {
		began := time.Now()
		made(s.ScanAll(ctx))
		s.pooled = began
		if scanned = time.Now(); all > 0 {
			allDue.Reset(all)
		}
	}
	scanAll()
	s.sayHow()
	for {
		select {
		case <-ctx.Done():
			return
		case <-allDue.C:
			scanAll()
		case <-again.C:
			scanAll()
		case <-oftenTick:
			if !s.markUnsure(ctx) {
				continue // everything is watched: nothing to look for
			}
			made(s.round(ctx, later))
		case <-lookTick:
			s.follow(ctx, false)
			if s.Interval >= 0 || time.Since(scanned) < s.Rarely/2 || !s.justLeft() {
				continue
			}
			scanAll() // the disks are awake now; at the end of the day they may sleep
		case <-s.d.disksChanged:
			s.follow(ctx, false)
			continue
		case <-later.C:
			made(s.round(ctx, later))
		case <-s.d.used:
			s.markPools(ctx)
			made(s.round(ctx, later))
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
			made(s.round(ctx, later))
		}
		s.mu.Lock()
		close(s.idle)
		s.idle = make(chan struct{})
		s.mu.Unlock()
	}
}

// round scans what has pending changes, and only that. It reports whether nothing failed.
func (s *Scanner) round(ctx context.Context, later *time.Timer) (ok bool) {
	ok = true
	s.mu.Lock()
	dirty := s.dirty
	s.dirty = map[part]bool{}
	s.mu.Unlock()
	users := map[string]bool{}
	for p := range dirty {
		users[p.user] = true
	}
	var next time.Time
	wait := func(p part, until time.Time) {
		s.mu.Lock()
		s.dirty[p] = true
		s.mu.Unlock()
		if next.IsZero() || until.Before(next) {
			next = until
		}
	}
	scanned := false
	for username := range users {
		id, err := s.d.UserByFolder(ctx, username)
		if err != nil {
			ok = ok && errors.Is(err, ErrNotFound) // a folder of nobody's
			continue
		}
		now := time.Now()
		leave, unsure, look := map[string]bool{}, map[string]bool{}, []part{}
		for name, m := range s.d.disksOf(username) {
			p := part{username, name}
			_, gone := s.away[m.Path]
			// One in the settings whose person came after the start has not changed, but was never looked at either.
			due := dirty[p] || !gone && !s.d.listed(ctx, id, name)
			switch {
			case due && s.d.beingListed(id, name): // it was just attached
				wait(p, now.Add(s.Look))
				leave[name] = true
			case due && now.Before(s.rest[p]):
				wait(p, s.rest[p])
				leave[name], unsure[name] = true, true
			case due && !dirty[part{user: username}] && s.nobody() && s.surely(m.Path):
				s.hold(p)
				leave[name], unsure[name] = true, true
			case due:
				look = append(look, p)
			case gone || s.surely(m.Path):
				leave[name] = true
			default:
				leave[name], unsure[name] = true, true
			}
		}
		if len(look) == 0 && !dirty[part{user: username}] {
			continue
		}
		ok = s.scanUser(ctx, id, leave, unsure) && ok
		scanned = true
		for _, p := range look {
			s.rest[p] = time.Now().Add(min(time.Since(now)*restFactor, s.Often))
		}
	}
	if scanned {
		s.hash(ctx)
	}
	if !next.IsZero() {
		later.Reset(max(time.Until(next), time.Millisecond))
	}
	return ok
}

// nobody reports whether nobody has used KeptBox for a while.
func (s *Scanner) nobody() bool {
	return time.Since(s.d.LastUse()) > s.Unused
}

// justLeft reports whether somebody used KeptBox until a while ago. Disks usually wait half an hour before they sleep.
func (s *Scanner) justLeft() bool {
	return s.nobody() && time.Since(s.d.DisksUsed()) < 2*s.Unused
}

// hold keeps in mind that a disk has changes, without a scan. A scan writes to the list of files, which is on the disk of the
// data folder: a camera that writes to another disk all night kept that one awake. They are looked at when somebody
// uses KeptBox (Used), with the next change in the person's own folder, or by the daily scan.
func (s *Scanner) hold(p part) {
	s.mu.Lock()
	s.dirty[p] = true
	s.mu.Unlock()
	s.d.waits.Store(true)
	if !s.nobody() { // somebody came just now
		s.d.Used()
	}
}

// ScanAll scans every user's folder, then hashes new files. It reports whether nothing failed.
func (s *Scanner) ScanAll(ctx context.Context) (ok bool) {
	users, err := s.d.Users(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Error("scan: list users", "err", err)
		}
		return false
	}
	ok = true
	s.mu.Lock()
	clear(s.dirty) // seen by this
	s.mu.Unlock()
	for _, id := range users {
		ok = s.scanUser(ctx, id, nil, nil) && ok
	}
	s.hash(ctx)
	return ok
}

func (s *Scanner) scanUser(ctx context.Context, userID string, leave, unsure map[string]bool) (ok bool) {
	start := time.Now()
	res, err := s.d.scanUser(ctx, userID, leave, unsure)
	switch {
	case ctx.Err() != nil:
		return false
	case errors.Is(err, ErrStorageUnavailable):
		s.log.Error("scan: skipped", "user", userID, "err", err)
		return false
	case err != nil:
		s.log.Error("scan failed", "user", userID, "err", err)
		return false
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
	return true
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
