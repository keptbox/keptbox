package desktop_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/desktop"
)

// What changes on the server (the web, the phone) comes here at once, not at the next round: the client
// listens to the server's stream of changes (K1814).
func TestWhatChangesThereComesAtOnce(t *testing.T) {
	w := newWorld(t)
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	c.SignIn(w.ctx, w.url, "alice", "correct horse battery", "")
	c.Interval = time.Hour // no round comes: only the stream can bring it
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	go c.Run(ctx)
	c.Choose(w.local, w.synced.ID, "Laptop")
	eventually(t, "the first pass", func() bool { return c.Status().State == desktop.Idle && !c.Status().Last.IsZero() })
	time.Sleep(3 * time.Second) // the stream is open (it waits at most 2 s for a folder to be chosen)
	w.upload(w.synced, "from the web.txt", "uploaded in a browser")
	eventually(t, "brought here at once", func() bool { got, ok := w.read("from the web.txt"); return ok && got == "uploaded in a browser" })
	// A second change, later: the stream is still there.
	w.upload(w.synced, "and another.txt", "later")
	eventually(t, "the next one too", func() bool { _, ok := w.read("and another.txt"); return ok })
}

func code(secret string, at time.Time) string {
	raw, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(at.Unix()/30))
	m := hmac.New(sha1.New, raw)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[off:off+4])&0x7fffffff)%1_000_000)
}

// With two-step sign-in on, the name and password are asked first, then the code: the client tells the
// window which it is, a wrong password, the code wanted, or a wrong code (K1813).
func TestTwoStepSignInAsksForTheCodeAfterThePassword(t *testing.T) {
	w := newWorld(t)
	a := auth.New(w.db)
	session, _, err := a.CreateSession(w.ctx, w.user.ID, auth.Proof{}, auth.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	secret, _, err := a.TOTPStart(w.ctx, w.user, session, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	spare, err := a.TOTPConfirm(w.ctx, w.user.ID, session, code(secret, time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	if err := c.SignIn(w.ctx, w.url, "alice", "not it", ""); err == nil || desktop.NeedsCode(err) {
		t.Fatalf("a wrong password asked for the code: %v", err)
	}
	err = c.SignIn(w.ctx, w.url, "alice", "correct horse battery", "")
	if !desktop.NeedsCode(err) || desktop.BadCode(err) {
		t.Fatalf("the code was not asked for: %v", err)
	}
	if c.Status().State != desktop.SignedOut {
		t.Fatal("signed in without the code")
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", "12345678"); !desktop.BadCode(err) {
		t.Fatalf("a wrong code: %v", err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", spare[0]); err != nil {
		t.Fatal(err)
	}
	if c.Status().State != desktop.Choosing {
		t.Fatalf("%v", c.Status().State)
	}
}

// refuseStream turns the first stream down, as a network down for a moment does; while_ runs then.
type refuseStream struct {
	refused atomic.Bool
	while_  func()
}

func (f *refuseStream) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path == "/api/v1/events" && f.refused.CompareAndSwap(false, true) {
		f.while_()
		return nil, errors.New("the network went away")
	}
	return http.DefaultTransport.RoundTrip(r)
}

// What changed while the stream was down is brought when it is up again, with no round to wait for.
func TestWhatChangedWhileTheStreamWasDownComesWhenItIsBack(t *testing.T) {
	w := newWorld(t)
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	c.SignIn(w.ctx, w.url, "alice", "correct horse battery", "")
	c.Choose(w.local, w.synced.ID, "Laptop")
	c.UseHTTP(&http.Client{Transport: &refuseStream{while_: func() {
		// After the first pass, which would bring it anyway: only the stream coming back can bring it now.
		for c.Status().Last.IsZero() {
			time.Sleep(20 * time.Millisecond)
		}
		w.upload(w.synced, "meanwhile.txt", "while it was down")
	}}})
	c.Interval = time.Hour
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	go c.Run(ctx)
	eventually(t, "brought once the stream is back", func() bool { _, ok := w.read("meanwhile.txt"); return ok })
}
