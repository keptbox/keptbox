package api

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/disks"
	"github.com/keptbox/keptbox/server/internal/drive"
)

const sessionCookie = "kept_session"

type ctxKey struct{}

type appKey struct{}

func userFrom(ctx context.Context) auth.User { return ctx.Value(ctxKey{}).(auth.User) }

// appFrom says whether the request's session is the app's (review F1).
func appFrom(ctx context.Context) bool {
	app, _ := ctx.Value(appKey{}).(bool)
	return app
}

type tokenKey struct{}

// tokenFrom is the request's session token, as authed found it.
func tokenFrom(r *http.Request) string {
	token, _ := r.Context().Value(tokenKey{}).(string)
	return token
}

// cookieToken is the session token a browser sent. There is one, unless another name under the same domain
// planted a second (a cookie for the whole domain), which may come first: then the one that is a session
// counts, and if they are sessions of two people none does, rather than working in a stranger's account (L8).
func (s *server) cookieToken(r *http.Request) string {
	cookies := r.CookiesNamed(sessionCookie)
	if len(cookies) == 0 {
		return ""
	}
	if len(cookies) == 1 {
		return cookies[0].Value
	}
	token, user := cookies[0].Value, ""
	for _, c := range cookies[:min(len(cookies), 200)] { // more than a browser keeps for one domain
		u, err := s.Auth.Authenticate(r.Context(), c.Value)
		switch {
		case err != nil || u.ID == user:
		case user != "":
			s.Log.Warn("two sessions of two accounts in one request: refused", "ip", s.clientIP(r))
			return ""
		default:
			token, user = c.Value, u.ID
		}
	}
	return token
}

// fromTheApp says whether a sign-in comes from the app and not a browser: the app names itself, and
// sends nothing a browser always sends with a POST. What keeps a page out is the second part: some
// browsers let a script set the User-Agent, none lets it drop Origin from a POST (review A4). Any
// other program can say all this; that is fine, since what it guards (the vault header) also needs
// the account password and the second factor (app-confirm).
func fromTheApp(r *http.Request) bool {
	return strings.HasPrefix(r.UserAgent(), "KeptBox ") && r.Header.Get("Origin") == "" && r.Header.Get("Sec-Fetch-Site") == ""
}

// authed requires a valid session (cookie, or "Authorization: Bearer" for apps).
// Browser requests that change something must come from our own origin.
func (s *server) authed(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, viaCookie := "", false
		if v, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			token = strings.TrimSpace(v)
		} else if v := s.cookieToken(r); v != "" {
			token, viaCookie = v, true
		}
		if token == "" {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "sign in to continue")
			return
		}
		if viaCookie && !safeMethod(r.Method) && !sameOrigin(r) {
			writeError(w, http.StatusForbidden, "cross_origin", "cross-site request refused")
			return
		}
		u, sess, err := s.Auth.AuthenticateSession(r.Context(), token)
		if errors.Is(err, auth.ErrSessionNotFound) {
			if viaCookie {
				s.clearCookie(w, r)
			}
			writeError(w, http.StatusUnauthorized, "unauthenticated", "your session has ended; sign in again")
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if !s.fromItsPage(r, token, sess) {
			// The cookie stays: this may be another program on the machine asking, not the person's page.
			writeError(w, http.StatusUnauthorized, "unauthenticated", "your session has ended; sign in again")
			return
		}
		known(r)
		s.learnMute(r)
		if !onlyWaits(r) {
			s.Drive.Used()
		}
		ctx := context.WithValue(context.WithValue(r.Context(), ctxKey{}, u), appKey{}, sess.App && !viaCookie)
		ctx = context.WithValue(ctx, tokenKey{}, token)
		ctx = drive.WhileSignedIn(ctx, func(ctx context.Context) error {
			if lives, err := s.Auth.SessionLives(ctx, token); err != nil || !lives {
				return cmp.Or(err, auth.ErrSessionNotFound)
			}
			return nil
		})
		if name, ok := strings.CutPrefix(r.UserAgent(), "KeptBox-Desktop ("); ok { // it syncs: nobody does that by hand (ADR 0070)
			name, _, _ = strings.Cut(name, ";")
			ctx = drive.Through(ctx, "desktop:"+strings.ToValidUTF8(name[:min(len(name), 60)], ""))
		}
		h(w, r.WithContext(ctx))
	})
}

// onlyWaits reports whether a request only asks whether something is new: nobody uses KeptBox then (drive.Used). The desktop
// program asks every half minute and lists its folders every five, all night if the computer is on. It counts when it sends or
// changes something, and when it begins to listen: a computer was turned on.
func onlyWaits(r *http.Request) bool {
	return r.URL.Path == "/api/v1/changes" ||
		safeMethod(r.Method) && r.URL.Path != "/api/v1/events" && strings.HasPrefix(r.UserAgent(), "KeptBox-Desktop (")
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

func (s *server) setCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", Expires: expires,
		HttpOnly: true, Secure: s.isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})
}

func (s *server) clearCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})
}

type meResponse struct {
	User      auth.User `json:"user"`
	RootID    string    `json:"root_id"`
	UsedBytes int64     `json:"used_bytes"`
	// Without a quota, the disk is the limit: its size and what is left, for the side menu's bar, as
	// the storage report shows them (K1125). Left out with a quota, or where the disk cannot be read.
	DiskTotal *int64 `json:"disk_total,omitempty"`
	DiskFree  *int64 `json:"disk_free,omitempty"`
}

func (s *server) meFor(r *http.Request, u auth.User) (meResponse, error) {
	root, err := s.Drive.Root(r.Context(), u.ID)
	if err != nil {
		return meResponse{}, err
	}
	used, err := s.Drive.Usage(r.Context(), u.ID)
	me := meResponse{User: u, RootID: root.ID, UsedBytes: used}
	if u.QuotaBytes == nil {
		if free, total, known := s.Drive.DiskSpace(); known {
			me.DiskFree, me.DiskTotal = &free, &total
		}
	}
	return me, err
}

func (s *server) startSession(w http.ResponseWriter, r *http.Request, u auth.User, by auth.Proof, status int) {
	s.startSessionAs(w, r, u, by, status, fromTheApp(r))
}

// startSessionAs starts a session of the kind given: the app's only for the app's own sign-in.
func (s *server) startSessionAs(w http.ResponseWriter, r *http.Request, u auth.User, by auth.Proof, status int, app bool) {
	key := r.Header.Get(pageHeader)
	if app || !auth.PageKeyFormed(key) {
		key = ""
	}
	token, expires, err := s.Auth.CreateSession(r.Context(), u.ID, by, auth.SessionMeta{UserAgent: r.UserAgent(), IP: s.clientIP(r), App: app, PageKey: key})
	if errors.Is(err, auth.ErrSessionNotFound) {
		err = errAppCode // the session that vouched has ended
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	me, err := s.meFor(r, u)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if r.Header.Get(owedHeader) != "" {
		s.endBefore(r, token)
	}
	s.setCookie(w, r, token, expires)
	writeJSON(w, status, me)
}

// owedHeader is how a page says with a sign-in that somebody signed out there before, and the server did not hear of it. Only then: the same cookie
// can be in use in another place, as an iPhone may copy it for an app on the home screen.
const owedHeader = "X-KeptBox-Owed"

// endBefore ends the page's session whose cookie the new one takes the place of.
func (s *server) endBefore(r *http.Request, token string) {
	before := s.cookieToken(r)
	if before == "" || before == token {
		return
	}
	if _, sess, err := s.Auth.AuthenticateSession(r.Context(), before); err != nil || !sess.HasPage() {
		return
	}
	if err := s.Auth.DeleteSession(r.Context(), before); err != nil {
		s.Log.Warn("the session before this sign-in could not be ended", "err", err)
	}
}

func (s *server) setupStatus(w http.ResponseWriter, r *http.Request) {
	needs, err := s.Auth.NeedsSetup(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := setupState{NeedsSetup: needs}
	if needs {
		out.Database = s.databaseChoices(r.Context())
	}
	if needs && s.dataStaysToChoose() {
		// Only with something to choose. Nobody has signed in yet, so this says no more than
		// the size of the disks.
		if places := s.places(); len(places) > 1 {
			out.Places = places
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type setupState struct {
	NeedsSetup bool          `json:"needs_setup"`
	Places     []disks.Place `json:"places,omitempty"`
	// Which database, and whether it can be chosen here (K1730).
	Database *databaseChoice `json:"database,omitempty"`
}

// dataStaysToChoose is false once the place is decided: whoever runs the server named it, as Docker
// and the systemd unit do, or a disk was chosen and the signpost points there.
func (s *server) dataStaysToChoose() bool {
	return !s.Config.DataDirGiven && (s.Config.Signpost == "" || s.Config.Signpost == s.Config.DataDir)
}

func (s *server) places() []disks.Place {
	if s.Places != nil {
		return s.Places(s.Config.DataDir)
	}
	return disks.List(s.Config.DataDir)
}

// setupLocation is the first question of a new server, on a machine with more than one disk:
// where the data goes. It can only name a disk from the list, and only before anyone has an
// account, so it can reach nothing that the person doing the setup could not have chosen.
func (s *server) setupLocation(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "cross_origin", "cross-site request refused")
		return
	}
	var in struct {
		Path string `json:"path"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	s.setupMu.Lock() // checked and done with no first account made between (K1791)
	defer s.setupMu.Unlock()
	needs, err := s.Auth.NeedsSetup(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !needs || s.restarting || !s.dataStaysToChoose() || s.Restart == nil {
		s.fail(w, r, auth.ErrSetupDone)
		return
	}
	i := slices.IndexFunc(s.places(), func(p disks.Place) bool { return p.Path == in.Path })
	if i < 0 {
		writeError(w, http.StatusBadRequest, "invalid_input", "that disk is not one of the choices")
		return
	}
	place := s.places()[i]
	if place.Current {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !place.Writable {
		writeError(w, http.StatusForbidden, "disk_not_writable", "KeptBox has no permission to write to that disk")
		return
	}
	folder := disks.Folder(place)
	if config.IsFast(folder) {
		writeError(w, http.StatusConflict, "disk_not_usable", "KeptBox's database is in that folder of the disk; choose another disk")
		return
	}
	target := config.Config{DataDir: folder}
	had := config.HasData(folder) // with data it is a server coming back after a reinstall
	if !had {
		if err := target.EnsureDirs(); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if err := s.Config.HandFast(folder, had); err != nil {
		if errors.Is(err, config.ErrDiskMissing) {
			writeError(w, http.StatusConflict, "disk_not_usable", err.Error())
			return
		}
		s.fail(w, r, err)
		return
	}
	if !had && s.Config.FastDir == "" {
		f, err := os.OpenFile(target.DBPath(), os.O_CREATE|os.O_WRONLY, 0o640) // SQLite takes an empty file as new
		if err != nil {
			s.fail(w, r, err)
			return
		}
		f.Close()
	}
	signpost := s.Config.Signpost
	if signpost == "" {
		signpost = s.Config.DataDir
	}
	if err := config.PointTo(signpost, folder); err != nil {
		s.fail(w, r, err)
		return
	}
	s.Log.Info("the data will live on another disk; starting again there", "folder", folder)
	s.restarting = true
	writeJSON(w, http.StatusAccepted, map[string]string{"folder": folder})
	s.Restart()
}

func (s *server) setup(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "cross_origin", "cross-site request refused")
		return
	}
	var in auth.NewUser
	if !readJSON(w, r, &in) {
		return
	}
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.restarting { // the data or the database chosen is elsewhere: an account here would be lost
		s.fail(w, r, auth.ErrSetupDone)
		return
	}
	u, err := s.Auth.Setup(r.Context(), in, func(tx *sql.Tx, u auth.User) error {
		_, err := s.Drive.CreateRoot(r.Context(), tx, u.ID, u.Username)
		return err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.Log.Info("server set up", "admin", u.Username)
	s.startSession(w, r, u, auth.Proof{}, http.StatusCreated)
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "cross_origin", "cross-site request refused")
		return
	}
	var in struct {
		Login    string `json:"login"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	name := s.Auth.AccountKey(r.Context(), in.Login) // the account, however it was named (K1788)
	key := s.limitKey(r) + "|" + name
	held, ok := false, s.loginIPs.Allow(s.limitKey(r)) && s.logins.Allow(key)
	if ok {
		held = s.accountFails.Allow(name) // one of the account's, from anywhere; given back unless the password is wrong
		ok = held || s.knownAddress(r, name)
	}
	if !ok {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many sign-in attempts; wait a minute and try again")
		return
	}
	u, by, err := s.Auth.Login(r.Context(), in.Login, in.Password)
	if held && !errors.Is(err, auth.ErrBadCredentials) {
		s.accountFails.GiveBack(name)
	}
	if err != nil {
		if errors.Is(err, auth.ErrBadCredentials) {
			// Not what was typed as the name: people type their password there by mistake (review F12).
			s.Log.Warn("failed sign-in", "ip", s.clientIP(r))
		}
		s.fail(w, r, err)
		return
	}
	if !s.secondFactor(w, r, u, in.Code) {
		return
	}
	s.startSession(w, r, u, by, http.StatusOK)
}

// knownAddress says whether the account (as AccountKey names it) is signed in from where this request comes.
// Such an address goes on when somebody elsewhere has spent the account's tries: else a few wrong passwords a
// minute keep its owner out (L3). Its own limits, per client and per client and account, stay.
//
// The address is the one signed in from, not where the session was last used: else whoever took a session would
// make their own address a known one.
func (s *server) knownAddress(r *http.Request, account string) bool {
	id, ok := strings.CutPrefix(account, "account:")
	if !ok {
		return false
	}
	from, err := s.Auth.SessionAddresses(r.Context(), id)
	if err != nil {
		return false
	}
	here := s.limitKey(r)
	return slices.ContainsFunc(from, func(ip string) bool { return limitKeyOf(ip) == here })
}

// triesOf names the tries of somebody signed in, or who gave the right password: the account's, from anywhere,
// and at an address the account is signed in from that address's own. So tries spent elsewhere do not use up
// those at home, and the ones at home are counted as well.
func (s *server) triesOf(r *http.Request, id string) string {
	if s.knownAddress(r, "account:"+id) {
		return id + "|" + s.limitKey(r)
	}
	return id
}

// secondFactor checks the authenticator's code when the account has two-factor on: for a sign-in, and
// for anything that stands in for one (review A2). It answers false after writing why.
func (s *server) secondFactor(w http.ResponseWriter, r *http.Request, u auth.User, code string) bool {
	on, err := s.Auth.TOTPEnabled(r.Context(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return false
	}
	if !on {
		return true
	}
	if strings.TrimSpace(code) == "" {
		s.fail(w, r, auth.ErrTOTPRequired)
		return false
	}
	// Per account, from anywhere: six digits must not be guessed from many addresses, nor over days. A recovery
	// code is too long to guess, so it signs in whatever somebody else has spent (L3).
	isCode, tries := auth.IsTOTPCode(code), s.triesOf(r, u.ID)
	if isCode && !s.totpWrong.Allow(tries) {
		w.Header().Set("Retry-After", "2880")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many wrong codes today; use a recovery code")
		return false
	}
	if isCode && !s.totpTries.Allow(tries) {
		s.totpWrong.GiveBack(tries) // not read
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many sign-in attempts; wait a minute and try again")
		return false
	}
	err = s.Auth.TOTPVerify(r.Context(), u.ID, code)
	if isCode && !errors.Is(err, auth.ErrBadCode) {
		s.totpWrong.GiveBack(tries)
	}
	if err != nil {
		s.Log.Warn("failed two-factor code", "user", u.Username, "ip", s.clientIP(r))
		s.fail(w, r, err)
		return false
	}
	return true
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	// The app's token ends too: signing out must not leave its session alive on the server (review A1).
	// No same-origin check for it: a page cannot send another site's Bearer token.
	if v, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		if err := s.Auth.DeleteSession(r.Context(), strings.TrimSpace(v)); err != nil {
			s.fail(w, r, err) // it would live on, and nobody would know
			return
		}
	}
	if v := s.cookieToken(r); v != "" {
		if !sameOrigin(r) {
			writeError(w, http.StatusForbidden, "cross_origin", "cross-site request refused")
			return
		}
		// A page whose sign-out did not come through says so again later, with the key it took since. Somebody may have signed in with that one
		// meanwhile, in another tab: the cookie is theirs then, and the session that was meant ended as they did.
		if r.URL.Query().Has("earlier") {
			_, sess, err := s.Auth.AuthenticateSession(r.Context(), v)
			if err != nil && !errors.Is(err, auth.ErrSessionNotFound) {
				s.fail(w, r, err)
				return
			}
			if err == nil && sess.PageIs(r.Header.Get(pageHeader)) {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		if err := s.Auth.DeleteSession(r.Context(), v); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.clearCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) me(w http.ResponseWriter, r *http.Request) {
	me, err := s.meFor(r, userFrom(r.Context()))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, me)
}
