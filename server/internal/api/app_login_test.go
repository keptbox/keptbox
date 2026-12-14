package api_test

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

const appSecret = "the-secret-only-the-app-knows-it-is-long-enough-1234567890"

func appChallengeOf(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (c *client) appCode(secret string) string {
	c.t.Helper()
	var out struct {
		Code string `json:"code"`
	}
	c.expect(c.do("POST", "/api/v1/auth/app-code", fmt.Sprintf(`{"challenge":%q}`, appChallengeOf(secret))), 200).json(&out)
	return out.Code
}

func exchange(code, secret string) string {
	return fmt.Sprintf(`{"code":%q,"verifier":%q}`, code, secret)
}

func TestSigningInToTheAppThroughThePage(t *testing.T) {
	c := newClient(t)
	c.setup()
	app := c.anon()

	r := app.expect(app.do("POST", "/api/v1/auth/app-token", exchange(c.appCode(appSecret), appSecret)), 200)
	var cookie string
	for _, v := range r.Header.Values("Set-Cookie") {
		if strings.HasPrefix(v, "kept_session=") {
			cookie = strings.SplitN(strings.TrimPrefix(v, "kept_session="), ";", 2)[0]
		}
	}
	if cookie == "" {
		t.Fatalf("no session: %v", r.Header)
	}
	// A session of its own, by Bearer token, as the app uses it.
	fresh := c.anon()
	fresh.expect(fresh.do("GET", "/api/v1/me", "", "Authorization", "Bearer "+cookie), 200)
}

func TestAnAppSignInCannotBeTakenOver(t *testing.T) {
	c := newClient(t)
	c.setup()
	app := c.anon()

	// Whoever caught the code from the keptbox:// link does not have the secret.
	code := c.appCode(appSecret)
	app.expect(app.do("POST", "/api/v1/auth/app-token", exchange(code, strings.Repeat("x", 43))), 400)
	// And that attempt used it up, so it cannot be tried again.
	app.expect(app.do("POST", "/api/v1/auth/app-token", exchange(code, appSecret)), 400)

	// One use.
	code = c.appCode(appSecret)
	app.expect(app.do("POST", "/api/v1/auth/app-token", exchange(code, appSecret)), 200)
	app.anon().expect(app.anon().do("POST", "/api/v1/auth/app-token", exchange(code, appSecret)), 400)

	// Nothing made up works.
	a := c.anon()
	a.expect(a.do("POST", "/api/v1/auth/app-token", exchange("made-up", appSecret)), 400)
	a.expect(a.do("POST", "/api/v1/auth/app-token", exchange("", "")), 400)

	// The hash of the secret is not the secret.
	code = c.appCode(appSecret)
	a.expect(a.do("POST", "/api/v1/auth/app-token", exchange(code, appChallengeOf(appSecret))), 400)

	// A short secret could be guessed.
	short := "tooshort"
	code = c.appCode(short)
	a.expect(a.do("POST", "/api/v1/auth/app-token", exchange(code, short)), 400)

	// Only someone signed in gets a code, and not from another site.
	a.expect(a.do("POST", "/api/v1/auth/app-code", fmt.Sprintf(`{"challenge":%q}`, appChallengeOf(appSecret))), 401)
	c.expect(c.do("POST", "/api/v1/auth/app-code", fmt.Sprintf(`{"challenge":%q}`, appChallengeOf(appSecret)), "Sec-Fetch-Site", "cross-site"), 403)
	for _, bad := range []string{"", "short", strings.Repeat("a", 44), strings.Repeat("!", 43)} {
		c.expect(c.do("POST", "/api/v1/auth/app-code", fmt.Sprintf(`{"challenge":%q}`, bad)), 400)
	}
}

func TestADisabledAccountGetsNoSessionFromACode(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	u, bob, _ := admin.addUser("bob", "")
	code := bob.appCode(appSecret)
	admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+u.ID, `{"disabled":true}`), 200)
	a := admin.anon()
	r := a.do("POST", "/api/v1/auth/app-token", exchange(code, appSecret))
	if r.StatusCode == 200 {
		t.Fatal("a disabled account signed in")
	}
}
