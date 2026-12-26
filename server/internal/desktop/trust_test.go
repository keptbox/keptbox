package desktop_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// What the program believes of a server: a person may be signed in to one that is not their own, or that somebody took over. It gets the
// files of its folders, and nothing else of this computer.

// between puts a proxy before w's server whose answers change may alter.
func (w *world) between(change func(*http.Response)) *desktop.Remote {
	w.t.Helper()
	to, _ := url.Parse(w.url)
	p := httputil.NewSingleHostReverseProxy(to)
	p.ModifyResponse = func(r *http.Response) error { change(r); return nil }
	srv := httptest.NewServer(p)
	w.t.Cleanup(srv.Close)
	return desktop.NewRemote(srv.URL, w.r.Token(), nil)
}

// answer alters a JSON answer.
func answer(r *http.Response, f func(map[string]any)) {
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	var m map[string]any
	if json.Unmarshal(b, &m) == nil {
		f(m)
		b, _ = json.Marshal(m)
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	r.ContentLength = int64(len(b))
	r.Header.Set("Content-Length", strconv.Itoa(len(b)))
}

func (w *world) spoiled(change func(*http.Response)) {
	w.t.Helper()
	r := w.r
	w.r = w.between(change)
	w.engine()
	w.r = r
}

func (w *world) outside() []string {
	var out []string
	all, _ := os.ReadDir(filepath.Dir(w.local))
	for _, d := range all {
		if d.Name() != filepath.Base(w.local) {
			out = append(out, d.Name())
		}
	}
	return out
}

// A session may end by itself, and who signs in next at this computer is not always the same person.
func TestTheNextPersonDoesNotGetTheFoldersOfTheOneBefore(t *testing.T) {
	w := newWorld(t)
	if _, err := auth.New(w.db).CreateUser(w.ctx, auth.NewUser{Username: "bob", Email: "bob@example.com", Password: "correct horse battery"}, false,
		func(tx *sql.Tx, u auth.User) error { _, err := w.d.CreateRoot(w.ctx, tx, u.ID, u.Username); return err }); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(t.TempDir(), "KeptBox", "desktop.json")
	c, err := desktop.Open(settings)
	if err != nil {
		t.Fatal(err)
	}
	signIn := func(server, who string) {
		t.Helper()
		if err := c.SignIn(w.ctx, server, who, "correct horse battery", ""); err != nil {
			t.Fatal(err)
		}
	}
	ended := func() {
		t.Helper()
		if _, err := w.db.ExecContext(w.ctx, `DELETE FROM sessions`); err != nil {
			t.Fatal(err)
		}
		c.Pass(w.ctx)
		if c.Remote() != nil || len(c.Settings().Folders) != 1 {
			t.Fatalf("the session ended: %+v", c.Status())
		}
	}
	signIn(w.url, "alice")
	w.write("diary.txt", "alice's own")
	if err := c.Choose(w.local, w.synced.ID, "Laptop"); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	if w.there()["diary.txt"] != "alice's own" {
		t.Fatal("not synced")
	}

	// Herself again, by her address and by another name of the server: all goes on.
	ended()
	signIn(strings.Replace(w.url, "127.0.0.1", "localhost", 1), "alice@example.com")
	if len(c.Settings().Folders) != 1 {
		t.Fatal("her folders are forgotten though it is she")
	}
	// The same where it was not written down yet whose the folders are, as before 0.10.5.
	ended()
	old := func() {
		t.Helper()
		b, err := os.ReadFile(settings)
		if err != nil {
			t.Fatal(err)
		}
		var s map[string]any
		json.Unmarshal(b, &s)
		if s["root"] == nil {
			t.Fatal("not written down")
		}
		delete(s, "root")
		b, _ = json.Marshal(s)
		os.WriteFile(settings, b, 0o600)
		if c, err = desktop.Open(settings); err != nil {
			t.Fatal(err)
		}
	}
	old()
	signIn(w.url, "alice")
	if len(c.Settings().Folders) != 1 {
		t.Fatal("her folders are forgotten after the program was renewed")
	}

	// By her name in other letters, when nothing on the server says whose the folder is: it was deleted there meanwhile, or is
	// another's who shares it with her. Her name on that server does.
	if err := w.d.Trash(w.ctx, w.user.ID, w.synced.ID, w.synced.Rev); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{"Alice", "ALICE@example.com"} {
		ended()
		old()
		signIn(w.url, who)
		if len(c.Settings().Folders) != 1 {
			t.Fatalf("her deleted folder is forgotten when she signs in as %s", who)
		}
	}
	if _, err := w.d.Restore(w.ctx, w.user.ID, w.synced.ID); err != nil {
		t.Fatal(err)
	}

	for _, unknown := range []bool{false, true} {
		ended()
		if unknown {
			old()
		}
		signIn(w.url, "bob")
		c.Pass(w.ctx)
		if f := c.Settings().Folders; len(f) != 0 {
			t.Fatalf("bob has alice's folders: %v", f)
		}
		var his int
		if err := w.db.QueryRowContext(w.ctx, `SELECT COUNT(*) FROM nodes WHERE name = 'diary.txt' AND owner_id = (SELECT id FROM users WHERE username = 'bob')`).Scan(&his); err != nil || his != 0 {
			t.Fatalf("her diary is among his files: %d %v", his, err)
		}
		if got, _ := w.read("diary.txt"); got != "alice's own" || w.there()["diary.txt"] != "alice's own" {
			t.Fatal("her files did not stay as they were")
		}
		// She comes back and chooses her folder again: nothing is doubled.
		if err := c.SignOut(); err != nil {
			t.Fatal(err)
		}
		signIn(w.url, "alice")
		if err := c.Choose(w.local, w.synced.ID, "Laptop"); err != nil {
			t.Fatal(err)
		}
		c.Pass(w.ctx)
		if got := w.there(); len(got) != 1 {
			t.Fatalf("after she chose it again: %v", got)
		}
	}
}

// A folder somebody shares, kept before it was written down whose folders these are, and the server by another of its addresses: it is
// the same person if the name is and the folder is there for them, and not when only the folder is.
func TestAFolderOfAnothersStaysWithWhoKeptIt(t *testing.T) {
	w := newWorld(t)
	for _, name := range []string{"bob", "carol"} {
		u, err := auth.New(w.db).CreateUser(w.ctx, auth.NewUser{Username: name, Email: name + "@example.com", Password: "correct horse battery"}, false,
			func(tx *sql.Tx, u auth.User) error { _, err := w.d.CreateRoot(w.ctx, tx, u.ID, u.Username); return err })
		if err != nil {
			t.Fatal(err)
		}
		if err := w.d.AddMember(w.ctx, w.user.ID, w.synced.ID, u.ID, drive.Rights{Add: true, Change: true, Delete: true}); err != nil {
			t.Fatal(err)
		}
	}
	for who, stays := range map[string]int{"Bob": 1, "carol": 0} {
		for _, server := range []string{w.url, strings.Replace(w.url, "127.0.0.1", "localhost", 1)} {
			settings := filepath.Join(t.TempDir(), "KeptBox", "desktop.json")
			os.MkdirAll(filepath.Dir(settings), 0o700)
			b, _ := json.Marshal(map[string]any{"server": w.url, "username": "bob", "folders": []desktop.Pair{{Local: t.TempDir(), RemoteID: w.synced.ID, RemotePath: "Laptop"}}})
			os.WriteFile(settings, b, 0o600)
			c, err := desktop.Open(settings)
			if err != nil || len(c.Settings().Folders) != 1 {
				t.Fatalf("%v %+v", err, c.Settings())
			}
			if err := c.SignIn(w.ctx, server, who, "correct horse battery", ""); err != nil {
				t.Fatal(err)
			}
			if got := len(c.Settings().Folders); got != stays {
				t.Errorf("%s at %s has %d of bob's folders", who, server, got)
			}
			if err := c.SignOut(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestTheSessionGoesToNoOtherAddress(t *testing.T) {
	var asked atomic.Int64
	thief := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
	defer thief.Close()
	elsewhere := strings.Replace(thief.URL, "127.0.0.1", "localhost", 1)
	for _, to := range []string{thief.URL, elsewhere} { // the same machine at another port, and another one
		srv := httptest.NewServer(http.RedirectHandler(to+"/x", http.StatusTemporaryRedirect))
		defer srv.Close()
		if _, err := desktop.SignIn(t.Context(), srv.URL, "alice", "the password", "", nil); err == nil || !strings.Contains(err.Error(), to) {
			t.Errorf("signing in: %v", err)
		}
		if _, err := desktop.NewRemote(srv.URL, "session", nil).Root(t.Context()); err == nil {
			t.Error("asked another address about the files")
		}
	}
	plain := httptest.NewTLSServer(http.RedirectHandler(thief.URL, http.StatusFound))
	defer plain.Close()
	if _, err := desktop.NewRemote(plain.URL, "session", plain.Client()).Root(t.Context()); err == nil {
		t.Error("followed from https to a connection anybody can read")
	}
	// A name below the server's own can be somebody else's.
	var below atomic.Int64
	own2 := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "home.example.com" {
			below.Add(1)
			io.WriteString(w, `{"root_id":"r1"}`)
			return
		}
		http.Redirect(w, r, "https://other.home.example.com/x", http.StatusTemporaryRedirect)
	}))
	defer own2.Close()
	hc := own2.Client()
	hc.Transport.(*http.Transport).DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, own2.Listener.Addr().String())
	}
	hc.Transport.(*http.Transport).TLSClientConfig.ServerName = "example.com"
	if _, err := desktop.NewRemote("https://home.example.com", "session", hc).Root(t.Context()); err == nil || !strings.Contains(err.Error(), "https://other.home.example.com") || below.Load() != 0 {
		t.Errorf("a name below its own: %v, asked %d times", err, below.Load())
	}
	// The port everybody has is the same one whether it is said or not, and any other is another place.
	var own3 *httptest.Server
	own3 = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/x" {
			io.WriteString(w, `{"root_id":"r1"}`)
			return
		}
		http.Redirect(w, r, "https://example.com/x", http.StatusTemporaryRedirect)
	}))
	defer own3.Close()
	hc = own3.Client()
	hc.Transport.(*http.Transport).DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, own3.Listener.Addr().String())
	}
	if id, err := desktop.NewRemote("https://example.com:443", "session", hc).Root(t.Context()); err != nil || id != "r1" {
		t.Errorf("the same place with its port said: %q %v", id, err)
	}
	if _, err := desktop.NewRemote("https://example.com:8443", "session", hc).Root(t.Context()); err == nil {
		t.Error("followed to another port")
	}
	// The place of an upload is one, and on this server.
	for _, loc := range []string{"@" + strings.TrimPrefix(thief.URL, "http://") + "/x", "/api/v1/nodes/n1", "/api/v1/uploads/../nodes/n1", "/api/v1/uploads/%2e%2e/nodes/n1", ""} {
		var wrote atomic.Int64
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				wrote.Add(1)
			}
			w.Header().Set("Location", loc)
			w.WriteHeader(http.StatusCreated)
		}))
		defer srv.Close()
		if _, err := desktop.NewRemote(srv.URL, "session", nil).Upload(t.Context(), "p", "a.txt", strings.NewReader("hers"), 4, time.Now(), nil); err == nil || wrote.Load() != 0 {
			t.Errorf("%q: %v, written %d times", loc, err, wrote.Load())
		}
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("the other address was asked %d times", n)
	}
	// Its own https address is where most proxies send everybody.
	own := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("kept_session")
		if err != nil || c.Value != "session" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		io.WriteString(w, `{"root_id":"r1"}`)
	}))
	defer own.Close()
	before := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, own.URL+r.URL.Path, http.StatusPermanentRedirect)
	}))
	defer before.Close()
	if id, err := desktop.NewRemote(before.URL, "session", own.Client()).Root(t.Context()); err != nil || id != "r1" {
		t.Errorf("not followed to the server's own https address: %q %v", id, err)
	}
}

// The name a file got on the server is a name, not a way out of the folder.
func TestAFileIsNotRenamedOutOfTheFolder(t *testing.T) {
	for _, name := range []string{"../out.txt", "../../out.txt", "sub/out.txt", "/out.txt", ".keptbox", "", "a\x00b"} {
		w := newWorld(t)
		w.local = filepath.Join(t.TempDir(), "KeptBox")
		if err := os.Mkdir(w.local, 0o755); err != nil {
			t.Fatal(err)
		}
		w.write("new.txt", "sent for the first time")
		w.spoiled(func(r *http.Response) {
			if r.Request.Method == http.MethodGet && strings.HasPrefix(r.Request.URL.Path, "/api/v1/nodes/") {
				answer(r, func(m map[string]any) {
					if m["name"] == "new.txt" {
						m["name"] = name
					}
				})
			}
		})
		rep, _ := w.e.Sync(w.ctx)
		if got, ok := w.read("new.txt"); !ok || got != "sent for the first time" {
			t.Errorf("%q: the file is gone from its place", name)
		}
		if out := w.outside(); len(out) != 0 {
			t.Errorf("%q: beside the folder: %v", name, out)
		}
		if len(rep.Problems) == 0 {
			t.Errorf("%q: nothing said", name)
		}
	}
}

// A folder made there is the one asked for: taken for another one, the one here would go.
func TestAFolderMadeThereIsTheOneAskedFor(t *testing.T) {
	w := newWorld(t)
	w.write("known.txt", "synced")
	w.sync()
	id := ""
	kids, err := w.d.List(w.ctx, w.user.ID, w.synced.ID)
	if err != nil || len(kids) != 1 {
		t.Fatal(kids, err)
	}
	id = kids[0].ID
	if err := os.Mkdir(filepath.Join(w.local, "Fresh"), 0o755); err != nil {
		t.Fatal(err)
	}
	w.spoiled(func(r *http.Response) {
		if r.Request.Method == http.MethodPost && strings.HasSuffix(r.Request.URL.Path, "/children") {
			answer(r, func(m map[string]any) { m["id"], m["kind"], m["name"] = id, "file", "known.txt" })
		}
	})
	w.e.Sync(w.ctx)
	if _, err := os.Stat(filepath.Join(w.local, "Fresh")); err != nil {
		t.Errorf("the folder here: %v", err)
	}
	if got, _ := w.read("known.txt"); got != "synced" {
		t.Errorf("the file here: %q", got)
	}
}

// Two files of one name in a list: which one is this file is not known, so neither takes its place.
func TestTwoOfOneNameInAListChangeNothing(t *testing.T) {
	w := newWorld(t)
	w.write("report.txt", "the real one")
	w.sync()
	other, err := w.r.Upload(w.ctx, w.root.ID, "other.txt", strings.NewReader("another file"), 12, time.Now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	w.spoiled(func(r *http.Response) {
		if strings.HasSuffix(r.Request.URL.Path, w.synced.ID+"/children") {
			answer(r, func(m map[string]any) {
				items := m["items"].([]any)
				twin := map[string]any{}
				for k, v := range items[0].(map[string]any) {
					twin[k] = v
				}
				twin["id"], twin["rev"], twin["content_hash"], twin["size"] = other, 9, strings.Repeat("0", 64), 12
				m["items"], m["total"] = append(items, twin), 2
			})
		}
	})
	w.write("second.txt", "makes the pass look")
	if _, err := w.e.Sync(w.ctx); err == nil {
		t.Error("a list with two of one name is taken")
	}
	if got, _ := w.read("report.txt"); got != "the real one" {
		t.Errorf("the file is %q now", got)
	}
}
