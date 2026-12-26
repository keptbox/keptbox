package update

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		latest, current string
		want            bool
	}{
		{"1.2.3", "1.2.2", true}, {"v1.10.0", "v1.9.9", true}, {"2.0.0", "1.99.99", true},
		{"1.2.3", "1.2.3", false}, {"1.2.2", "1.2.3", false},
		{"1.2.3", "dev", false}, {"1.2.3", "abc123-dirty", false}, {"nonsense", "1.0.0", false}, {"1.2", "1.0.0", false},
	} {
		if got := Newer(c.latest, c.current); got != c.want {
			t.Errorf("%s over %s: %v", c.latest, c.current, got)
		}
	}
}

// releaseKey signs the manifests of these tests; otherKey is anyone else's.
var releaseKey, otherKey = newKey(), newKey()

func newKey() ed25519.PrivateKey {
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	return k
}

// manifest is a release signed with key, then changed by change (to try what a signature must catch).
func manifest(t *testing.T, key ed25519.PrivateKey, version, notes string, important bool, change func(*Manifest)) string {
	t.Helper()
	m := Manifest{Version: version, URL: notes, Important: important, Files: map[string]File{}}
	m.Signature = SignRelease(key, m)
	if change != nil {
		change(&m)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestOnlyReleasesAsk(t *testing.T) {
	for v, want := range map[string]bool{"1.2.3": true, "v0.9.0": true, "dev": false, "cde60aa": false, "cde60aa-dirty": false, "0.9.0-alpha": false} {
		if Versioned(v) != want {
			t.Errorf("%s: %v", v, !want)
		}
	}
}

func serve(t *testing.T, body string, status int, seen *http.Header) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			*seen = r.Header.Clone()
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func watcher(srv *httptest.Server, current string) *Watcher {
	return &Watcher{Address: srv.URL, Current: current, Keys: []ed25519.PublicKey{releaseKey.Public().(ed25519.PublicKey)},
		Client: srv.Client(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

// The test servers are http; the address must be https (Fetch), so they are reached as TLS ones.
func tls(t *testing.T, body string, status int, seen *http.Header) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			*seen = r.Header.Clone()
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestWatcherTellsOnlyAboutNewer(t *testing.T) {
	var seen http.Header
	srv := tls(t, manifest(t, releaseKey, "1.3.0", "https://example.com/notes", true, nil), 200, &seen)
	w := watcher(srv, "1.2.0")
	w.CheckNow(context.Background())
	if r := w.Available(); r == nil || r.Version != "1.3.0" || r.URL != "https://example.com/notes" || !r.Important {
		t.Fatalf("%+v", r)
	}
	if got := fmt.Sprint(seen); strings.Contains(got, "1.2.0") || seen.Get("User-Agent") != "KeptBox" {
		t.Fatalf("the request says too much: %v", seen)
	}
	same := watcher(srv, "1.3.0")
	same.CheckNow(context.Background())
	if same.Available() != nil {
		t.Fatal("told about its own version")
	}
	var none *Watcher
	if none.Available() != nil {
		t.Fatal("off must mean nothing")
	}
}

// What comes back is untrusted: it ends up on every page an administrator opens. Only what the
// release key signed is believed, and nothing in it can be changed after signing.
func TestOnlyASignedReleaseIsBelieved(t *testing.T) {
	notes := "https://example.com/notes"
	for name, body := range map[string]string{
		"not signed":         manifest(t, releaseKey, "9.9.9", notes, false, func(m *Manifest) { m.Signature = "" }),
		"signed by another":  manifest(t, otherKey, "9.9.9", notes, false, nil),
		"version changed":    manifest(t, releaseKey, "1.0.1", notes, false, func(m *Manifest) { m.Version = "9.9.9" }),
		"link changed":       manifest(t, releaseKey, "9.9.9", notes, false, func(m *Manifest) { m.URL = "https://evil.example/" }),
		"made important":     manifest(t, releaseKey, "9.9.9", notes, false, func(m *Manifest) { m.Important = true }),
		"made not important": manifest(t, releaseKey, "9.9.9", notes, true, func(m *Manifest) { m.Important = false }),
		"signature cut":      manifest(t, releaseKey, "9.9.9", notes, false, func(m *Manifest) { m.Signature = m.Signature[:40] }),
		"script link":        manifest(t, releaseKey, "9.9.9", "javascript:alert(1)", false, nil),
		"plain http":         manifest(t, releaseKey, "9.9.9", "http://example.com", false, nil),
		"data link":          manifest(t, releaseKey, "9.9.9", "data:text/html,x", false, nil),
		"no version":         manifest(t, releaseKey, "<b>", notes, false, nil),
		"not json":           `<html>`,
		"too long":           manifest(t, releaseKey, "9.9.9", notes+"/"+strings.Repeat("a", maxBody), false, nil),
	} {
		w := watcher(tls(t, body, 200, nil), "1.0.0")
		w.CheckNow(context.Background())
		if w.Available() != nil {
			t.Errorf("%s was believed", name)
		}
	}
	// A build without a key believes nothing, however it is signed.
	w := watcher(tls(t, manifest(t, releaseKey, "9.9.9", notes, false, nil), 200, nil), "1.0.0")
	w.Keys = nil
	w.CheckNow(context.Background())
	if w.Available() != nil {
		t.Error("a build without a key believed a release")
	}
	// Not over plain http, signed or not: Fetch wants https.
	w = watcher(serve(t, manifest(t, releaseKey, "9.9.9", notes, false, nil), 200, nil), "1.0.0")
	w.CheckNow(context.Background())
	if w.Available() != nil {
		t.Error("asked over plain http")
	}
}

func TestAFailedCheckKeepsTheLastAnswer(t *testing.T) {
	good := tls(t, manifest(t, releaseKey, "2.0.0", "", false, nil), 200, nil)
	w := watcher(good, "1.0.0")
	w.CheckNow(context.Background())
	if w.Available() == nil {
		t.Fatal("a release with no notes link was not told")
	}
	bad := tls(t, "", 500, nil)
	w.Address, w.Client = bad.URL, bad.Client()
	w.CheckNow(context.Background())
	if w.Available() == nil {
		t.Fatal("a failed check lost the answer")
	}
}

// Turned off by the administrator: nothing is asked, and what was known is no longer told.
func TestTurnedOffAsksNothing(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		io.WriteString(w, manifest(t, releaseKey, "2.0.0", "", false, nil))
	}))
	t.Cleanup(srv.Close)
	on := true
	w := watcher(srv, "1.0.0")
	w.Enabled = func(context.Context) bool { return on }
	w.CheckNow(context.Background())
	if w.Available() == nil || asked.Load() != 1 {
		t.Fatal("not asked while on")
	}
	on = false
	w.CheckNow(context.Background())
	if w.Available() != nil || asked.Load() != 1 {
		t.Fatalf("turned off, still asked (%d) or still told", asked.Load())
	}
}

// The app is told of the release's Android build only when that build is signed as well, and is
// downloaded over https.
func TestTheAppIsToldOfItsSignedBuild(t *testing.T) {
	apk := func(key ed25519.PrivateKey, address string) func(*Manifest) {
		return func(m *Manifest) {
			f := File{URL: address, SHA256: strings.Repeat("ab", 32), Size: 1000}
			f.Signature = Sign(key, m.Version, AppPlatform, f)
			m.Files[AppPlatform] = f
		}
	}
	signedThen := func(change func(*Manifest)) string {
		m := Manifest{Version: "2.0.0", URL: "https://example.com/notes", Files: map[string]File{}}
		change(&m)
		m.Signature = SignRelease(releaseKey, m)
		raw, _ := json.Marshal(m)
		return string(raw)
	}
	for name, c := range map[string]struct {
		body string
		want string
	}{
		"signed":            {signedThen(apk(releaseKey, "https://example.com/KeptBox.apk")), "https://example.com/KeptBox.apk"},
		"signed by another": {signedThen(apk(otherKey, "https://example.com/KeptBox.apk")), ""},
		"plain http":        {signedThen(apk(releaseKey, "http://example.com/KeptBox.apk")), ""},
		"next to it":        {signedThen(apk(releaseKey, "KeptBox.apk")), ""},
		"another site":      {signedThen(apk(releaseKey, "https://other.example/KeptBox.apk")), ""},
		"none":              {signedThen(func(*Manifest) {}), ""},
	} {
		w := watcher(tls(t, c.body, 200, nil), "3.0.0") // the server is newer: the app is still told
		w.CheckNow(context.Background())
		v, address := w.App()
		if address != c.want || (c.want != "" && v != "2.0.0") {
			t.Errorf("%s: %q %q", name, v, address)
		}
	}
	var none *Watcher
	if v, a := none.App(); v != "" || a != "" {
		t.Error("off must mean nothing")
	}
}

// The signature covers what is in the app, not where it lies: a changed address would send every phone's browser there.
func TestTheAppIsOnlyOfferedBesideItsNotes(t *testing.T) {
	const notes = "https://github.com/keptbox/keptbox/releases/tag/v1.2.3"
	for file, want := range map[string]bool{
		"https://github.com/keptbox/keptbox/releases/download/v1.2.3/KeptBox.apk":  true,
		"https://GitHub.com/keptbox/keptbox/releases/download/v1.2.3/KeptBox.apk":  true,
		"https://github.com/someone/else/releases/download/v1.2.3/KeptBox.apk":     false,
		"https://github.com/keptbox/keptbox/releases/../../../someone/KeptBox.apk": false,
		"https://github.com.evil.example/keptbox/keptbox/releases/KeptBox.apk":     false,
		"https://github.com@evil.example/keptbox/keptbox/releases/KeptBox.apk":     false,
		"https://user@github.com/keptbox/keptbox/releases/KeptBox.apk":             false,
	} {
		if beside(file, notes) != want {
			t.Errorf("%s: %v", file, !want)
		}
	}
	if beside("https://example.com/KeptBox.apk", "") {
		t.Error("without notes nothing says where the app belongs")
	}
}

func TestAnOlderReleaseHandedOutAgainTakesNothingBack(t *testing.T) {
	body := manifest(t, releaseKey, "2.0.0", "https://example.com/n", true, nil)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, body) }))
	t.Cleanup(srv.Close)
	w := watcher(srv, "1.0.0")
	w.CheckNow(context.Background())
	body = manifest(t, releaseKey, "1.0.0", "https://example.com/n", false, nil)
	w.CheckNow(context.Background())
	if r := w.Available(); r == nil || r.Version != "2.0.0" || !r.Important {
		t.Errorf("the security release is forgotten: %+v", r)
	}
}

func TestOnlyDigitsMakeAVersion(t *testing.T) {
	for _, v := range []string{"+1.2.3", "1.-0.3", "1.2.+3", "1.2.", "1..3"} {
		if Versioned(v) {
			t.Errorf("%q is taken for a version", v)
		}
	}
}
