package api

import (
	"fmt"
	"net/http"
	"slices"
	"time"
)

var keepaliveEvery = 25 * time.Second // below common proxy idle timeouts; tests do not wait that long

const quietAtMost = 5 * time.Minute

// events streams Server-Sent Events: "change" whenever the user's files
// change (from any client, or on disk). It carries no data; clients re-read
// what they show, or fetch /changes from their cursor.
func (s *server) events(w http.ResponseWriter, r *http.Request) {
	release, ok := s.streams.try(userFrom(r.Context()).ID)
	if !ok {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many open connections for this account")
		return
	}
	defer release()
	rc := http.NewResponseController(w)
	ch, stop := s.Drive.Events().Subscribe(userFrom(r.Context()).ID)
	defer stop()
	// Also what happens in folders shared with this user. It says only that
	// something changed. A folder shared later counts from the next connection; one shared no more does
	// not from then on, so it is asked again each time.
	me := userFrom(r.Context()).ID
	still := func(owner string) bool {
		owners, err := s.Drive.SharedOwners(r.Context(), me)
		return err == nil && slices.Contains(owners, owner)
	}
	merged := make(chan struct{}, 1)
	everybody := []string{me}
	if owners, err := s.Drive.SharedOwners(r.Context(), me); err == nil {
		everybody = append(everybody, owners...)
		for _, owner := range owners {
			other, stopOther := s.Drive.Events().Subscribe(owner)
			defer stopOther()
			go func() {
				for {
					select {
					case <-r.Context().Done():
						return
					case <-other:
						if !still(owner) {
							continue
						}
						select {
						case merged <- struct{}{}:
						default:
						}
					}
				}
			}()
		}
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // nginx: do not buffer the stream
	w.WriteHeader(http.StatusOK)
	// What changed while the page loaded, and before it listened, nobody told it (asked after listening began, so that nothing is between the two).
	// Longer than a page takes is not needed, and not said.
	quiet := min(s.Drive.Events().Quiet(everybody...), quietAtMost)
	if _, err := fmt.Fprintf(w, "retry: 3000\n\nevent: hello\ndata: {\"quiet\":%d}\n\n", quiet.Milliseconds()); err != nil || rc.Flush() != nil {
		return
	}

	keepalive := time.NewTicker(keepaliveEvery)
	defer keepalive.Stop()
	for {
		var msg string
		select {
		case <-r.Context().Done():
			return
		case <-s.Stopping: // whoever listens comes back in three seconds, to the one started after it
			return
		case <-ch:
			msg = "event: change\ndata: {}\n\n"
		case <-merged:
			msg = "event: change\ndata: {}\n\n"
		case <-keepalive.C:
			// Signed out, shut out or a new password meanwhile: the stream ends with its session.
			if lives, err := s.Auth.SessionLives(r.Context(), tokenFrom(r)); err == nil && !lives {
				return
			}
			msg = ": keepalive\n\n"
		}
		if _, err := w.Write([]byte(msg)); err != nil {
			return
		}
		if err := rc.Flush(); err != nil {
			return
		}
	}
}
