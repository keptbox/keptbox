package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// Updates must never break an install. Each file in testdata/upgrade is a data folder
// left behind by a real older build, filled through its API (see make.sh there). This
// opens it with today's code, skipping every version in between, and expects all of it.

type upgradeManifest struct {
	User        string            `json:"user"`
	Password    string            `json:"password"`
	Files       map[string]string `json:"files"`
	AppPassword string            `json:"app_password"`
	Versioned   struct {
		Path      string `json:"path"`
		OldSHA256 string `json:"old_sha256"`
	} `json:"versioned"`
	Trashed struct {
		Name   string `json:"name"`
		SHA256 string `json:"sha256"`
	} `json:"trashed"`
	Link struct {
		URL    string `json:"url"`
		SHA256 string `json:"sha256"`
	} `json:"link"`
	SecondUser *struct {
		User     string `json:"user"`
		Password string `json:"password"`
	} `json:"second_user"`
	// What newer versions have (K309), present only in their data folders.
	Extra struct {
		Favorite     string `json:"favorite"`
		SharedFolder *struct {
			Name string `json:"name"`
			With string `json:"with"`
		} `json:"shared_folder"`
		Album *struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
		} `json:"album"`
		Excluded *struct {
			Category string `json:"category"`
			Folder   string `json:"folder"`
		} `json:"excluded"`
	} `json:"extra"`
}

func TestUpgradeFromOlderVersions(t *testing.T) {
	fixtures, _ := filepath.Glob("testdata/upgrade/schema-*.tar.gz")
	if len(fixtures) == 0 {
		t.Fatal("no data folders to upgrade")
	}
	for _, fixture := range fixtures {
		t.Run(filepath.Base(fixture), func(t *testing.T) {
			data := t.TempDir()
			unpack(t, fixture, data)
			var m upgradeManifest
			raw, err := os.ReadFile(filepath.Join(data, "manifest.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatal(err)
			}

			stop, base := startServer(t, data)
			c := signIn(t, base, m.User, m.Password)
			checkEverything(t, c, m)
			checkOnce(t, c, m)
			stop()

			cfg := config.Config{DataDir: data}
			if backups, _ := os.ReadDir(cfg.BackupDir()); len(backups) == 0 {
				t.Error("no backup of the database was made before the upgrade")
			}
			checkSchema(t, cfg)

			// A second start, with the scanner running, finds it all still there.
			stop, base = startServer(t, data)
			defer stop()
			time.Sleep(800 * time.Millisecond)
			checkEverything(t, signIn(t, base, m.User, m.Password), m)
		})
	}
}

func checkSchema(t *testing.T, cfg config.Config) {
	t.Helper()
	ctx := context.Background()
	database, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	got, err := migrate.CurrentVersion(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	migs, err := migrate.Load(migrate.Embedded())
	if err != nil {
		t.Fatal(err)
	}
	if got != len(migs) {
		t.Errorf("schema is at %d, want %d", got, len(migs))
	}
}

// checkEverything looks at what must be there on every start.
func checkEverything(t *testing.T, c *client, m upgradeManifest) {
	t.Helper()
	me := c.json("GET", "/me", nil)
	root := me["root_id"].(string)
	for path, want := range m.Files {
		id := c.find(root, path)
		if got := c.hash("/nodes/" + id + "/content?download=1"); got != want {
			t.Errorf("%s: content changed", path)
		}
	}

	versions := c.json("GET", "/nodes/"+c.find(root, m.Versioned.Path)+"/versions", nil)["items"].([]any)
	if len(versions) != 1 {
		t.Fatalf("%s: %d versions, want 1", m.Versioned.Path, len(versions))
	}
	id := c.find(root, m.Versioned.Path)
	if got := c.hash("/nodes/" + id + "/versions/" + versions[0].(map[string]any)["id"].(string) + "/content"); got != m.Versioned.OldSHA256 {
		t.Errorf("%s: the old version changed", m.Versioned.Path)
	}

	token := strings.TrimPrefix(m.Link.URL, "/s/")
	info := anonymous(c).json("GET", "/public/"+url.PathEscape(token), nil)
	node, ok := info["root"].(map[string]any)
	if !ok {
		t.Fatalf("link: %v", info)
	}
	if got := anonymous(c).hash("/public/" + url.PathEscape(token) + "/nodes/" + node["id"].(string) + "/content?download=1"); got != m.Link.SHA256 {
		t.Error("link: content changed")
	}

	if found := c.json("GET", "/search?q=rapor", nil)["items"].([]any); len(found) == 0 {
		t.Error("search does not find a file from before the upgrade")
	}

	if m.AppPassword != "" {
		req, _ := http.NewRequest("GET", c.base+"/dav/"+url.PathEscape("paylasilan.txt"), nil)
		req.SetBasicAuth(m.User, m.AppPassword)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Errorf("WebDAV with an old app password: %d", res.StatusCode)
		}
	}

	var second *client
	if m.SecondUser != nil {
		second = signIn(t, c.base, m.SecondUser.User, m.SecondUser.Password)
	}
	checkNewer(t, c, second, m)
}

// checkNewer looks at what later versions added, where the data folder has it (K309).
func checkNewer(t *testing.T, c, second *client, m upgradeManifest) {
	t.Helper()
	names := func(items any) map[string]map[string]any {
		out := map[string]map[string]any{}
		list, _ := items.([]any)
		for _, x := range list {
			if n, ok := x.(map[string]any); ok {
				if name, ok := n["name"].(string); ok {
					out[name] = n
				} else if node, ok := n["node"].(map[string]any); ok {
					out[node["name"].(string)] = n
				}
			}
		}
		return out
	}
	if f := m.Extra.Favorite; f != "" {
		if _, ok := names(c.json("GET", "/me/favorites", nil)["items"])[f]; !ok {
			t.Errorf("favorite %s is gone", f)
		}
	}
	if sf := m.Extra.SharedFolder; sf != nil && second != nil {
		if _, ok := names(second.json("GET", "/shared-with-me", nil)["folders"])[sf.Name]; !ok {
			t.Errorf("the folder %s shared with %s is gone", sf.Name, sf.With)
		}
	}
	if a := m.Extra.Album; a != nil {
		got, ok := names(c.json("GET", "/albums", nil)["items"])[a.Name]
		if !ok {
			t.Fatalf("album %s is gone", a.Name)
		}
		if n, _ := got["count"].(float64); int(n) != a.Count {
			t.Errorf("album %s: %v items, want %d", a.Name, got["count"], a.Count)
		}
	}
	if e := m.Extra.Excluded; e != nil {
		if _, ok := names(c.json("GET", "/me/excluded/"+e.Category, nil)["items"])[e.Folder]; !ok {
			t.Errorf("%s is no longer left out of %s", e.Folder, e.Category)
		}
	}
}

// checkOnce changes things, so it runs a single time: the trash and a new upload.
func checkOnce(t *testing.T, c *client, m upgradeManifest) {
	t.Helper()
	var trashed string
	for _, item := range c.json("GET", "/trash", nil)["items"].([]any) {
		if n := item.(map[string]any); n["name"] == m.Trashed.Name {
			trashed = n["id"].(string)
		}
	}
	if trashed == "" {
		t.Fatalf("%s is not in the trash any more", m.Trashed.Name)
	}
	c.json("POST", "/trash/"+trashed+"/restore", nil)
	root := c.json("GET", "/me", nil)["root_id"].(string)
	if got := c.hash("/nodes/" + c.find(root, m.Trashed.Name) + "/content?download=1"); got != m.Trashed.SHA256 {
		t.Error("the restored file changed")
	}

	body := []byte("after the upgrade")
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	req := c.request("POST", "/uploads", nil)
	req.Header.Set("Tus-Resumable", "1.0.0")
	req.Header.Set("Upload-Length", fmt.Sprint(len(body)))
	req.Header.Set("Upload-Metadata", "filename "+b64("new.txt")+",parent_id "+b64(root))
	res := c.do(req, http.StatusCreated)
	res.Body.Close()
	req = c.request("PATCH", strings.TrimPrefix(res.Header.Get("Location"), "/api/v1"), bytes.NewReader(body))
	req.Header.Set("Tus-Resumable", "1.0.0")
	req.Header.Set("Upload-Offset", "0")
	req.Header.Set("Content-Type", "application/offset+octet-stream")
	c.do(req, http.StatusNoContent).Body.Close()
	sum := sha256.Sum256(body)
	if got := c.hash("/nodes/" + c.find(root, "new.txt") + "/content?download=1"); got != hex.EncodeToString(sum[:]) {
		t.Error("a new upload does not come back")
	}
	// Later checks count on the folder being as it was.
	n := c.json("GET", "/nodes/"+c.find(root, "new.txt"), nil)
	req = c.request("DELETE", "/nodes/"+n["id"].(string), nil)
	req.Header.Set("If-Match", fmt.Sprintf(`"%v"`, n["rev"]))
	c.do(req, http.StatusNoContent).Body.Close()
}

func unpack(t *testing.T, file, to string) {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	r := tar.NewReader(gz)
	for {
		h, err := r.Next()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(to, h.Name)
		if h.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(path, 0o750); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o640)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(out, r); err != nil {
			t.Fatal(err)
		}
		out.Close()
	}
}

// startServer runs the real serve path. stop may be called more than once.
// heard keeps what a server logs, and tells once where it listens.
type heard struct {
	mu   sync.Mutex
	all  bytes.Buffer
	told bool
	at   chan string
}

var listensAt = regexp.MustCompile(`listening"? addr=(\S+)`)

func (h *heard) Write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.all.Write(p)
	if m := listensAt.FindSubmatch(h.all.Bytes()); m != nil && !h.told {
		h.told = true
		h.at <- string(m[1])
	}
	return len(p), nil
}

func (h *heard) String() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.all.String()
}

func startServer(t *testing.T, data string) (stop func(), base string) {
	t.Helper()
	// Nothing from the internet: the programs KeptBox fetches for faces and previews were still being unpacked
	// here when the test was over and took its folder away.
	t.Setenv("KEPT_HELPERS", "off")
	t.Setenv("KEPT_FACES", "off")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	// The server takes a free port itself and says which. A port chosen here and let go of could be another
	// test's server by the time ours is up, with an account of the same name and none of these files.
	said := &heard{at: make(chan string, 1)}
	go func() {
		// The data folders were made on a day that only gets further away: nothing is let go of for its age,
		// or the trash and the old versions they hold empty themselves a month later (2026-12-06).
		done <- serveUntil(ctx, []string{"--listen", "127.0.0.1:0", "--data-dir", data, "--scan-interval", "200ms", "--trash-days", "0", "--version-days", "0"}, said)
	}()
	select {
	case addr := <-said.at:
		base = "http://" + addr
	case err := <-done:
		cancel()
		t.Fatalf("the server did not start: %v\n%s", err, said)
	case <-time.After(2 * time.Minute):
		cancel()
		t.Fatalf("the server did not say where it listens\n%s", said)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the server at %s said:\n%s", base, said)
		}
	})
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		if err := <-done; err != nil {
			t.Errorf("stopping: %v", err)
		}
	}
	t.Cleanup(stop)
	return stop, base
}

type client struct {
	t      *testing.T
	base   string
	cookie string
}

func anonymous(c *client) *client { return &client{t: c.t, base: c.base} }

func signIn(t *testing.T, base, user, password string) *client {
	t.Helper()
	c := &client{t: t, base: base}
	body, _ := json.Marshal(map[string]string{"login": user, "password": password})
	req := c.request("POST", "/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res := c.do(req, http.StatusOK)
	res.Body.Close()
	for _, ck := range res.Cookies() {
		if ck.Name == "kept_session" {
			c.cookie = ck.Value
		}
	}
	if c.cookie == "" {
		t.Fatal("no session")
	}
	return c
}

func (c *client) request(method, path string, body io.Reader) *http.Request {
	req, err := http.NewRequest(method, c.base+"/api/v1"+path, body)
	if err != nil {
		c.t.Fatal(err)
	}
	if c.cookie != "" {
		req.AddCookie(&http.Cookie{Name: "kept_session", Value: c.cookie})
	}
	return req
}

func (c *client) do(req *http.Request, want int) *http.Response {
	c.t.Helper()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	if res.StatusCode != want {
		b, _ := io.ReadAll(res.Body)
		c.t.Fatalf("%s %s: %d, want %d: %s", req.Method, req.URL.Path, res.StatusCode, want, b)
	}
	return res
}

func (c *client) json(method, path string, body io.Reader) map[string]any {
	c.t.Helper()
	req := c.request(method, path, body)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		c.t.Fatalf("%s %s: %d: %s", method, path, res.StatusCode, raw)
	}
	out := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			c.t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return out
}

func (c *client) hash(path string) string {
	c.t.Helper()
	res := c.do(c.request("GET", path, nil), http.StatusOK)
	defer res.Body.Close()
	h := sha256.New()
	if _, err := io.Copy(h, res.Body); err != nil {
		c.t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// find walks a path down from a folder and returns the item's id.
func (c *client) find(folder, path string) string {
	c.t.Helper()
	id := folder
next:
	for _, name := range strings.Split(path, "/") {
		for _, item := range c.json("GET", "/nodes/"+id+"/children", nil)["items"].([]any) {
			if n := item.(map[string]any); n["name"] == name {
				id = n["id"].(string)
				continue next
			}
		}
		c.t.Fatalf("%s: %q is gone", path, name)
	}
	return id
}

// Every signed-in page and phone keeps a stream of news open. A server that is told to stop ends them: waiting for them
// to leave by themselves, an update or a restart took half a minute.
func TestAStoppingServerDoesNotWaitForThoseWhoListen(t *testing.T) {
	stop, base := startServer(t, t.TempDir())
	c := &client{t: t, base: base}
	req := c.request("POST", "/setup", strings.NewReader(`{"username":"alice","email":"alice@example.com","password":"correct horse battery"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode >= 300 {
		t.Fatal(res, err)
	}
	res.Body.Close()
	c = signIn(t, base, "alice", "correct horse battery")
	news, err := http.DefaultClient.Do(c.request("GET", "/events", nil))
	if err != nil || news.StatusCode != 200 {
		t.Fatal(news, err)
	}
	defer news.Body.Close()
	began := time.Now()
	stop()
	if took := time.Since(began); took > 10*time.Second {
		t.Fatalf("it took %v to stop", took.Round(time.Second))
	}
}
