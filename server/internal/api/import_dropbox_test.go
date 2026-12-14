package api_test

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/config"
)

// Dropbox is offered where the server has an app key, and its sign-in page carries the key and a PKCE
// challenge only (K1140). Without a key it is not offered, and a sign-in cannot be begun.
func TestDropboxIsOfferedOnlyWithAnAppKeyAndNeedsNoSecret(t *testing.T) {
	plain := newClient(t)
	plain.setup()
	var offer struct{ Dropbox bool }
	plain.expect(plain.do("GET", "/api/v1/me/import", ""), 200).json(&offer)
	if offer.Dropbox {
		t.Fatal("offered without a key")
	}
	plain.expect(plain.do("POST", "/api/v1/me/import/dropbox", ""), 404)
	plain.expect(plain.do("POST", "/api/v1/me/import", `{"kind":"dropbox","code":"x"}`), 404)

	srv := newServerWith(t, func(c *config.Config) { c.DropboxAppKey = "the-app-key" })
	jar, _ := cookiejar.New(nil)
	keyed := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	keyed.setup()
	keyed.expect(keyed.do("GET", "/api/v1/me/import", ""), 200).json(&offer)
	if !offer.Dropbox {
		t.Fatal("not offered with a key")
	}
	var begun struct{ URL string }
	keyed.expect(keyed.do("POST", "/api/v1/me/import/dropbox", ""), 200).json(&begun)
	u, err := url.Parse(begun.URL)
	if err != nil || u.Host != "www.dropbox.com" {
		t.Fatalf("the page: %q", begun.URL)
	}
	q := u.Query()
	if q.Get("client_id") != "the-app-key" || q.Get("code_challenge_method") != "S256" || q.Has("client_secret") || q.Has("redirect_uri") {
		t.Fatalf("the page asks: %v", q)
	}
	// A code with no sign-in of one's own behind it goes nowhere.
	other := &client{t: t, url: srv.URL, c: &http.Client{}}
	other.expect(other.do("POST", "/api/v1/me/import", `{"kind":"dropbox","code":"x"}`), 401)
	if r := keyed.do("POST", "/api/v1/me/import", `{"kind":"dropbox","code":"`+strings.Repeat("y", 600)+`"}`); r.StatusCode != 400 {
		t.Fatalf("a huge code: %d", r.StatusCode)
	}
	keyed.expect(keyed.do("POST", "/api/v1/me/import", `{"kind":"dropbox","code":"x"}`), 400) // used once: gone
}
