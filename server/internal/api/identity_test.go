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
