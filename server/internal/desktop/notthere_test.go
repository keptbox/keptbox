package desktop_test

import (
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// cutOff is a network that answers until there is an error.
type cutOff struct{ err error }

func (c *cutOff) RoundTrip(r *http.Request) (*http.Response, error) {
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
