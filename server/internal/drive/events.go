package drive

import (
	"sync"
	"time"
)

// Hub tells subscribers that a user's change journal grew. It carries no
// data: subscribers re-read what they need (a folder listing, or the change
// feed from their cursor). Signals are coalesced, so a slow subscriber never
// blocks writers and never sees a backlog.
type Hub struct {
	mu   sync.Mutex
	subs map[string]map[chan struct{}]struct{}
	last map[string]time.Time // each user's last change
	born time.Time
}

func newHub() *Hub {
	return &Hub{subs: map[string]map[chan struct{}]struct{}{}, last: map[string]time.Time{}, born: time.Now()}
}

// Quiet is how long nothing of these users has changed, as far as is known: at most since the server started.
func (h *Hub) Quiet(userIDs ...string) time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	last := h.born
	for _, id := range userIDs {
		if at := h.last[id]; at.After(last) {
			last = at
		}
	}
	return time.Since(last)
}

// Subscribe returns a channel that receives a value after changes to
// userID's files, and a function to stop listening.
func (h *Hub) Subscribe(userID string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	if h.subs[userID] == nil {
		h.subs[userID] = map[chan struct{}]struct{}{}
	}
	h.subs[userID][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs[userID], ch)
		if len(h.subs[userID]) == 0 {
			delete(h.subs, userID)
		}
		h.mu.Unlock()
	}
}

func (h *Hub) publish(userID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.last[userID] = time.Now()
	for ch := range h.subs[userID] {
		select {
		case ch <- struct{}{}:
		default: // already signalled
		}
	}
}
