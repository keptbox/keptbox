package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/keptbox/keptbox/server/internal/nearby"
)

// The app prefers the home address, where the disk is a few metres away. But it must not hand its
// session to whatever answers at 192.168.1.5 on someone else's Wi-Fi. So an address has to prove
// that it is this server first, with a key the app got over its signed-in connection. Nothing
// secret travels: the app sends a random text, and the server signs it (ADR 0026).

const homeProofPrefix = "keptbox-home:"

var proofNonce = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

func (s *server) homeKey(ctx context.Context) ([]byte, error) {
	var stored string
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = 'home_key'`).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO server_settings (key, value) VALUES ('home_key', ?) ON CONFLICT DO NOTHING`, hex.EncodeToString(key)); err != nil {
			return nil, err
		}
		// Two first requests at once: use whichever was stored.
		err = s.DB.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = 'home_key'`).Scan(&stored)
	}
	if err != nil {
		return nil, err
	}
	return hex.DecodeString(stored)
}

// getHomeKey gives the key to someone signed in: they can only ever use it to recognise this server.
func (s *server) getHomeKey(w http.ResponseWriter, r *http.Request) {
	key, err := s.homeKey(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// The public address goes with it: an app signed in at a home address learns from it where to go
	// when away, instead of keeping the home address as the only one (it is in every link anyway).
	writeJSON(w, http.StatusOK, map[string]string{"key": hex.EncodeToString(key), "public_url": strings.TrimRight(s.Config.PublicURL, "/")})
}

// homeProof signs the text it is given, for whoever is near. It says nothing about anyone, so it needs no sign-in.
func (s *server) homeProof(w http.ResponseWriter, r *http.Request) {
	nonce := r.URL.Query().Get("nonce")
	if !proofNonce.MatchString(nonce) {
		writeError(w, http.StatusBadRequest, "bad_request", "nonce must be 16 to 128 letters, digits, - or _")
		return
	}
	if s.askedFromAfar(r) {
		writeError(w, http.StatusForbidden, "not_near", "this is only answered on the network the server is in")
		return
	}
	key, err := s.homeKey(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(homeProofPrefix + nonce))
	writeJSON(w, http.StatusOK, map[string]string{"proof": hex.EncodeToString(mac.Sum(nil))})
}

// askedFromAfar says whether the question comes over the internet, where nobody needs the answer: the app asks it at a home
// address, or at one of Tailscale's. Somebody who has the home address on another network could else pass it on to the server's
// public address, give the app its answer, and be sent the session (ADR 0026).
//
// What a proxy wrote about who asks is looked at whether or not the proxy is a trusted one: a word too many here
// only refuses.
func (s *server) askedFromAfar(r *http.Request) bool {
	if s.atPublicHTTPS(r) {
		return true
	}
	if r.Header.Get("Tailscale-Funnel-Request") != "" || s.mute.has(r) {
		return true
	}
	from := append(whoAsks(r), r.RemoteAddr)
	var own []netip.Prefix
	return slices.ContainsFunc(from, func(who string) bool {
		a, ok := nearby.Parse(who)
		if !ok || nearby.Is(a, nil) {
			return false
		}
		if own == nil {
			own = nearby.Own()
		}
		return !nearby.Is(a, own)
	})
}

// whoAsks is what proxies wrote about who asks.
func whoAsks(r *http.Request) (from []string) {
	for _, name := range []string{"X-Forwarded-For", "X-Real-Ip", "Cf-Connecting-Ip", "True-Client-Ip"} {
		from = append(from, strings.Split(strings.Join(r.Header.Values(name), ","), ",")...)
	}
	for _, m := range forwardedFor.FindAllStringSubmatch(strings.Join(r.Header.Values("Forwarded"), ","), -1) {
		from = append(from, m[1])
	}
	return slices.DeleteFunc(from, func(who string) bool { return strings.TrimSpace(who) == "" })
}

// muteProxies are the addresses of proxies that do not write down who asks. Everybody on the internet seems to be at the proxy's own address then,
// which is a near one, and what a request says of itself is the stranger's own word.
type muteProxies struct {
	mu sync.Mutex
	at map[string]bool
}

func proxyAt(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (m *muteProxies) has(r *http.Request) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.at[proxyAt(r)]
}

// learnMute looks at a request of somebody signed in: KeptBox itself speaks no https, so one at the public https address came through a proxy. A
// stranger's request teaches nothing, or anybody could keep the phones at home from their home address.
func (s *server) learnMute(r *http.Request) {
	if !s.atPublicHTTPS(r) {
		return
	}
	at, says := proxyAt(r), len(whoAsks(r)) > 0
	s.mute.mu.Lock()
	defer s.mute.mu.Unlock()
	if s.mute.at[at] == !says {
		return
	}
	if says { // it was set up better meanwhile
		delete(s.mute.at, at)
		return
	}
	if len(s.mute.at) >= 100 {
		return
	}
	if s.mute.at == nil {
		s.mute.at = map[string]bool{}
	}
	s.mute.at[at] = true
	s.Log.Warn("the proxy in front of KeptBox does not say who asks: it should set X-Forwarded-For. Until then phones do not use the home address through it", "proxy", at)
}

// atPublicHTTPS says whether a request was sent to the public address, where whoever asks knows the server by its certificate.
func (s *server) atPublicHTTPS(r *http.Request) bool {
	if !s.publicHost(r) {
		return false
	}
	u, err := url.Parse(s.Config.PublicURL)
	return err == nil && u.Scheme == "https" && !nearby.Host(u.Hostname())
}

var forwardedFor = regexp.MustCompile(`(?i)\bfor="?([^",;\s]+)`)
