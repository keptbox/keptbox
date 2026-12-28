package desktop_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// 192.168.1.5 is on every network. A laptop taken to a café asks there every half a minute, and whoever has the address of the
// server at home would be sent the session.

// place is an address that stays the same while who answers there does not.
type place struct {
	*httptest.Server
	mu      sync.Mutex
	who     http.Handler
	session []string // the requests that brought the session, since somebody else is there
	asked   int
}

func (w *world) place() *place {
	w.t.Helper()
	to, _ := url.Parse(w.url)
	p := &place{who: httputil.NewSingleHostReverseProxy(to)}
	p.Server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		who := p.who
		p.mu.Unlock()
		who.ServeHTTP(rw, r)
	}))
	w.t.Cleanup(p.Close)
	return p
}

// taken puts somebody else there, who answers everything as the server would, but for what only the server can.
func (p *place) taken(proof func(w http.ResponseWriter, r *http.Request)) {
	p.mu.Lock()
	p.who = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.asked++
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			p.session = append(p.session, r.Method+" "+r.URL.Path)
		}
		p.mu.Unlock()
		if r.URL.Path == "/api/v1/server/proof" {
			proof(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok","root_id":"theirs","items":[],"total":0}`))
	})
	p.mu.Unlock()
	p.CloseClientConnections()
}

func (p *place) got() (sessions []string, asked int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string{}, p.session...), p.asked
}

func TestWhoeverHasTheServersAddressElsewhereGetsNoSession(t *testing.T) {
	for name, proof := range map[string]func(http.ResponseWriter, *http.Request){
		"a wrong answer": func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]string{"proof": strings.Repeat("f", 64)})
		},
		"no such thing": func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
		"yes to all":    func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>Welcome to our Wi-Fi</html>")) },
		"sent on":       func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/elsewhere", http.StatusFound) },
		"without end": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "99999999")
			w.Write(make([]byte, 1<<20))
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			p := w.place()
			c, err := desktop.Open(filepath.Join(t.TempDir(), "KeptBox", "desktop.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := c.SignIn(w.ctx, p.URL, "alice", "correct horse battery", ""); err != nil {
				t.Fatal(err)
			}
			if _, err := c.Remote().Root(w.ctx); err != nil {
				t.Fatalf("at home: %v", err)
			}
			at := p.who
			p.taken(proof)
			root, err := c.Remote().Root(w.ctx)
			if err == nil {
				t.Errorf("what it says is believed: %q", root)
			}
			if err != nil && !desktop.NotThere(err) {
				t.Errorf("it is not taken as the server being away: %v", err)
			}
			sessions, asked := p.got()
			if len(sessions) != 0 {
				t.Errorf("it was sent the session with %v", sessions)
			}
			if asked == 0 {
				t.Error("nobody was asked: the test shows nothing")
			}
			p.mu.Lock() // back home
			p.who = at
			p.mu.Unlock()
			p.CloseClientConnections()
			if _, err := c.Remote().Root(w.ctx); err != nil {
				t.Errorf("home again: %v", err)
			}
		})
	}
}

// The program was signed in before it asked for the proof: it learns it with the first pass, and has it when it starts again.
func TestAProgramSignedInBeforeLearnsTheProof(t *testing.T) {
	w := newWorld(t)
	p := w.place()
	settings := filepath.Join(t.TempDir(), "KeptBox", "desktop.json")
	kept, _ := json.Marshal(desktop.Settings{Server: p.URL, Token: w.r.Token(), Username: "alice", Root: w.root.ID, Folders: []desktop.Pair{{Local: w.local, RemoteID: w.synced.ID, RemotePath: "Laptop"}}})
	os.MkdirAll(filepath.Dir(settings), 0o700)
	if err := os.WriteFile(settings, kept, 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := desktop.Open(settings)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(w.ctx)
	ran := make(chan struct{})
	go func() { defer close(ran); c.Run(ctx) }()
	for end := time.Now().Add(20 * time.Second); c.Settings().HomeKey == ""; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the proof was not learned")
		}
	}
	cancel()
	<-ran
	p.taken(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	again, err := desktop.Open(settings)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := again.Remote().Root(w.ctx); err == nil {
		t.Error("somebody else is believed after a new start")
	}
	if sessions, _ := p.got(); len(sessions) != 0 {
		t.Errorf("the session was sent with %v", sessions)
	}
}

// A server from before there was a proof goes on as it did.
func TestAServerWithoutAProofIsUsedAsBefore(t *testing.T) {
	w := newWorld(t)
	p := w.place()
	inner := p.who
	p.who = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/server/") {
			http.NotFound(rw, r)
			return
		}
		inner.ServeHTTP(rw, r)
	})
	c, err := desktop.Open(filepath.Join(t.TempDir(), "KeptBox", "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, p.URL, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Remote().Root(w.ctx); err != nil || c.Settings().HomeKey != "" {
		t.Fatalf("%v, key %q", err, c.Settings().HomeKey)
	}
}

// A proxy that ends the connection after each answer: the proof is asked for, and the next connection is the one used.
func TestAServerThatEndsEachConnectionStillWorks(t *testing.T) {
	w := newWorld(t)
	p := w.place()
	inner := p.who
	p.who = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Connection", "close")
		inner.ServeHTTP(rw, r)
	})
	c, err := desktop.Open(filepath.Join(t.TempDir(), "KeptBox", "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, p.URL, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := c.Remote().Root(w.ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// Signing in elsewhere is to another server, or to the same one set up anew: what proves the old one does not stand in the way.
func TestSigningInLearnsTheProofAnew(t *testing.T) {
	one, two := newWorld(t), newWorld(t)
	p := one.place()
	c, err := desktop.Open(filepath.Join(t.TempDir(), "KeptBox", "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(one.ctx, p.URL, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	was := c.Settings().HomeKey
	to, _ := url.Parse(two.url)
	p.mu.Lock()
	p.who = httputil.NewSingleHostReverseProxy(to)
	p.mu.Unlock()
	p.CloseClientConnections()
	if _, err := c.Remote().Root(one.ctx); err == nil {
		t.Fatal("another server at the address is believed")
	}
	if err := c.SignIn(two.ctx, p.URL, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	if now := c.Settings().HomeKey; now == "" || now == was {
		t.Fatalf("the proof was not learned anew: %q, before %q", now, was)
	}
	if _, err := c.Remote().Root(two.ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.SignOut(); err != nil || c.Settings().HomeKey != "" {
		t.Fatalf("%v; after signing out the key stays: %q", err, c.Settings().HomeKey)
	}
}

// Nobody waits for ever for somebody who takes the call and says nothing.
func TestSomebodyWhoSaysNothingIsNotWaitedForLong(t *testing.T) {
	desktop.ProofWithin(t, 300*time.Millisecond)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	r := desktop.NewRemote("http://"+l.Addr().String(), "secret", nil)
	r.ProvenBy(strings.Repeat("ab", 32))
	began := time.Now()
	if _, err := r.Root(context.Background()); err == nil || !desktop.NotThere(err) {
		t.Fatalf("%v", err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Fatalf("waited %v", took)
	}
}
