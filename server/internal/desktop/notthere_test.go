package desktop_test

import (
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// cutOff is a network that answers until there is an error.
type cutOff struct {
	err     error
	missing string // "not found" is the answer to these: a method and the end of the address
}

func (c *cutOff) RoundTrip(r *http.Request) (*http.Response, error) {
	if c.missing != "" && strings.HasSuffix(r.Method+" "+r.URL.Path, c.missing) {
		return &http.Response{StatusCode: 404, Header: http.Header{"Content-Type": {"application/json"}}, Request: r,
			Body: io.NopCloser(strings.NewReader(`{"error":{"code":"not_found","message":"not found"}}`))}, nil
	}
	if c.err != nil {
		return nil, c.err
	}
	return http.DefaultTransport.RoundTrip(r)
}

// 2026-12-24, the owner, of the window on the Mac while the server was off: "connection refused". Signing in said it in our words
// already; the state of the folders showed the system's.
func TestAPassWithoutAServerSaysSoInOurWords(t *testing.T) {
	w := newWorld(t)
	c, err := desktop.Open(filepath.Join(t.TempDir(), "KeptBox", "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	w.write("mine.txt", "here first")
	if err := c.Choose(w.local, w.synced.ID, "Laptop"); err != nil {
		t.Fatal(err)
	}
	line := &cutOff{}
	c.UseHTTP(&http.Client{Transport: line})
	c.Pass(w.ctx)
	if st := c.Status(); st.Err != "" {
		t.Fatalf("with the server there: %q", st.Err)
	}
	line.err = &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connect: connection refused")}
	c.Pass(w.ctx)
	st := c.Status()
	if st.State != desktop.Trouble || st.Err != desktop.NotThereWords {
		t.Errorf("%v: %q", st.State, st.Err)
	}
	if len(st.Folders) != 1 || st.Folders[0].Err != desktop.NotThereWords {
		t.Errorf("%+v", st.Folders)
	}
	// Any other trouble keeps its own words: they are what tells one from another.
	line.err = errors.New("tls: bad certificate")
	c.Pass(w.ctx)
	if st := c.Status(); st.State != desktop.Trouble || st.Err == desktop.NotThereWords || st.Err == "" {
		t.Errorf("%v: %q", st.State, st.Err)
	}
}

// 2026-12-26, the owner: the kept folder had been deleted on the server, and the window said "not found" and no more. Nothing is deleted
// here, both ways of keeping it, and brought back there it goes on by itself.
func TestAFolderDeletedThereIsSaidInWords(t *testing.T) {
	for _, way := range []string{desktop.Both, desktop.Up} {
		w := newWorld(t)
		c, err := desktop.Open(filepath.Join(t.TempDir(), "KeptBox", "desktop.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
			t.Fatal(err)
		}
		w.write("mine.txt", "here first")
		if err := c.Choose(w.local, w.synced.ID, "Laptop"); err != nil {
			t.Fatal(err)
		}
		if err := c.SetWay(w.synced.ID, way); err != nil {
			t.Fatal(err)
		}
		c.Pass(w.ctx)
		n, err := w.d.Get(w.ctx, w.user.ID, w.synced.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.d.Trash(w.ctx, w.user.ID, n.ID, n.Rev); err != nil {
			t.Fatal(err)
		}
		c.Pass(w.ctx)
		st := c.Status()
		if st.State != desktop.Trouble || st.Err != desktop.GoneThereWords || len(st.Folders) != 1 || st.Folders[0].Err != desktop.GoneThereWords {
			t.Errorf("%s: %v: %q %+v", way, st.State, st.Err, st.Folders)
		}
		if here := w.here(); here["mine.txt"] != "here first" {
			t.Errorf("%s: here %v", way, here)
		}
		if _, err := w.d.Restore(w.ctx, w.user.ID, n.ID); err != nil {
			t.Fatal(err)
		}
		w.write("more.txt", "later")
		c.Pass(w.ctx)
		if st := c.Status(); st.Err != "" || w.there()["more.txt"] != "later" || w.there()["mine.txt"] != "here first" {
			t.Errorf("%s: it does not go on: %q %v", way, st.Err, w.there())
		}
	}
}

// Something in the folder that is not found is not the folder: that it was deleted may only be said when it was.
func TestAFileNotFoundThereIsNotTheFolder(t *testing.T) {
	w := newWorld(t)
	c, err := desktop.Open(filepath.Join(t.TempDir(), "KeptBox", "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	w.write("mine.txt", "here first")
	if err := c.Choose(w.local, w.synced.ID, "Laptop"); err != nil {
		t.Fatal(err)
	}
	line := &cutOff{}
	c.UseHTTP(&http.Client{Transport: line})
	c.Pass(w.ctx)
	line.missing = "GET /api/v1/changes"
	c.Pass(w.ctx)
	st := c.Status()
	if st.Err == "" || st.Err == desktop.GoneThereWords || len(st.Folders) != 1 || st.Folders[0].Err == desktop.GoneThereWords {
		t.Errorf("%v: %q %+v", st.State, st.Err, st.Folders)
	}
}
