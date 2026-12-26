package api

import (
	"context"
	"errors"
	"math"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// The locked folder (ADR 0064). A session alone never opens it: whoever finds a phone or a browser signed in sees
// neither what is in it nor how much of what. It opens for the session with the account's password, or in the app
// with a key that phone keeps behind its own lock, and closes when asked to or when nothing is asked of it for a
// while. What is open is only in memory: a server that starts again has every one closed.

// lockedIdle is how long the locked folder stays open with nothing asked of it. The app and the web close it
// sooner themselves; this is for those that cannot any more.
const lockedIdle = 10 * time.Minute

// openLocks is the sessions with the locked folder open, by their token, and until when.
type openLocks struct {
	mu    sync.Mutex
	until map[string]time.Time
}

var lockedNow = time.Now // tests turn the clock

func (o *openLocks) open(token string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := lockedNow()
	for t, until := range o.until {
		if !until.After(now) {
			delete(o.until, t)
		}
	}
	if o.until == nil {
		o.until = map[string]time.Time{}
	}
	o.until[token] = now.Add(lockedIdle)
}

func (o *openLocks) close(token string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.until, token)
}

// isOpen says whether it is open; with use it stays so for another while.
func (o *openLocks) isOpen(token string, use bool) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := lockedNow()
	until, ok := o.until[token]
	if !ok || !until.After(now) {
		delete(o.until, token)
		return false
	}
	if use {
		o.until[token] = now.Add(lockedIdle)
	}
	return true
}

type lockedKeyCtx struct{}

// fromLocked says whether an answer gives out what is in the locked folder: no browser is to keep it on its disk.
func fromLocked(ctx context.Context) bool { return ctx.Value(lockedKeyCtx{}) != nil }

// unlocked is authed for what is in the locked folder: only while this very session has it open.
func (s *server) unlocked(h http.HandlerFunc) http.Handler {
	return s.authed(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !s.locks.isOpen(tokenFrom(r), true) {
			s.fail(w, r, errLockedClosed)
			return
		}
		ctx := drive.WhileAllowed(context.WithValue(r.Context(), lockedKeyCtx{}, true), func(context.Context) error {
			if !s.locks.isOpen(tokenFrom(r), false) {
				return errLockedClosed
			}
			return nil
		})
		h(&lockedAnswer{w, func() { s.locks.isOpen(tokenFrom(r), true) }}, r.WithContext(ctx))
	})
}

// lockedAnswer keeps the folder open while an answer is being taken: a film goes over in a single one that lasts as
// long as the film, and a jump in it afterwards is a new request. What was closed meanwhile stays closed.
type lockedAnswer struct {
	http.ResponseWriter
	used func()
}

func (a *lockedAnswer) Write(b []byte) (int, error) {
	a.used()
	return a.ResponseWriter.Write(b)
}

func (a *lockedAnswer) Unwrap() http.ResponseWriter { return a.ResponseWriter }

type lockedState struct {
	Open        bool `json:"open"`
	HasKey      bool `json:"has_key"` // this session has a key it can be opened with
	IdleSeconds int  `json:"idle_seconds"`
}

func (s *server) writeLockedState(w http.ResponseWriter, r *http.Request) {
	has, err := s.Auth.HasLockedKey(r.Context(), tokenFrom(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, lockedState{Open: s.locks.isOpen(tokenFrom(r), false), HasKey: has, IdleSeconds: int(lockedIdle.Seconds())})
}

// openLocked opens the locked folder for this session, with the account's password or the app's key.
func (s *server) openLocked(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
		Key      string `json:"key"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Key != "" {
		// 256 random bits: there is nothing to guess, so nothing to count.
		ok, err := s.Auth.CheckLockedKey(r.Context(), tokenFrom(r), in.Key)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if !ok {
			writeError(w, http.StatusForbidden, "bad_key", "this key does not open the locked folder; use the account's password")
			return
		}
	} else if !s.passwordAgain(w, r, in.Password) { // limited like a sign-in
		return
	}
	s.locks.open(tokenFrom(r))
	s.writeLockedState(w, r)
}

func (s *server) closeLocked(w http.ResponseWriter, r *http.Request) {
	s.locks.close(tokenFrom(r))
	w.WriteHeader(http.StatusNoContent)
}

// appOnly refuses a browser. It goes by what the request says of itself, not by how the session was made (fromBrowser): a phone signed in
// through the server's page asks these too, before each backup, and it may never have typed the password. What someone with a stolen session
// learns by saying the same is whether a file they already knew of is in there. A key needs the password besides.
func appOnly(w http.ResponseWriter, r *http.Request) bool {
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") && fromTheApp(r) {
		return true
	}
	writeError(w, http.StatusForbidden, "app_only", "only the app can do this")
	return false
}

// makeLockedKey gives the app a key to open the locked folder with from now on, for the account's password. The app
// keeps it where only the phone's own lock gets it out. A browser has no such place and gets none.
func (s *server) makeLockedKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !appOnly(w, r) {
		return
	}
	if !s.passwordAgain(w, r, in.Password) {
		return
	}
	key, err := s.Auth.NewLockedKey(r.Context(), tokenFrom(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.locks.open(tokenFrom(r))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"key": key})
}

func (s *server) dropLockedKey(w http.ResponseWriter, r *http.Request) {
	if err := s.Auth.DropLockedKey(r.Context(), tokenFrom(r)); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) listLocked(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, ok := wholeNumber(q.Get("offset"))
	limit, good := wholeNumber(q.Get("limit"))
	if !ok || !good || offset > math.MaxInt32 {
		writeError(w, http.StatusBadRequest, "bad_request", "offset and limit must be whole numbers")
		return
	}
	if limit == 0 || limit > 1000 {
		limit = 1000
	}
	items, total, err := s.Drive.Locked(r.Context(), userFrom(r.Context()).ID, int(offset), int(limit))
	if err == nil {
		items, err = s.Drive.WithDurations(r.Context(), items)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

type lockedRefusal struct {
	ID      string `json:"id"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// lockedIDs reads the files a request is about.
func lockedIDs(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if !readJSON(w, r, &in) {
		return nil, false
	}
	if len(in.IDs) == 0 || len(in.IDs) > 10000 {
		writeError(w, http.StatusBadRequest, "bad_request", "between 1 and 10000 at a time")
		return nil, false
	}
	return in.IDs, true
}

func (s *server) lockedRefusals(r *http.Request, refused []drive.TrashRefusal) []lockedRefusal {
	out := []lockedRefusal{}
	for _, f := range refused {
		code, message := s.errorCode(r, f.Err)
		out = append(out, lockedRefusal{ID: f.ID, Code: code, Message: message})
	}
	return out
}

// lockItems moves files into the locked folder. It need not be open for that: putting away shows nothing.
func (s *server) lockItems(w http.ResponseWriter, r *http.Request) {
	ids, ok := lockedIDs(w, r)
	if !ok {
		return
	}
	me := userFrom(r.Context()).ID
	went, refused, err := s.Drive.LockMany(r.Context(), me, ids)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for i, f := range refused {
		if !errors.Is(f.Err, drive.ErrNotFound) {
			continue
		}
		if _, _, _, shared, err := s.Drive.SharedScopeRole(r.Context(), me, f.ID); err == nil && shared {
			refused[i].Err = errOnlyOwner // they see it, so "not found" would be no answer
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"locked": went, "refused": s.lockedRefusals(r, refused)})
}

func (s *server) unlockItems(w http.ResponseWriter, r *http.Request) {
	ids, ok := lockedIDs(w, r)
	if !ok {
		return
	}
	back, refused, err := s.Drive.UnlockMany(r.Context(), userFrom(r.Context()).ID, ids)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"restored": back, "refused": s.lockedRefusals(r, refused)})
}

func (s *server) purgeLocked(w http.ResponseWriter, r *http.Request) {
	ids, ok := lockedIDs(w, r)
	if !ok {
		return
	}
	gone, refused, err := s.Drive.PurgeLocked(r.Context(), userFrom(r.Context()).ID, ids)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"purged": gone, "refused": s.lockedRefusals(r, refused)})
}

// verifyLocked says whether a locked file holds exactly these bytes, read from the disk now: a phone asks before it
// deletes the only other copy there is (ADR 0004). It need not be open: the answer shows nothing to whoever does not
// have the file already. A browser has no gallery to delete from and is told nothing.
func (s *server) verifyLocked(w http.ResponseWriter, r *http.Request) {
	if !appOnly(w, r) {
		return
	}
	var in drive.Content
	if !readJSON(w, r, &in) {
		return
	}
	if !isSHA256(in.SHA256) || in.Size < 0 {
		writeError(w, http.StatusBadRequest, "bad_request", "a sha256 and a size are needed")
		return
	}
	same, err := s.Drive.LockedHolds(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"same": same})
}

// lockedHeld answers which of these files are in the locked folder now, open or not: a phone keeps the photos it put
// there out of its backup for as long as they are.
func (s *server) lockedHeld(w http.ResponseWriter, r *http.Request) {
	if !appOnly(w, r) {
		return
	}
	ids, ok := lockedIDs(w, r)
	if !ok {
		return
	}
	held, err := s.Drive.LockedHeld(r.Context(), userFrom(r.Context()).ID, ids)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"held": held})
}

func (s *server) lockedOpen(r *http.Request) (*os.File, drive.Node, error) {
	return s.Drive.OpenLocked(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
}

func (s *server) lockedNode(r *http.Request) (drive.Node, error) {
	return s.Drive.LockedNode(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
}
