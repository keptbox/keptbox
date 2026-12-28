package api

import (
	"crypto/sha256"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/ids"
)

// The page's half of a browser's session (ADR 0114). A browser keeps one drawer of cookies for a machine, not one for each port: whatever else runs
// on the server at home, on another port, is sent KeptBox's cookie when it is opened, and can put another there. What a page stores for itself is kept
// apart by port as well. So KeptBox's page makes a key once, stores it there, and sends it with everything it asks; a session belongs to the page that
// signed in. The cookie alone then only opens what a browser fetches by itself.

// pageHeader is what the page sends its key in.
const pageHeader = "X-KeptBox-Page"

const pageKeyRoute = "POST /api/v1/auth/page-key"

// byItself are the routes a browser asks for by itself, for a picture, a film or a download: no header can be sent with those. What
// they give is named by numbers nobody can work out (package ids), which only a request with the key tells; events says only that something changed.
var byItself = map[string]bool{
	"GET /api/v1/nodes/{id}/content":                  true,
	"GET /api/v1/nodes/{id}/thumbnail":                true,
	"GET /api/v1/nodes/{id}/archive/entry":            true,
	"GET /api/v1/nodes/{id}/versions/{vid}/content":   true,
	"GET /api/v1/nodes/{id}/versions/{vid}/thumbnail": true,
	"GET /api/v1/trash/{id}/thumbnail":                true,
	"GET /api/v1/locked/items/{id}/content":           true,
	"GET /api/v1/locked/items/{id}/thumbnail":         true,
	"GET /api/v1/albums/{album}/items/{id}/content":   true,
	"GET /api/v1/albums/{album}/items/{id}/thumbnail": true,
	"GET /api/v1/faces/{id}/picture":                  true,
	"GET /api/v1/zip":                                 true,
	"GET /api/v1/events":                              true,
}

// fromItsPage reports whether a request may use the session it names. One that belongs to no page is for whoever sends no key: the app, the desktop
// program, scripts, and a browser that signed in before there were keys. A page with a key was put into such a one by somebody else.
func (s *server) fromItsPage(r *http.Request, token string, sess auth.Session) bool {
	key := r.Header.Get(pageHeader)
	return !sess.HasPage() && key == "" || sess.PageIs(key) || byItself[r.Pattern] || r.Pattern == pageKeyRoute ||
		r.Pattern == exportRoute && s.exports.has(r.URL.Query().Get("ticket"), token, time.Now())
}

// setPageKey makes a session from before there were keys the asking page's. A page does this only while it has never had a session.
func (s *server) setPageKey(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		writeError(w, http.StatusForbidden, "forbidden", "only a browser's session has a page")
		return
	}
	if err := s.Auth.SetPageKey(r.Context(), tokenFrom(r), r.Header.Get(pageHeader)); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// The download of everything names nothing by a number, and is too large for the page to fetch itself: the page asks for a ticket first.
const (
	exportRoute = "GET /api/v1/me/export"
	exportLife  = 2 * time.Minute // some browsers ask a second time, from their list of downloads
	mostExports = 1000
)

type exportTickets struct {
	mu  sync.Mutex
	all map[[sha256.Size]byte]exportTicket
}

type exportTicket struct {
	session string
	until   time.Time
}

func (e *exportTickets) make(session string, now time.Time) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	for k, t := range e.all {
		if now.After(t.until) || len(e.all) >= mostExports {
			delete(e.all, k)
		}
	}
	if e.all == nil {
		e.all = map[[sha256.Size]byte]exportTicket{}
	}
	ticket := ids.Token()
	e.all[sha256.Sum256([]byte(ticket))] = exportTicket{session, now.Add(exportLife)}
	return ticket
}

func (e *exportTickets) has(ticket, session string, now time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, ok := e.all[sha256.Sum256([]byte(ticket))]
	return ok && t.session == session && !now.After(t.until)
}

func (s *server) exportTicket(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"ticket": s.exports.make(tokenFrom(r), time.Now())})
}
