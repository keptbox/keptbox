package importer

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// A Dropbox of its own: the token exchange checks the PKCE pair, the list comes in two pages, files come
// by id. Among the entries: a nested file, a Paper doc with no file, a name that tries to climb, and a file
// whose folder was never listed.
type fakeDropbox struct {
	*httptest.Server
	mu        sync.Mutex
	challenge string // from the authorize address, set by the test
	asked     []string
	listCalls int
}

const goodCode, goodToken = "good-code", "short-lived-token"

func newFakeDropbox(t *testing.T) *fakeDropbox {
	f := &fakeDropbox{}
	files := map[string]string{"id:a": "alpha", "id:b": "beta deep down"}
	page1 := `{"entries":[
		{".tag":"folder","id":"id:f1","name":"Work","path_lower":"/work"},
		{".tag":"file","id":"id:a","name":"a.txt","path_lower":"/a.txt","size":5,"client_modified":"2024-03-04T05:06:07Z"},
		{".tag":"folder","id":"id:up","name":"..","path_lower":"/.."}
	],"cursor":"c1","has_more":true}`
	page2 := `{"entries":[
		{".tag":"folder","id":"id:f2","name":"Deep","path_lower":"/work/deep"},
		{".tag":"file","id":"id:b","name":"b.txt","path_lower":"/work/deep/b.txt","size":14},
		{".tag":"file","id":"id:paper","name":"Notes.paper","path_lower":"/notes.paper","size":0,"is_downloadable":false},
		{".tag":"file","id":"id:lost","name":"lost.txt","path_lower":"/never/listed/lost.txt","size":1},
		{".tag":"deleted","name":"gone.txt","path_lower":"/gone.txt"}
	],"cursor":"c2","has_more":false}`
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.asked = append(f.asked, r.URL.Path)
		f.mu.Unlock()
		if r.URL.Path == "/oauth2/token" {
			r.ParseForm()
			sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
			f.mu.Lock()
			pair := base64.RawURLEncoding.EncodeToString(sum[:]) == f.challenge
			f.mu.Unlock()
			if r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("client_id") != "app-key" || r.PostForm.Get("code") != goodCode || !pair || r.PostForm.Has("client_secret") {
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			w.Write([]byte(`{"access_token":"` + goodToken + `","token_type":"bearer","expires_in":14400}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+goodToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/2/files/list_folder":
			f.mu.Lock()
			f.listCalls++
			first := f.listCalls == 1
			f.mu.Unlock()
			if first { // once too many, to be waited for
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			w.Write([]byte(page1))
		case "/2/files/list_folder/continue":
			var in struct{ Cursor string }
			json.NewDecoder(r.Body).Decode(&in)
			if in.Cursor != "c1" {
				w.WriteHeader(http.StatusConflict)
				return
			}
			w.Write([]byte(page2))
		case "/2/files/download":
			var arg struct{ Path string }
			json.Unmarshal([]byte(r.Header.Get("Dropbox-API-Arg")), &arg)
			body, ok := files[arg.Path]
			if !ok {
				w.WriteHeader(http.StatusConflict)
				return
			}
			w.Write([]byte(body))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func dropboxSetup(t *testing.T) (*Manager, *fakeDropbox, string, string) {
	m, _, user, root := setup(t)
	f := newFakeDropbox(t)
	m.DropboxKey = "app-key"
	m.Dropbox = DropboxHosts{Auth: f.URL + "/oauth2/authorize", API: f.URL, Content: f.URL}
	return m, f, user, root
}

// start begins a sign-in and tells the fake Dropbox its challenge, as Dropbox's page would keep it.
func start(t *testing.T, m *Manager, f *fakeDropbox, user string) url.Values {
	t.Helper()
	address, err := m.DropboxStart(user)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	f.mu.Lock()
	f.challenge = q.Get("code_challenge")
	f.mu.Unlock()
	return q
}

func TestDropboxComesOverWithItsFoldersAndDatesByTheKeyAlone(t *testing.T) {
	m, f, user, root := dropboxSetup(t)
	q := start(t, m, f, user)
	// The key and a challenge, never a secret nor an address to come back to.
	if q.Get("client_id") != "app-key" || q.Get("code_challenge_method") != "S256" || len(q.Get("code_challenge")) != 43 || q.Get("response_type") != "code" {
		t.Fatalf("the sign-in address: %v", q)
	}
	if q.Get("scope") != "files.metadata.read files.content.read" {
		t.Fatalf("only what an import needs, no team scope (K1204): %q", q.Get("scope"))
	}
	if q.Has("redirect_uri") || q.Has("client_secret") {
		t.Fatalf("no redirect, no secret: %v", q)
	}
	ctx := context.Background()
	if err := m.DropboxImport(ctx, user, root, "  "+goodCode+"\n"); err != nil {
		t.Fatal(err)
	}
	j := wait(t, m, user)
	if j.State != "done" || j.Kind != "dropbox" || j.Files != 2 || j.Bytes != 19 {
		t.Fatalf("%+v", j)
	}
	// The Paper doc, the climbing name and the file with no listed folder are skipped, and said.
	if j.Skipped != 3 {
		t.Fatalf("skipped %d", j.Skipped)
	}
	// What there was to bring, and the folders made, said along the way (K1310).
	if j.Total != 3 || j.TotalBytes != 20 || j.Folders != 2 || j.Phase != "files" { // lost.txt counted in Dropbox's total, then left out
		t.Fatalf("totals and phase: %+v", j)
	}
	top, _ := m.Drive.List(ctx, user, j.Folder)
	var names []string
	for _, n := range top {
		names = append(names, n.Name)
		if n.Name == "a.txt" && n.Mtime != time.Date(2024, 3, 4, 5, 6, 7, 0, time.UTC).UnixMilli() {
			t.Fatalf("its date: %d", n.Mtime)
		}
	}
	slices.Sort(names)
	if strings.Join(names, " ") != "Work a.txt" {
		t.Fatalf("the top: %v", names)
	}
	var deep string
	for _, n := range top {
		if n.Name == "Work" {
			in, _ := m.Drive.List(ctx, user, n.ID)
			if len(in) != 1 || in[0].Name != "Deep" {
				t.Fatalf("Work holds %v", in)
			}
			deep = in[0].ID
		}
	}
	in, _ := m.Drive.List(ctx, user, deep)
	if len(in) != 1 || in[0].Name != "b.txt" || in[0].Size != 14 {
		t.Fatalf("Deep holds %v", in)
	}
	// What people see of it holds no token.
	shown, _ := json.Marshal(m.Status(user))
	if strings.Contains(string(shown), goodToken) {
		t.Fatalf("the token shows: %s", shown)
	}
}

func TestADropboxSignInIsUsedOnceAndOnlyByWhoBeganIt(t *testing.T) {
	m, f, user, root := dropboxSetup(t)
	ctx := context.Background()
	// Not begun: nothing to finish.
	if err := m.DropboxImport(ctx, user, root, goodCode); !errors.Is(err, ErrDropboxExpired) {
		t.Fatalf("not begun: %v", err)
	}
	// Begun by someone else: theirs.
	start(t, m, f, "someone-else")
	if err := m.DropboxImport(ctx, user, root, goodCode); !errors.Is(err, ErrDropboxExpired) {
		t.Fatalf("another's sign-in: %v", err)
	}
	// A wrong code is said at once, and ends the sign-in: no guessing round after round.
	start(t, m, f, user)
	if err := m.DropboxImport(ctx, user, root, "wrong"); !errors.Is(err, ErrDropboxCode) {
		t.Fatalf("a wrong code: %v", err)
	}
	if err := m.DropboxImport(ctx, user, root, goodCode); !errors.Is(err, ErrDropboxExpired) {
		t.Fatalf("after a wrong code the sign-in is gone: %v", err)
	}
	// Too late.
	start(t, m, f, user)
	m.mu.Lock()
	p := m.verifiers[user]
	p.until = time.Now().Add(-time.Second)
	m.verifiers[user] = p
	m.mu.Unlock()
	if err := m.DropboxImport(ctx, user, root, goodCode); !errors.Is(err, ErrDropboxExpired) {
		t.Fatalf("too late: %v", err)
	}
	// Right, then once only.
	start(t, m, f, user)
	if err := m.DropboxImport(ctx, user, root, goodCode); err != nil {
		t.Fatal(err)
	}
	wait(t, m, user)
	if err := m.DropboxImport(ctx, user, root, goodCode); !errors.Is(err, ErrDropboxExpired) {
		t.Fatalf("used twice: %v", err)
	}
	// An empty or a huge code goes nowhere.
	for _, code := range []string{"", "   ", strings.Repeat("x", 600)} {
		start(t, m, f, user)
		if err := m.DropboxImport(ctx, user, root, code); !errors.Is(err, ErrDropboxCode) {
			t.Fatalf("code %q: %v", code[:min(len(code), 8)], err)
		}
	}
}

func TestWithoutAKeyDropboxIsNotOffered(t *testing.T) {
	m, _, user, root := setup(t)
	if _, err := m.DropboxStart(user); !errors.Is(err, ErrNoDropbox) {
		t.Fatal(err)
	}
	if err := m.DropboxImport(context.Background(), user, root, goodCode); !errors.Is(err, ErrNoDropbox) {
		t.Fatal(err)
	}
}
