package auth_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

func accounts(t *testing.T) (*sql.DB, *auth.Service, auth.User, auth.User) {
	t.Helper()
	dir := t.TempDir()
	d := dbtest.Open(t, filepath.Join(dir, "db.sqlite"))
	if _, err := migrate.Run(t.Context(), d, migrate.Embedded(), filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	s := auth.New(d)
	admin, err := s.Setup(t.Context(), auth.NewUser{Username: "alice", Email: "a@example.com", Password: "the first password"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	bob, err := s.CreateUser(t.Context(), auth.NewUser{Username: "bob", Email: "b@example.com", Password: "bob's old password"}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	return d, s, admin, bob
}

// Whoever knows the old password and is signing in while it is changed does not stay in: the sign-in has checked the
// password already, and the session it makes would come after all sessions were ended.
func TestASignInWithAPasswordThatIsNoMoreMakesNoSession(t *testing.T) {
	next, yes := "what the administrator set", true
	for name, end := range map[string]func(*auth.Service, auth.User, auth.User) error{
		"an administrator's reset": func(s *auth.Service, admin, bob auth.User) error {
			_, err := s.UpdateUser(t.Context(), admin.ID, bob.ID, auth.UserChange{Password: &next})
			return err
		},
		"a new password": func(s *auth.Service, admin, bob auth.User) error {
			return s.ChangePassword(t.Context(), bob.ID, "bob's old password", next, "", false)
		},
		"the account turned off": func(s *auth.Service, admin, bob auth.User) error {
			_, err := s.UpdateUser(t.Context(), admin.ID, bob.ID, auth.UserChange{Disabled: &yes})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, s, admin, bob := accounts(t)
			u, by, err := s.Login(t.Context(), "bob", "bob's old password")
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := s.CreateSession(t.Context(), u.ID, by, auth.SessionMeta{}); err != nil {
				t.Fatalf("nothing has changed yet: %v", err)
			}
			if err := end(s, admin, bob); err != nil {
				t.Fatal(err)
			}
			if token, _, err := s.CreateSession(t.Context(), u.ID, by, auth.SessionMeta{}); err == nil {
				_, err := s.Authenticate(t.Context(), token)
				t.Fatalf("a session came of it (it opens the account: %v)", err == nil)
			}
			if at, err := s.SessionAddresses(t.Context(), bob.ID); err != nil || len(at) != 0 {
				t.Fatalf("sessions left: %v %v", at, err)
			}
		})
	}
}

// What outlives a session is not made by one that has just ended: the request was let in, and then the password
// was changed or everybody else signed out.
func TestASessionThatHasEndedMakesNoWayIn(t *testing.T) {
	_, s, _, bob := accounts(t)
	in := func() string {
		token, _, err := s.CreateSession(t.Context(), bob.ID, auth.Proof{}, auth.SessionMeta{})
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	thief, own := in(), in()
	key := func(id string) *webauthn.Credential { return &webauthn.Credential{ID: []byte(id)} }
	if _, _, err := s.CreateSession(t.Context(), bob.ID, auth.VouchedBy(own), auth.SessionMeta{}); err != nil {
		t.Fatalf("vouched for by one that is there: %v", err)
	}
	if err := s.SignOutOthers(t.Context(), bob.ID, own); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateAppPassword(t.Context(), bob.ID, thief, "mine now"); !errors.Is(err, auth.ErrSessionNotFound) {
		t.Errorf("an app password: %v", err)
	}
	if _, err := s.AddPasskey(t.Context(), bob.ID, thief, "mine now", key("a")); !errors.Is(err, auth.ErrSessionNotFound) {
		t.Errorf("a passkey: %v", err)
	}
	if _, _, err := s.CreateSession(t.Context(), bob.ID, auth.VouchedBy(thief), auth.SessionMeta{}); !errors.Is(err, auth.ErrSessionNotFound) {
		t.Errorf("another session: %v", err)
	}
	if n, err := s.AppPasswords(t.Context(), bob.ID); err != nil || len(n) != 0 {
		t.Errorf("app passwords: %v %v", n, err)
	}
	if n, err := s.Passkeys(t.Context(), bob.ID); err != nil || len(n) != 0 {
		t.Errorf("passkeys: %v %v", n, err)
	}
	if _, _, err := s.CreateAppPassword(t.Context(), bob.ID, own, "laptop"); err != nil {
		t.Errorf("one's own: %v", err)
	}
	if _, err := s.AddPasskey(t.Context(), bob.ID, own, "phone", key("b")); err != nil {
		t.Errorf("one's own: %v", err)
	}
}

// Nobody is vouched for by another person's session.
func TestASessionVouchesForItsOwnAccountOnly(t *testing.T) {
	_, s, admin, bob := accounts(t)
	token, _, err := s.CreateSession(t.Context(), bob.ID, auth.Proof{}, auth.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateSession(t.Context(), admin.ID, auth.VouchedBy(token), auth.SessionMeta{}); !errors.Is(err, auth.ErrSessionNotFound) {
		t.Fatalf("a session of the administrator: %v", err)
	}
}

// The new password and the end of the app passwords are one thing: when the second cannot be, neither is, and the
// person is told so with the old password still theirs, rather than believing that the old ways in are closed.
func TestAPasswordChangeEndsTheAppPasswordsOrChangesNothing(t *testing.T) {
	d, s, _, bob := accounts(t)
	own, _, err := s.CreateSession(t.Context(), bob.ID, auth.Proof{}, auth.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	_, secret, err := s.CreateAppPassword(t.Context(), bob.ID, own, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	if dbtest.OnPostgres() {
		t.Skip("the trigger is SQLite's")
	}
	if _, err := d.Exec(`CREATE TRIGGER no BEFORE DELETE ON app_passwords BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.ChangePassword(t.Context(), bob.ID, "bob's old password", "bob's new password", own, false); err == nil {
		t.Fatal("no error")
	}
	if _, _, err := s.Login(t.Context(), "bob", "bob's old password"); err != nil {
		t.Errorf("the old password: %v", err)
	}
	if _, err := d.Exec(`DROP TRIGGER no`); err != nil {
		t.Fatal(err)
	}
	if err := s.ChangePassword(t.Context(), bob.ID, "bob's old password", "bob's new password", own, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AuthenticateApp(t.Context(), "bob", secret); err != nil {
		t.Errorf("kept when asked to: %v", err)
	}
	if err := s.ChangePassword(t.Context(), bob.ID, "bob's new password", "bob's third password", own, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AuthenticateApp(t.Context(), "bob", secret); err == nil {
		t.Error("the app password still works")
	}
}
