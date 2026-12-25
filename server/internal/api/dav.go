package api

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/webdav"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/dav"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/names"
)

// WebDAV at /dav/, for file managers, rclone and mobile apps. Clients sign in
// with HTTP Basic auth: their username or email and an app password (never
// the account password, see auth/apppass.go).

const davPrefix = "/dav"

// davLocks keeps one lock table per user: paths are per user, so a shared
// table would let one user's lock block another's file of the same name.
type davLocks struct {
	mu sync.Mutex
	m  map[string]*userLocks
}

// userLocks is a person's lock table, with an end: a client that locks and never unlocks would fill the memory.
type userLocks struct {
	webdav.LockSystem
	mu   sync.Mutex
	held map[string]time.Time // token: until when
}

const (
	mostLocks   = 512
	longestLock = 24 * time.Hour
)

func (l *userLocks) Create(now time.Time, d webdav.LockDetails) (string, error) {
	if d.Duration < 0 { // the package's own, around one request: a client's always ends (shorterLock)
		return l.LockSystem.Create(now, d)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for token, until := range l.held {
		if now.After(until) {
			delete(l.held, token)
		}
	}
	if len(l.held) >= mostLocks {
		return "", webdav.ErrLocked
	}
	token, err := l.LockSystem.Create(now, d)
	if err == nil {
		l.held[token] = now.Add(d.Duration)
	}
	return token, err
}

func (l *userLocks) Refresh(now time.Time, token string, d time.Duration) (webdav.LockDetails, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	got, err := l.LockSystem.Refresh(now, token, d)
	if err == nil {
		l.held[token] = now.Add(d)
	}
	return got, err
}

func (l *userLocks) Unlock(now time.Time, token string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	err := l.LockSystem.Unlock(now, token)
	if err == nil {
		delete(l.held, token)
	}
	return err
}

// shorterLock has a LOCK ask for a day at most, so that the answer says how long it really holds. A client
// that needs it longer refreshes it, as the standard asks of them.
func shorterLock(r *http.Request) {
	asked, _, _ := strings.Cut(r.Header.Get("Timeout"), ",")
	asked = strings.TrimSpace(asked)
	if n, err := strconv.ParseInt(strings.TrimPrefix(asked, "Second-"), 10, 64); asked == "" || asked == "Infinite" || (err == nil && n > int64(longestLock/time.Second)) {
		r.Header.Set("Timeout", "Second-"+strconv.Itoa(int(longestLock/time.Second)))
	}
}

// drop forgets the locks of an account that is gone.
func (l *davLocks) drop(userID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.m, userID)
}

func (l *davLocks) get(userID string) webdav.LockSystem {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]*userLocks{}
	}
	ls, ok := l.m[userID]
	if !ok {
		ls = &userLocks{LockSystem: webdav.NewMemLS(), held: map[string]time.Time{}}
		l.m[userID] = ls
	}
	return ls
}

func (s *server) davUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="KeptBox", charset="UTF-8"`)
	http.Error(w, "Sign in with your username and an app password (create one under Account > App passwords).", http.StatusUnauthorized)
}

func (s *server) dav(w http.ResponseWriter, r *http.Request) {
	// Browsers send cached Basic credentials automatically. WebDAV methods
	// other than GET need a CORS preflight, which is never granted, but
	// refuse anything that announces another origin anyway.
	if origin := r.Header.Get("Origin"); origin != "" && !sameOrigin(r) {
		http.Error(w, "cross-site request refused", http.StatusForbidden)
		return
	}
	login, secret, ok := r.BasicAuth()
	if !ok {
		s.davUnauthorized(w)
		return
	}
	ip, key := s.clientIP(r), s.limitKey(r)
	if !s.davFails.Available(key) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "too many failed sign-ins; wait a minute", http.StatusTooManyRequests)
		return
	}
	u, err := s.Auth.AuthenticateApp(r.Context(), login, secret)
	if errors.Is(err, auth.ErrBadCredentials) {
		s.davFails.Allow(key)                         // count the failure
		s.Log.Warn("failed WebDAV sign-in", "ip", ip) // not what was sent as the name (review D2)
		s.davUnauthorized(w)
		return
	}
	if err != nil {
		s.Log.Error("webdav auth", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	s.Drive.Used()
	r = r.WithContext(drive.Through(r.Context(), "webdav")) // a program, not a hand (ADR 0070)

	// Check the name of what is being created first: the webdav package would
	// answer a bad name with a misleading 404 or 405.
	if target := davTarget(r); target != "" {
		if base := path.Base(target); base != "/" && !drive.Clutter(base) {
			if _, err := names.Clean(base); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
		}
	}

	// A disk that is only read, or is away (ADR 0014, ADR 0044): say so up front, in the words of
	// WebDAV. The package would only answer with a generic failure, after the upload.
	if err := s.davDiskRefuses(r, u.Username); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	if davOntoItself(r) {
		http.Error(w, "something cannot be moved or copied onto itself, into itself, or onto the folder it is in", http.StatusForbidden)
		return
	}

	fsys := &dav.FS{D: s.Drive, UserID: u.ID, Method: r.Method, From: strings.TrimPrefix(path.Clean(r.URL.Path), davPrefix)}
	// What does not fit is refused where it would be written, which is before the client sends it when it says
	// how much is coming; the answer then says why.
	switch r.Method {
	case http.MethodPut:
		body := &davBody{r: r.Body}
		r.Body, fsys.Body, fsys.Size = body, body, r.ContentLength
		w = &davResponse{ResponseWriter: w, fs: fsys, full: s.Drive.ReleaseBallast}
	case "LOCK": // who holds it is kept with it
		shorterLock(r)
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	case "COPY", "MOVE", "MKCOL", http.MethodDelete:
		w = &davResponse{ResponseWriter: w, fs: fsys, full: s.Drive.ReleaseBallast}
		fallthrough
	default:
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // a few lines of XML, or nothing
	}
	// ownCloud's extension, used by rclone (vendor "owncloud" or "nextcloud")
	// and other sync tools: keep the file's own modification time.
	if v := r.Header.Get("X-OC-Mtime"); v != "" && r.Method == http.MethodPut {
		if sec, err := strconv.ParseInt(v, 10, 64); err == nil && sec > 0 && sec < 1<<40 {
			t := time.Unix(sec, 0)
			fsys.Mtime = &t
			w.Header().Set("X-OC-Mtime", "accepted")
		}
	}
	// A browser can open /dav/ URLs as well. The webdav package serves files
	// with their own type (text/html for .html), inline, under the app's CSP,
	// so a file someone uploaded through a link would run as a page on our
	// origin, with the owner's session cookie. Always download, never run.
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		w.Header().Set("Content-Disposition", attachment(path.Base(r.URL.Path)))
		w.Header().Set("Content-Security-Policy", sandboxCSP)
	}
	h := &webdav.Handler{
		Prefix:     davPrefix,
		FileSystem: fsys,
		LockSystem: s.davLocks.get(u.ID),
		Logger: func(r *http.Request, err error) {
			if err != nil {
				s.Log.Debug("webdav", "method", r.Method, "path", r.URL.Path, "err", err)
			}
		},
	}
	h.ServeHTTP(w, r)
}

// davBody is a PUT body that remembers whether it arrived whole.
type davBody struct {
	r   io.ReadCloser
	err error
}

func (b *davBody) Read(p []byte) (int, error) {
	if b.err != nil {
		return 0, b.err
	}
	n, err := b.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		b.err = err
	}
	return n, err
}

func (b *davBody) Close() error { return b.r.Close() }

// Err is the reason the body did not arrive whole, or nil.
func (b *davBody) Err() error { return b.err }

// davResponse answers what did not fit, or met a disk that takes nothing, with the right status:
// the webdav package can only say 403, 405 or 500, which a program takes for "never".
type davResponse struct {
	http.ResponseWriter
	fs       *dav.FS
	full     func() // the disk is full: the reserve is let go, as for the app
	replaced bool
}

func (w *davResponse) WriteHeader(code int) {
	if full := w.fs.Full; code >= 400 && full != nil && !w.replaced {
		status := http.StatusInsufficientStorage
		switch {
		case errors.Is(full, drive.ErrQuotaExceeded):
			status = http.StatusRequestEntityTooLarge
		case errors.Is(full, drive.ErrDiskFull):
			w.full()
		case errors.Is(full, drive.ErrStorageReadOnly), errors.Is(full, drive.ErrStorageOffline):
			status = http.StatusServiceUnavailable // it may work again in a moment
		}
		w.replaced = true
		w.Header().Set("Connection", "close") // the rest of the body is not read
		http.Error(w.ResponseWriter, full.Error(), status)
		return
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *davResponse) Write(p []byte) (int, error) {
	if w.replaced {
		return len(p), nil
	}
	return w.ResponseWriter.Write(p)
}

func (w *davResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// --- App passwords (managed in the web app) -----------------------------------

func (s *server) listAppPasswords(w http.ResponseWriter, r *http.Request) {
	items, err := s.Auth.AppPasswords(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) createAppPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		lastingBody
	}
	// The password again (K1781, audit A3): an app password is a way in that outlives the session.
	if !readJSON(w, r, &in) || !s.passwordAndCode(w, r, in.lastingBody) {
		return
	}
	u := userFrom(r.Context())
	a, secret, err := s.Auth.CreateAppPassword(r.Context(), u.ID, tokenFrom(r), in.Name)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.Log.Info("app password created", "user", u.Username, "name", a.Name)
	// The secret is returned this once and cannot be shown again.
	writeJSON(w, http.StatusCreated, map[string]any{"app_password": a, "secret": secret, "username": u.Username})
}

func (s *server) renameAppPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.Auth.RenameAppPassword(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), in.Name); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) deleteAppPassword(w http.ResponseWriter, r *http.Request) {
	if err := s.Auth.DeleteAppPassword(r.Context(), userFrom(r.Context()).ID, r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// davDiskRefuses says why a request may not change a disk (read only, or away): as
// what it changes, or as where a MOVE or COPY goes. COPY only reads its source.
func (s *server) davDiskRefuses(r *http.Request, username string) error {
	switch r.Method {
	case http.MethodPut, http.MethodDelete, "MKCOL", "MOVE", "PROPPATCH", "LOCK":
		if err := s.Drive.DiskRefuses(username, strings.TrimPrefix(path.Clean(r.URL.Path), davPrefix)); err != nil {
			return err
		}
	}
	if target := davTarget(r); target != "" {
		return s.Drive.DiskRefuses(username, target)
	}
	return nil
}

// davOntoItself reports a MOVE or COPY whose destination is the thing itself or a folder it is in, or lies
// inside it. The package removes what is at the destination first, which is then the source. A MOVE that only
// changes the case of a name is a rename, and goes on (dav.FS.Stat).
func davOntoItself(r *http.Request) bool {
	if r.Method != "MOVE" && r.Method != "COPY" {
		return false
	}
	from, to := names.Key(strings.TrimPrefix(path.Clean(r.URL.Path), davPrefix)), names.Key(davTarget(r))
	if from == to {
		return r.Method == "COPY"
	}
	inside := func(a, b string) bool { return strings.HasPrefix(a, strings.TrimSuffix(b, "/")+"/") }
	return inside(from, to) || inside(to, from)
}

// davTarget is the path a request creates: the URL for PUT and MKCOL, the
// Destination for MOVE and COPY. Empty for other methods.
func davTarget(r *http.Request) string {
	var p string
	switch r.Method {
	case http.MethodPut, "MKCOL":
		p = r.URL.Path
	case "MOVE", "COPY":
		u, err := url.Parse(r.Header.Get("Destination"))
		if err != nil {
			return ""
		}
		p = u.Path
	default:
		return ""
	}
	p = strings.TrimPrefix(path.Clean(p), davPrefix)
	if p == "" {
		return "/"
	}
	return p
}
