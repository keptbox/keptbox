package drive

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/keptbox/keptbox/server/internal/disks"
)

// Look is one scan the scanner made after changes: whose, and which of their disks it left in peace.
type Look struct{ User, Left string }

// Looks records what a scanner scans, for tests.
type Looks struct {
	mu  sync.Mutex
	all []Look
}

func (l *Looks) Take() []Look {
	l.mu.Lock()
	defer l.mu.Unlock()
	all := l.all
	l.all = nil
	return all
}

// Record notes each scan, and says what is mounted instead of the kernel.
func (s *Scanner) Record(mounts func() disks.Mounts) *Looks {
	l := &Looks{}
	s.tells = mounts
	s.d.beforeScan = func(user string, leave map[string]bool) {
		l.mu.Lock()
		l.all = append(l.all, Look{user, strings.Join(slices.Sorted(maps.Keys(leave)), ",")})
		l.mu.Unlock()
	}
	return l
}

// ScanLeaving scans a user's folder without looking at the disks named.
func (d *Drive) ScanLeaving(ctx context.Context, userID string, disks ...string) (ScanResult, error) {
	leave := map[string]bool{}
	for _, name := range disks {
		leave[name] = true
	}
	return d.scanUser(ctx, userID, leave, nil)
}

// PoolsWait says whether a pool waits for its disks to be used.
func (d *Drive) PoolsWait() bool { return d.pools.Load() }
