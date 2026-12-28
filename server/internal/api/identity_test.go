package api_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/cookiejar"
	"testing"

	"github.com/keptbox/keptbox/server/internal/config"
)

func proofFor(t *testing.T, key, nonce string) string {
	t.Helper()
	raw, err := hex.DecodeString(key)
	if err != nil || len(raw) != 32 {
		t.Fatalf("key %q: %v", key, err)
	}
	mac := hmac.New(sha256.New, raw)
	mac.Write([]byte("keptbox-home:" + nonce))
	return hex.EncodeToString(mac.Sum(nil))
}

const goodNonce = "0123456789abcdef_-XY"

func TestTheServerProvesItIsItself(t *testing.T) {
	c := newClient(t)
	c.setup()
	var got struct{ Key string }
	c.expect(c.do("GET", "/api/v1/server/home-key", ""), http.StatusOK).json(&got)
	var again struct{ Key string }
	c.expect(c.do("GET", "/api/v1/server/home-key", ""), http.StatusOK).json(&again)
	if got.Key != again.Key {
		t.Fatal("the key changed")
	}
	var answer struct{ Proof string }
	c.anon().expect(c.anon().do("GET", "/api/v1/server/proof?nonce="+goodNonce, ""), http.StatusOK).json(&answer)
	if answer.Proof != proofFor(t, got.Key, goodNonce) {
		t.Fatalf("got %s", answer.Proof)
	}
}

func TestTheKeyIsOnlyForSomeoneSignedIn(t *testing.T) {
	c := newClient(t)
	c.setup()
	c.anon().expect(c.anon().do("GET", "/api/v1/server/home-key", ""), http.StatusUnauthorized)
}

func TestTwoServersHaveDifferentKeys(t *testing.T) {
	a, b := newClient(t), newClient(t)
	a.setup()
	b.setup()
	var x, y struct{ Key string }
	a.expect(a.do("GET", "/api/v1/server/home-key", ""), http.StatusOK).json(&x)
	b.expect(b.do("GET", "/api/v1/server/home-key", ""), http.StatusOK).json(&y)
	if x.Key == y.Key {
		t.Fatal("the same key twice")
	}
}

func TestTheAnswerDependsOnTheQuestion(t *testing.T) {
	c := newClient(t)
	c.setup()
	var one, two struct{ Proof string }
	c.expect(c.do("GET", "/api/v1/server/proof?nonce="+goodNonce, ""), http.StatusOK).json(&one)
	c.expect(c.do("GET", "/api/v1/server/proof?nonce="+goodNonce+"z", ""), http.StatusOK).json(&two)
	if one.Proof == two.Proof {
		t.Fatal("an old answer would do for a new question")
	}
}

func TestAProofIsOnlyGivenForAProperQuestion(t *testing.T) {
	c := newClient(t)
	c.setup()
	for _, nonce := range []string{"", "short", "has%20space%20in%20it%20here", "aaaaaaaaaaaaaaaa%0A"} {
		c.expect(c.do("GET", "/api/v1/server/proof?nonce="+nonce, ""), http.StatusBadRequest)
	}
}

// An app signed in over a home address learns where the server is from outside.
func TestTheKeyComesWithThePublicAddress(t *testing.T) {
	srv := newServerWith(t, func(c *config.Config) { c.PublicURL = "https://kept.example.org/" })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()
	var got struct {
		Key       string
		PublicURL string `json:"public_url"`
	}
	c.expect(c.do("GET", "/api/v1/server/home-key", ""), http.StatusOK).json(&got)
	if got.PublicURL != "https://kept.example.org" || got.Key == "" {
		t.Fatalf("%+v", got)
	}
	plain := newClient(t)
	plain.setup()
	got.PublicURL = "x"
	plain.expect(plain.do("GET", "/api/v1/server/home-key", ""), http.StatusOK).json(&got)
	if got.PublicURL != "" {
		t.Fatalf("no public address set, got %q", got.PublicURL)
	}
}

// The proof is for whoever stands on the same network. Somebody at a café who answers at the home address could else hand the question
// on to the server's address on the internet, give the app its answer, and be sent the session.
func TestTheProofIsNotGivenToSomebodyFarAway(t *testing.T) {
	c := newClient(t)
	c.setup()
	ask := func(headers ...string) int {
		return c.anon().do("GET", "/api/v1/server/proof?nonce="+goodNonce, "", headers...).StatusCode
	}
	for _, far := range [][]string{
		{"X-Forwarded-For", "203.0.113.9"},
		{"X-Forwarded-For", "203.0.113.9, 192.168.1.4"},
		{"X-Forwarded-For", "192.168.1.4, 2001:db8::7"},
		{"X-Real-Ip", "203.0.113.9"},
		{"Cf-Connecting-Ip", "203.0.113.9"},
		{"Forwarded", `for=192.0.2.60;proto=https, for="[2001:db8:cafe::17]:4711"`},
		{"Tailscale-Funnel-Request", "?1"},
	} {
		if got := ask(far...); got != http.StatusForbidden {
			t.Errorf("%v: %d", far, got)
		}
	}
	for _, near := range [][]string{
		{},
		{"X-Forwarded-For", "192.168.1.4"},
		{"X-Forwarded-For", "100.101.102.103"}, // over Tailscale
		{"X-Forwarded-For", "fd7a:115c:a1e0::1, 172.18.0.1"},
		{"X-Real-Ip", "10.0.0.7:51000"},
	} {
		if got := ask(near...); got != http.StatusOK {
			t.Errorf("%v: %d", near, got)
		}
	}
}

// Behind a proxy that says nothing of who asks, the address asked at tells: at the public https address the certificate says who it is.
// An address of the home network or of Tailscale is none of those, https or not: the apps before 0.10.6 ask there.
func TestTheProofIsNotGivenAtThePublicAddress(t *testing.T) {
	for public, hosts := range map[string]map[string]int{
		"https://kept.example.org": {"kept.example.org": http.StatusForbidden, "KEPT.example.org": http.StatusForbidden, "192.168.1.5:8044": http.StatusOK, "nas": http.StatusOK},
		"http://kept.example.org":  {"kept.example.org": http.StatusOK},
		"https://nas.local":        {"nas.local": http.StatusOK},
	} {
		srv := newServerWith(t, func(c *config.Config) { c.PublicURL = public })
		for host, want := range hosts {
			req, _ := http.NewRequest("GET", srv.URL+"/api/v1/server/proof?nonce="+goodNonce, nil)
			req.Host = host
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != want {
				t.Errorf("of %s, asked at %s: %d", public, host, res.StatusCode)
			}
		}
	}
}

// A proxy that does not write down who asks makes the whole internet look like the home network, and passes on what a stranger claims about it. The
// people who come in through it show that it is one: they ask at the public address, and nothing says from where.
func TestAProxyThatDoesNotSayWhoAsksIsNotNear(t *testing.T) {
	srv := newServerWith(t, func(c *config.Config) { c.PublicURL = "https://kept.example.org" })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()
	token := c.cookie()
	ask := func(at, path string, headers ...string) int {
		t.Helper()
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		req.Host = at
		for i := 0; i < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	proof := func(want int, headers ...string) {
		t.Helper()
		if got := ask("192.168.1.5:8044", "/api/v1/server/proof?nonce="+goodNonce, headers...); got != want {
			t.Fatalf("%v: %d, want %d", headers, got, want)
		}
	}
	bearer := []string{"Authorization", "Bearer " + token}

	proof(200)
	ask("kept.example.org", "/api/v1/me") // a stranger can say what they like: nothing is learnt from it
	proof(200)
	if got := ask("192.168.1.5:8044", "/api/v1/me", bearer...); got != 200 {
		t.Fatal(got)
	}
	proof(200) // somebody at home

	if got := ask("kept.example.org", "/api/v1/me", bearer...); got != 200 {
		t.Fatal(got)
	}
	proof(403)
	proof(403, "X-Forwarded-For", "192.168.1.20") // from there it is the stranger's own word

	// The proxy was told to say it.
	if got := ask("kept.example.org", "/api/v1/me", append(bearer, "X-Forwarded-For", "203.0.113.9")...); got != 200 {
		t.Fatal(got)
	}
	proof(200)
	proof(403, "X-Forwarded-For", "203.0.113.9")
}
