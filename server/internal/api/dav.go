package api

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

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
// The package compares paths letter by letter; here a file is the same in capitals too, so it is locked by its key.
type userLocks struct {
	webdav.LockSystem
	mu   sync.Mutex
	held map[string]heldLock // by token
}

type heldLock struct {
	until time.Time
	root  string // as the client wrote it
}

const (
	mostLocks   = 512
	longestLock = 24 * time.Hour
	mostXML     = 16 << 10 // a few lines. Each property that is asked for, however often, is answered for each file.
)

func (l *userLocks) Create(now time.Time, d webdav.LockDetails) (string, error) {
	root := d.Root
	d.Root = names.Key(root)
	if d.Duration < 0 { // the package's own, around one request: a client's always ends (shorterLock)
		return l.LockSystem.Create(now, d)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for token, lock := range l.held {
		if now.After(lock.until) {
			delete(l.held, token)
		}
	}
	if len(l.held) >= mostLocks {
		return "", webdav.ErrLocked
	}
	token, err := l.LockSystem.Create(now, d)
	if err == nil {
		l.held[token] = heldLock{now.Add(d.Duration), root}
	}
	return token, err
}

func (l *userLocks) Refresh(now time.Time, token string, d time.Duration) (webdav.LockDetails, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	got, err := l.LockSystem.Refresh(now, token, d)
	if err == nil {
		got.Root = l.held[token].root
		l.held[token] = heldLock{now.Add(d), got.Root}
	}
	return got, err
}

func (l *userLocks) Confirm(now time.Time, name0, name1 string, conditions ...webdav.Condition) (func(), error) {
	return l.LockSystem.Confirm(now, names.Key(name0), names.Key(name1), conditions...)
}

// requestLocks is the table for one request. The If header may name the file its token is for, and the package
// then looks at that file only: the token of one's own lock on any file opened every other one.
type requestLocks struct {
	*userLocks
	changes string // what the request changes besides its Destination, "" for a COPY
}

// Create is given both ends of a MOVE, which are the same file when only the capitals of its name change.
func (l requestLocks) Create(now time.Time, d webdav.LockDetails) (string, error) {
	if d.Duration < 0 && d.Root != l.changes && names.Key(d.Root) == names.Key(l.changes) {
		return "", nil // the package has it already, and lets go only of what has a token
	}
	return l.userLocks.Create(now, d)
}

func (l requestLocks) Confirm(now time.Time, name0, name1 string, conditions ...webdav.Condition) (func(), error) {
	release, err := l.userLocks.Confirm(now, l.changes, name1, conditions...)
	if err == nil || names.Key(name0) == names.Key(l.changes) {
		return release, err
	}
	// The token is for something else. That is fine as long as nobody has a lock on what is changed.
	release, err = l.userLocks.Confirm(now, name0, name1, conditions...)
	if err != nil || l.changes == "" {
		return release, err
	}
	token, err := l.Create(now, webdav.LockDetails{Root: l.changes, Duration: -1, ZeroDepth: true})
	if err != nil {
		release()
		return nil, webdav.ErrConfirmationFailed
	}
	return func() {
		_ = l.LockSystem.Unlock(now, token)
		release()
	}, nil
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

func (l *davLocks) get(userID string) *userLocks {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]*userLocks{}
	}
	ls, ok := l.m[userID]
	if !ok {
		ls = &userLocks{LockSystem: webdav.NewMemLS(), held: map[string]heldLock{}}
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
	// refuse anything that comes from another site anyway. Only a link may.
	if reads := r.Method == http.MethodGet || r.Method == http.MethodHead; !sameOrigin(r) && (!reads || r.Header.Get("Origin") != "") {
		http.Error(w, "cross-site request refused", http.StatusForbidden)
		return
	}
	login, secret, ok := r.BasicAuth()
	if !ok || oddText(login) {
		s.davUnauthorized(w)
		return
	}
	ip, key := s.clientIP(r), s.limitKey(r)
	// A device whose password was taken away goes on asking with it, and there may be others behind the same router or proxy.
	sum := sha256.Sum256([]byte(login + "\x00" + secret))
	same := key + "\x00" + string(sum[:])
	if !s.davFails.Available(key) || !s.davFails.Available(same) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "too many failed sign-ins; wait a minute", http.StatusTooManyRequests)
		return
	}
	u, err := s.Auth.AuthenticateApp(r.Context(), login, secret)
	if errors.Is(err, auth.ErrBadCredentials) {
		s.davFails.Allow(same) // count the failure
		if s.davOnce.Allow(same) {
			s.davFails.Allow(key)
			s.Log.Warn("failed WebDAV sign-in", "ip", ip)
		}
		s.davUnauthorized(w)
		return
	}
	if err != nil {
		s.Log.Error("webdav auth", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	known(r)
	s.Drive.Used()
	r = r.WithContext(drive.WhileSignedIn(drive.Through(r.Context(), "webdav"), func(ctx context.Context) error { // a program, not a hand (ADR 0070)
		_, err := s.Auth.AuthenticateApp(ctx, login, secret)
		return err
	}))

	// One spelling of every path from here on, for the checks, the package, its locks and the files. Each of
	// them cleaned "/dav/../dav/x" or "docs/" in a way of its own, and a check looked at another file.
	from, status := davPaths(r)
	if status != 0 {
		http.Error(w, http.StatusText(status), status)
		return
	}

	// Check the name of what is being created first: the webdav package would
	// answer a bad name with a misleading 404 or 405.
	target := davTarget(r)
	if base := path.Base(target); target != "" && base != "/" {
		if _, err := names.Clean(base); err != nil && !drive.Clutter(base) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		// Written, such a file is taken and dropped (dav.FS). A folder, or what is moved there, would be out of sight.
		if drive.Clutter(base) && r.Method != http.MethodPut && r.Method != "LOCK" {
			http.Error(w, "KeptBox does not keep files with this name", http.StatusForbidden)
			return
		}
	}

	// A disk that is only read, or is away (ADR 0014, ADR 0044): say so up front, in the words of
	// WebDAV. The package would only answer with a generic failure, after the upload.
	if err := s.davDiskRefuses(r, u); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	if davOntoItself(r) {
		http.Error(w, "something cannot be moved or copied onto itself, into itself, or onto the folder it is in", http.StatusForbidden)
		return
	}

	fsys := &dav.FS{D: s.Drive, UserID: u.ID, Method: r.Method, From: from, Alone: r.Header.Get("Depth") == "0", Wants: davWants(r)}
	switch r.Method {
	case http.MethodPut:
		if r.Header.Get("Content-Range") != "" { // a piece of a file, which would become all of it (RFC 9110, 14.4)
			http.Error(w, "a file is written whole here, not in pieces", http.StatusBadRequest)
			return
		}
	case http.MethodDelete, "MOVE", "COPY", "PROPPATCH", "LOCK": // PUT is asked where the file is put in place, GET and HEAD by the package
		var there os.FileInfo
		if fi, err := fsys.Stat(r.Context(), from); err == nil {
			there = fi
		}
		if !fsys.Wants.Met(there) {
			http.Error(w, "it has changed", http.StatusPreconditionFailed)
			return
		}
	}
	switch r.Method {
	case http.MethodPost: // the package answers it like GET, without what is set for GET below
		w.Header().Set("Allow", "OPTIONS, GET, HEAD, PUT, DELETE, PROPFIND, PROPPATCH, MKCOL, COPY, MOVE, LOCK, UNLOCK")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	case "MOVE": // the package removes what is at the destination, and only then finds nothing to put there
		if _, err := fsys.Stat(r.Context(), from); errors.Is(err, os.ErrNotExist) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
	case "LOCK": // makes an empty file where there is none, and says it did when it could not
		if err := fsys.CanHold(r.Context(), from); errors.Is(err, os.ErrPermission) {
			http.Error(w, "nothing can be put here", http.StatusForbidden)
			return
		} else if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "the folder does not exist", http.StatusConflict)
			return
		}
	}
	// What does not fit is refused where it would be written, which is before the client sends it when it says
	// how much is coming; the answer then says why.
	switch r.Method {
	case http.MethodPut:
		body := &davBody{r: r.Body}
		r.Body, fsys.Body, fsys.Size = body, body, r.ContentLength
		w = &davResponse{ResponseWriter: w, fs: fsys, full: func() { s.giveRoom(r) }}
	case "LOCK": // who holds it is kept with it
		shorterLock(r)
		r.Body = http.MaxBytesReader(w, r.Body, mostXML)
		w = &davResponse{ResponseWriter: w, fs: fsys, full: func() { s.giveRoom(r) }}
	case "COPY", "MOVE", "MKCOL", http.MethodDelete:
		w = &davResponse{ResponseWriter: w, fs: fsys, full: func() { s.giveRoom(r) }}
		fallthrough
	default:
		r.Body = http.MaxBytesReader(w, r.Body, mostXML) // or nothing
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
		w = &davResponse{ResponseWriter: w, fs: fsys, full: func() { s.giveRoom(r) }} // a disk that is away is no "not found"
		w.Header().Set("Content-Disposition", attachment(path.Base(r.URL.Path)))
		w.Header().Set("Content-Security-Policy", sandboxCSP)
		if strings.Contains(mime.TypeByExtension(path.Ext(from)), "script") { // a page of ours could be made to load it
			w.Header().Set("Content-Type", "application/octet-stream")
		}
	}
	locks := requestLocks{userLocks: s.davLocks.get(u.ID), changes: from}
	if r.Method == "COPY" {
		locks.changes = ""
	}
	h := &webdav.Handler{
		Prefix:     davPrefix,
		FileSystem: fsys,
		LockSystem: locks,
		Logger: func(r *http.Request, err error) {
			if err != nil {
				s.Log.Debug("webdav", "method", r.Method, "path", logPath(r), "err", err)
			}
		},
	}
	if r.Method == http.MethodGet {
		defer watched(w, r)()
	}
	h.ServeHTTP(w, r)
}

// davWants reads If-Match and If-None-Match: *. The package looks at neither when it writes: a program that saves what it read
// an hour ago would put it over what somebody else saved since, and be told that all is well.
func davWants(r *http.Request) (w dav.Wants) {
	for _, v := range r.Header.Values("If-Match") {
		for tag := range strings.SplitSeq(v, ",") {
			w.Tags = append(w.Tags, strings.TrimSpace(tag))
		}
	}
	w.Nothing = strings.TrimSpace(r.Header.Get("If-None-Match")) == "*"
	return w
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
	if code >= 400 && w.fs.Stale && !w.replaced {
		w.replaced = true
		w.Header().Set("Connection", "close")
		http.Error(w.ResponseWriter, "it has changed", http.StatusPreconditionFailed)
		return
	}
	if full := w.fs.Full; code >= 400 && full != nil && !w.replaced {
		status := http.StatusInsufficientStorage
		switch {
		case errors.Is(full, drive.ErrQuotaExceeded):
			status = http.StatusRequestEntityTooLarge
		case errors.Is(full, drive.ErrDiskFull):
			w.full()
		case errors.Is(full, drive.ErrStorageReadOnly), errors.Is(full, drive.ErrBusy), drive.IsAway(full):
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

// ReadFrom keeps the fast way a file takes to the network.
func (w *davResponse) ReadFrom(r io.Reader) (int64, error) {
	if w.replaced {
		return io.Copy(io.Discard, r)
	}
	return io.Copy(w.ResponseWriter, r)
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
func (s *server) davDiskRefuses(r *http.Request, u auth.User) error {
	switch r.Method {
	case http.MethodPut, http.MethodDelete, "MKCOL", "MOVE", "PROPPATCH", "LOCK":
		if err := s.Drive.DiskRefuses(r.Context(), u.ID, u.Username, strings.TrimPrefix(r.URL.Path, davPrefix)); err != nil {
			return err
		}
	}
	if target := davTarget(r); target != "" {
		return s.Drive.DiskRefuses(r.Context(), u.ID, u.Username, target)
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
	from, to := names.Key(strings.TrimPrefix(r.URL.Path, davPrefix)), names.Key(davTarget(r))
	if from == to {
		return r.Method == "COPY"
	}
	inside := func(a, b string) bool { return strings.HasPrefix(a, strings.TrimSuffix(b, "/")+"/") }
	return inside(from, to) || inside(to, from)
}

// davPaths writes the path of a request, and its Destination, in the one way they are read everywhere after it, and
// returns the first without the prefix. The status says what is wrong with them, or is 0.
func davPaths(r *http.Request) (string, int) {
	from, ok := davClean(r.URL.Path)
	if !ok {
		return "", http.StatusBadRequest
	}
	u := *r.URL
	u.Path, u.RawPath = davPrefix+from, ""
	r.URL = &u
	if r.Method != "MOVE" && r.Method != "COPY" {
		return from, 0
	}
	to, err := url.Parse(r.Header.Get("Destination"))
	if err != nil || to.Path == "" {
		return "", http.StatusBadRequest
	}
	clean, ok := davClean(to.Path)
	if !ok {
		return "", http.StatusBadGateway // somewhere else, as another host is
	}
	to.Path, to.RawPath = davPrefix+clean, ""
	r.Header.Set("Destination", to.String())
	return from, 0
}

func davClean(p string) (string, bool) {
	rest, ok := strings.CutPrefix(path.Clean(p), davPrefix)
	if !ok || (rest != "" && rest[0] != '/') || strings.ContainsRune(rest, 0) || !utf8.ValidString(rest) {
		return "", false
	}
	return "/" + strings.TrimPrefix(rest, "/"), true
}

// davTarget is the path a request creates: the URL for PUT, MKCOL and LOCK, the
// Destination for MOVE and COPY. Empty for other methods. After davPaths.
func davTarget(r *http.Request) string {
	switch r.Method {
	case http.MethodPut, "MKCOL", "LOCK":
		return strings.TrimPrefix(r.URL.Path, davPrefix)
	case "MOVE", "COPY":
		if u, err := url.Parse(r.Header.Get("Destination")); err == nil {
			return strings.TrimPrefix(u.Path, davPrefix)
		}
	}
	return ""
}
