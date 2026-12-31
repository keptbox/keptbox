package preview

import (
	"context"
	"sync"
)

// lanes are the few places heavy work is done in. Who is waiting for a picture on a screen goes before the
// work done ahead, and the one who asked last goes first: after scrolling through a thousand photos, what is
// on the screen was asked for last (ADR 0052). Every fourth place goes to whoever has waited longest, so that
// nobody waits for good. Work done ahead takes at most half of the places, and none while someone waits.
type lanes struct {
	mu            sync.Mutex
	free          int
	ahead         int // places work done ahead has now
	mostAhead     int
	turn          int
	asked, behind []*waiting // those looking, oldest first; the work done ahead
}

type waiting struct{ ready chan struct{} }

func newLanes(n int) *lanes { return &lanes{free: n, mostAhead: max(1, n/2)} }

func (l *lanes) take(ctx context.Context, ahead bool) (release func(), err error) {
	l.mu.Lock()
	if err := ctx.Err(); err != nil {
		l.mu.Unlock()
		return nil, err
	}
	w := &waiting{ready: make(chan struct{})}
	if ahead {
		l.behind = append(l.behind, w)
	} else {
		l.asked = append(l.asked, w)
	}
	l.give()
	l.mu.Unlock()
	done := sync.OnceFunc(func() {
		l.mu.Lock()
		l.free++
		if ahead {
			l.ahead--
		}
		l.give()
		l.mu.Unlock()
	})
	select {
	case <-w.ready:
		return done, nil
	case <-ctx.Done():
	}
	l.mu.Lock()
	gone := remove(&l.asked, w) || remove(&l.behind, w)
	l.mu.Unlock()
	if !gone { // it was given a place just now
		done()
	}
	return nil, ctx.Err()
}

// give hands out the free places. With mu held.
func (l *lanes) give() {
	for l.free > 0 {
		var w *waiting
		switch n := len(l.asked); {
		case n > 0:
			l.turn++
			if l.turn%4 == 0 {
				w, l.asked = l.asked[0], l.asked[1:]
			} else {
				w, l.asked = l.asked[n-1], l.asked[:n-1]
			}
		case len(l.behind) > 0 && l.ahead < l.mostAhead:
			w, l.behind = l.behind[0], l.behind[1:]
			l.ahead++
		default:
			return
		}
		l.free--
		close(w.ready)
	}
}

// busy says whether somebody waits for a place.
func (l *lanes) busy() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.asked) > 0 || l.free == 0
}

func remove(list *[]*waiting, w *waiting) bool {
	for i, x := range *list {
		if x == w {
			*list = append((*list)[:i:i], (*list)[i+1:]...)
			return true
		}
	}
	return false
}
