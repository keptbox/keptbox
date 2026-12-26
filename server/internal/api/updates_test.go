package api_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/update"
)

type updatesView struct {
	Check   bool            `json:"check"`
	Address bool            `json:"address"`
	Latest  *update.Release `json:"latest"`
	How     string          `json:"how"`
}

// updatesServer: a server that knows of release 9.9.9, signed, and can be updated from the web app.
func updatesServer(t *testing.T, install func(context.Context) (string, error)) (*client, *update.Watcher, *atomic.Int32) {
	t.Helper()
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	m := update.Manifest{Version: "9.9.9", URL: "https://example.com/9.9.9", Important: true}
	m.Signature = update.SignRelease(key, m)
	raw, _ := json.Marshal(m)
	rel := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(raw) }))
	t.Cleanup(rel.Close)
	restarts := &atomic.Int32{}
	var watcher *update.Watcher
	srv, _ := newServerDeps(t, nil, func(d *api.Deps) {
		db := d.DB
		watcher = &update.Watcher{Address: rel.URL, Current: "1.0.0", Keys: []ed25519.PublicKey{key.Public().(ed25519.PublicKey)},
			Client: rel.Client(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
			Enabled: func(ctx context.Context) bool { return api.UpdatesOn(ctx, db) }}
		d.Updates, d.InstallUpdate, d.Restart = watcher, install, func() { restarts.Add(1) }
		if install != nil {
			d.UpdateHow = "button"
		} else {
			d.UpdateHow = "container"
		}
	})
	jar, _ := cookiejar.New(nil)
	return &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}, watcher, restarts
}

// The setting, what an administrator is told, and "Update now" (ADR 0049).
func TestAdministratorsHearOfANewVersionAndUpdate(t *testing.T) {
	installs := &atomic.Int32{}
	c, watcher, restarts := updatesServer(t, func(context.Context) (string, error) { installs.Add(1); return "9.9.9", nil })
	c.setup()
	_, member, _ := c.addUser("member", "")
	anon := c.anon()
	watcher.CheckNow(context.Background())

	var v updatesView
	c.expect(c.do("GET", "/api/v1/admin/updates", ""), 200).json(&v)
	if !v.Check || !v.Address || v.How != "button" || v.Latest == nil || v.Latest.Version != "9.9.9" || !v.Latest.Important {
		t.Fatalf("on by default, and told: %+v %+v", v, v.Latest)
	}
	member.expect(member.do("GET", "/api/v1/admin/updates", ""), 403)
	member.expect(member.do("PUT", "/api/v1/admin/updates", `{"check":false}`), 403)
	anon.expect(anon.do("GET", "/api/v1/admin/updates", ""), 401)

	// Turned off: not told, and nothing asked any more.
	c.expect(c.do("PUT", "/api/v1/admin/updates", `{"check":false}`), 200).json(&v)
	if v.Check || v.Latest != nil {
		t.Fatalf("turned off: %+v", v)
	}
	deadline := time.Now().Add(5 * time.Second)
	for watcher.Available() != nil && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if watcher.Available() != nil {
		t.Fatal("still known after being turned off")
	}
	c.expect(c.do("PUT", "/api/v1/admin/updates", `{"check":true}`), 200)
	for watcher.Available() == nil && time.Now().Before(deadline.Add(5*time.Second)) {
		time.Sleep(20 * time.Millisecond)
	}
	if watcher.Available() == nil {
		t.Fatal("turned on again, not asked at once")
	}

	// Installing asks for the password, and only an administrator may.
	member.expect(member.do("POST", "/api/v1/admin/updates/install", `{"password":"correct horse battery"}`), 403)
	if r := c.do("POST", "/api/v1/admin/updates/install", `{"password":"wrong one"}`); r.StatusCode == 202 {
		t.Fatal("installed with a wrong password")
	}
	if installs.Load() != 0 || restarts.Load() != 0 {
		t.Fatal("something was installed without the password")
	}
	var done struct {
		Version string `json:"version"`
	}
	c.expect(c.do("POST", "/api/v1/admin/updates/install", `{"password":"correct horse battery"}`), 202).json(&done)
	if done.Version != "9.9.9" || installs.Load() != 1 || restarts.Load() != 1 {
		t.Fatalf("installed %q %d times, %d restarts", done.Version, installs.Load(), restarts.Load())
	}
	// Until the server is back, a second press would take the new build for the one before, and going back would lead nowhere.
	c.expect(c.do("POST", "/api/v1/admin/updates/install", `{"password":"correct horse battery"}`), 409)
	if installs.Load() != 1 {
		t.Fatal("installed twice before the restart")
	}
}

// Where the server is not updated by itself (a container), the button does nothing.
func TestAContainerIsNotUpdatedFromTheWebApp(t *testing.T) {
	c, _, restarts := updatesServer(t, nil)
	c.setup()
	var v updatesView
	c.expect(c.do("GET", "/api/v1/admin/updates", ""), 200).json(&v)
	if v.How != "container" {
		t.Fatalf("%+v", v)
	}
	c.expect(c.do("POST", "/api/v1/admin/updates/install", `{"password":"correct horse battery"}`), 409)
	if restarts.Load() != 0 {
		t.Fatal("restarted")
	}
}

// Everyone's app hears of a new app; nobody signed out does, and nobody once turned off.
func TestTheAppHearsOfANewApp(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	f := update.File{URL: "https://example.com/KeptBox.apk", SHA256: "00", Size: 10}
	f.Signature = update.Sign(key, "9.9.9", update.AppPlatform, f)
	m := update.Manifest{Version: "9.9.9", URL: "https://example.com/9.9.9", Files: map[string]update.File{update.AppPlatform: f}}
	m.Signature = update.SignRelease(key, m)
	raw, _ := json.Marshal(m)
	rel := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(raw) }))
	t.Cleanup(rel.Close)
	var watcher *update.Watcher
	srv, _ := newServerDeps(t, nil, func(d *api.Deps) {
		db := d.DB
		watcher = &update.Watcher{Address: rel.URL, Current: "9.9.9", Keys: []ed25519.PublicKey{key.Public().(ed25519.PublicKey)},
			Client: rel.Client(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
			Enabled: func(ctx context.Context) bool { return api.UpdatesOn(ctx, db) }}
		d.Updates = watcher
	})
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()
	_, member, _ := c.addUser("member", "")
	watcher.CheckNow(context.Background())
	var app struct{ Version, URL string }
	member.expect(member.do("GET", "/api/v1/updates/app", ""), 200).json(&app)
	if app.Version != "9.9.9" || app.URL != "https://example.com/KeptBox.apk" {
		t.Fatalf("%+v", app)
	}
	c.anon().expect(c.anon().do("GET", "/api/v1/updates/app", ""), 401)
	c.expect(c.do("PUT", "/api/v1/admin/updates", `{"check":false}`), 200)
	app.Version, app.URL = "", ""
	member.expect(member.do("GET", "/api/v1/updates/app", ""), 200).json(&app)
	if app.URL != "" {
		t.Fatalf("turned off, still told: %+v", app)
	}
}
