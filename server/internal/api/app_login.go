package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
)

// Signing in to the app through this server's own page in the browser (ADR 0023). That is how the
// app gets passkeys: a browser can use them with no setup, while an app can only on servers that
// publish its signature, and every self-hosted server would have to.
//
// It is PKCE. The app keeps a secret and sends its hash. The page, where the person is signed in and
// says yes, gets a one-time code for that hash and hands it to the app through a keptbox:// link.
// Any app can claim that scheme, so the code alone is worth nothing: it takes the secret too,
// which never left the app that started this.

const appCodeLife = 2 * time.Minute

// mostAppCodes is how many codes of one account wait at once; the oldest gives way. Nobody signs in to so many
// phones in two minutes.
const mostAppCodes = 10

var (
	errAppChallenge = errors.New("this sign-in request is not valid")
	errAppCode      = errors.New("this sign-in has expired; start again in the app")
	appChallenge    = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	appVerifier     = regexp.MustCompile(`^[A-Za-z0-9_-]{43,128}$`)
)

type appGrant struct {
	userID, challenge string
	session           string // the token of the session that asked: the code ends with it (L2)
	expires           time.Time
}

type appCodes struct {
	mu     sync.Mutex
	grants map[[sha256.Size]byte]appGrant
}

func (c *appCodes) add(code string, g appGrant, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.grants == nil {
		c.grants = map[[sha256.Size]byte]appGrant{}
	}
	var oldest [sha256.Size]byte
	theirs := 0
	for k, have := range c.grants {
		switch {
		case now.After(have.expires):
			delete(c.grants, k)
		case have.userID == g.userID:
			if theirs++; theirs == 1 || have.expires.Before(c.grants[oldest].expires) {
				oldest = k
			}
		}
	}
	if theirs >= mostAppCodes {
		delete(c.grants, oldest)
	}
	g.expires = now.Add(appCodeLife)
	c.grants[sha256.Sum256([]byte(code))] = g
}

// take returns the grant of a code, once: a wrong secret uses it up too.
func (c *appCodes) take(code string) (appGrant, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := sha256.Sum256([]byte(code))
	g, ok := c.grants[key]
	delete(c.grants, key)
	return g, ok
}

// appCode is called by the page, for the person signed in there.
func (s *server) appCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Challenge string `json:"challenge"`
		UserID    string `json:"user_id"` // whom the page named
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.UserID != "" && in.UserID != userFrom(r.Context()).ID {
		writeError(w, http.StatusConflict, "conflict", "somebody else is signed in now; open the page again")
		return
	}
	if !appChallenge.MatchString(in.Challenge) {
		s.fail(w, r, errAppChallenge)
		return
	}
	raw := make([]byte, 32)
	rand.Read(raw)
	code := base64.RawURLEncoding.EncodeToString(raw)
	s.appCodes.add(code, appGrant{userID: userFrom(r.Context()).ID, challenge: in.Challenge, session: tokenFrom(r)}, time.Now())
	writeJSON(w, http.StatusOK, map[string]string{"code": code})
}

// appToken is called by the app, with the code and its secret. It answers like a sign-in.
func (s *server) appToken(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) { // the app sends no such headers; another site's page does
		writeError(w, http.StatusForbidden, "cross_origin", "cross-site request refused")
		return
	}
	var in struct {
		Code     string `json:"code"`
		Verifier string `json:"verifier"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !s.loginIPs.Allow(s.limitKey(r)) {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many sign-in attempts; wait a minute and try again")
		return
	}
	grant, ok := s.appCodes.take(in.Code)
	sum := sha256.Sum256([]byte(in.Verifier))
	hash := base64.RawURLEncoding.EncodeToString(sum[:])
	if !ok || time.Now().After(grant.expires) || !appVerifier.MatchString(in.Verifier) || subtle.ConstantTimeCompare([]byte(hash), []byte(grant.challenge)) != 1 {
		s.Log.Warn("failed app sign-in", "ip", s.clientIP(r))
		s.fail(w, r, errAppCode)
		return
	}
	u, err := s.Auth.User(r.Context(), grant.userID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if u.Disabled {
		s.fail(w, r, auth.ErrDisabled)
		return
	}
	// Not the app's own yet: a browser's session vouched for it, and a stolen one could have (review
	// F1). The account password, typed once in the app, makes it so (POST /auth/app-confirm).
	//
	// The session that asked must still be there: else whoever took one keeps a code ready and is back in
	// after "sign out everywhere", a new password or an administrator's reset (L2).
	s.startSessionAs(w, r, u, auth.VouchedBy(grant.session), http.StatusOK, false)
}
