package api

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/ids"
)

// Passkeys (WebAuthn): sign in with a fingerprint, face or phone instead of a
// password. Discoverable credentials, so no username is typed. The
// challenge of each ceremony is kept in memory for five minutes, tied to a
// short-lived cookie of the browser that started it, and used once.

const passkeyCookie = "kept_webauthn"

var errPasskeyHost = errors.New("passkeys need the server to be opened by its domain name over HTTPS (or as localhost), not by an IP address")

type ceremony struct {
	data    webauthn.SessionData
	userID  string // registration only, as is session
	session string
	expires time.Time
}

// ceremonies are the passkey questions asked and not answered yet. Anyone may ask for one to sign in, so
// there are never more than mostCeremonies, and what has passed is looked for now and then, not each time.
type ceremonies struct {
	mu    sync.Mutex
	m     map[string]ceremony
	swept time.Time
}

const (
	mostCeremonies = 20_000
	sweepEvery     = 10 * time.Second
)

func (c *ceremonies) put(cer ceremony) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]ceremony{}
	}
	if now := time.Now(); now.Sub(c.swept) >= sweepEvery {
		c.swept = now
		for k, v := range c.m {
			if now.After(v.expires) {
				delete(c.m, k)
			}
		}
	}
	for k := range c.m { // any one: whoever asked for it starts again
		if len(c.m) < mostCeremonies {
			break
		}
		delete(c.m, k)
	}
	id := ids.Token()
	c.m[id] = cer
	return id
}

// take returns the ceremony and forgets it: a challenge is answered once.
func (c *ceremonies) take(id string) (ceremony, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cer, ok := c.m[id]
	delete(c.m, id)
	if !ok || time.Now().After(cer.expires) {
		return ceremony{}, false
	}
	return cer, true
}

// webAuthnFor configures WebAuthn for the address the browser is using.
// Credentials are bound to the domain, so the server must be reached by
// name (or localhost); browsers refuse IP addresses.
func (s *server) webAuthnFor(r *http.Request) (*webauthn.WebAuthn, error) {
	host := r.Host
	hostname := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		hostname = h
	}
	hostname = strings.Trim(hostname, "[]")
	if hostname == "" || net.ParseIP(hostname) != nil {
		return nil, errPasskeyHost
	}
	scheme := "http"
	if s.isHTTPS(r) {
		scheme = "https"
	}
	if scheme == "http" && hostname != "localhost" {
		return nil, errPasskeyHost
	}
	return webauthn.New(&webauthn.Config{
		RPID:          hostname,
		RPDisplayName: "KeptBox",
		RPOrigins:     []string{scheme + "://" + host},
	})
}

func (s *server) setCeremony(w http.ResponseWriter, r *http.Request, cer ceremony) {
	http.SetCookie(w, &http.Cookie{
		Name: passkeyCookie, Value: s.passkeys.put(cer), Path: "/api/v1/", MaxAge: 300,
		HttpOnly: true, Secure: s.isHTTPS(r), SameSite: http.SameSiteStrictMode,
	})
}

func (s *server) takeCeremony(w http.ResponseWriter, r *http.Request) (ceremony, bool) {
	c, err := r.Cookie(passkeyCookie)
	http.SetCookie(w, &http.Cookie{Name: passkeyCookie, Value: "", Path: "/api/v1/", MaxAge: -1, HttpOnly: true,
		Secure: s.isHTTPS(r), SameSite: http.SameSiteStrictMode})
	if err != nil {
		return ceremony{}, false
	}
	return s.passkeys.take(c.Value)
}

func (s *server) passkeyError(w http.ResponseWriter, err error) {
	if errors.Is(err, errPasskeyHost) {
		writeError(w, http.StatusBadRequest, "passkey_host", err.Error())
		return
	}
	writeError(w, http.StatusBadRequest, "passkey_failed", "the passkey could not be verified; try again")
}

// --- Registration (signed in) -------------------------------------------------

func (s *server) beginPasskeyRegistration(w http.ResponseWriter, r *http.Request) {
	// The password again, as for two-step sign-in (K1780, audit A2): a session taken from someone must not
	// leave the taker a passkey of their own, which a change of password would not take away.
	var in lastingBody
	if !readJSON(w, r, &in) || !s.passwordAndCode(w, r, in) {
		return
	}
	wa, err := s.webAuthnFor(r)
	if err != nil {
		s.passkeyError(w, err)
		return
	}
	pu, err := s.Auth.PasskeyUserFor(r.Context(), userFrom(r.Context()))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var exclude []protocol.CredentialDescriptor
	for _, c := range pu.WebAuthnCredentials() {
		exclude = append(exclude, c.Descriptor())
	}
	options, data, err := wa.BeginRegistration(pu,
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithExclusions(exclude),
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationRequired,
		}))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setCeremony(w, r, ceremony{data: *data, userID: pu.User.ID, session: tokenFrom(r), expires: time.Now().Add(5 * time.Minute)})
	writeJSON(w, http.StatusOK, options)
}

func (s *server) finishPasskeyRegistration(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	cer, ok := s.takeCeremony(w, r)
	if !ok || cer.userID != u.ID || cer.session != tokenFrom(r) {
		s.passkeyError(w, errors.New("no registration in progress"))
		return
	}
	wa, err := s.webAuthnFor(r)
	if err != nil {
		s.passkeyError(w, err)
		return
	}
	pu, err := s.Auth.PasskeyUserFor(r.Context(), u)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	cred, err := wa.FinishRegistration(pu, cer.data, r)
	if err != nil {
		s.Log.Info("passkey registration refused", "user", u.Username, "err", err)
		s.passkeyError(w, err)
		return
	}
	p, err := s.Auth.AddPasskey(r.Context(), u.ID, tokenFrom(r), r.URL.Query().Get("name"), cred)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.Log.Info("passkey added", "user", u.Username, "name", p.Name)
	writeJSON(w, http.StatusCreated, p)
}

func (s *server) listPasskeys(w http.ResponseWriter, r *http.Request) {
	items, err := s.Auth.Passkeys(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) deletePasskey(w http.ResponseWriter, r *http.Request) {
	if err := s.Auth.DeletePasskey(r.Context(), userFrom(r.Context()).ID, r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Sign-in --------------------------------------------------------------------

func (s *server) beginPasskeyLogin(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "cross_origin", "cross-site request refused")
		return
	}
	if !s.loginIPs.Allow(s.limitKey(r)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many sign-in attempts; wait a minute and try again")
		return
	}
	wa, err := s.webAuthnFor(r)
	if err != nil {
		s.passkeyError(w, err)
		return
	}
	options, data, err := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setCeremony(w, r, ceremony{data: *data, expires: time.Now().Add(5 * time.Minute)})
	writeJSON(w, http.StatusOK, options)
}

func (s *server) finishPasskeyLogin(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "cross_origin", "cross-site request refused")
		return
	}
	cer, ok := s.takeCeremony(w, r)
	if !ok || cer.userID != "" {
		s.passkeyError(w, errors.New("no sign-in in progress"))
		return
	}
	wa, err := s.webAuthnFor(r)
	if err != nil {
		s.passkeyError(w, err)
		return
	}
	var found *auth.PasskeyUser
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		pu, err := s.Auth.PasskeyUserByHandle(r.Context(), userHandle)
		if err != nil {
			return nil, err
		}
		found = pu
		return pu, nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	_, cred, err := wa.FinishPasskeyLogin(handler, cer.data, r)
	if err != nil || found == nil {
		s.Log.Warn("failed passkey sign-in", "ip", s.clientIP(r), "err", err)
		s.passkeyError(w, fmt.Errorf("passkey sign-in: %w", err))
		return
	}
	// A sign counter that goes backwards means the key may have been copied.
	if cred.Authenticator.CloneWarning {
		s.Log.Error("passkey sign counter went backwards; refusing", "user", found.User.Username)
		writeError(w, http.StatusForbidden, "passkey_cloned", "this passkey looks like a copy; sign in with your password and remove it")
		return
	}
	if found.User.Disabled {
		s.fail(w, r, auth.ErrDisabled)
		return
	}
	if err := s.Auth.UpdatePasskeyUse(r.Context(), found.User.ID, cred); err != nil {
		s.fail(w, r, err)
		return
	}
	s.startSession(w, r, found.User, auth.Proof{}, http.StatusOK) // passkeys outlive a new password
}
