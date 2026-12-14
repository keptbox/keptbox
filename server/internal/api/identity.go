package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"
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

// homeProof signs the text it is given. It says nothing about anyone, so it needs no sign-in.
func (s *server) homeProof(w http.ResponseWriter, r *http.Request) {
	nonce := r.URL.Query().Get("nonce")
	if !proofNonce.MatchString(nonce) {
		writeError(w, http.StatusBadRequest, "bad_request", "nonce must be 16 to 128 letters, digits, - or _")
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
