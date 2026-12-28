package api_test

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
)

type davClient struct {
	t          *testing.T
	url        string
	user, pass string
}

func (d davClient) do(method, path, body string, headers ...string) (*http.Response, string) {
	d.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, d.url+"/dav"+path, rd)
	if d.user != "" {
		req.SetBasicAuth(d.user, d.pass)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		d.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func (d davClient) expect(status int, method, path, body string, headers ...string) string {
	d.t.Helper()
	res, b := d.do(method, path, body, headers...)
	if res.StatusCode != status {
		d.t.Fatalf("%s %s: status %d, want %d: %s", method, path, res.StatusCode, status, b)
	}
	return b
}

// appPassword creates an app password for the client's account.
func (c *client) appPassword(name string) (username, secret, id string) {
	c.t.Helper()
	var out struct {
		Secret      string `json:"secret"`
		Username    string `json:"username"`
		AppPassword struct {
			ID string `json:"id"`
		} `json:"app_password"`
	}
	c.expect(c.do("POST", "/api/v1/me/app-passwords", fmt.Sprintf(`{"name":%q,"password":%q}`, name, c.pw)), 201).json(&out)
	if len(out.Secret) != 39 { // 32 characters in groups of four
		c.t.Fatalf("secret %q", out.Secret)
	}
	return out.Username, out.Secret, out.AppPassword.ID
}

func TestWebDAVRequiresAnAppPassword(t *testing.T) {
	c := newClient(t)
	c.setup()
	anon := davClient{t: t, url: c.url}
	res, _ := anon.do("PROPFIND", "/", "", "Depth", "0")
	if res.StatusCode != 401 || !strings.Contains(res.Header.Get("WWW-Authenticate"), "Basic") {
		t.Fatalf("no credentials: %d %v", res.StatusCode, res.Header)
	}
	// The account password is not accepted for WebDAV.
	davClient{t: t, url: c.url, user: "alice", pass: "correct horse battery"}.expect(401, "PROPFIND", "/", "", "Depth", "0")

	user, secret, id := c.appPassword("Laptop")
	ok := davClient{t: t, url: c.url, user: user, pass: secret}
	ok.expect(207, "PROPFIND", "/", "", "Depth", "0")
	// However it is typed: without dashes, upper case, or by email.
	davClient{t: t, url: c.url, user: "alice@example.com", pass: strings.ToUpper(strings.ReplaceAll(secret, "-", ""))}.expect(207, "PROPFIND", "/", "", "Depth", "0")

	// Revoked: refused at once.
	c.expect(c.do("DELETE", "/api/v1/me/app-passwords/"+id, ""), 204)
	ok.expect(401, "PROPFIND", "/", "", "Depth", "0")
}

func TestWebDAVFileOperations(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	user, secret, _ := c.appPassword("rclone")
	d := davClient{t: t, url: c.url, user: user, pass: secret}

	d.expect(201, "MKCOL", "/Docs", "")
	d.expect(201, "PUT", "/Docs/report.txt", "first draft")
	if got := d.expect(200, "GET", "/Docs/report.txt", ""); got != "first draft" {
		t.Fatalf("GET: %q", got)
	}
	// Names match ignoring case, like in the web app.
	if got := d.expect(200, "GET", "/docs/REPORT.txt", ""); got != "first draft" {
		t.Fatalf("case-insensitive GET: %q", got)
	}

	// The file is a normal KeptBox file: in the web app and in the journal.
	var list struct{ Items []node }
	c.expect(c.do("GET", "/api/v1/nodes/"+root+"/children", ""), 200).json(&list)
	if len(list.Items) != 1 || list.Items[0].Name != "Docs" {
		t.Fatalf("web view: %+v", list.Items)
	}
	docs := list.Items[0].ID
	c.expect(c.do("GET", "/api/v1/nodes/"+docs+"/children", ""), 200).json(&list)
	fileID := list.Items[0].ID

	// Overwriting keeps the file's identity and makes a new revision.
	d.expect(201, "PUT", "/Docs/report.txt", "second draft")
	var n node
	c.expect(c.do("GET", "/api/v1/nodes/"+fileID, ""), 200).json(&n)
	if n.Rev != 2 || n.Size != int64(len("second draft")) {
		t.Fatalf("after overwrite: %+v", n)
	}

	// PROPFIND lists the folder.
	listing := d.expect(207, "PROPFIND", "/Docs/", "", "Depth", "1")
	if !strings.Contains(listing, "report.txt") || !strings.Contains(listing, "getetag") {
		t.Fatalf("propfind: %s", listing)
	}

	// MOVE renames and keeps the identity.
	d.expect(201, "MOVE", "/Docs/report.txt", "", "Destination", c.url+"/dav/Docs/final.txt")
	c.expect(c.do("GET", "/api/v1/nodes/"+fileID, ""), 200).json(&n)
	if n.Name != "final.txt" {
		t.Fatalf("after move: %+v", n)
	}

	d.expect(201, "COPY", "/Docs/final.txt", "", "Destination", c.url+"/dav/Docs/copy.txt")
	if got := d.expect(200, "GET", "/Docs/copy.txt", ""); got != "second draft" {
		t.Fatalf("copy: %q", got)
	}

	// DELETE moves to the trash: it can be undone.
	d.expect(204, "DELETE", "/Docs/final.txt", "")
	d.expect(404, "GET", "/Docs/final.txt", "")
	c.expect(c.do("GET", "/api/v1/trash", ""), 200).json(&list)
	if len(list.Items) != 1 || list.Items[0].ID != fileID {
		t.Fatalf("trash: %+v", list.Items)
	}

	// Locking, as Finder and Windows do before writing.
	lock := `<?xml version="1.0"?><d:lockinfo xmlns:d="DAV:"><d:lockscope><d:exclusive/></d:lockscope><d:locktype><d:write/></d:locktype></d:lockinfo>`
	res, _ := d.do("LOCK", "/Docs/copy.txt", lock, "Timeout", "Second-60")
	if res.StatusCode != 200 || res.Header.Get("Lock-Token") == "" {
		t.Fatalf("LOCK: %d", res.StatusCode)
	}
	d.expect(204, "UNLOCK", "/Docs/copy.txt", "", "Lock-Token", res.Header.Get("Lock-Token"))
}

func TestWebDAVRulesStillApply(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	user, secret, _ := c.appPassword("pc")
	d := davClient{t: t, url: c.url, user: user, pass: secret}

	// Invalid names are refused, nothing is created.
	d.expect(403, "PUT", "/bad:name.txt", "x")
	d.expect(403, "MKCOL", "/CON", "")
	// The root cannot be deleted.
	if res, _ := d.do("DELETE", "/", ""); res.StatusCode < 400 {
		t.Fatalf("DELETE /: %d", res.StatusCode)
	}
	d.expect(207, "PROPFIND", "/", "", "Depth", "0")
	// A folder cannot be overwritten by a file.
	d.expect(201, "MKCOL", "/Folder", "")
	if res, _ := d.do("PUT", "/Folder", "x"); res.StatusCode < 400 {
		t.Fatalf("PUT over a folder: %d", res.StatusCode)
	}
	// Paths cannot climb out of the user's files.
	d.expect(201, "PUT", "/inside.txt", "mine")
	for _, p := range []string{"/../inside.txt", "/Folder/../../inside.txt", "/%2e%2e/%2e%2e/etc/passwd"} {
		res, body := d.do("GET", p, "")
		if res.StatusCode == 200 && body != "mine" {
			t.Fatalf("%s escaped: %q", p, body)
		}
	}
	// OS clutter is accepted and dropped.
	d.expect(201, "PUT", "/.DS_Store", "junk")
	d.expect(201, "PUT", "/._inside.txt", "junk")
	d.expect(404, "GET", "/.DS_Store", "")
	var list struct{ Items []node }
	c.expect(c.do("GET", "/api/v1/nodes/"+root+"/children", ""), 200).json(&list)
	for _, n := range list.Items {
		if strings.HasPrefix(n.Name, ".DS") || strings.HasPrefix(n.Name, "._") {
			t.Fatalf("clutter stored: %s", n.Name)
		}
	}
}

func TestWebDAVQuota(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, bob, _ := admin.addUser("bob", `,"quota_bytes":100`)
	user, secret, _ := bob.appPassword("phone")
	d := davClient{t: t, url: admin.url, user: user, pass: secret}

	d.expect(201, "PUT", "/a.bin", strings.Repeat("x", 60))
	res, _ := d.do("PUT", "/b.bin", strings.Repeat("x", 60))
	if res.StatusCode != 413 {
		t.Fatalf("over quota: %d", res.StatusCode)
	}
	d.expect(404, "GET", "/b.bin", "")
}

func TestWebDAVIsolatesUsers(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	au, as, _ := admin.appPassword("admin pc")
	davClient{t: t, url: admin.url, user: au, pass: as}.expect(201, "PUT", "/secret.txt", "admin only")

	bobU, bob, _ := admin.addUser("bob", "")
	user, secret, _ := bob.appPassword("bob pc")
	d := davClient{t: t, url: admin.url, user: user, pass: secret}
	d.expect(404, "GET", "/secret.txt", "")
	// Bob's app password does not work with alice's name, and vice versa.
	davClient{t: t, url: admin.url, user: "alice", pass: secret}.expect(401, "PROPFIND", "/", "", "Depth", "0")
	davClient{t: t, url: admin.url, user: "bob", pass: as}.expect(401, "PROPFIND", "/", "", "Depth", "0")
	// Same path for both users, separate files and separate locks.
	d.expect(201, "PUT", "/secret.txt", "bob's")
	adminDav := davClient{t: t, url: admin.url, user: au, pass: as}
	if got := adminDav.expect(200, "GET", "/secret.txt", ""); got != "admin only" {
		t.Fatalf("admin's file changed: %q", got)
	}

	// A disabled account's app passwords stop working.
	admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+bobU.ID, `{"disabled":true}`), 200)
	d.expect(401, "PROPFIND", "/", "", "Depth", "0")
}

func TestWebDAVRefusesCrossSiteAndGuessing(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("pc")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	d.expect(403, "PUT", "/x.txt", "x", "Origin", "https://evil.example")
	d.expect(403, "PUT", "/x.txt", "x", "Sec-Fetch-Site", "cross-site")
	d.expect(201, "PUT", "/x.txt", "x")
	d.expect(403, "GET", "/x.txt", "", "Origin", "https://evil.example")
	d.expect(200, "GET", "/x.txt", "", "Sec-Fetch-Site", "cross-site") // a link to it somewhere

	guess := davClient{t: t, url: c.url, user: "alice", pass: "aaaa-bbbb-cccc-dddd-eeee-ffff-gggg-hhhh"}
	limited := false
	for i := 0; i < 20; i++ {
		if res, _ := guess.do("PROPFIND", "/", "", "Depth", "0"); res.StatusCode == 429 {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("app password guessing is not rate limited")
	}
}

func TestWebDAVKeepsTheClientsModificationTime(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("rclone")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	res, _ := d.do("PUT", "/old.txt", "from 2020", "X-OC-Mtime", "1600000000")
	if res.StatusCode != 201 || res.Header.Get("X-OC-Mtime") != "accepted" {
		t.Fatalf("PUT: %d %v", res.StatusCode, res.Header)
	}
	listing := d.expect(207, "PROPFIND", "/old.txt", "", "Depth", "0")
	if !strings.Contains(listing, "Sun, 13 Sep 2020 12:26:40 GMT") {
		t.Fatalf("modification time not kept: %s", listing)
	}
	// Nonsense is ignored rather than applied.
	res, _ = d.do("PUT", "/other.txt", "x", "X-OC-Mtime", "-5")
	if res.StatusCode != 201 || res.Header.Get("X-OC-Mtime") != "" {
		t.Fatalf("bad mtime: %d %v", res.StatusCode, res.Header)
	}
}

// A browser can open /dav/ URLs too (it asks for the app password, or reuses
// one it remembers). A file someone uploaded, say through an upload-only
// link, must never run as a page on KeptBox's origin, where its script
// would act with the owner's session cookie.
func TestWebDAVNeverRendersFilesAsPages(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("Laptop")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	for _, name := range []string{"page.html", "image.svg", "page.xhtml", "notes.txt"} {
		d.expect(201, "PUT", "/"+name, "<script>alert(document.cookie)</script>")
		for _, method := range []string{"GET", "HEAD"} {
			res, _ := d.do(method, "/"+name, "")
			if res.StatusCode != 200 {
				t.Fatalf("%s %s: %d", method, name, res.StatusCode)
			}
			if !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") {
				t.Errorf("%s %s: not forced to download: %q", method, name, res.Header.Get("Content-Disposition"))
			}
			if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") || strings.Contains(csp, "script-src") {
				t.Errorf("%s %s: CSP %q", method, name, csp)
			}
		}
		if res, b := d.do("POST", "/"+name, ""); res.StatusCode != 405 || strings.Contains(b, "script") {
			t.Errorf("POST %s: %d %q", name, res.StatusCode, b)
		}
	}
	// A page of ours that was made to load a script from here gets none.
	for _, name := range []string{"evil.js", "evil.MJS"} {
		d.expect(201, "PUT", "/"+name, "alert(1)")
		if res, _ := d.do("GET", "/"+name, ""); res.Header.Get("Content-Type") != "application/octet-stream" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("GET %s: %v", name, res.Header)
		}
	}
}

// A proxy in front may keep pictures for everybody by the ending of their address, whoever asked: Nginx Proxy Manager does with "Cache
// Assets" on, for half an hour, and leaves Cache-Control out of account. Addresses over WebDAV end so, and are the same for each account:
// a stranger then got a picture without a password, another account got it in place of its own, and one refusal held for everybody (tried
// with nginx, 2026-12-28). It does heed "Vary: *". What is refused must say it too.
func TestWhatGoesOverWebDAVIsKeptByNoProxy(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("pc")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	d.expect(201, "PUT", "/one.jpg", "\xff\xd8\xffpicture")
	first, _ := d.do("GET", "/one.jpg", "")
	stranger := davClient{t: t, url: c.url}
	guess := davClient{t: t, url: c.url, user: user, pass: "aaaa-bbbb-cccc-dddd-eeee-ffff-gggg-hhhh"}
	for _, try := range []struct {
		who          davClient
		method, path string
		status       int
		headers      []string
	}{
		{d, "GET", "/one.jpg", 200, nil},
		{d, "HEAD", "/one.jpg", 200, nil},
		{d, "GET", "/one.jpg", 206, []string{"Range", "bytes=0-1"}},
		{d, "GET", "/one.jpg", 416, []string{"Range", "bytes=900-"}},
		{d, "GET", "/one.jpg", 304, []string{"If-None-Match", first.Header.Get("ETag")}},
		{d, "GET", "/none.jpg", 404, nil},
		{d, "GET", "/one.jpg", 403, []string{"Origin", "https://evil.example"}},
		{d, "PROPFIND", "/one.jpg", 207, []string{"Depth", "0"}},
		{stranger, "GET", "/one.jpg", 401, nil},
		{stranger, "HEAD", "/one.jpg", 401, nil},
		{guess, "GET", "/one.jpg", 401, nil},
		{guess, "GET", "/one.jpg", 429, nil},
	} {
		res, _ := try.who.do(try.method, try.path, "", try.headers...)
		for i := 0; try.status == 429 && res.StatusCode != 429 && i < 20; i++ {
			res, _ = try.who.do(try.method, try.path, "")
		}
		if res.StatusCode != try.status {
			t.Errorf("%s %s %v: status %d, want %d", try.method, try.path, try.headers, res.StatusCode, try.status)
		}
		// Go takes Cache-Control off a 416, which holds nothing of the file.
		if got := res.Header.Values("Vary"); len(got) != 1 || got[0] != "*" || !strings.HasPrefix(res.Header.Get("Cache-Control"), "private") && try.status != 416 {
			t.Errorf("%s %s, %d: a proxy may keep it: Vary %q, Cache-Control %q", try.method, try.path, res.StatusCode, got, res.Header.Get("Cache-Control"))
		}
	}
}

// rawPut sends a PUT whose body ends after sent of the declared bytes (the
// connection is half-closed, as when a network drops), and returns the
// status line of the server's answer.
func (d davClient) rawPut(path string, declared int, sent string) string {
	d.t.Helper()
	u, _ := url.Parse(d.url)
	conn, err := net.Dial("tcp", u.Host)
	if err != nil {
		d.t.Fatal(err)
	}
	defer conn.Close()
	auth := base64.StdEncoding.EncodeToString([]byte(d.user + ":" + d.pass))
	fmt.Fprintf(conn, "PUT /dav%s HTTP/1.1\r\nHost: %s\r\nAuthorization: Basic %s\r\nContent-Length: %d\r\n\r\n%s",
		path, u.Host, auth, declared, sent)
	conn.(*net.TCPConn).CloseWrite()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, _ := bufio.NewReader(conn).ReadString('\n')
	return strings.TrimSpace(line)
}

// rawChunkedPut sends a chunked PUT whose body breaks off with a malformed
// chunk, on a connection that stays open, and returns the status line.
func (d davClient) rawChunkedPut(path, good string) string {
	d.t.Helper()
	u, _ := url.Parse(d.url)
	conn, err := net.Dial("tcp", u.Host)
	if err != nil {
		d.t.Fatal(err)
	}
	defer conn.Close()
	auth := base64.StdEncoding.EncodeToString([]byte(d.user + ":" + d.pass))
	fmt.Fprintf(conn, "PUT /dav%s HTTP/1.1\r\nHost: %s\r\nAuthorization: Basic %s\r\nTransfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\nzz\r\n",
		path, u.Host, auth, len(good), good)
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, _ := bufio.NewReader(conn).ReadString('\n')
	return strings.TrimSpace(line)
}

// A PUT that does not arrive whole must change nothing: the webdav package
// closes the file even when copying the body failed, and closing is what
// puts it in place.
func TestWebDAVInterruptedPutChangesNothing(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("Laptop")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	d.expect(201, "PUT", "/report.txt", "the complete original")

	if st := d.rawPut("/report.txt", 1000, "the first ten"); strings.Contains(st, " 201 ") || strings.Contains(st, " 204 ") {
		t.Errorf("interrupted overwrite answered %q", st)
	}
	if got := d.expect(200, "GET", "/report.txt", ""); got != "the complete original" {
		t.Fatalf("an interrupted upload replaced the file with %q", got)
	}
	d.rawPut("/new.txt", 1000, "only part")
	d.expect(404, "GET", "/new.txt", "")
	// A body that breaks without the connection dropping (the request's
	// context stays alive, so nothing stops the import by accident).
	if st := d.rawChunkedPut("/report.txt", "the first ten"); strings.Contains(st, " 201 ") || strings.Contains(st, " 204 ") {
		t.Errorf("broken chunked overwrite answered %q", st)
	}
	if got := d.expect(200, "GET", "/report.txt", ""); got != "the complete original" {
		t.Fatalf("a broken upload replaced the file with %q", got)
	}
	d.rawChunkedPut("/new.txt", "only part")
	d.expect(404, "GET", "/new.txt", "")
	// No version was made of the original either.
	var versions struct{ Items []any }
	var tree struct {
		Items []node `json:"items"`
	}
	var me struct {
		RootID string `json:"root_id"`
	}
	c.expect(c.do("GET", "/api/v1/me", ""), 200).json(&me)
	c.expect(c.do("GET", "/api/v1/nodes/"+me.RootID+"/children", ""), 200).json(&tree)
	if len(tree.Items) != 1 {
		t.Fatalf("files: %+v", tree.Items)
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+tree.Items[0].ID+"/versions", ""), 200).json(&versions)
	if len(versions.Items) != 0 {
		t.Fatalf("versions: %+v", versions.Items)
	}
}

// unsized is a body of unknown length: the client sends it chunked, with no
// Content-Length for the server to check in advance.
type unsized struct{ io.Reader }

// Without a Content-Length the quota cannot be checked before the upload,
// so it is enforced while the bytes arrive: nothing over it is kept.
func TestWebDAVChunkedPutRespectsTheQuota(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, bob, _ := admin.addUser("bob", `,"quota_bytes":1000`)
	user, secret, _ := bob.appPassword("Laptop")
	d := davClient{t: t, url: bob.url, user: user, pass: secret}

	var sent *atomic.Int64 // the client may still be reading the body after the answer
	put := func(name string, size int) *http.Response {
		sent = new(atomic.Int64)
		req, _ := http.NewRequest("PUT", d.url+"/dav/"+name, unsized{&counting{r: strings.NewReader(strings.Repeat("x", size)), n: sent}})
		req.SetBasicAuth(user, secret)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if req.ContentLength != 0 || len(req.TransferEncoding) > 0 && req.TransferEncoding[0] != "chunked" {
			t.Fatalf("request was not chunked: %d %v", req.ContentLength, req.TransferEncoding)
		}
		return res
	}
	// 64 MiB offered: the server must stop reading soon after the quota, not
	// write it all to disk first and refuse it afterwards.
	if res := put("big.bin", 64<<20); res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("over quota: %d", res.StatusCode)
	}
	if n := sent.Load(); n > 8<<20 {
		t.Errorf("the server read %d bytes of an upload over a 1000-byte quota", n)
	}
	d.expect(404, "GET", "/big.bin", "")
	if res := put("small.bin", 600); res.StatusCode != http.StatusCreated {
		t.Fatalf("within quota: %d", res.StatusCode)
	}
	// 600 used: another 600 does not fit.
	if res := put("second.bin", 600); res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("second over quota: %d", res.StatusCode)
	}
	d.expect(404, "GET", "/second.bin", "")
}

type counting struct {
	r io.Reader
	n *atomic.Int64
}

func (c *counting) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	return n, err
}

func TestRenamingAnAppPassword(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, bob, _ := admin.addUser("bob", "")
	user, secret, id := bob.appPassword("Laptop")
	bob.expect(bob.do("PATCH", "/api/v1/me/app-passwords/"+id, `{"name":"Phone"}`), 204)
	if b := string(bob.expect(bob.do("GET", "/api/v1/me/app-passwords", ""), 200).body); !strings.Contains(b, "Phone") || strings.Contains(b, "Laptop") {
		t.Fatalf("list: %s", b)
	}
	// The secret stays what it was.
	davClient{t: t, url: bob.url, user: user, pass: secret}.expect(207, "PROPFIND", "/", "", "Depth", "0")
	bob.expect(bob.do("PATCH", "/api/v1/me/app-passwords/"+id, `{"name":"  "}`), 400)
	admin.expect(admin.do("PATCH", "/api/v1/me/app-passwords/"+id, `{"name":"Mine"}`), 404) // someone else's
}

// Over WebDAV an attached disk is a folder to read, and every change is
// refused up front with a status that says so.
func TestWebDAVOnAttachedDisk(t *testing.T) {
	disk := t.TempDir()
	os.WriteFile(filepath.Join(disk, "photo.txt"), []byte("on the disk"), 0o640)
	srv, drv := newServerDrive(t, func(c *config.Config) { c.Disks = []config.Disk{{User: "alice", Name: "Photos", Path: disk}} })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()
	ids, err := drv.Users(context.Background())
	if err != nil || len(ids) != 1 {
		t.Fatal(err, ids)
	}
	if _, err := drv.ScanUser(context.Background(), ids[0]); err != nil {
		t.Fatal(err)
	}
	user, secret, _ := c.appPassword("laptop")
	d := davClient{t: t, url: c.url, user: user, pass: secret}

	if got := d.expect(207, "PROPFIND", "/", "", "Depth", "1"); !strings.Contains(got, "Photos") {
		t.Fatalf("listing: %s", got)
	}
	if got := d.expect(200, "GET", "/Photos/photo.txt", ""); got != "on the disk" {
		t.Fatalf("read: %q", got)
	}
	d.expect(201, "PUT", "/mine.txt", "mine")
	dest := func(p string) string { return c.url + "/dav" + p }
	d.expect(403, "PUT", "/Photos/new.txt", "no")
	d.expect(403, "PUT", "/Photos/photo.txt", "overwrite")
	d.expect(403, "MKCOL", "/Photos/folder", "")
	d.expect(403, "DELETE", "/Photos/photo.txt", "")
	d.expect(403, "DELETE", "/Photos", "")
	d.expect(403, "MOVE", "/Photos/photo.txt", "", "Destination", dest("/moved.txt"))
	d.expect(403, "MOVE", "/mine.txt", "", "Destination", dest("/Photos/mine.txt"))
	d.expect(403, "COPY", "/mine.txt", "", "Destination", dest("/Photos/mine.txt"))
	d.expect(403, "LOCK", "/Photos/photo.txt", "")
	for _, method := range []string{"LOCK", "PUT", "MKCOL", "DELETE"} { // in capitals or not, it is the same disk
		d.expect(403, method, "/photos/new", "")
	}
	d.expect(201, "COPY", "/Photos/photo.txt", "", "Destination", dest("/copy.txt")) // reading is fine
	if got := d.expect(200, "GET", "/copy.txt", ""); got != "on the disk" {
		t.Fatalf("copy: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(disk, "photo.txt")); string(got) != "on the disk" {
		t.Fatalf("the disk changed: %q", got)
	}
	if list, _ := os.ReadDir(disk); len(list) != 1 {
		t.Fatalf("something was added: %v", list)
	}
}

// WebDAV does not see the vault's folder (review D1): an app password cannot move or trash the vault,
// nor write over a sealed file. The folder itself is the vault's on every route.
func TestWebDAVDoesNotSeeTheVault(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	user, secret, _ := c.appPassword("player")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	// Before there is a vault, WebDAV cannot make its folder either: the vault would take it as its own.
	if res, _ := d.do("MKCOL", "/KeptBox%20Vault", ""); res.StatusCode < 400 {
		t.Fatalf("MKCOL of the vault's folder: %d", res.StatusCode)
	}
	c.expect(c.do("PUT", "/api/v1/me/vault", `{"header":"one","revision":0}`), 200)
	vault := c.mkdir(root, "KeptBox Vault")
	sealed := c.tusUpload(vault.ID, "x.kbv", "sealed")

	d.expect(404, "PROPFIND", "/KeptBox%20Vault", "")
	d.expect(404, "GET", "/KeptBox%20Vault/x.kbv", "")
	d.expect(404, "GET", "/keptbox%20vault/x.kbv", "") // names match ignoring case: so does this
	d.expect(404, "DELETE", "/KeptBox%20Vault", "")
	for _, method := range []string{"PUT", "MKCOL"} {
		if res, _ := d.do(method, "/KeptBox%20Vault/new.kbv", "x"); res.StatusCode < 400 {
			t.Fatalf("%s into the vault: %d", method, res.StatusCode)
		}
	}
	if got := d.expect(207, "PROPFIND", "/", ""); strings.Contains(got, "KeptBox") {
		t.Fatalf("the root's listing shows it: %s", got)
	}
	// Still there, untouched; and the folder itself cannot be renamed or trashed by hand.
	c.expect(c.do("GET", "/api/v1/nodes/"+sealed+"/content", ""), 200)
	c.expect(c.do("PATCH", "/api/v1/nodes/"+vault.ID, `{"name":"Not a vault"}`, "If-Match", c.rev(vault.ID)), 403)
	c.expect(c.do("DELETE", "/api/v1/nodes/"+vault.ID, "", "If-Match", c.rev(vault.ID)), 403)
}

// A COPY that does not fit says so and leaves nothing, not even the part that did.
func TestWebDAVCopyKeepsTheQuota(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, bob, _ := admin.addUser("bob", `,"quota_bytes":100`)
	user, secret, _ := bob.appPassword("phone")
	d := davClient{t: t, url: admin.url, user: user, pass: secret}
	d.expect(201, "PUT", "/a.bin", strings.Repeat("x", 60))
	req, err := http.NewRequest("COPY", d.url+"/dav/a.bin", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(user, secret)
	req.Header.Set("Destination", d.url+"/dav/b.bin")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("copy over quota: %d", res.StatusCode)
	}
	d.expect(404, "GET", "/b.bin", "")
}

// PROPPATCH opens what it is about for writing, and closes it: Finder and Explorer send one after every
// upload to set its time, and the file came out empty (the review before the release, 04 #1).
func TestWebDAVPropertiesLeaveTheFileAlone(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("Finder")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	d.expect(201, "MKCOL", "/Docs", "")
	d.expect(201, "PUT", "/Docs/report.txt", "second draft")
	for _, prop := range []string{`<Z:Win32LastModifiedTime xmlns:Z="urn:schemas-microsoft-com:">Sun, 13 Dec 2026 10:00:00 GMT</Z:Win32LastModifiedTime>`, `<D:lastmodified>Sun, 13 Dec 2026 10:00:00 GMT</D:lastmodified>`, `<D:getlastmodified>Sun, 13 Dec 2026 10:00:00 GMT</D:getlastmodified>`} {
		body := `<?xml version="1.0" encoding="utf-8"?><D:propertyupdate xmlns:D="DAV:"><D:set><D:prop>` + prop + `</D:prop></D:set></D:propertyupdate>`
		for path, want := range map[string]int{"/Docs/report.txt": 207, "/Docs": 207, "/Docs/new.txt": 404} {
			if res, b := d.do("PROPPATCH", path, body); res.StatusCode != want || want == 207 && !strings.Contains(b, "403") {
				t.Errorf("%s: %d, want %d: %s", path, res.StatusCode, want, b)
			}
		}
		if got := d.expect(200, "GET", "/Docs/report.txt", ""); got != "second draft" {
			t.Fatalf("after %s the file holds %q", prop, got)
		}
		d.expect(404, "GET", "/Docs/new.txt", "")
	}
	var versions struct{ Items []any }
	var found struct{ Items []struct{ ID string } }
	c.expect(c.do("GET", "/api/v1/search?q=report.txt", ""), 200).json(&found)
	if len(found.Items) != 1 {
		t.Fatalf("%+v", found)
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+found.Items[0].ID+"/versions", ""), 200).json(&versions)
	if len(versions.Items) != 0 {
		t.Errorf("%d older versions of a file that was written once", len(versions.Items))
	}
}

// A MOVE or COPY removes what is at its destination first. Where that is the thing itself, or what it is in,
// it removed what it was about to move.
func TestWebDAVMovesOntoItselfLoseNothing(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("sync")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	d.expect(201, "MKCOL", "/Docs", "")
	d.expect(201, "MKCOL", "/Docs/Inner", "")
	d.expect(201, "PUT", "/Docs/Report.txt", "the report")
	d.expect(201, "PUT", "/Docs/Inner/deep.txt", "deep")
	to := func(p string) []string { return []string{"Destination", c.url + "/dav" + p, "Overwrite", "T"} }

	// Only the case changes: a rename, as anywhere else.
	d.expect(201, "MOVE", "/Docs/Report.txt", "", to("/docs/report.txt")...)
	if b := d.expect(207, "PROPFIND", "/Docs", "", "Depth", "1"); !strings.Contains(b, "report.txt") || strings.Contains(b, "Report.txt") {
		t.Errorf("not renamed: %s", b)
	}
	d.expect(201, "MOVE", "/Docs", "", to("/DOCS")...)

	for _, try := range [][3]string{
		{"COPY", "/Docs/report.txt", "/docs/REPORT.txt"}, {"COPY", "/Docs", "/docs"}, {"COPY", "/Docs", "/Docs/Inner"}, {"COPY", "/Docs", "/Docs/new"},
		{"COPY", "/Docs/Inner/deep.txt", "/docs/inner"}, {"MOVE", "/Docs/Inner/deep.txt", "/docs"}, {"MOVE", "/Docs", "/docs/Inner"}, {"MOVE", "/Docs", "/docs/new"},
	} {
		if res, b := d.do(try[0], try[1], "", to(try[2])...); res.StatusCode != 403 {
			t.Errorf("%v: %d %s", try, res.StatusCode, b)
		}
		if got := d.expect(200, "GET", "/Docs/report.txt", ""); got != "the report" {
			t.Fatalf("after %v: %q", try, got)
		}
		if got := d.expect(200, "GET", "/Docs/Inner/deep.txt", ""); got != "deep" {
			t.Fatalf("after %v: %q", try, got)
		}
	}
	var trash struct{ Items []any }
	c.expect(c.do("GET", "/api/v1/trash", ""), 200).json(&trash)
	if len(trash.Items) != 0 {
		t.Errorf("%d things in the trash", len(trash.Items))
	}

	// A folder is copied with what is in it.
	d.expect(201, "COPY", "/Docs", "", to("/Docs2")...)
	if got := d.expect(200, "GET", "/Docs2/Inner/deep.txt", ""); got != "deep" {
		t.Errorf("copied: %q", got)
	}
}

// What is not kept is not said to be kept: an upload under a name KeptBox uses itself is refused, and a name
// that only looks like one is an ordinary name (04 #4).
func TestWebDAVNamesThatLookLikeOurs(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("sync")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	for _, name := range []string{"/budget.kept-partial-2026.xlsx", "/notes.kept-old-1.txt", "/about .kept-old- files.md"} {
		res, _ := d.do("PUT", name, "x")
		if res.StatusCode == 403 {
			continue
		}
		if got, b := d.do("GET", name, ""); res.StatusCode != 201 || got.StatusCode != 200 || b != "x" {
			t.Errorf("%s: PUT %d, GET %d %q", name, res.StatusCode, got.StatusCode, b)
		}
	}
}

// The checks, the package, its locks and the files read a path in the same way, however it is written.
func TestWebDAVPathsAreReadInOneWay(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("sync")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	d.expect(201, "MKCOL", "/Docs", "")
	d.expect(201, "PUT", "/Docs/report.txt", "the report")
	d.expect(201, "MKCOL", "/dav", "")
	d.expect(201, "MKCOL", "/dav/Sub", "")
	d.expect(201, "PUT", "/dav/Sub/deep.txt", "deep")
	to := func(p string) []string { return []string{"Destination", c.url + p, "Overwrite", "T"} }
	whole := func(when string) {
		t.Helper()
		for p, want := range map[string]string{"/docs/report.txt": "the report", "/dav/Sub/deep.txt": "deep"} {
			if res, got := d.do("GET", p, ""); res.StatusCode != 200 || got != want {
				t.Fatalf("%s: %s: %d %q", when, p, res.StatusCode, got)
			}
		}
	}

	// Only the capitals change, and the rest is written oddly: a rename, not a way into the trash.
	for _, p := range []string{"/dav/docs/", "/dav/./DOCS", "/dav//docs/"} {
		d.expect(201, "MOVE", "/Docs", "", to(p)...)
		whole("MOVE to " + p)
	}
	d.expect(201, "MOVE", "/Docs/report.txt", "", to("/dav/docs//./REPORT.txt")...)
	whole("a file")

	// Onto itself, or into itself, by way of a folder that is called like the address.
	for _, try := range [][2]string{{"COPY", "/dav/../dav/dav/Sub/new"}, {"MOVE", "/dav/../dav/dav/Sub/deep.txt"}, {"MOVE", "/dav/x/../dav/sub/new"}} {
		if res, b := d.do(try[0], "/dav/Sub", "", to(try[1])...); res.StatusCode != 403 {
			t.Errorf("%v: %d %s", try, res.StatusCode, b)
		}
		whole(try[0] + " " + try[1])
	}
	// Out of the files altogether, also where the name only begins alike.
	for _, p := range []string{"/api/v1/x", "/davx", "/dav/../x"} {
		if res, b := d.do("COPY", "/Docs/report.txt", "", to(p)...); res.StatusCode != 502 {
			t.Errorf("to %s: %d %s", p, res.StatusCode, b)
		}
	}
	for _, p := range []string{"/a%00b.txt", "/%ff%fe.txt"} {
		if res, b := d.do("LOCK", p, lockAsk); res.StatusCode != 400 {
			t.Errorf("LOCK %s: %d %s", p, res.StatusCode, b)
		}
	}
}

const lockAsk = `<?xml version="1.0"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockinfo>`

// What is at the destination makes way only for something that comes.
func TestWebDAVKeepsWhatNothingReplaces(t *testing.T) {
	c := newClient(t)
	c.setup()
	_, bob, _ := c.addUser("bob", `,"quota_bytes":1000`)
	user, secret, _ := bob.appPassword("sync")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	d.expect(201, "PUT", "/keep.txt", "keep")
	d.expect(201, "MKCOL", "/big", "")
	d.expect(201, "PUT", "/big/a.bin", strings.Repeat("a", 700))
	to := []string{"Destination", c.url + "/dav/keep.txt", "Overwrite", "T"}
	if res, b := d.do("MOVE", "/not-there.txt", "", to...); res.StatusCode != 404 {
		t.Errorf("MOVE of nothing: %d %s", res.StatusCode, b)
	}
	d.expect(200, "GET", "/keep.txt", "")

	for _, from := range []string{"/big/a.bin", "/big"} {
		if res, b := d.do("COPY", from, "", to...); res.StatusCode != 413 {
			t.Errorf("COPY of %s without room: %d %s", from, res.StatusCode, b)
		}
		if got := d.expect(200, "GET", "/keep.txt", ""); got != "keep" {
			t.Errorf("after a copy that did not fit: %q", got)
		}
	}
}

// Somebody else's lock holds, however the name is written and whatever other lock one has.
func TestWebDAVLocksHold(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("sync")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	lock := func(p string) string {
		t.Helper()
		res, b := d.do("LOCK", p, lockAsk, "Timeout", "Second-600")
		if res.StatusCode != 200 && res.StatusCode != 201 {
			t.Fatalf("LOCK %s: %d %s", p, res.StatusCode, b)
		}
		return "(" + res.Header.Get("Lock-Token") + ")"
	}
	d.expect(201, "MKCOL", "/Docs", "")
	d.expect(201, "PUT", "/Docs/Café.txt", "mine")
	mine, other := lock("/Docs/Café.txt"), lock("/other.txt")

	for _, p := range []string{"/docs/CAFÉ.TXT", "/Docs/Café.txt"} {
		for _, method := range []string{"PUT", "DELETE"} {
			if res, b := d.do(method, p, "theirs"); res.StatusCode != 423 {
				t.Errorf("%s %s: %d %s", method, p, res.StatusCode, b)
			}
		}
	}
	tagged := "<" + c.url + "/dav/other.txt> " + other
	for _, method := range []string{"PUT", "DELETE"} {
		if res, b := d.do(method, "/Docs/Café.txt", "theirs", "If", tagged); res.StatusCode != 412 {
			t.Errorf("%s with the token of another file: %d %s", method, res.StatusCode, b)
		}
	}
	if got := d.expect(200, "GET", "/Docs/Café.txt", ""); got != "mine" {
		t.Errorf("%q", got)
	}

	// Whoever has the lock goes on, under any spelling, and the token of another file harms nothing that is free.
	d.expect(201, "PUT", "/docs/café.txt", "mine too", "If", mine)
	d.expect(201, "PUT", "/free.txt", "x", "If", tagged)
	d.expect(201, "PUT", "/free.txt", "x again") // and leaves no lock behind
	res, b := d.do("LOCK", "/Docs/Café.txt", "", "If", mine, "Timeout", "Second-600")
	if res.StatusCode != 200 || !strings.Contains(b, "/Docs/Café.txt") {
		t.Errorf("renewed: %d %s", res.StatusCode, b)
	}
	d.expect(201, "MOVE", "/free.txt", "", "Destination", c.url+"/dav/FREE.txt")
	d.expect(201, "PUT", "/free.txt", "x once more")
}

// A lock is only given where a file can be, and the answer says what is wrong.
func TestWebDAVLocksNothingThatCannotBe(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("sync")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	for p, want := range map[string]int{
		"/bad:name.txt": 403, "/CON": 403, "/trailing.": 403, "/.keptbox": 403, "/KeptBox%20Vault/new.kbv": 403, "/none/file.txt": 409,
		"/new.txt": 201, "/._new.txt": 201,
	} {
		if res, b := d.do("LOCK", p, lockAsk); res.StatusCode != want {
			t.Errorf("LOCK %s: %d %s, want %d", p, res.StatusCode, b, want)
		}
	}
	// Nor is a folder made, or a file moved, where WebDAV itself does not see it.
	d.expect(201, "PUT", "/real.txt", "real")
	for _, name := range []string{"/.DS_Store", "/._x", "/~$x.docx", "/.keptbox"} {
		if res, b := d.do("MKCOL", name, ""); res.StatusCode != 403 {
			t.Errorf("MKCOL %s: %d %s", name, res.StatusCode, b)
		}
		if res, b := d.do("MOVE", "/real.txt", "", "Destination", c.url+"/dav"+name); res.StatusCode != 403 {
			t.Errorf("MOVE to %s: %d %s", name, res.StatusCode, b)
		}
	}
	d.expect(403, "PUT", "/.keptbox", "x")
	d.expect(200, "GET", "/real.txt", "")
}

// A small question may not have an answer without end: each property asked for is answered for each file.
func TestWebDAVQuestionsAreShort(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("sync")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	ask := func(n int) string {
		return `<D:propfind xmlns:D="DAV:"><D:prop>` + strings.Repeat("<D:getetag/>", n) + `</D:prop></D:propfind>`
	}
	d.expect(207, "PROPFIND", "/", ask(20), "Depth", "1")
	if res, b := d.do("PROPFIND", "/", ask(5000), "Depth", "1"); res.StatusCode != 400 {
		t.Errorf("%d, %d bytes", res.StatusCode, len(b))
	}
}
