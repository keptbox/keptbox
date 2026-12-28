package api_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/api"
)

// Who reports a problem puts the log into it, for everybody to read. The names of their files over WebDAV are not in the lines about requests,
// not even in the longest log.
func TestTheLogDoesNotNameTheFilesOfWebDAV(t *testing.T) {
	var logs bytes.Buffer
	srv, _ := newServerDeps(t, nil, func(d *api.Deps) {
		d.Log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()
	login, secret, _ := c.appPassword("test client")
	dav := davClient{t: t, url: srv.URL, user: login, pass: secret}
	dav.expect(http.StatusNotFound, "GET", "/Family/medical-record.pdf", "")
	dav.expect(http.StatusConflict, "PUT", "/Family/medical-record.pdf", "words")
	dav.expect(http.StatusCreated, "PUT", "/medical-record.pdf", "words")
	dav.expect(http.StatusOK, "GET", "/medical-record.pdf", "")
	for _, line := range strings.Split(logs.String(), "\n") {
		if strings.Contains(line, "medical-record") || strings.Contains(line, "Family") {
			t.Errorf("the log names a file: %s", line)
		}
	}
	if !strings.Contains(logs.String(), "path=/dav/…") {
		t.Fatal("no line about WebDAV at all")
	}
}
