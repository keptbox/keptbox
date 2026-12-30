package api_test

import (
	"database/sql"
	"fmt"
	"github.com/keptbox/keptbox/server/internal/api"
	"net/http"
	"net/http/cookiejar"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/config"
)

// unsafeRoutes reads every state-changing API route from api.go, so a route
// added later is covered without anyone remembering to add it here.
// Routes under /api/v1/public/ use no session and are left out.
func unsafeRoutes(t *testing.T) [][2]string {
	t.Helper()
	src, err := os.ReadFile("api.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`mux\.Handle(?:Func)?\("(POST|PUT|PATCH|DELETE) (/api/v1/[^"]+)"`)
	var out [][2]string
	for _, m := range re.FindAllStringSubmatch(string(src), -1) {
		if strings.HasPrefix(m[2], "/api/v1/public/") {
			continue
		}
		out = append(out, [2]string{m[1], regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(m[2], "x")})
	}
	if len(out) < 25 { // the pattern above stopped matching: fail rather than test nothing
		t.Fatalf("found only %d state-changing routes in api.go", len(out))
	}
	return out
}

// A signed-in browser visiting another site must not be made to change
// anything: every state-changing route refuses a cookie-carrying request
// that comes from elsewhere, before doing any work.
func TestEveryStateChangingRouteRefusesCrossSiteRequests(t *testing.T) {
	c := newClient(t)
	c.setup() // an administrator, so admin routes get as far as the check too
	attacks := []struct {
		name    string
		headers []string
	}{
		{"cross-site", []string{"Sec-Fetch-Site", "cross-site"}},
		{"same-site (another subdomain)", []string{"Sec-Fetch-Site", "same-site"}},
		{"old browser, foreign Origin", []string{"Sec-Fetch-Site", "", "Origin", "https://evil.example"}},
		{"old browser, opaque Origin", []string{"Sec-Fetch-Site", "", "Origin", "null"}},
	}
	for _, route := range unsafeRoutes(t) {
		for _, a := range attacks {
			r := c.do(route[0], route[1], `{}`, a.headers...)
			if r.StatusCode != http.StatusForbidden || !strings.Contains(string(r.body), "cross_origin") {
				t.Errorf("%s %s (%s): %d %s", route[0], route[1], a.name, r.StatusCode, r.body)
			}
		}
	}
	// And the session survived all of it (logout was among the routes).
	c.expect(c.do("GET", "/api/v1/me", ""), 200)
}

// WebDAV uses Basic auth, which browsers also send by themselves once
// entered. Anything announcing another origin is refused, whatever the method.
func TestWebDAVRefusesCrossSiteRequests(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("Laptop")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	d.expect(201, "PUT", "/keep.txt", "keep")
	for _, method := range []string{"PUT", "DELETE", "MKCOL", "MOVE", "COPY", "PROPPATCH", "LOCK", "UNLOCK", "POST", "PROPFIND"} {
		d.expect(403, method, "/keep.txt", "x", "Origin", "https://evil.example", "Destination", "/dav/moved.txt")
	}
	if got := d.expect(200, "GET", "/keep.txt", ""); got != "keep" {
		t.Fatalf("file changed: %q", got)
	}
}

func sessionCookie(t *testing.T, res *http.Response) *http.Cookie {
	t.Helper()
	for _, ck := range res.Cookies() {
		if ck.Name == "kept_session" {
			return ck
		}
	}
	t.Fatalf("no session cookie in %v", res.Header["Set-Cookie"])
	return nil
}

// The session cookie is out of reach of scripts and of other sites, and is
// marked Secure whenever the browser is talking HTTPS: directly, through a
// trusted proxy, or at the configured https:// public address. A client
// cannot claim HTTPS itself when no proxy is trusted.
func TestSessionCookieFlags(t *testing.T) {
	cases := []struct {
		name       string
		cfg        func(*config.Config)
		headers    map[string]string
		wantSecure bool
	}{
		{"plain http", nil, nil, false},
		{"untrusted X-Forwarded-Proto", nil, map[string]string{"X-Forwarded-Proto": "https"}, false},
		{"trusted proxy", func(c *config.Config) { c.TrustProxy = true }, map[string]string{"X-Forwarded-Proto": "https"}, true},
		{"https public URL", func(c *config.Config) { c.PublicURL = "https://files.example" }, map[string]string{"Host": "files.example"}, true},
		{"https public URL, other host", func(c *config.Config) { c.PublicURL = "https://files.example" }, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newServerWith(t, tc.cfg)
			req, _ := http.NewRequest("POST", srv.URL+"/api/v1/setup",
				strings.NewReader(`{"username":"alice","email":"alice@example.com","password":"correct horse battery"}`))
			req.Header.Set("Content-Type", "application/json")
			for k, v := range tc.headers {
				if k == "Host" {
					req.Host = v
				} else {
					req.Header.Set(k, v)
				}
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != 201 {
				t.Fatalf("setup: %d", res.StatusCode)
			}
			ck := sessionCookie(t, res)
			if !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/" || ck.Secure != tc.wantSecure {
				t.Fatalf("cookie: HttpOnly=%v SameSite=%v Path=%q Secure=%v (want Secure=%v)",
					ck.HttpOnly, ck.SameSite, ck.Path, ck.Secure, tc.wantSecure)
			}
			if len(ck.Value) != 43 {
				t.Fatalf("token length %d", len(ck.Value))
			}
		})
	}
}

// Over HTTPS the browser is told to never use plain HTTP for this host
// again, so a first visit typed as http:// cannot be intercepted later.
// Not for other hosts on the same domain (no includeSubDomains), and never
// because a client claims HTTPS without a trusted proxy.
func TestHSTSOnlyOverHTTPS(t *testing.T) {
	cases := []struct {
		name    string
		cfg     func(*config.Config)
		headers map[string]string
		want    bool
	}{
		{"plain http", nil, nil, false},
		{"untrusted X-Forwarded-Proto", nil, map[string]string{"X-Forwarded-Proto": "https"}, false},
		{"trusted proxy", func(c *config.Config) { c.TrustProxy = true }, map[string]string{"X-Forwarded-Proto": "https"}, true},
		{"trusted proxy, plain http", func(c *config.Config) { c.TrustProxy = true }, map[string]string{"X-Forwarded-Proto": "http"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newServerWith(t, tc.cfg)
			for _, p := range []string{"/", "/api/v1/health"} {
				req, _ := http.NewRequest("GET", srv.URL+p, nil)
				for k, v := range tc.headers {
					req.Header.Set(k, v)
				}
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
				got := res.Header.Get("Strict-Transport-Security")
				if opener := res.Header.Get("Cross-Origin-Opener-Policy"); (opener == "same-origin") != (got != "") {
					t.Errorf("%s: Cross-Origin-Opener-Policy %q beside %q", p, opener, got)
				}
				if (got != "") != tc.want || (got != "" && (got != "max-age=31536000" || strings.Contains(got, "includeSubDomains"))) {
					t.Errorf("%s: Strict-Transport-Security %q", p, got)
				}
			}
		})
	}
}

// An IPv6 client usually has a whole /64 to itself and can pick a new
// address in it for every request: limits count the /64, not the address.
func TestRateLimitsCountAnIPv6NetworkAsOneClient(t *testing.T) {
	srv := newServerWith(t, func(c *config.Config) { c.TrustProxy = true })
	c := &client{t: t, url: srv.URL, c: &http.Client{}}
	c.setup()
	login := func(from string) int {
		return c.do("POST", "/api/v1/auth/login", `{"login":"alice","password":"wrong password!"}`, "X-Forwarded-For", from).StatusCode
	}
	limited := false
	for i := 1; i <= 40; i++ {
		if login(fmt.Sprintf("2001:db8:1:2::%x", i)) == 429 {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("40 failed sign-ins from one /64, each from another address, were never limited")
	}
	// Another /64, and an IPv4 address written as IPv6, are other clients.
	if st := login("2001:db8:1:3::1"); st == 429 {
		t.Errorf("another /64 was limited too")
	}
	if st := login("::ffff:192.0.2.7"); st == 429 {
		t.Errorf("an IPv4 client was limited too")
	}
}

// Wrong passwords for one account are limited from anywhere, not only per address (review A5): after
// 30 the account answers one try a minute, also with the right password; other accounts go on.
func TestWrongPasswordsAreLimitedPerAccount(t *testing.T) {
	srv := newServerWith(t, func(c *config.Config) { c.TrustProxy = true })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()
	c.addUser("bob", "")
	try := func(ip, login, password string) int {
		return c.anon().do("POST", "/api/v1/auth/login", fmt.Sprintf(`{"login":%q,"password":%q}`, login, password), "X-Forwarded-For", ip).StatusCode
	}
	for i := range 30 {
		if got := try(fmt.Sprintf("203.0.113.%d", i/8+1), "alice", "not the password"); got != 401 {
			t.Fatalf("try %d: %d", i, got)
		}
	}
	if got := try("198.51.100.1", "alice", "correct horse battery"); got != 429 {
		t.Fatalf("after 30 wrong ones from four addresses: %d, want 429", got)
	}
	if got := try("198.51.100.1", "Alice ", "correct horse battery"); got != 429 {
		t.Fatalf("the same account by another spelling: %d", got)
	}
	if got := try("198.51.100.1", "bob", "another good password"); got != 200 {
		t.Fatalf("another account: %d", got)
	}
}

// An account without a password (none can be made today; OIDC is planned) never passes "type your
// password again", whatever is typed, and a session alone cannot give it one (review A3).
func TestNoPasswordIsNeverAPassword(t *testing.T) {
	var d *sql.DB // the server's own, SQLite or PostgreSQL
	srv, _ := newServerDeps(t, nil, func(deps *api.Deps) { d = deps.DB })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()
	c.expect(c.do("PUT", "/api/v1/me/vault", `{"header":"one","revision":0}`), 200)
	if _, err := d.Exec(`UPDATE users SET password_hash = NULL WHERE username = 'alice'`); err != nil {
		t.Fatal(err)
	}
	for _, typed := range []string{"", "anything at all"} {
		body := fmt.Sprintf(`{"password":%q}`, typed)
		if r := c.do("POST", "/api/v1/me/vault/delete", body); r.StatusCode != 403 || !strings.Contains(string(r.body), "no_password") {
			t.Fatalf("starting the vault over with %q: %d %s", typed, r.StatusCode, r.body)
		}
		c.expect(c.do("POST", "/api/v1/me/totp/start", body), 403)
	}
	c.expect(c.do("POST", "/api/v1/me/password", `{"current_password":"","new_password":"a brand new password"}`), 403)
	c.expect(c.do("GET", "/api/v1/me/vault", ""), 200) // still there
}
