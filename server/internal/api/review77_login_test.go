package api_test

import (
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync"
	"testing"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/config"
)

// The review of December 2026, first subject: signing in and sessions (docs/reviews/2026-12-before-release.md).

// A code for the app dies with the session that asked for it: else whoever took a session keeps one ready and
// is back in right after "sign out everywhere", a new password or an administrator's reset.
func TestACodeDiesWithTheSessionThatAskedForIt(t *testing.T) {
	for name, end := range map[string]func(admin, c, stolen *client, id string){
		"sign out the others": func(_, c, _ *client, _ string) { c.expect(c.do("POST", "/api/v1/me/devices/sign-out-others", ""), 204) },
		"a new password": func(_, c, _ *client, _ string) {
			c.expect(c.do("POST", "/api/v1/me/password", `{"current_password":"another good password","new_password":"a brand new long password"}`), 204)
		},
		"the administrator's reset": func(admin, _, _ *client, id string) {
			admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+id, `{"password":"temporary password 1","own_password":"correct horse battery"}`), 200)
		},
		"signing out": func(_, _, stolen *client, _ string) { stolen.expect(stolen.do("POST", "/api/v1/auth/logout", ""), 204) },
	} {
		t.Run(name, func(t *testing.T) {
			admin := newClient(t)
			admin.setup()
			u, c, _ := admin.addUser("bob", "")
			stolen := admin.anon()
			stolen.expect(stolen.do("POST", "/api/v1/auth/login", `{"login":"bob","password":"another good password"}`), 200)
			code := stolen.appCode(appSecret)
			end(admin, c, stolen, u.ID)
			app := admin.anon()
			app.expect(app.do("POST", "/api/v1/auth/app-token", exchange(code, appSecret)), 400)
			app.expect(app.do("GET", "/api/v1/me", ""), 401)
		})
	}
}

// Somebody who spends an account's tries from elsewhere does not keep its owner out, at an address they are
// signed in from; anyone at another address waits, also with the right password.
func TestSpentTriesDoNotShutTheOwnerOut(t *testing.T) {
	srv := newServerWith(t, func(c *config.Config) { c.TrustProxy = true })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()
	try := func(ip, password string) int {
		return c.anon().do("POST", "/api/v1/auth/login", fmt.Sprintf(`{"login":"alice","password":%q}`, password), "X-Forwarded-For", ip).StatusCode
	}
	for _, home := range []string{"192.0.2.10", "2001:db8:7:7::1"} {
		if got := try(home, "correct horse battery"); got != 200 {
			t.Fatalf("signing in at home: %d", got)
		}
	}
	for i := range 30 {
		try(fmt.Sprintf("203.0.113.%d", i/8+1), "wrong")
	}
	if got := try("198.51.100.1", "correct horse battery"); got != 429 {
		t.Fatalf("a strange address: %d, want 429", got)
	}
	for _, home := range []string{"192.0.2.10", "2001:db8:7:7::beef"} { // the same /64
		if got := try(home, "correct horse battery"); got != 200 {
			t.Fatalf("the owner at %s is kept out: %d", home, got)
		}
	}
	// And that address gives no more guesses than any other.
	limited := false
	for i := 0; i < 15 && !limited; i++ {
		limited = try("192.0.2.10", "wrong") == 429
	}
	if !limited {
		t.Fatal("guessing from a known address is not held back")
	}
}

// With two-factor on, a session and the password are not enough for what lasts: turning it off, a passkey, an
// app password.
func TestLastingChangesAskForTheSecondFactor(t *testing.T) {
	c := newClient(t)
	c.setup()
	_, recovery := enableTOTP(t, c, c.pw)
	type route struct{ path, body string }
	routes := []route{
		{"/api/v1/me/passkeys/begin", `{"password":"correct horse battery"%s}`},
		{"/api/v1/me/app-passwords", `{"name":"laptop","password":"correct horse battery"%s}`},
		{"/api/v1/me/totp/disable", `{"password":"correct horse battery"%s}`},
	}
	for i, ro := range routes {
		if r := c.doHost("POST", ro.path, c.host(), fmt.Sprintf(ro.body, "")); r.StatusCode != 401 || !strings.Contains(string(r.body), "totp_required") {
			t.Fatalf("%s without a code: %d %s", ro.path, r.StatusCode, r.body)
		}
		if i == 0 { // the account has five tries a minute
			if r := c.doHost("POST", ro.path, c.host(), fmt.Sprintf(ro.body, `,"code":"000000"`)); r.StatusCode < 400 {
				t.Fatalf("%s with a wrong code: %d", ro.path, r.StatusCode)
			}
		}
		if r := c.doHost("POST", ro.path, c.host(), fmt.Sprintf(ro.body, `,"code":"`+recovery[i]+`"`)); r.StatusCode >= 300 {
			t.Fatalf("%s with a code: %d %s", ro.path, r.StatusCode, r.body)
		}
	}
	// Off now, so the password alone does again.
	c.expect(c.do("POST", "/api/v1/me/app-passwords", `{"name":"second","password":"correct horse battery"}`), 201)
}

// An administrator's reset ends the app passwords too, as the person's own change does.
func TestAResetEndsTheAppPasswords(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	u, bob, _ := admin.addUser("bob", "")
	_, secret, _ := bob.appPassword("laptop")
	a := "Basic " + base64.StdEncoding.EncodeToString([]byte("bob:"+secret))
	admin.expect(admin.anon().do("PROPFIND", "/dav/", "", "Authorization", a, "Depth", "0"), 207)
	admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+u.ID, `{"password":"temporary password 1","own_password":"correct horse battery"}`), 200)
	admin.expect(admin.anon().do("PROPFIND", "/dav/", "", "Authorization", a, "Depth", "0"), 401)
}

// Two session cookies: one was planted from another name under the same domain, and may come first.
func TestAPlantedSessionCookieDoesNotWin(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	session := func(user, password string) string {
		r := admin.anon().do("POST", "/api/v1/auth/login", fmt.Sprintf(`{"login":%q,"password":%q}`, user, password))
		for _, ck := range r.Cookies() {
			if ck.Name == "kept_session" {
				return ck.Value
			}
		}
		t.Fatalf("no session for %s: %d", user, r.StatusCode)
		return ""
	}
	admin.addUser("mallory", "")
	own, theirs := session("alice", "correct horse battery"), session("mallory", "another good password")
	get := func(cookie string) resp { return admin.anon().do("GET", "/api/v1/me", "", "Cookie", cookie) }
	if r := get("kept_session=" + theirs + "; kept_session=" + own); r.StatusCode != 401 {
		t.Fatalf("two sessions of two people: %d %s", r.StatusCode, r.body)
	}
	many := strings.TrimSuffix(strings.Repeat(strings.Repeat("a", len(own))+"; kept_session=", 60), "; kept_session=")
	for _, junk := range []string{"junk", strings.Repeat("a", len(own)), many} {
		r := admin.expect(get("kept_session="+junk+"; kept_session="+own), 200)
		if !strings.Contains(string(r.body), `"alice"`) {
			t.Fatalf("not alice: %s", r.body)
		}
	}
}

// What version runs here is for those who are signed in.
func TestTheVersionIsNotToldToStrangers(t *testing.T) {
	c := newClient(t)
	c.setup()
	c.expect(c.anon().do("GET", "/api/v1/server/info", ""), 401)
	c.expect(c.do("GET", "/api/v1/server/info", ""), 200)
}

// behindProxy is a client whose address each request says, as one behind a trusted proxy.
func behindProxy(t *testing.T) *client {
	srv := newServerWith(t, func(c *config.Config) { c.TrustProxy = true })
	jar, _ := cookiejar.New(nil)
	return &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
}

// Six digits at five tries a minute are found within a month or two by whoever has the password. Wrong ones add
// up over the day; a recovery code goes on working, and so do codes at home (N1).
func TestTwoFactorCodesAreNotGuessedOverDays(t *testing.T) {
	api.CodesAMinute(t, 1000)
	c := behindProxy(t)
	c.setup()
	secret, recovery := enableTOTP(t, c, "correct horse battery")
	in := func(ip, code string) int {
		return c.anon().do("POST", "/api/v1/auth/login", fmt.Sprintf(`{"login":"alice","password":"correct horse battery","code":%q}`, code), "X-Forwarded-For", ip).StatusCode
	}
	const home = "192.0.2.10"
	if got := in(home, recovery[0]); got != 200 {
		t.Fatalf("at home: %d", got)
	}
	wrong := "000000"
	for offset := int64(-2); offset <= 2; offset++ {
		if codeFor(t, secret, offset) == wrong {
			wrong = "000001"
		}
	}
	refused := 0
	for i := range 60 {
		switch got := in(fmt.Sprintf("203.0.113.%d", i/6+1), wrong); got {
		case 401:
		case 429:
			refused++
		default:
			t.Fatalf("a wrong code: %d", got)
		}
	}
	if refused != 30 {
		t.Errorf("%d of 60 wrong codes refused unread", refused)
	}
	if got := in("203.0.113.99", codeFor(t, secret, 1)); got != 429 {
		t.Errorf("the right code after them: %d", got)
	}
	if got := in("203.0.113.98", recovery[1]); got != 200 {
		t.Errorf("a recovery code: %d", got)
	}
	if got := in(home, codeFor(t, secret, 1)); got != 200 {
		t.Errorf("a code at home: %d", got)
	}
}

// A stolen session does not guess the password through the questions that ask for it again, from however many
// addresses; and it does not use up the tries of signing in (N2).
func TestAStolenSessionDoesNotGuessThePassword(t *testing.T) {
	for name, try := range map[string]func(password string) (method, path, body string){
		"an app password": func(p string) (string, string, string) {
			return "POST", "/api/v1/me/app-passwords", fmt.Sprintf(`{"name":"x","password":%q}`, p)
		},
		"two-factor": func(p string) (string, string, string) {
			return "POST", "/api/v1/me/totp/start", fmt.Sprintf(`{"password":%q}`, p)
		},
		"a new password": func(p string) (string, string, string) {
			return "POST", "/api/v1/me/password", fmt.Sprintf(`{"current_password":%q,"new_password":"a brand new long password"}`, p)
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := behindProxy(t)
			c.setup()
			tested := 0
			for i := range 60 {
				method, path, body := try(fmt.Sprintf("guess number %d", i))
				if r := c.do(method, path, body, "X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i+1)); r.StatusCode == 403 {
					tested++
				} else if r.StatusCode != 429 {
					t.Fatalf("%d %s", r.StatusCode, r.body)
				}
			}
			if tested != 30 {
				t.Errorf("%d of 60 guesses tested", tested)
			}
			method, path, body := try("correct horse battery")
			c.expect(c.do(method, path, body, "X-Forwarded-For", "203.0.113.200"), 429)
			c.expect(c.anon().do("POST", "/api/v1/auth/login", `{"login":"alice","password":"correct horse battery"}`, "X-Forwarded-For", "203.0.113.201"), 200)
		})
	}
}

// The token of a link opens it: no line of the log holds one (N8).
func TestNoLogLineHoldsALink(t *testing.T) {
	api.SlowAnswer(t, 0)
	var log syncBuffer
	srv, _ := newServerDeps(t, nil, func(d *api.Deps) {
		d.Log = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()
	l := c.link(c.mkdir(root, "Holiday").ID, `{"allow_download":true}`)
	c.anon().do("GET", "/api/v1/public/"+l.Token, "")
	c.anon().do("GET", "/s/"+l.Token, "")
	c.anon().do("GET", "/api/v1/public/"+l.Token+"/nodes/x/content", "")
	if got := log.String(); strings.Contains(got, l.Token) || !strings.Contains(got, "/api/v1/public/…/nodes/x/content") || !strings.Contains(got, "slow answer") {
		t.Errorf("the log: %s", got)
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}
func (b *syncBuffer) String() string { b.mu.Lock(); defer b.mu.Unlock(); return b.b.String() }
