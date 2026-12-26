package api

import (
	"errors"
	"net/http"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/backup"
)

func (s *server) totpStatus(w http.ResponseWriter, r *http.Request) {
	on, err := s.Auth.TOTPEnabled(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": on})
}

type passwordBody struct {
	Password string `json:"password"`
}

// lastingBody is for what outlives the session that did it: a passkey, an app password, two-factor turned off.
// The password and, with two-factor on, a code: else a session and the password got around it (L4).
type lastingBody struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (s *server) passwordAndCode(w http.ResponseWriter, r *http.Request, in lastingBody) bool {
	return s.passwordAgain(w, r, in.Password) && s.secondFactor(w, r, userFrom(r.Context()), in.Code)
}

// allowPassword limits guessing of the password through these routes: from one address, and from all of them
// together. The second count is apart from the one of signing in, which a stolen session must not use up.
//
// A try is taken here, and checked gives it back unless what came of it was a wrong password: counted only
// afterwards, a hundred at once would all pass.
func (s *server) allowPassword(w http.ResponseWriter, r *http.Request) (checked func(error), ok bool) {
	me := userFrom(r.Context()).ID
	tries := s.triesOf(r, me)
	if s.logins.Allow(s.limitKey(r)+"|totp|"+me) && s.againFails.Allow(tries) {
		return func(err error) {
			if !errors.Is(err, auth.ErrWrongPassword) && !errors.Is(err, backup.ErrWrongKey) {
				s.againFails.GiveBack(tries)
			}
		}, true
	}
	w.Header().Set("Retry-After", "60")
	writeError(w, http.StatusTooManyRequests, "rate_limited", "too many attempts; wait a minute and try again")
	return nil, false
}

func (s *server) totpStart(w http.ResponseWriter, r *http.Request) {
	var in passwordBody
	if !readJSON(w, r, &in) {
		return
	}
	checked, ok := s.allowPassword(w, r)
	if !ok {
		return
	}
	secret, uri, err := s.Auth.TOTPStart(r.Context(), userFrom(r.Context()), tokenFrom(r), in.Password)
	checked(err)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"secret": secret, "uri": uri})
}

func (s *server) totpConfirm(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	checked, ok := s.allowPassword(w, r)
	if !ok {
		return
	}
	codes, err := s.Auth.TOTPConfirm(r.Context(), userFrom(r.Context()).ID, tokenFrom(r), in.Code)
	checked(err)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

func (s *server) totpDisable(w http.ResponseWriter, r *http.Request) {
	var in lastingBody
	if !readJSON(w, r, &in) || !s.passwordAndCode(w, r, in) {
		return
	}
	if err := s.Auth.TOTPDisable(r.Context(), userFrom(r.Context()).ID, tokenFrom(r), in.Password); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
