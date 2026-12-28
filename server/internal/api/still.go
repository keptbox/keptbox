package api

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/share"
)

// Whether someone may is asked as a request comes in. What comes after can take as long as they like: they send a few
// lines of JSON one letter a minute, a big file for hours, and take as long to fetch one. Signed out, put out of a folder
// or a link turned off meanwhile, they would still get what they asked for. So each way in (authed, asMember, inAlbum, unlocked,
// publicWith, WebDAV) also says with drive.WhileAllowed how to ask again, and it is asked again once the body is read
// (readJSON, allowedStill), once a password was checked, before a file sent is put in its place, and every few seconds
// while an answer is being fetched (watched).

// stillEvery is how often a long answer asks whether it may go on. A variable for the tests.
var stillEvery = 10 * time.Second

// errLockedClosed is the locked folder closed while something of it was still asked for.
var errLockedClosed = errors.New("the locked folder is closed; open it first")

// told is how err is answered, if it is one people are told of.
func told(err error) (status int, code string, known bool) {
	for _, m := range errorMap {
		if errors.Is(err, m.err) {
			return m.status, m.code, true
		}
	}
	return 0, "", false
}

// allowedStill asks again, and answers when it may not be any more.
func allowedStill(w http.ResponseWriter, r *http.Request) bool {
	err := drive.StillAllowed(r.Context())
	if err == nil {
		return true
	}
	if status, code, known := told(err); known {
		writeError(w, status, code, err.Error())
		return false
	}
	if r.Context().Err() == nil {
		slog.Error("asking whether a request may go on", "method", r.Method, "path", logPath(r), "err", err)
	}
	writeError(w, http.StatusInternalServerError, "internal", "something went wrong on the server")
	return false
}

// watched ends an answer that is still being fetched once it may not be any more: the connection is cut, so that what
// came is not taken for the whole. A database that does not answer ends nothing. The function it returns is called when
// the answer is over.
func watched(w http.ResponseWriter, r *http.Request) (over func()) {
	ctx, rc := r.Context(), http.NewResponseController(w)
	var mu sync.Mutex
	var isOver, cut bool
	var next *time.Timer
	mu.Lock()
	defer mu.Unlock()
	next = time.AfterFunc(stillEvery, func() {
		err := drive.StillAllowed(ctx)
		mu.Lock()
		defer mu.Unlock()
		if isOver {
			return
		}
		if _, _, known := told(err); known {
			cut = rc.SetWriteDeadline(time.Unix(1, 0)) == nil
			return
		}
		next.Reset(stillEvery)
	})
	return func() {
		mu.Lock()
		defer mu.Unlock()
		isOver = true
		next.Stop()
		if cut { // it had all gone out just before: the connection is good for the next request
			rc.SetWriteDeadline(time.Time{})
		}
	}
}

// inAlbum is for an item of an album: it goes out while who asks is in the album and the item is.
func (s *server) inAlbum(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me, album, id := userFrom(r.Context()).ID, r.PathValue("album"), r.PathValue("id")
		h(w, r.WithContext(drive.WhileAllowed(r.Context(), func(ctx context.Context) error { return s.Drive.InAlbum(ctx, me, album, id) })))
	}
}

// stillMember asks again whether person is let into the owner's folder with nodeID in it.
func (s *server) stillMember(person, owner, nodeID string) func(context.Context) error {
	return func(ctx context.Context) error {
		now, _, _, ok, err := s.Drive.SharedScopeRole(ctx, person, nodeID)
		if err == nil && (!ok || now != owner) {
			err = drive.ErrNotFound
		}
		return err
	}
}

// rightsNow is what the member may do by now; everything, for anyone acting for themselves.
func (s *server) rightsNow(ctx context.Context) (drive.Rights, error) {
	scope := scopeFrom(ctx)
	if scope == nil {
		return drive.Rights{Add: true, Change: true, Delete: true}, nil
	}
	_, _, rights, ok, err := s.Drive.SharedScopeRole(ctx, scope.person, scope.node)
	if err == nil && !ok {
		err = drive.ErrNotFound
	}
	return rights, err
}

// stillLinked asks again whether the link lets do what it did. That its time or its downloads ran out meanwhile stops
// nobody who had begun: what must not go on then (an upload, a download to be counted) asks for that itself.
func (s *server) stillLinked(r *http.Request, l share.Link) func(context.Context) error {
	token, upload := r.PathValue("token"), r.PathValue("uid") != ""
	return func(ctx context.Context) error {
		now, err := s.Share.Resolve(ctx, token)
		if err != nil && !ended(err) {
			return err
		}
		if now.HasPassword {
			if c, err := r.Cookie(unlockCookie(now)); err != nil || !s.Share.Unlocked(now, c.Value) {
				return share.ErrPasswordRequired
			}
		}
		if !upload && l.AllowDownload && !now.AllowDownload {
			return share.ErrNotAllowed
		}
		if now.RecipientID != nil {
			if lives, err := s.Auth.SessionLives(ctx, s.cookieToken(r)); err != nil || !lives {
				return cmp.Or(err, auth.ErrSessionNotFound)
			}
		}
		return nil
	}
}
