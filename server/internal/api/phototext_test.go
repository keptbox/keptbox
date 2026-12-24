package api_test

import (
	"net/http"
	"net/http/cookiejar"
	"sync/atomic"
	"testing"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/faces"
)

// Reading the text in photos is the administrator's to turn on, and nobody else's (ADR 0071).
func TestTheAdministratorTurnsPhotoTextOn(t *testing.T) {
	status := new(faces.Status)
	srv, _ := newServerDeps(t, nil, func(d *api.Deps) {
		d.FacesOn = new(atomic.Bool)
		d.TextsStatus = status
	})
	jar, _ := cookiejar.New(nil)
	admin := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	admin.setup()
	const at = "/api/v1/admin/photo-text"
	var got struct {
		Available, On bool
		Read, Photos  int
		Download      struct{ Error string }
	}
	admin.expect(admin.do("GET", at, ""), 200).json(&got)
	if got.On || got.Available {
		t.Fatalf("at first: %+v", got)
	}
	admin.expect(admin.do("PUT", at, `{"on":true}`), 204)
	status.Failed("OpenCV 4.6 cannot run the models")
	admin.expect(admin.do("GET", at, ""), 200).json(&got)
	if !got.On || got.Download.Error != "OpenCV 4.6 cannot run the models" {
		t.Fatalf("on, and it does not work: %+v", got)
	}
	for _, body := range []string{`{}`, `{"on":"yes"}`, ``} {
		admin.expect(admin.do("PUT", at, body), 400)
	}
	admin.expect(admin.do("GET", at, ""), 200).json(&got)
	if !got.On {
		t.Fatal("a request that says nothing turned it off")
	}
	nobody := admin.anon()
	nobody.expect(nobody.do("GET", at, ""), 401)
	nobody.expect(nobody.do("PUT", at, `{"on":false}`), 401)
	_, bob, _ := admin.addUser("bob", "")
	bob.expect(bob.do("GET", at, ""), 403)
	bob.expect(bob.do("PUT", at, `{"on":false}`), 403)
}
