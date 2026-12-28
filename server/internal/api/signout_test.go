package api_test

import (
	"database/sql"
	"net/http"
	"net/http/cookiejar"
	"testing"

	"github.com/keptbox/keptbox/server/internal/api"
	random "github.com/keptbox/keptbox/server/internal/ids"
)

// A sign-out that the database did not take was answered like any other. The session lived on, and nobody knew.
func TestASignOutThatDidNotHappenIsNotSaidToHave(t *testing.T) {
	t.Parallel()
	var d *sql.DB
	srv, _ := newServerDeps(t, nil, func(all *api.Deps) { d = all.DB })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()
	token := c.cookie()
	name := func(from, to string) {
		if _, err := d.Exec(`ALTER TABLE ` + from + ` RENAME TO ` + to); err != nil {
			t.Fatal(err)
		}
	}
	name("sessions", "sessions_away")
	answer := c.do("POST", "/api/v1/auth/logout", "")
	bearer := c.anon().do("POST", "/api/v1/auth/logout", "", "Authorization", "Bearer "+token)
	name("sessions_away", "sessions")
	if answer.StatusCode != 500 || answer.Header.Get("Set-Cookie") != "" || bearer.StatusCode != 500 {
		t.Fatalf("%d, Set-Cookie %q; as the app: %d", answer.StatusCode, answer.Header.Get("Set-Cookie"), bearer.StatusCode)
	}
	c.expect(c.do("GET", "/api/v1/me", ""), 200)
	c.expect(c.do("POST", "/api/v1/auth/logout", ""), 204)
	c.expect(c.do("GET", "/api/v1/me", ""), 401)
}

// signIn signs in as the page with this key does, with whatever cookie c has.
func (c *client) signInAsPage(key string, more ...string) {
	c.t.Helper()
	c.expect(c.do("POST", "/api/v1/auth/login", `{"login":"alice","password":"correct horse battery"}`, append(more, pageHeader, key)...), 200)
}

// A page that could not sign out at once tells the server again and again. Somebody may have signed in here meanwhile, in another tab: the late
// word is about the session before, and the cookie is theirs by then.
func TestALateSignOutLeavesTheNextSessionAlone(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.setup()
	was, is := c.pageKey(), random.Token()
	token := c.cookie()
	late := func() resp { return c.do("POST", "/api/v1/auth/logout?earlier=1", "", pageHeader, is) }

	c.expect(late(), 204)
	before := &client{t: t, url: c.url, c: &http.Client{}}
	c.expect(before.do("GET", "/api/v1/me", "", "Cookie", "kept_session="+token, pageHeader, was), 401)

	c.signInAsPage(is)
	answer := late()
	if c.expect(answer, 204); answer.Header.Get("Set-Cookie") != "" {
		t.Fatalf("the cookie of who is in now goes: %q", answer.Header.Get("Set-Cookie"))
	}
	c.expect(c.do("GET", "/api/v1/me", "", pageHeader, is), 200)
	c.expect(c.do("POST", "/api/v1/auth/logout", "", pageHeader, is), 204) // signing out itself is as it was
	c.expect(c.do("GET", "/api/v1/me", "", pageHeader, is), 401)
}

// Somebody signed out, and it never came through. Who signs in next takes the cookie's place, and nothing could end that session any more: it ends with
// the sign-in, if the page says that this is so. Otherwise it is left alone, as the same cookie may be in use elsewhere.
func TestASignInEndsTheSessionWhoseSignOutIsOwed(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.setup()
	was := c.pageKey()
	token := c.cookie()
	before := &client{t: t, url: c.url, c: &http.Client{}}
	asBefore := func() resp {
		return before.do("GET", "/api/v1/me", "", "Cookie", "kept_session="+token, pageHeader, was)
	}
	c.expect(c.do("POST", "/api/v1/auth/login", `{"login":"alice","password":"not that one at all"}`, pageHeader, random.Token(), "X-KeptBox-Owed", "1"), 401)
	c.expect(asBefore(), 200) // nobody came in

	here := c.withCookie() // the same cookie in another place
	here.signInAsPage(random.Token())
	c.expect(asBefore(), 200)

	c.signInAsPage(random.Token(), "X-KeptBox-Owed", "1")
	c.expect(asBefore(), 401)
}
