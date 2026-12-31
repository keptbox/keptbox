package api_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	stdlog "log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/disks"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

func newServer(t *testing.T) *httptest.Server { return newServerWith(t, nil) }

// newServerWith starts a server whose configuration change can adjust first.
func newServerWith(t *testing.T, change func(*config.Config)) *httptest.Server {
	t.Helper()
	srv, _ := newServerDrive(t, change)
	return srv
}

// newServerDrive also returns the drive, for scanning.
func newServerDrive(t *testing.T, change func(*config.Config)) (*httptest.Server, *drive.Drive) {
	t.Helper()
	return newServerDeps(t, change, nil)
}

// newServerDeps can also change what the server is given.
func newServerDeps(t *testing.T, change func(*config.Config), deps func(*api.Deps)) (*httptest.Server, *drive.Drive) {
	t.Helper()
	cfg := config.Config{DataDir: t.TempDir()}
	if change != nil {
		change(&cfg)
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if dir := t.TempDir(); os.Getenv("KEPT_TEST_FAST") != "" && cfg.FastDir == "" { // the database in a fast folder (KEPT_FAST_DIR, ADR 0139)
		err := cfg.BeginFast(dir)
		if err == nil {
			err = cfg.SwitchFast(dir)
		}
		if err == nil {
			cfg, err = cfg.WithFast(dir)
		}
		if err != nil || cfg.EnsureDirs() != nil {
			t.Fatalf("a fast folder: %v", err)
		}
	}
	d := dbtest.Open(t, cfg.DBPath())
	if _, err := migrate.Run(context.Background(), d, migrate.Embedded(), cfg.BackupDir()); err != nil {
		t.Fatal(err)
	}
	var out io.Writer = io.Discard
	if os.Getenv("KEPT_TEST_LOG") != "" { // KEPT_TEST_LOG=1 go test ... shows the server's log
		out = os.Stderr
	}
	log := slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: slog.LevelDebug}))
	drv := drive.New(d, cfg, log)
	all := api.Deps{DB: d, Config: cfg, Log: log, Drive: drv}
	// The disks of the machine running the tests are none of their business.
	all.Places = func(current string) []disks.Place { return []disks.Place{{Path: current, Current: true}} }
	if deps != nil {
		deps(&all)
	}
	srv := httptest.NewUnstartedServer(api.New(all))
	srv.Config.ErrorLog = stdlog.New(oneAnswer{t}, "", 0)
	srv.Start()
	t.Cleanup(srv.Close)
	return srv, drv
}

// oneAnswer reads what the web server complains of, so that every test is a test of this as well: each request has one answer.
type oneAnswer struct{ t *testing.T }

func (o oneAnswer) Write(said []byte) (int, error) {
	if bytes.Contains(said, []byte("superfluous response.WriteHeader")) {
		o.t.Errorf("a request was answered twice: %s", said)
	}
	return len(said), nil
}

func get(t *testing.T, url string) (*http.Response, []byte) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, body
}

func TestHealth(t *testing.T) {
	srv := newServer(t)
	resp, body := get(t, srv.URL+"/api/v1/health")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	var v map[string]string
	if err := json.Unmarshal(body, &v); err != nil || v["status"] != "ok" {
		t.Fatalf("body %s, err %v", body, err)
	}
}

// The app lets go of a question as soon as the server has answered at its other address. That is no fault of the database.
func TestHealthOfOneWhoHungUpIsNoError(t *testing.T) {
	var log bytes.Buffer
	srv, _ := newServerDeps(t, nil, func(d *api.Deps) { d.Log = slog.New(slog.NewTextHandler(&log, nil)) })
	ctx, hangUp := context.WithCancel(t.Context())
	hangUp()
	srv.Config.Handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/v1/health", nil).WithContext(ctx))
	if strings.Contains(log.String(), "database") {
		t.Fatalf("the log blames the database: %s", log.String())
	}
}

func TestServerInfo(t *testing.T) {
	c := newClient(t)
	c.setup()
	body := c.expect(c.do("GET", "/api/v1/server/info", ""), 200).body
	var v struct {
		Name          string `json:"name"`
		SchemaVersion int    `json:"schema_version"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatal(err)
	}
	if v.Name != "KeptBox" || v.SchemaVersion < 1 {
		t.Fatalf("unexpected info %s", body)
	}
}

func TestUnknownAPIPathIsJSON404(t *testing.T) {
	srv := newServer(t)
	resp, body := get(t, srv.URL+"/api/v1/does-not-exist")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var v struct {
		Error struct{ Code string } `json:"error"`
	}
	if err := json.Unmarshal(body, &v); err != nil || v.Error.Code != "not_found" {
		t.Fatalf("body %s", body)
	}
}

func TestClientRoutesServeTheApp(t *testing.T) {
	srv := newServer(t)
	for _, p := range []string{"/", "/files/some/folder", "/trash"} {
		resp, _ := get(t, srv.URL+p)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s: status %d", p, resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Errorf("%s: content type %q", p, ct)
		}
	}
	if resp, _ := get(t, srv.URL+"/_app/immutable/missing.js"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("missing asset: status %d, want 404", resp.StatusCode)
	}
}

func TestSecurityHeaders(t *testing.T) {
	srv := newServer(t)
	resp, _ := get(t, srv.URL+"/api/v1/health")
	for _, h := range []string{"X-Content-Type-Options", "Content-Security-Policy", "Referrer-Policy"} {
		if resp.Header.Get(h) == "" {
			t.Errorf("missing header %s", h)
		}
	}
}

// The app's own inline scripts are allowed by their hashes, and nothing
// else inline: HTML that reaches our origin some other way (an uploaded
// file served by mistake) cannot run script with the user's session.
func TestAppAllowsOnlyItsOwnInlineScripts(t *testing.T) {
	srv := newServer(t)
	resp, body := get(t, srv.URL+"/")
	csp := resp.Header.Get("Content-Security-Policy")
	var scriptSrc string
	for _, d := range strings.Split(csp, ";") {
		if f := strings.Fields(d); len(f) > 0 && f[0] == "script-src" {
			scriptSrc = strings.Join(f[1:], " ")
		}
	}
	if scriptSrc == "" || strings.Contains(scriptSrc, "'unsafe-inline'") || strings.Contains(scriptSrc, "*") {
		t.Fatalf("script-src %q", scriptSrc)
	}
	re := regexp.MustCompile(`(?s)<script(\s[^>]*)?>(.*?)</script>`)
	n := 0
	for _, m := range re.FindAllStringSubmatch(string(body), -1) {
		if strings.Contains(m[1], "src=") {
			continue
		}
		sum := sha256.Sum256([]byte(m[2]))
		if h := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"; !strings.Contains(scriptSrc, h) {
			t.Errorf("inline script %d (%.40q…) not allowed: %s missing", n, m[2], h)
		}
		n++
	}
	t.Logf("%d inline scripts in the served page", n)
}
