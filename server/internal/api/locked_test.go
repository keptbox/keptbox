package api_test

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/api"
)

// The locked folder's door (ADR 0064): a session alone opens nothing.

const goodPassword = `{"password":"correct horse battery"}`

// asApp asks as the app does, with the same session in its header.
func (c *client) asApp(method, path, body string) resp {
	c.t.Helper()
	at, _ := url.Parse(c.url)
	for _, k := range c.c.Jar.Cookies(at) {
		if k.Name == "kept_session" {
			return c.anon().do(method, path, body, "Authorization", "Bearer "+k.Value, "User-Agent", "KeptBox Android (test)", "Sec-Fetch-Site", "")
		}
	}
	c.t.Fatal("not signed in")
	return resp{}
}

func (c *client) lockItems(ids ...string) resp {
	c.t.Helper()
	return c.expect(c.do("POST", "/api/v1/locked/items", fmt.Sprintf(`{"ids":["%s"]}`, strings.Join(ids, `","`))), 200)
}

func (c *client) lockedNames() (out []string) {
	c.t.Helper()
	var v struct {
		Items []node `json:"items"`
		Total int    `json:"total"`
	}
	c.expect(c.do("GET", "/api/v1/locked/items", ""), 200).json(&v)
	for _, n := range v.Items {
		out = append(out, n.Name)
	}
	if v.Total != len(out) {
		c.t.Errorf("total %d of %d", v.Total, len(out))
	}
	return out
}

// everythingLocked is each request that gives out or changes what is in the locked folder.
func everythingLocked(id string) [][3]string {
	return [][3]string{
		{"GET", "/api/v1/locked/items", ""},
		{"GET", "/api/v1/locked/items/" + id + "/content", ""},
		{"GET", "/api/v1/locked/items/" + id + "/thumbnail", ""},
		{"PUT", "/api/v1/locked/items/" + id + "/thumbnail?rev=1", "x"},
		{"GET", "/api/v1/locked/items/" + id + "/details", ""},
		{"POST", "/api/v1/locked/restore", `{"ids":["` + id + `"]}`},
		{"POST", "/api/v1/locked/purge", `{"ids":["` + id + `"]}`},
	}
}

func (c *client) refusesAllLocked(id, why string) {
	c.t.Helper()
	for _, q := range everythingLocked(id) {
		r := c.do(q[0], q[1], q[2])
		if r.StatusCode != 403 || !strings.Contains(string(r.body), `"locked"`) || strings.Contains(string(r.body), "secretword") {
			c.t.Errorf("%s: %s %s: %d %s", why, q[0], q[1], r.StatusCode, r.body)
		}
	}
}

func TestASessionAloneDoesNotOpenTheLockedFolder(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "secretword.jpg", "picture")
	c.lockItems(id)
	c.refusesAllLocked(id, "before it was opened")
	if got := string(c.expect(c.do("GET", "/api/v1/locked", ""), 200).body); !strings.Contains(got, `"open":false`) || strings.Contains(got, "secretword") {
		t.Errorf("%s", got)
	}
	c.expect(c.do("POST", "/api/v1/locked/open", `{"password":"wrong password!"}`), 403)
	c.expect(c.do("POST", "/api/v1/locked/open", `{}`), 403)
	c.expect(c.do("POST", "/api/v1/locked/open", `{"key":"made-up"}`), 403)
	c.refusesAllLocked(id, "after wrong passwords")

	c.expect(c.do("POST", "/api/v1/locked/open", goodPassword), 200)
	if got := c.lockedNames(); len(got) != 1 || got[0] != "secretword.jpg" {
		t.Errorf("%v", got)
	}
	r := c.expect(c.do("GET", "/api/v1/locked/items/"+id+"/content", ""), 200)
	if string(r.body) != "picture" || r.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("%q, Cache-Control %q", r.body, r.Header.Get("Cache-Control"))
	}
	if r := c.expect(c.do("GET", "/api/v1/locked/items/"+id+"/content", "", "Range", "bytes=3-"), 206); string(r.body) != "ture" {
		t.Errorf("a part of it: %q", r.body)
	}

	// Another session of the same account has it closed.
	other := c.secondDevice("alice", "correct horse battery")
	other.refusesAllLocked(id, "in another session")

	c.expect(c.do("POST", "/api/v1/locked/close", ""), 204)
	c.refusesAllLocked(id, "after closing")
}

func TestGuessingTheLockedFoldersPasswordIsLimited(t *testing.T) {
	c := newClient(t)
	c.setup()
	for range 40 {
		if c.do("POST", "/api/v1/locked/open", `{"password":"wrong password!"}`).StatusCode == 429 {
			if c.do("POST", "/api/v1/locked/open", goodPassword).StatusCode == 200 {
				t.Error("the right one still gets through, which tells who guesses that it is right")
			}
			return
		}
	}
	t.Error("forty wrong passwords, and no limit")
}

func TestOthersNeverReachALockedFile(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "secretword.jpg", "picture")
	c.lockItems(id)
	_, bob, _ := c.addUser("bobby", "")
	bob.expect(bob.do("POST", "/api/v1/locked/open", `{"password":"another good password"}`), 200)
	if got := bob.lockedNames(); len(got) != 0 {
		t.Errorf("%v", got)
	}
	bob.expect(bob.do("GET", "/api/v1/locked/items/"+id+"/content", ""), 404)
	bob.expect(bob.do("GET", "/api/v1/locked/items/"+id+"/thumbnail", ""), 404)
	for _, what := range []string{"restore", "purge"} {
		if r := bob.expect(bob.do("POST", "/api/v1/locked/"+what, `{"ids":["`+id+`"]}`), 200); !strings.Contains(string(r.body), "not_found") {
			t.Errorf("%s: %s", what, r.body)
		}
	}
	c.anon().expect(c.anon().do("GET", "/api/v1/locked", ""), 401)
}

// While it is open for a session, the ways to every other file still do not lead to a locked one.
func TestTheOrdinaryWaysStayClosedWhileItIsOpen(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "secretword.jpg", "picture")
	link := c.link(id, `{"allow_download":true}`)
	c.lockItems(id)
	c.expect(c.do("POST", "/api/v1/locked/open", goodPassword), 200)
	for _, p := range []string{"/api/v1/nodes/" + id, "/api/v1/nodes/" + id + "/content", "/api/v1/nodes/" + id + "/thumbnail",
		"/api/v1/nodes/" + id + "/details", "/api/v1/nodes/" + id + "/sha256", "/api/v1/nodes/" + id + "/versions", "/api/v1/nodes/" + id + "/path",
		"/api/v1/nodes/" + id + "/links", "/api/v1/trash/" + id + "/thumbnail", "/api/v1/public/" + link.Token} {
		if r := c.do("GET", p, ""); r.StatusCode != 404 {
			t.Errorf("%s: %d %s", p, r.StatusCode, r.body)
		}
	}
	for _, p := range []string{"/api/v1/nodes/" + root + "/children", "/api/v1/search?q=secretword", "/api/v1/trash", "/api/v1/activity",
		"/api/v1/changes?cursor=0", "/api/v1/me/storage"} {
		r := c.expect(c.do("GET", p, ""), 200)
		if strings.Contains(string(r.body), "secretword") {
			t.Errorf("%s shows it: %s", p, r.body)
		}
	}
	for _, q := range [][2]string{{"/api/v1/trash/restore", `{"ids":["` + id + `"]}`}, {"/api/v1/trash/purge", `{"ids":["` + id + `"]}`}} {
		if r := c.do("POST", q[0], q[1]); strings.Contains(string(r.body), "secretword") {
			t.Errorf("%s: %s", q[0], r.body)
		}
	}
	if got := c.lockedNames(); len(got) != 1 {
		t.Errorf("after all that: %v", got)
	}
}

func TestTheLockedFolderClosesByItself(t *testing.T) {
	now := time.Now()
	api.LockedClock(t, func() time.Time { return now })
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "secretword.jpg", "picture")
	c.lockItems(id)
	c.expect(c.do("POST", "/api/v1/locked/open", goodPassword), 200)
	now = now.Add(9 * time.Minute)
	c.lockedNames() // used: open for another while
	now = now.Add(9 * time.Minute)
	c.expect(c.do("GET", "/api/v1/locked", ""), 200) // asking whether it is open is no use of it
	now = now.Add(2 * time.Minute)
	c.refusesAllLocked(id, "after ten minutes")
}

// A film goes over in one answer that takes as long as the film: watching it is using the folder, so that a jump in
// it after half an hour still works. Once closed, what is still on its way opens nothing again.
func TestAFilmBeingWatchedKeepsTheLockedFolderOpen(t *testing.T) {
	var clock atomic.Int64
	clock.Store(time.Now().UnixNano())
	api.LockedClock(t, func() time.Time { return time.Unix(0, clock.Load()) })
	later := func(d time.Duration) { clock.Add(int64(d)) }
	c := newClient(t)
	root := c.setup()
	film := strings.Repeat("0123456789abcdef", 4<<20) // 64 MB: more than the connection itself holds
	id := c.tusUpload(root, "secretword.mp4", film)
	c.lockItems(id)
	watch := func() (part func(int), end func()) {
		c.expect(c.do("POST", "/api/v1/locked/open", goodPassword), 200)
		req, _ := http.NewRequest("GET", c.url+"/api/v1/locked/items/"+id+"/content", nil)
		res, err := c.c.Do(req)
		if err != nil || res.StatusCode != 200 {
			t.Fatal(err, res.StatusCode)
		}
		return func(n int) {
			if _, err := io.CopyN(io.Discard, res.Body, int64(n)); err != nil {
				t.Fatal(err)
			}
		}, func() { res.Body.Close() }
	}
	part, end := watch()
	defer end()
	for range 3 {
		part(16 << 20)
		later(9 * time.Minute)
	}
	part(16 << 20)
	c.lockedNames()

	part, end = watch()
	defer end()
	part(16 << 20)
	c.expect(c.do("POST", "/api/v1/locked/close", ""), 204)
	later(time.Minute)
	part(16 << 20)
	c.refusesAllLocked(id, "closed while a film was on its way")
}

// Before a phone deletes the only other copy it asks whether this one is whole, read from the disk now.
func TestWhetherALockedFileHoldsTheseBytes(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	id, open := c.tusUpload(root, "secretword.jpg", "picture"), c.tusUpload(root, "open.jpg", "picture")
	c.lockItems(id)
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte("picture")))
	ask := func(c *client, id, sum string, size int) string {
		r := c.asApp("POST", "/api/v1/locked/items/"+id+"/verify", fmt.Sprintf(`{"sha256":"%s","size":%d}`, sum, size))
		return fmt.Sprint(r.StatusCode, " ", strings.TrimSpace(string(r.body)))
	}
	if got := ask(c, id, sum, 7); got != `200 {"same":true}` {
		t.Error("the same bytes, the folder closed:", got)
	}
	_, bob, _ := c.addUser("bobby", "")
	other := fmt.Sprintf("%x", sha256.Sum256([]byte("another")))
	if got := ask(c, id, other, 7); got != `200 {"same":false}` {
		t.Error("other bytes:", got)
	}
	if got := ask(c, id, sum, 8); got != `200 {"same":false}` {
		t.Error("another length:", got)
	}
	for why, got := range map[string]string{"one not locked": ask(c, open, sum, 7), "none": ask(c, "nothing", sum, 7), "someone else": ask(bob, id, sum, 7)} {
		if !strings.HasPrefix(got, "404 ") {
			t.Errorf("%s: %s", why, got)
		}
	}
	if got := ask(c, id, "x", 7); !strings.HasPrefix(got, "400 ") {
		t.Error("no sum:", got)
	}
}

func TestWhichFilesAreStillInTheLockedFolder(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	in, out, gone, open := c.tusUpload(root, "in.jpg", "1"), c.tusUpload(root, "out.jpg", "2"), c.tusUpload(root, "gone.jpg", "3"), c.tusUpload(root, "open.jpg", "4")
	c.lockItems(in, out, gone)
	c.expect(c.do("POST", "/api/v1/locked/open", goodPassword), 200)
	c.expect(c.do("POST", "/api/v1/locked/restore", `{"ids":["`+out+`"]}`), 200)
	c.expect(c.do("POST", "/api/v1/locked/purge", `{"ids":["`+gone+`"]}`), 200)
	c.expect(c.do("POST", "/api/v1/locked/close", ""), 204)
	_, bob, _ := c.addUser("bobby", "")
	ask := func(c *client) string {
		body := fmt.Sprintf(`{"ids":["%s","%s","%s","%s","nothing"]}`, out, in, gone, open)
		return strings.TrimSpace(string(c.expect(c.asApp("POST", "/api/v1/locked/held", body), 200).body))
	}
	if got := ask(c); got != `{"held":["`+in+`"]}` {
		t.Error("the owner, the folder closed:", got)
	}
	if got := ask(bob); got != `{"held":[]}` {
		t.Error("someone else:", got)
	}
	c.expect(c.asApp("POST", "/api/v1/locked/held", `{"ids":[]}`), 400)
	// A browser left signed in is told nothing about what is in there.
	c.expect(c.do("POST", "/api/v1/locked/held", `{"ids":["`+in+`"]}`), 403)
	c.expect(c.do("POST", "/api/v1/locked/items/"+in+"/verify", fmt.Sprintf(`{"sha256":"%x","size":1}`, sha256.Sum256([]byte("1")))), 403)
}

func TestTakingOutAndDeletingThroughTheAPI(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	a, b := c.tusUpload(root, "a.jpg", "a"), c.tusUpload(root, "b.jpg", "b")
	dir := c.mkdir(root, "Folder")
	r := c.lockItems(a, b, dir.ID, "nothing")
	if s := string(r.body); !strings.Contains(s, "is_a_folder") || !strings.Contains(s, "not_found") {
		t.Errorf("%s", s)
	}
	c.expect(c.do("POST", "/api/v1/locked/open", goodPassword), 200)
	c.expect(c.do("POST", "/api/v1/locked/restore", `{"ids":["`+a+`"]}`), 200)
	c.expect(c.do("GET", "/api/v1/nodes/"+a+"/content", ""), 200)
	c.expect(c.do("POST", "/api/v1/locked/purge", `{"ids":["`+b+`"]}`), 200)
	if got := c.lockedNames(); len(got) != 0 {
		t.Errorf("%v", got)
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+b, ""), 404)
	c.expect(c.do("POST", "/api/v1/locked/restore", `{"ids":[]}`), 400)
}

func TestAnUploadStraightIntoTheLockedFolderThroughTheAPI(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	up := func(want int, kv ...string) resp {
		t.Helper()
		return c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "7", "Upload-Metadata", meta(kv...)), want)
	}
	up(400, "filename", "x.jpg", "parent_id", root, "locked", "yes")
	up(400, "filename", "x.jpg", "parent_id", root, "locked", "1", "on_conflict", "replace")
	loc := up(201, "filename", "secretword.jpg", "locked", "1").Header.Get("Location")
	id := c.expect(c.do("PATCH", loc, "picture", "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"), 204).Header.Get("Kept-Node-Id")
	c.expect(c.do("GET", "/api/v1/nodes/"+id, ""), 404)
	if r := c.expect(c.do("GET", "/api/v1/nodes/"+root+"/children", ""), 200); strings.Contains(string(r.body), "secretword") {
		t.Errorf("%s", r.body)
	}
	c.expect(c.do("POST", "/api/v1/locked/open", goodPassword), 200)
	if got := c.lockedNames(); len(got) != 1 {
		t.Errorf("%v", got)
	}
}

// The app's key: its own session's only, and only for the app.
func TestTheAppsKeyOpensTheLockedFolder(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "secretword.jpg", "picture")
	c.lockItems(id)
	app := func(token, method, path, body string) resp {
		return c.anon().do(method, path, body, "Authorization", "Bearer "+token, "User-Agent", "KeptBox Android (test)", "Sec-Fetch-Site", "")
	}
	signIn := func() string {
		r := c.anon().do("POST", "/api/v1/auth/login", `{"login":"alice","password":"correct horse battery"}`, "User-Agent", "KeptBox Android (test)", "Sec-Fetch-Site", "")
		return sessionOf(t, c.expect(r, 200))
	}
	phone, tablet := signIn(), signIn()

	c.expect(c.do("POST", "/api/v1/locked/key", goodPassword), 403) // a browser gets none
	c.expect(app(phone, "POST", "/api/v1/locked/key", `{"password":"wrong password!"}`), 403)
	var made struct{ Key string }
	c.expect(app(phone, "POST", "/api/v1/locked/key", goodPassword), 200).json(&made)
	if len(made.Key) < 40 {
		t.Fatalf("key %q", made.Key)
	}
	c.expect(app(phone, "POST", "/api/v1/locked/close", ""), 204)
	c.expect(app(phone, "GET", "/api/v1/locked/items", ""), 403)
	if r := app(phone, "GET", "/api/v1/locked", ""); !strings.Contains(string(r.body), `"has_key":true`) || strings.Contains(string(r.body), made.Key) {
		t.Errorf("%s", r.body)
	}
	open := `{"key":"` + made.Key + `"}`
	c.expect(app(tablet, "POST", "/api/v1/locked/open", open), 403) // stolen, it is nothing in another session
	c.expect(c.do("POST", "/api/v1/locked/open", open), 403)
	c.expect(app(phone, "POST", "/api/v1/locked/open", `{"key":"`+made.Key[1:]+`"}`), 403)
	c.expect(app(phone, "POST", "/api/v1/locked/open", open), 200)
	c.expect(app(phone, "GET", "/api/v1/locked/items/"+id+"/content", ""), 200)
	c.expect(app(phone, "DELETE", "/api/v1/locked/key", ""), 204)
	c.expect(app(phone, "POST", "/api/v1/locked/open", open), 403)
}

func sessionOf(t *testing.T, r resp) string {
	t.Helper()
	for _, v := range r.Header.Values("Set-Cookie") {
		if v, ok := strings.CutPrefix(v, "kept_session="); ok {
			return strings.SplitN(v, ";", 2)[0]
		}
	}
	t.Fatalf("no session: %v", r.Header)
	return ""
}
