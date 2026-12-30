package auth

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// Keys have an end, and a flood of new ones does not push out who has spent their tries.
func TestAFloodOfKeysKeepsWhoIsHeldBack(t *testing.T) {
	defer func(was int) { mostBuckets = was }(mostBuckets)
	mostBuckets = 2000
	l := NewLimiter(1, 30)
	at := time.Unix(1_000_000, 0)
	l.now = func() time.Time { return at }
	for l.Allow("guesser") {
	}
	for i := range 10_000 {
		l.Allow(fmt.Sprint(i))
	}
	if len(l.buckets) > mostBuckets {
		t.Errorf("%d keys", len(l.buckets))
	}
	if l.Available("guesser") {
		t.Error("the one held back was forgotten")
	}
}

// What is given back can be used, and never adds up to more than there was.
func TestGivingBack(t *testing.T) {
	l := NewLimiter(0, 2)
	l.Allow("a")
	l.GiveBack("a")
	l.GiveBack("a")
	l.GiveBack("nobody")
	if !l.Allow("a") || !l.Allow("a") || l.Allow("a") {
		t.Error("not two")
	}
}

func service(t *testing.T) (*Service, User) {
	t.Helper()
	dir := t.TempDir()
	d := dbtest.Open(t, filepath.Join(dir, "db.sqlite"))
	if _, err := migrate.Run(t.Context(), d, migrate.Embedded(), filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	s := New(d)
	u, err := s.Setup(t.Context(), NewUser{Username: "alice", Email: "a@example.com", Password: "the first password"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s, u
}

func session(t *testing.T, s *Service, u User) string {
	t.Helper()
	token, _, err := s.CreateSession(t.Context(), u.ID, Proof{}, SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func code(t *testing.T, s *Service, secret string) string {
	t.Helper()
	raw, err := totpB32.DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	return hotp(raw, s.now().Unix()/totpPeriod)
}

// Confirmed twice at once, only one set of recovery codes is shown: those of the other would not work.
func TestTwoFactorIsTurnedOnOnce(t *testing.T) {
	s, u := service(t)
	here := session(t, s, u)
	secret, _, err := s.TOTPStart(t.Context(), u, here, "the first password")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var all sync.WaitGroup
	var shown [][]string
	first, start := code(t, s, secret), make(chan struct{})
	// Each waits until all have seen that it is not on yet: the clock is looked at right after that.
	const at = 12
	now, seen := s.now, sync.WaitGroup{}
	var looks atomic.Int64
	seen.Add(at)
	s.now = func() time.Time {
		if looks.Add(1) <= at {
			seen.Done()
			seen.Wait()
		}
		return now()
	}
	for range at {
		all.Add(1)
		go func() {
			defer all.Done()
			<-start
			codes, err := s.TOTPConfirm(t.Context(), u.ID, here, first)
			if err == nil {
				mu.Lock()
				shown = append(shown, codes)
				mu.Unlock()
			} else if !errors.Is(err, ErrTOTPOn) {
				t.Error(err)
			}
		}()
	}
	close(start)
	all.Wait()
	if len(shown) != 1 {
		t.Fatalf("shown %d times", len(shown))
	}
	if err := s.TOTPVerify(t.Context(), u.ID, shown[0][0]); err != nil {
		t.Errorf("a recovery code shown: %v", err)
	}
}

// A set-up begun in another window does not turn off what was turned on meanwhile.
func TestAnotherSetUpDoesNotTurnTwoFactorOff(t *testing.T) {
	for range 8 {
		s, u := service(t)
		secret, _, err := s.TOTPStart(t.Context(), u, session(t, s, u), "the first password")
		if err != nil {
			t.Fatal(err)
		}
		stop := make(chan struct{})
		var all sync.WaitGroup
		for range 6 {
			all.Add(1)
			go func() {
				defer all.Done()
				for {
					select {
					case <-stop:
						return
					default:
						s.TOTPStart(t.Context(), u, session(t, s, u), "the first password")
					}
				}
			}()
		}
		on := false
		for range 40 { // each new set-up changes the secret: the code is of the one there now
			s.db.QueryRow(`SELECT secret FROM totp`).Scan(&secret)
			if _, err := s.TOTPConfirm(t.Context(), u.ID, session(t, s, u), code(t, s, secret)); err == nil {
				on = true
				break
			}
		}
		time.Sleep(60 * time.Millisecond)
		close(stop)
		all.Wait()
		if still, err := s.TOTPEnabled(t.Context(), u.ID); err != nil || still != on {
			t.Fatalf("turned on %v, on %v (%v)", on, still, err)
		}
	}
}
