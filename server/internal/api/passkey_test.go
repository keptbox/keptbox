package api_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/fxamacker/cbor/v2"
)

// softKey is a software authenticator, built from the WebAuthn spec: what a
// phone or security key does, minus the hardware.
type softKey struct {
	priv       *ecdsa.PrivateKey
	credID     []byte
	userHandle []byte
	count      uint32
}

func newSoftKey() *softKey {
	priv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := make([]byte, 16)
	rand.Read(id)
	return &softKey{priv: priv, credID: id}
}

var b64 = base64.RawURLEncoding

// doHost sends a request as if the browser were at http://<host>.
func (c *client) doHost(method, path, host, body string) resp {
	c.t.Helper()
	req, _ := http.NewRequest(method, c.url+path, strings.NewReader(body))
	req.Host = host
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	// With another Host the client would not use its cookie jar: do it by hand.
	base := mustURL(c.url + path)
	for _, ck := range c.c.Jar.Cookies(base) {
		req.AddCookie(ck)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	c.c.Jar.SetCookies(base, res.Cookies())
	b, _ := io.ReadAll(res.Body)
	return resp{res, b}
}

func (c *client) host() string { return "localhost:" + c.url[strings.LastIndex(c.url, ":")+1:] }

type creationOptions struct {
	PublicKey struct {
		Challenge string              `json:"challenge"`
		RP        struct{ ID string } `json:"rp"`
		User      struct{ ID string } `json:"user"`
	} `json:"publicKey"`
}

type requestOptions struct {
	PublicKey struct {
		Challenge string `json:"challenge"`
		RPID      string `json:"rpId"`
	} `json:"publicKey"`
}

func clientData(typ, challenge, origin string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": challenge, "origin": origin, "crossOrigin": false})
	return b
}

func (k *softKey) register(o creationOptions, origin string) string {
	k.userHandle, _ = b64.DecodeString(o.PublicKey.User.ID)
	rpHash := sha256.Sum256([]byte(o.PublicKey.RP.ID))
	cose, _ := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: k.priv.X.FillBytes(make([]byte, 32)), -3: k.priv.Y.FillBytes(make([]byte, 32))})
	auth := append(rpHash[:], 0x45) // user present, user verified, attested credential data
	auth = binary.BigEndian.AppendUint32(auth, 0)
	auth = append(auth, make([]byte, 16)...) // AAGUID
	auth = binary.BigEndian.AppendUint16(auth, uint16(len(k.credID)))
	auth = append(auth, k.credID...)
	auth = append(auth, cose...)
	att, _ := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": auth})
	body, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString(k.credID), "rawId": b64.EncodeToString(k.credID), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(clientData("webauthn.create", o.PublicKey.Challenge, origin)),
			"attestationObject": b64.EncodeToString(att),
		},
		"clientExtensionResults": map[string]any{},
	})
	return string(body)
}

func (k *softKey) assert(o requestOptions, origin string, count uint32) string {
	rpHash := sha256.Sum256([]byte(o.PublicKey.RPID))
	auth := binary.BigEndian.AppendUint32(append(rpHash[:], 0x05), count) // present, verified
	cd := clientData("webauthn.get", o.PublicKey.Challenge, origin)
	cdHash := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, auth...), cdHash[:]...))
	sig, _ := ecdsa.SignASN1(rand.Reader, k.priv, digest[:])
	body, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString(k.credID), "rawId": b64.EncodeToString(k.credID), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(cd),
			"authenticatorData": b64.EncodeToString(auth),
			"signature":         b64.EncodeToString(sig),
			"userHandle":        b64.EncodeToString(k.userHandle),
		},
		"clientExtensionResults": map[string]any{},
	})
	return string(body)
}

// enroll registers a soft key for the signed-in client.
func (c *client) enroll(k *softKey) {
	c.t.Helper()
	var o creationOptions
	c.expect(c.doHost("POST", "/api/v1/me/passkeys/begin", c.host(), `{"password":"`+c.pw+`"}`), 200).json(&o)
	if o.PublicKey.RP.ID != "localhost" {
		c.t.Fatalf("rp id %q", o.PublicKey.RP.ID)
	}
	c.expect(c.doHost("POST", "/api/v1/me/passkeys/finish?name=Phone", c.host(), k.register(o, "http://"+c.host())), 201)
}

// signIn runs a passkey sign-in and returns the finishing response.
func (c *client) signIn(k *softKey, origin string, count uint32) resp {
	c.t.Helper()
	var o requestOptions
	c.expect(c.doHost("POST", "/api/v1/auth/passkey/begin", c.host(), ""), 200).json(&o)
	return c.doHost("POST", "/api/v1/auth/passkey/finish", c.host(), k.assert(o, origin, count))
}

func TestPasskeyRegisterAndSignIn(t *testing.T) {
	c := newClient(t)
	c.setup()
	k := newSoftKey()
	c.enroll(k)

	var list struct{ Items []struct{ ID, Name string } }
	c.expect(c.do("GET", "/api/v1/me/passkeys", ""), 200).json(&list)
	if len(list.Items) != 1 || list.Items[0].Name != "Phone" {
		t.Fatalf("%+v", list.Items)
	}

	// A new browser signs in with the passkey only: no username, no password.
	b := c.anon()
	r := b.expect(b.signIn(k, "http://"+c.host(), 1), 200)
	if !strings.Contains(string(r.body), `"username":"alice"`) {
		t.Fatalf("signed in as: %s", r.body)
	}
	b.expect(b.do("GET", "/api/v1/me", ""), 200)
	// And again, with the counter moving forward.
	c.anon().expect(c.anon().signIn(k, "http://"+c.host(), 2), 200)
}

func TestPasskeyRefusesForgeriesAndReplays(t *testing.T) {
	c := newClient(t)
	c.setup()
	k := newSoftKey()
	c.enroll(k)

	// Signed for another site.
	a := c.anon()
	a.expect(a.signIn(k, "https://evil.example", 1), 400)
	a.expect(a.do("GET", "/api/v1/me", ""), 401)

	// A valid answer can be used once.
	var o requestOptions
	b := c.anon()
	b.expect(b.doHost("POST", "/api/v1/auth/passkey/begin", c.host(), ""), 200).json(&o)
	answer := k.assert(o, "http://"+c.host(), 5)
	b.expect(b.doHost("POST", "/api/v1/auth/passkey/finish", c.host(), answer), 200)
	b.expect(b.doHost("POST", "/api/v1/auth/passkey/finish", c.host(), answer), 400)

	// It cannot be used from another browser's ceremony either.
	other := c.anon()
	other.expect(other.doHost("POST", "/api/v1/auth/passkey/begin", c.host(), ""), 200)
	other.expect(other.doHost("POST", "/api/v1/auth/passkey/finish", c.host(), answer), 400)

	// An unknown key.
	stranger := newSoftKey()
	stranger.userHandle = k.userHandle // even claiming alice's handle
	c.anon().expect(c.anon().signIn(stranger, "http://"+c.host(), 1), 400)

	// A counter going backwards means a copied key.
	r := c.anon().signIn(k, "http://"+c.host(), 3)
	if r.StatusCode != 403 || !strings.Contains(string(r.body), "passkey_cloned") {
		t.Fatalf("cloned key: %d %s", r.StatusCode, r.body)
	}
}

func TestPasskeyRulesAroundAccounts(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	u, bob, _ := admin.addUser("bob", "")
	k := newSoftKey()
	bob.enroll(k)

	// Disabled accounts cannot sign in with a passkey.
	admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+u.ID, `{"disabled":true}`), 200)
	admin.anon().expect(admin.anon().signIn(k, "http://"+admin.host(), 1), 403)
	admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+u.ID, `{"disabled":false}`), 200)

	// A removed passkey stops working.
	bob.expect(bob.do("POST", "/api/v1/auth/login", `{"login":"bob","password":"another good password"}`), 200)
	var list struct{ Items []struct{ ID string } }
	bob.expect(bob.do("GET", "/api/v1/me/passkeys", ""), 200).json(&list)
	bob.expect(bob.do("DELETE", "/api/v1/me/passkeys/"+list.Items[0].ID, ""), 204)
	admin.anon().expect(admin.anon().signIn(k, "http://"+admin.host(), 2), 400)

	// Registration needs a signed-in account, and its ceremony belongs to it.
	admin.anon().expect(admin.anon().doHost("POST", "/api/v1/me/passkeys/begin", admin.host(), ""), 401)
}

func TestPasskeysNeedADomainName(t *testing.T) {
	c := newClient(t)
	c.setup()
	r := c.do("POST", "/api/v1/me/passkeys/begin", `{"password":"`+c.pw+`"}`) // via 127.0.0.1
	if r.StatusCode != 400 || !strings.Contains(string(r.body), "passkey_host") {
		t.Fatalf("IP address: %d %s", r.StatusCode, r.body)
	}
	c.expect(c.doHost("POST", "/api/v1/auth/passkey/begin", "kept.example.com", ""), 400) // plain HTTP on a real name
	c.expect(c.doHost("POST", "/api/v1/auth/passkey/begin", c.host(), ""), 200)
	c.expect(c.do("POST", "/api/v1/auth/passkey/begin", "", "Sec-Fetch-Site", "cross-site"), 403)
}

// K1780, K1781 (audit A2, A3): a session taken from someone (its cookie, without the password) can make
// neither a passkey nor an app password, the two ways in a change of password would not take away; and
// guessing the password there is held back as elsewhere.
func TestAStolenSessionMakesNoLastingWayIn(t *testing.T) {
	c := newClient(t)
	c.setup()
	for _, body := range []string{``, `{}`, `{"password":""}`, `{"password":"not the password"}`} {
		if r := c.doHost("POST", "/api/v1/me/passkeys/begin", c.host(), body); r.StatusCode == 200 {
			t.Fatalf("a passkey begun with %q", body)
		}
		if r := c.do("POST", "/api/v1/me/app-passwords", strings.Replace(body, "{", `{"name":"thief",`, 1)); r.StatusCode == 201 {
			t.Fatalf("an app password made with %q", body)
		}
	}
	var list struct{ Items []any }
	c.expect(c.do("GET", "/api/v1/me/app-passwords", ""), 200).json(&list)
	if len(list.Items) != 0 {
		t.Fatalf("made anyway: %v", list.Items)
	}
	// Guessing is held back: after a few wrong ones, even the right one waits.
	limited := false
	for i := 0; i < 30 && !limited; i++ {
		limited = c.do("POST", "/api/v1/me/app-passwords", `{"name":"x","password":"guess `+strconv.Itoa(i)+`"}`).StatusCode == 429
	}
	if !limited {
		t.Fatal("guessing the password is not held back")
	}
}

// A new password takes the app passwords away unless asked to keep them (K1781).
func TestANewPasswordEndsTheAppPasswords(t *testing.T) {
	c := newClient(t)
	c.setup()
	_, secret, _ := c.appPassword("laptop")
	c.expect(c.do("POST", "/api/v1/me/password", `{"current_password":"correct horse battery","new_password":"a brand new long password"}`), 204)
	r := c.anon().do("PROPFIND", "/dav/", "", "Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("alice:"+secret)), "Depth", "0")
	if r.StatusCode != 401 {
		t.Fatalf("the old app password still works: %d", r.StatusCode)
	}
}

// K1788 (audit A11): wrong passwords count for the account, however it is named: once the username has used
// up its tries, the email gets none of its own.
func TestTheEmailSharesTheUsernamesTries(t *testing.T) {
	c := newClient(t)
	c.setup()
	anon := c.anon()
	limited := false
	for i := 0; i < 60 && !limited; i++ {
		limited = anon.do("POST", "/api/v1/auth/login", `{"login":"alice","password":"wrong `+strconv.Itoa(i)+`"}`).StatusCode == 429
	}
	if !limited {
		t.Fatal("never held back")
	}
	if r := anon.do("POST", "/api/v1/auth/login", `{"login":"ALICE@example.com","password":"correct horse battery"}`); r.StatusCode != 429 {
		t.Fatalf("the email had tries of its own: %d", r.StatusCode)
	}
}
