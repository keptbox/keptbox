package api_test

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptrace"
	"net/url"
	"strings"
	"testing"
	"time"
)

type client struct {
	t   *testing.T
	url string
	c   *http.Client
	pw  string // the account's password, where the test knows it: asked again for some changes (K1780)
}

func newClient(t *testing.T) *client {
	srv := newServer(t)
	jar, _ := cookiejar.New(nil)
	return &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
}

type resp struct {
	*http.Response
	body []byte
}

func (r resp) json(v any) {
	if err := json.Unmarshal(r.body, v); err != nil {
		panic(fmt.Sprintf("decode %s: %v", r.body, err))
	}
}

func (c *client) do(method, path string, body string, headers ...string) resp {
	c.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, c.url+path, rd)
	if body != "" && strings.HasPrefix(body, "{") {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i+1] == "" {
			req.Header.Del(headers[i])
		} else {
			req.Header.Set(headers[i], headers[i+1])
		}
	}
	res, err := c.c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{res, b}
}

func (c *client) expect(r resp, status int) resp {
	c.t.Helper()
	if r.StatusCode != status {
		c.t.Fatalf("%s %s: status %d, want %d: %s", r.Request.Method, r.Request.URL.Path, r.StatusCode, status, r.body)
	}
	return r
}

type node struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Rev  int64  `json:"rev"`
	Size int64  `json:"size"`
}

func (c *client) setup() string {
	c.t.Helper()
	r := c.expect(c.do("POST", "/api/v1/setup", `{"username":"alice","email":"alice@example.com","password":"correct horse battery"}`), 201)
	c.pw = "correct horse battery"
	var me struct {
		RootID string `json:"root_id"`
	}
	r.json(&me)
	return me.RootID
}

func TestSetupLoginLogout(t *testing.T) {
	c := newClient(t)
	var st struct {
		NeedsSetup bool `json:"needs_setup"`
	}
	c.expect(c.do("GET", "/api/v1/setup", ""), 200).json(&st)
	if !st.NeedsSetup {
		t.Fatal("fresh server should need setup")
	}
	c.expect(c.do("GET", "/api/v1/me", ""), 401)

	c.expect(c.do("POST", "/api/v1/setup", `{"username":"x","email":"x@example.com","password":"correct horse battery"}`), 400) // username too short
	c.expect(c.do("POST", "/api/v1/setup", `{"username":"alice","email":"alice@example.com","password":"short"}`), 400)
	c.setup()
	c.expect(c.do("GET", "/api/v1/me", ""), 200)

	// Setup cannot be repeated to create another admin.
	c.expect(c.do("POST", "/api/v1/setup", `{"username":"mallory","email":"m@example.com","password":"correct horse battery"}`), 409)

	c.expect(c.do("POST", "/api/v1/auth/logout", ""), 204)
	c.expect(c.do("GET", "/api/v1/me", ""), 401)

	c.expect(c.do("POST", "/api/v1/auth/login", `{"login":"alice","password":"wrong password!"}`), 401)
	c.expect(c.do("POST", "/api/v1/auth/login", `{"login":"ALICE@example.com","password":"correct horse battery"}`), 200)
	c.expect(c.do("GET", "/api/v1/me", ""), 200)
}

func TestLoginRateLimit(t *testing.T) {
	c := newClient(t)
	c.setup()
	limited := false
	for i := 0; i < 15; i++ {
		if c.do("POST", "/api/v1/auth/login", `{"login":"alice","password":"wrong password!"}`).StatusCode == 429 {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("repeated failed logins should be rate limited")
	}
}

func TestCrossSiteRequestsAreRefused(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	c.expect(c.do("POST", "/api/v1/nodes/"+root+"/children", `{"name":"x","kind":"dir"}`, "Sec-Fetch-Site", "cross-site"), 403)
	c.expect(c.do("POST", "/api/v1/nodes/"+root+"/children", `{"name":"x","kind":"dir"}`,
		"Sec-Fetch-Site", "", "Origin", "https://evil.example"), 403)
	// Reads are fine; SameSite cookies keep them from being sent cross-site anyway.
	c.expect(c.do("GET", "/api/v1/nodes/"+root+"/children", "", "Sec-Fetch-Site", "cross-site"), 200)
}

func TestFolderOperations(t *testing.T) {
	c := newClient(t)
	root := c.setup()

	var dir node
	c.expect(c.do("POST", "/api/v1/nodes/"+root+"/children", `{"name":"Photos","kind":"dir"}`), 201).json(&dir)
	c.expect(c.do("POST", "/api/v1/nodes/"+root+"/children", `{"name":"photos","kind":"dir"}`), 409)
	c.expect(c.do("POST", "/api/v1/nodes/"+root+"/children", `{"name":"a/b","kind":"dir"}`), 400)

	c.expect(c.do("PATCH", "/api/v1/nodes/"+dir.ID, `{"name":"Pictures"}`), 428)
	c.expect(c.do("PATCH", "/api/v1/nodes/"+dir.ID, `{"name":"Pictures"}`, "If-Match", `"99"`), 412)
	var renamed node
	c.expect(c.do("PATCH", "/api/v1/nodes/"+dir.ID, `{"name":"Pictures"}`, "If-Match", fmt.Sprint(dir.Rev)), 200).json(&renamed)
	if renamed.Name != "Pictures" || renamed.Rev != dir.Rev+1 {
		t.Fatalf("rename: %+v", renamed)
	}

	var path struct{ Items []node }
	c.expect(c.do("GET", "/api/v1/nodes/"+dir.ID+"/path", ""), 200).json(&path)
	if len(path.Items) != 2 || path.Items[0].ID != root || path.Items[1].ID != dir.ID {
		t.Fatalf("path: %+v", path.Items)
	}

	c.expect(c.do("DELETE", "/api/v1/nodes/"+dir.ID, "", "If-Match", fmt.Sprint(renamed.Rev)), 204)
	var list struct{ Items []node }
	c.expect(c.do("GET", "/api/v1/nodes/"+root+"/children", ""), 200).json(&list)
	if len(list.Items) != 0 {
		t.Fatal("trashed folder still listed")
	}
	c.expect(c.do("GET", "/api/v1/trash", ""), 200).json(&list)
	if len(list.Items) != 1 {
		t.Fatalf("trash: %+v", list.Items)
	}
	c.expect(c.do("POST", "/api/v1/trash/"+dir.ID+"/restore", ""), 200)
	c.expect(c.do("GET", "/api/v1/nodes/"+root+"/children", ""), 200).json(&list)
	if len(list.Items) != 1 {
		t.Fatal("restored folder not listed")
	}

	var changes struct {
		Changes []struct{ Op string }
		Cursor  int64
		Mark    string
		Back    *bool `json:"went_back"`
	}
	c.expect(c.do("GET", "/api/v1/changes?cursor=0", ""), 200).json(&changes)
	if len(changes.Changes) != 5 { // root, mkdir, rename, trash, restore
		t.Fatalf("changes: %+v", changes.Changes)
	}
	// Whether the server still has what it had then (a backup put back on it).
	for q, want := range map[string]bool{
		fmt.Sprintf("cursor=%d&mark=%s", changes.Cursor, url.QueryEscape(changes.Mark)):                   false,
		fmt.Sprintf("cursor=%d&mark=%d-0123456789abcdef", changes.Cursor, changes.Cursor):                 true, // something else under this number
		fmt.Sprintf("cursor=%d", changes.Cursor+1):                                                        true,
		fmt.Sprintf("cursor=0&mark=%d%s", changes.Cursor+1, strings.TrimLeft(changes.Mark, "0123456789")): true,
	} {
		changes.Back = nil
		c.expect(c.do("GET", "/api/v1/changes?"+q, ""), 200).json(&changes)
		if changes.Mark == "" || changes.Back == nil || *changes.Back != want {
			t.Errorf("%s: went back %v, mark %q", q, changes.Back, changes.Mark)
		}
	}
}

func meta(kv ...string) string {
	var parts []string
	for i := 0; i+1 < len(kv); i += 2 {
		parts = append(parts, kv[i]+" "+base64.StdEncoding.EncodeToString([]byte(kv[i+1])))
	}
	return strings.Join(parts, ",")
}

func (c *client) tusUpload(parent, name, content string, chunks ...int) string {
	c.t.Helper()
	r := c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0",
		"Upload-Length", fmt.Sprint(len(content)), "Upload-Metadata", meta("filename", name, "parent_id", parent)), 201)
	loc := r.Header.Get("Location")
	if len(content) == 0 {
		return r.Header.Get("Kept-Node-Id")
	}
	if len(chunks) == 0 {
		chunks = []int{len(content)}
	}
	off := 0
	var nodeID string
	for _, n := range chunks {
		r := c.expect(c.do("PATCH", loc, content[off:off+n], "Tus-Resumable", "1.0.0",
			"Content-Type", "application/offset+octet-stream", "Upload-Offset", fmt.Sprint(off)), 204)
		off += n
		if r.Header.Get("Upload-Offset") != fmt.Sprint(off) {
			c.t.Fatalf("Upload-Offset = %s, want %d", r.Header.Get("Upload-Offset"), off)
		}
		nodeID = r.Header.Get("Kept-Node-Id")
		h := c.do("HEAD", loc, "", "Tus-Resumable", "1.0.0")
		if off < len(content) && h.Header.Get("Upload-Offset") != fmt.Sprint(off) {
			c.t.Fatalf("HEAD offset = %s", h.Header.Get("Upload-Offset"))
		}
	}
	if nodeID == "" {
		c.t.Fatal("final PATCH did not return Kept-Node-Id")
	}
	return nodeID
}

func TestTusUploadAndDownload(t *testing.T) {
	c := newClient(t)
	root := c.setup()

	opt := c.do("OPTIONS", "/api/v1/uploads", "")
	if opt.Header.Get("Tus-Version") != "1.0.0" || !strings.Contains(opt.Header.Get("Tus-Extension"), "creation") {
		t.Fatalf("OPTIONS headers: %v", opt.Header)
	}
	c.expect(c.do("POST", "/api/v1/uploads", "", "Upload-Length", "3"), 412) // missing Tus-Resumable

	content := "Hello from a resumable upload, sent in three parts."
	id := c.tusUpload(root, "hello.txt", content, 10, 20, len(content)-30)

	r := c.expect(c.do("GET", "/api/v1/nodes/"+id+"/content", ""), 200)
	if string(r.body) != content || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("download: %q %s", r.body, r.Header.Get("Content-Type"))
	}
	if !strings.HasPrefix(r.Header.Get("Content-Disposition"), "inline") {
		t.Fatal("text should display inline")
	}

	part := c.expect(c.do("GET", "/api/v1/nodes/"+id+"/content", "", "Range", "bytes=6-9"), 206)
	if string(part.body) != "from" {
		t.Fatalf("range: %q", part.body)
	}

	dl := c.do("GET", "/api/v1/nodes/"+id+"/content?download=1", "")
	if !strings.HasPrefix(dl.Header.Get("Content-Disposition"), "attachment") {
		t.Fatal("?download=1 should force attachment")
	}

	empty := c.tusUpload(root, "empty.txt", "")
	if empty == "" {
		t.Fatal("zero-byte upload should complete on creation")
	}
}

func TestDangerousTypesAreNeverRendered(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	for _, name := range []string{"page.html", "image.svg", "script.js"} {
		id := c.tusUpload(root, name, "<script>alert(1)</script>")
		r := c.expect(c.do("GET", "/api/v1/nodes/"+id+"/content", ""), 200)
		if ct := r.Header.Get("Content-Type"); ct != "application/octet-stream" {
			t.Errorf("%s served as %q", name, ct)
		}
		if !strings.HasPrefix(r.Header.Get("Content-Disposition"), "attachment") {
			t.Errorf("%s not forced to download", name)
		}
		if !strings.Contains(r.Header.Get("Content-Security-Policy"), "sandbox") {
			t.Errorf("%s missing sandbox CSP", name)
		}
	}
}

// A file coming out of the vault goes back to its own date; a date that makes no
// sense is refused before anything is sent.
func TestUploadKeepsTheDateItIsGiven(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	const when = int64(1500000000000)
	start := func(name, size, date string, status int) resp {
		c.t.Helper()
		return c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", size,
			"Upload-Metadata", meta("filename", name, "parent_id", root, "mtime", date)), status)
	}
	dates := func(id string) (mtime, created int64) {
		c.t.Helper()
		var n struct {
			Mtime     int64 `json:"mtime"`
			CreatedAt int64 `json:"created_at"`
		}
		c.expect(c.do("GET", "/api/v1/nodes/"+id, ""), 200).json(&n)
		return n.Mtime, n.CreatedAt
	}

	r := start("old.jpg", "3", fmt.Sprint(when), 201)
	done := c.expect(c.do("PATCH", r.Header.Get("Location"), "abc", "Tus-Resumable", "1.0.0",
		"Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"), 204)
	mtime, created := dates(done.Header.Get("Kept-Node-Id"))
	if mtime != when {
		t.Errorf("mtime = %d, want %d", mtime, when)
	}
	if created <= when {
		t.Errorf("created_at = %d: when it arrived is still now", created)
	}

	if m, _ := dates(start("empty.txt", "0", fmt.Sprint(when), 201).Header.Get("Kept-Node-Id")); m != when {
		t.Errorf("empty file: mtime = %d, want %d", m, when)
	}

	if m, _ := dates(c.tusUpload(root, "new.txt", "abc")); m <= when {
		t.Errorf("no date given: mtime = %d, want now", m)
	}

	for _, bad := range []string{"soon", "-1", "0", "1.5", fmt.Sprint(time.Now().Add(48 * time.Hour).UnixMilli())} {
		start("bad.txt", "3", bad, 400)
	}
}

func TestUploadOffsetMismatch(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	r := c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0",
		"Upload-Length", "10", "Upload-Metadata", meta("filename", "x.bin", "parent_id", root)), 201)
	loc := r.Header.Get("Location")
	c.expect(c.do("PATCH", loc, "abc", "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "5"), 409)
	c.expect(c.do("PATCH", loc, "abc", "Tus-Resumable", "1.0.0", "Content-Type", "text/plain", "Upload-Offset", "0"), 415)
	c.expect(c.do("DELETE", loc, "", "Tus-Resumable", "1.0.0"), 204)
	c.expect(c.do("HEAD", loc, "", "Tus-Resumable", "1.0.0"), 404)
}

// A page asks for its list and listens; what changes between the two is told as soon as it listens.
func TestAPageHearsOfWhatChangedBeforeItListened(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	time.Sleep(1200 * time.Millisecond)
	quiet := func() (ms int) {
		t.Helper()
		req, _ := http.NewRequest("GET", c.url+"/api/v1/events", nil)
		res, err := c.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		lines := bufio.NewScanner(res.Body)
		for lines.Scan() {
			if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				if _, err := fmt.Sscanf(data, `{"quiet":%d}`, &ms); err != nil {
					t.Fatalf("%q: %v", data, err)
				}
				return ms
			}
		}
		t.Fatal("no word at the beginning")
		return 0
	}
	if ms := quiet(); ms < 1200 {
		t.Fatalf("nothing changed for %d ms", ms)
	}
	c.expect(c.do("POST", "/api/v1/nodes/"+root+"/children", `{"name":"live","kind":"dir"}`), 201)
	if ms := quiet(); ms >= 1200 {
		t.Fatalf("a folder was made just now, and nothing changed for %d ms", ms)
	}
}

func TestEventsStream(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	req, _ := http.NewRequest("GET", c.url+"/api/v1/events", nil)
	res, err := c.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	got := make(chan string, 1)
	go func() {
		buf := make([]byte, 4096)
		var all string
		for {
			n, err := res.Body.Read(buf)
			all += string(buf[:n])
			if strings.Contains(all, "event: change") {
				got <- all
				return
			}
			if err != nil {
				return
			}
		}
	}()
	c.expect(c.do("POST", "/api/v1/nodes/"+root+"/children", `{"name":"live","kind":"dir"}`), 201)
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("no change event received")
	}
}

func TestVersionsOverHTTP(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	r := c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "2",
		"Upload-Metadata", meta("filename", "v.txt", "parent_id", root)), 201)
	c.expect(c.do("PATCH", r.Header.Get("Location"), "v1", "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"), 204)
	r = c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "2",
		"Upload-Metadata", meta("filename", "v.txt", "parent_id", root, "on_conflict", "replace")), 201)
	done := c.expect(c.do("PATCH", r.Header.Get("Location"), "v2", "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"), 204)
	id := done.Header.Get("Kept-Node-Id")

	var list struct{ Items []struct{ ID string } }
	c.expect(c.do("GET", "/api/v1/nodes/"+id+"/versions", ""), 200).json(&list)
	if len(list.Items) != 1 {
		t.Fatalf("%+v", list.Items)
	}
	v := list.Items[0].ID
	dl := c.expect(c.do("GET", "/api/v1/nodes/"+id+"/versions/"+v+"/content", ""), 200)
	if string(dl.body) != "v1" || !strings.HasPrefix(dl.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("version download: %q %v", dl.body, dl.Header)
	}
	c.expect(c.do("POST", "/api/v1/nodes/"+id+"/versions/"+v+"/restore", ""), 428)
	var n node
	c.expect(c.do("GET", "/api/v1/nodes/"+id, ""), 200).json(&n)
	c.expect(c.do("POST", "/api/v1/nodes/"+id+"/versions/"+v+"/restore", "", "If-Match", fmt.Sprint(n.Rev)), 200)
	if got := c.expect(c.do("GET", "/api/v1/nodes/"+id+"/content", ""), 200); string(got.body) != "v1" {
		t.Fatalf("after restore: %q", got.body)
	}
	// Signed-out people and other links get nothing.
	c.anon().expect(c.anon().do("GET", "/api/v1/nodes/"+id+"/versions", ""), 401)
}

// Two writes to one upload at once would interleave bytes in the file. The
// second is refused while the first runs, and the result is exactly the
// first's content.
func TestConcurrentPatchesToOneUpload(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	content := strings.Repeat("a", 64<<10) + strings.Repeat("b", 64<<10)
	r := c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0",
		"Upload-Length", fmt.Sprint(len(content)), "Upload-Metadata", meta("filename", "big.txt", "parent_id", root)), 201)
	loc := r.Header.Get("Location")

	pr, pw := io.Pipe()
	done := make(chan *http.Response, 1)
	go func() {
		req, _ := http.NewRequest("PATCH", c.url+loc, pr)
		req.Header.Set("Tus-Resumable", "1.0.0")
		req.Header.Set("Content-Type", "application/offset+octet-stream")
		req.Header.Set("Upload-Offset", "0")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		res, err := c.c.Do(req)
		if err != nil {
			t.Error(err)
			done <- nil
			return
		}
		res.Body.Close()
		done <- res
	}()
	pw.Write([]byte(content[:64<<10]))
	// Wait until the server is inside the first write (bytes reach the file).
	deadline := time.Now().Add(5 * time.Second)
	for {
		h := c.do("HEAD", loc, "", "Tus-Resumable", "1.0.0")
		if h.Header.Get("Upload-Offset") != "0" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the first PATCH never started writing")
		}
		time.Sleep(5 * time.Millisecond)
	}
	second := c.do("PATCH", loc, strings.Repeat("x", 10), "Tus-Resumable", "1.0.0",
		"Content-Type", "application/offset+octet-stream", "Upload-Offset", "0")
	if second.StatusCode != http.StatusLocked {
		t.Errorf("second PATCH during the first: %d %s", second.StatusCode, second.body)
	}
	pw.Write([]byte(content[64<<10:]))
	pw.Close()
	if res := <-done; res == nil || res.StatusCode != 204 {
		t.Fatalf("first PATCH: %v", res)
	}
	id := childID(t, c, root, "big.txt")
	got := c.expect(c.do("GET", "/api/v1/nodes/"+id+"/content", ""), 200)
	if string(got.body) != content {
		t.Fatalf("content differs (%d bytes)", len(got.body))
	}
}

// childID finds a file by name in a folder.
func childID(t *testing.T, c *client, parent, name string) string {
	t.Helper()
	var list struct {
		Items []node `json:"items"`
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+parent+"/children", ""), 200).json(&list)
	for _, n := range list.Items {
		if n.Name == name {
			return n.ID
		}
	}
	t.Fatalf("%s not found", name)
	return ""
}

// Emptying a full trash takes a while, and the person may leave the page meanwhile.
func TestEmptyTrashFinishesWhenTheClientLeaves(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	var ids []string
	for i := range 40 {
		ids = append(ids, c.tusUpload(root, fmt.Sprintf("f%d.bin", i), "content"))
	}
	for _, id := range ids {
		var n node
		c.expect(c.do("GET", "/api/v1/nodes/"+id, ""), 200).json(&n)
		c.expect(c.do("DELETE", "/api/v1/nodes/"+id, "", "If-Match", fmt.Sprint(n.Rev)), 204)
	}
	ctx, leave := context.WithCancel(context.Background())
	// Gone once the emptying has begun, not after a guess at how long that takes. On a busy machine 2 ms
	// after sending was sometimes before the server knew who was asking, and then rightly nothing was
	// emptied: it failed about once in a hundred runs.
	wrote := make(chan struct{})
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(httptrace.WroteRequestInfo) { close(wrote) }})
	req, _ := http.NewRequestWithContext(ctx, "DELETE", c.url+"/api/v1/trash", nil)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		if res, err := c.c.Do(req); err == nil {
			res.Body.Close()
		}
	}()
	<-wrote
	for began := false; !began; {
		select {
		case <-sent: // it was quicker than the looking
			began = true
		default:
			var trash struct {
				Items []node `json:"items"`
			}
			c.expect(c.do("GET", "/api/v1/trash", ""), 200).json(&trash)
			began = len(trash.Items) < len(ids)
		}
	}
	leave()
	<-sent
	deadline := time.Now().Add(10 * time.Second)
	for {
		var trash struct {
			Items []node `json:"items"`
		}
		c.expect(c.do("GET", "/api/v1/trash", ""), 200).json(&trash)
		if len(trash.Items) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d left in the trash after leaving", len(trash.Items))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A folder's size is what is in it, at any depth, without what is in the trash; it follows changes
// at once (K728).
func TestFolderSizes(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	top := c.mkdir(root, "Top")
	deep := c.mkdir(c.mkdir(top.ID, "Middle").ID, "Deep")
	c.tusUpload(top.ID, "a.txt", "12345")
	gone := c.tusUpload(deep.ID, "b.txt", "1234567890")
	size := func(parent, name string) int64 {
		t.Helper()
		var list struct{ Items []node }
		c.expect(c.do("GET", "/api/v1/nodes/"+parent+"/children", ""), 200).json(&list)
		for _, n := range list.Items {
			if n.Name == name {
				return n.Size
			}
		}
		t.Fatalf("no %s", name)
		return 0
	}
	if got := size(root, "Top"); got != 15 {
		t.Fatalf("Top: %d", got)
	}
	var one node
	c.expect(c.do("GET", "/api/v1/nodes/"+top.ID, ""), 200).json(&one)
	if one.Size != 15 {
		t.Fatalf("the folder itself: %d", one.Size)
	}
	c.expect(c.do("DELETE", "/api/v1/nodes/"+gone, "", "If-Match", c.rev(gone)), 204)
	if got := size(root, "Top"); got != 5 {
		t.Fatalf("after a delete, the trash is not counted: %d", got)
	}
	c.tusUpload(deep.ID, "c.txt", "123")
	if got := size(root, "Top"); got != 8 {
		t.Fatalf("after an upload: %d", got)
	}
}
