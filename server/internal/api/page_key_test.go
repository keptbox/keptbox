package api_test

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strings"
	"testing"

	random "github.com/keptbox/keptbox/server/internal/ids"
)

// A browser sends a cookie to every program on the same machine, whatever its port: a session's cookie alone must not be the account
// (ADR 0114).

const pageHeader = "X-KeptBox-Page"

// byTheBrowser are the addresses it asks for by itself, for a picture, a film or a download, with no way to add the key. All but one name what they give
// by a number nobody can work out; the one tells nothing but that something changed.
var byTheBrowser = []string{
	"GET /api/v1/nodes/{id}/content", "GET /api/v1/nodes/{id}/thumbnail", "GET /api/v1/nodes/{id}/archive/entry",
	"GET /api/v1/nodes/{id}/versions/{vid}/content", "GET /api/v1/nodes/{id}/versions/{vid}/thumbnail", "GET /api/v1/trash/{id}/thumbnail",
	"GET /api/v1/locked/items/{id}/content", "GET /api/v1/locked/items/{id}/thumbnail",
	"GET /api/v1/albums/{album}/items/{id}/content", "GET /api/v1/albums/{album}/items/{id}/thumbnail",
	"GET /api/v1/faces/{id}/picture", "GET /api/v1/zip", "GET /api/v1/events",
}

// pageKey makes c's session a page's, as the web app does with one from before there were keys.
func (c *client) pageKey() string {
	c.t.Helper()
	key := random.Token()
	c.expect(c.do("POST", "/api/v1/auth/page-key", "", pageHeader, key), 204)
	return key
}

func (c *client) cookie() string {
	u, _ := url.Parse(c.url)
	for _, k := range c.c.Jar.Cookies(u) {
		if k.Name == "kept_session" {
			return k.Value
		}
	}
	c.t.Fatal("no session")
	return ""
}

// withCookie is another program on the machine that was sent c's cookie.
func (c *client) withCookie() *client {
	u, _ := url.Parse(c.url)
	jar, _ := cookiejar.New(nil)
	jar.SetCookies(u, []*http.Cookie{{Name: "kept_session", Value: c.cookie(), Path: "/"}})
	return &client{t: c.t, url: c.url, c: &http.Client{Jar: jar}}
}

func TestEveryRouteAskedWithTheCookieAlone(t *testing.T) {
	t.Parallel()
	admin := newClient(t)
	admin.setup()
	v := newVictim(admin)
	thief, boss := v.withCookie(), admin.withCookie()
	v.expect(thief.do("GET", "/api/v1/me", ""), 200) // what this is about: before the key was taken, the cookie is all it takes
	before := v.state()
	key, bossKey := v.pageKey(), admin.pageKey()
	for _, r := range everyRoute(t) {
		if slices.Contains(openToAll, r.String()) || slices.Contains(byTheBrowser, r.String()) {
			continue
		}
		who := thief
		if strings.HasPrefix(r.path, "/api/v1/admin/") {
			who = boss
		}
		want := http.StatusUnauthorized
		if r.path == "/api/v1/auth/page-key" {
			want = http.StatusConflict // it has been taken
		}
		if got := v.ask(who, r, "nowhere"); got.StatusCode != want || strings.Contains(string(got.body), mark) {
			t.Errorf("%s: %d with the cookie alone: %.120s", r, got.StatusCode, got.body)
		}
		bearer := who.anon()
		req, _ := http.NewRequest(r.method, v.url+v.at(r.path), strings.NewReader(v.body(r, "nowhere")))
		req.Header.Set("Authorization", "Bearer "+who.cookie())
		req.Header.Set("Tus-Resumable", "1.0.0")
		res, err := bearer.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if r.path == "/api/v1/auth/page-key" {
			want = http.StatusForbidden // what sends its token itself has no page
		}
		if res.StatusCode != want {
			t.Errorf("%s: %d with the cookie's text as the app sends its own", r, res.StatusCode)
		}
	}
	// The page itself goes on, with its key, and nothing was changed.
	v.c.Transport = withHeader{pageHeader, key}
	admin.c.Transport = withHeader{pageHeader, bossKey}
	if after := v.state(); after != before {
		t.Errorf("changed with the cookie alone:\n%s\n---\n%s", before, after)
	}
	admin.expect(admin.do("GET", "/api/v1/admin/overview", ""), 200)
	// Pictures, films and downloads, which the browser fetches itself, as well.
	for path, want := range map[string]int{"/api/v1/nodes/" + v.file + "/content": 200, "/api/v1/zip?id=" + v.dir: 200, "/api/v1/nodes/" + v.file + "/versions/" + v.version + "/content": 200} {
		thief.expect(thief.do("GET", path, ""), want)
	}
	if got := thief.do("DELETE", "/api/v1/nodes/"+v.file+"/content", ""); got.StatusCode < 400 {
		t.Errorf("DELETE of a content: %d", got.StatusCode)
	}
}

type withHeader struct{ name, value string }

func (h withHeader) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(h.name, h.value)
	return http.DefaultTransport.RoundTrip(r)
}

func TestASessionBelongsToOnePage(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.setup()
	key, other := random.Token(), random.Token()
	if got := c.anon().do("POST", "/api/v1/auth/page-key", "", pageHeader, key); got.StatusCode != 401 {
		t.Errorf("without a session: %d", got.StatusCode)
	}
	if got := c.do("POST", "/api/v1/auth/page-key", "", pageHeader, key, "Sec-Fetch-Site", "same-site"); got.StatusCode != 403 {
		t.Errorf("from the page of another program on the machine: %d", got.StatusCode)
	}
	if got := c.do("POST", "/api/v1/auth/page-key", "", pageHeader, key, "Sec-Fetch-Site", "", "Origin", strings.Replace(c.url, "127.0.0.1:", "127.0.0.1:1", 1)); got.StatusCode != 403 {
		t.Errorf("from another port, by a browser that says only where from: %d", got.StatusCode)
	}
	if got := c.anon().do("POST", "/api/v1/auth/page-key", "", pageHeader, key, "Authorization", "Bearer "+c.cookie()); got.StatusCode < 400 {
		t.Errorf("an app has no page, and got one: %d", got.StatusCode)
	}
	for _, weak := range []string{"", "x", "aaaa", key[:len(key)-1], key + "A", key[:len(key)-1] + "=", key[:len(key)-1] + "+", strings.Repeat("A", 4000)} {
		if got := c.do("POST", "/api/v1/auth/page-key", "", pageHeader, weak); got.StatusCode != 409 {
			t.Errorf("key %.50q: %d", weak, got.StatusCode)
		}
	}
	c.expect(c.do("GET", "/api/v1/me", ""), 200) // none of that made it a page's
	c.expect(c.do("POST", "/api/v1/auth/page-key", "", pageHeader, key), 204)
	c.expect(c.do("POST", "/api/v1/auth/page-key", "", pageHeader, key), 204) // the page did not hear the answer, or another tab says it too
	for _, wrong := range []string{"", other, "x", key[:len(key)-1], key + "x", strings.ToLower(key), c.cookie()} {
		if got := c.do("POST", "/api/v1/auth/page-key", "", pageHeader, wrong); got.StatusCode != 409 {
			t.Errorf("taken over with key %q: %d", wrong, got.StatusCode)
		}
		if got := c.do("GET", "/api/v1/me", "", pageHeader, wrong); got.StatusCode != 401 || got.Header.Get("Set-Cookie") != "" {
			t.Errorf("key %q: %d, Set-Cookie %q", wrong, got.StatusCode, got.Header.Get("Set-Cookie"))
		}
	}
	c.expect(c.do("GET", "/api/v1/me", "", pageHeader, key), 200)
	if got := c.anon().do("GET", "/api/v1/me", "", pageHeader, key); got.StatusCode != 401 {
		t.Errorf("the key alone: %d", got.StatusCode)
	}
	c.expect(c.do("POST", "/api/v1/auth/logout", ""), 204) // signing out needs only the cookie
}

func TestTheExportWithAPageKey(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	root := c.setup()
	c.tusUpload(root, "a.txt", "hello")
	c.expect(c.do("GET", "/api/v1/me/export", ""), 200) // no key taken: as before
	key := c.pageKey()
	if got := c.do("GET", "/api/v1/me/export", ""); got.StatusCode != 401 {
		t.Fatalf("everything, with the cookie alone: %d", got.StatusCode)
	}
	if got := c.do("POST", "/api/v1/me/export", ""); got.StatusCode != 401 {
		t.Fatalf("a ticket with the cookie alone: %d", got.StatusCode)
	}
	var out struct {
		Ticket string `json:"ticket"`
	}
	c.expect(c.do("POST", "/api/v1/me/export", "", pageHeader, key), 200).json(&out)
	if got := c.do("GET", "/api/v1/me/export?ticket="+out.Ticket, ""); got.StatusCode != 200 || !strings.Contains(string(got.body), "a.txt") {
		t.Errorf("with its ticket: %d", got.StatusCode)
	}
	for _, bad := range []string{"", "x", key} {
		if got := c.do("GET", "/api/v1/me/export?ticket="+url.QueryEscape(bad), ""); got.StatusCode != 401 {
			t.Errorf("ticket %q: %d", bad, got.StatusCode)
		}
	}
	if got := c.do("GET", "/api/v1/me?ticket="+out.Ticket, ""); got.StatusCode != 401 {
		t.Errorf("the ticket opens something else: %d", got.StatusCode)
	}
	if got := c.anon().do("GET", "/api/v1/me/export?ticket="+out.Ticket, ""); got.StatusCode != 401 {
		t.Errorf("the ticket without its session: %d", got.StatusCode)
	}
	// Another person's session with this ticket.
	_, eve, _ := (&client{t: t, url: c.url, c: &http.Client{Jar: c.c.Jar, Transport: withHeader{pageHeader, key}}}).addUser("eve", "")
	eveKey := eve.pageKey()
	if got := eve.do("GET", "/api/v1/me/export?ticket="+out.Ticket, ""); got.StatusCode != 401 {
		t.Errorf("another person's session with this ticket: %d", got.StatusCode)
	}
	eve.expect(eve.do("GET", "/api/v1/me", "", pageHeader, eveKey), 200)
}

// Another program on the machine can set the cookie as well, and put the person into an account of its own: what they upload then would be its. A page
// that has a key is not taken along, whether or not that other session has one.
func TestAPageIsNotTakenIntoAnothersSession(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.setup()
	c.expect(c.do("POST", "/api/v1/admin/users", `{"username":"eve","email":"eve@example.com","password":"correct horse battery"}`), 201)
	key := random.Token()
	c.expect(c.do("POST", "/api/v1/auth/login", `{"login":"alice","password":"correct horse battery"}`, pageHeader, key), 200)
	c.expect(c.do("GET", "/api/v1/me", "", pageHeader, key), 200)
	if got := c.do("GET", "/api/v1/me", ""); got.StatusCode != 401 {
		t.Errorf("the cookie of that session alone: %d", got.StatusCode)
	}
	eve := c.anon()
	eve.c.Jar, _ = cookiejar.New(nil)
	eve.expect(eve.do("POST", "/api/v1/auth/login", `{"login":"eve","password":"correct horse battery"}`), 200)
	eve.expect(eve.do("GET", "/api/v1/me", ""), 200) // a script goes on as before
	for _, route := range []string{"GET /api/v1/me", "POST /api/v1/uploads", "POST /api/v1/me/export"} {
		method, path, _ := strings.Cut(route, " ")
		if got := eve.do(method, path, "", pageHeader, key, "Tus-Resumable", "1.0.0", "Upload-Length", "5"); got.StatusCode != 401 {
			t.Errorf("%s: alice's page in eve's session: %d %.200s", route, got.StatusCode, got.body)
		}
	}
	eve.pageKey() // nor with a page of its own
	if got := eve.do("GET", "/api/v1/me", "", pageHeader, key); got.StatusCode != 401 {
		t.Errorf("alice's page in the session of eve's page: %d", got.StatusCode)
	}
}

// The app has no page: its session goes on with the token alone, whatever it sends with the sign-in. The same goes for a key that is none.
func TestTheAppsSessionIsNoPages(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.setup()
	login := `{"login":"alice","password":"correct horse battery"}`
	c.expect(c.do("POST", "/api/v1/auth/login", login, pageHeader, random.Token(), "User-Agent", "KeptBox Android (test)", "Sec-Fetch-Site", ""), 200)
	c.expect(c.do("GET", "/api/v1/me", ""), 200)
	if got := c.do("POST", "/api/v1/auth/page-key", "", pageHeader, random.Token()); got.StatusCode != 409 {
		t.Errorf("a page took the app's session: %d", got.StatusCode)
	}
	c.expect(c.do("POST", "/api/v1/auth/login", login, pageHeader, "short"), 200)
	c.expect(c.do("GET", "/api/v1/me", ""), 200)
}
