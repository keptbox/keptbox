package auth

import (
	"errors"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
)

// Checking a password takes a moment, in which the session that asks may be signed out: what it asked for is then not done.
func TestAnEndedSessionChangesNoWayIn(t *testing.T) {
	s, u := service(t)
	here, gone := session(t, s, u), session(t, s, u)
	const password = "the first password"
	begun, _, err := s.TOTPStart(t.Context(), u, gone, password)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SignOutOthers(t.Context(), u.ID, here); err != nil {
		t.Fatal(err)
	}
	refused := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, ErrSessionNotFound) {
			t.Errorf("%s: %v", what, err)
		}
	}
	refused("a new password", s.ChangePassword(t.Context(), u.ID, password, "what the thief wanted", gone, false))
	_, err = s.TOTPConfirm(t.Context(), u.ID, gone, code(t, s, begun))
	refused("two-factor on", err)
	secret, _, err := s.TOTPStart(t.Context(), u, here, password)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.TOTPStart(t.Context(), u, gone, password)
	refused("two-factor begun", err)
	if _, err := s.TOTPConfirm(t.Context(), u.ID, session(t, s, u), code(t, s, secret)); !errors.Is(err, ErrTOTPBegin) {
		t.Error("finished by another session:", err)
	}
	if _, err := s.TOTPConfirm(t.Context(), u.ID, here, code(t, s, secret)); err != nil {
		t.Fatal("the secret of whoever is still there was replaced:", err)
	}
	refused("two-factor off", s.TOTPDisable(t.Context(), u.ID, gone, password))
	if on, err := s.TOTPEnabled(t.Context(), u.ID); err != nil || !on {
		t.Error("two-factor is off", err)
	}
	if _, err := s.Authenticate(t.Context(), here); err != nil {
		t.Error("whoever signed it out was signed out by it:", err)
	}
}

// A passkey deleted while its answer was on its way signs nobody in.
func TestADeletedPasskeySignsNobodyIn(t *testing.T) {
	s, u := service(t)
	cred := &webauthn.Credential{ID: []byte("a credential")}
	k, err := s.AddPasskey(t.Context(), u.ID, session(t, s, u), "Laptop", cred)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdatePasskeyUse(t.Context(), u.ID, cred); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePasskey(t.Context(), u.ID, k.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdatePasskeyUse(t.Context(), u.ID, cred); !errors.Is(err, ErrBadCredentials) {
		t.Error(err)
	}
}
