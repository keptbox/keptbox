package api_test

import (
	"net/http"
	"net/http/cookiejar"
	"sync/atomic"
	"testing"

	"github.com/keptbox/keptbox/server/internal/api"
)

// Anyone chooses for their own photos, for nobody else's, and not for the server (ADR 0082).
func TestAnyoneChoosesWhatIsReadInTheirPhotos(t *testing.T) {
	srv, _ := newServerDeps(t, nil, func(d *api.Deps) {
		d.FacesOn = new(atomic.Bool)
		d.FacesOn.Store(true)
	})
	jar, _ := cookiejar.New(nil)
	admin := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	admin.setup()
	_, bob, _ := admin.addUser("bob", "")
	const at = "/api/v1/me/photo-reading"
	type choice struct{ On, Server bool }
	is := func(who *client, people, texts choice) {
		t.Helper()
		var got struct{ People, Texts choice }
		who.expect(who.do("GET", at, ""), 200).json(&got)
		if got.People != people || got.Texts != texts {
			t.Fatalf("%+v", got)
		}
	}
	is(bob, choice{true, true}, choice{true, false})
	admin.expect(admin.do("PUT", "/api/v1/admin/photo-text", `{"on":true}`), 204)
	is(bob, choice{true, true}, choice{true, true})

	bob.expect(bob.do("PUT", at, `{"texts":false}`), 204)
	is(bob, choice{true, true}, choice{false, true})
	bob.expect(bob.do("PUT", at, `{"people":false}`), 204)
	is(bob, choice{false, true}, choice{false, true})
	is(admin, choice{true, true}, choice{true, true})
	var people struct{ Available, Off bool }
	bob.expect(bob.do("GET", "/api/v1/people", ""), 200).json(&people)
	if people.Available || !people.Off {
		t.Fatalf("people: %+v", people)
	}
	var others struct{ Available, Off bool }
	admin.expect(admin.do("GET", "/api/v1/people", ""), 200).json(&others)
	if !others.Available || others.Off {
		t.Fatalf("the administrator's people: %+v", others)
	}

	// Nothing said, or nonsense, changes nothing; nobody signed in is nobody.
	for _, body := range []string{`{}`, `{"people":"no"}`, `{"texts":null}`, ``, `{"user":"admin","people":false}`} {
		bob.expect(bob.do("PUT", at, body), 400)
	}
	nobody := admin.anon()
	nobody.expect(nobody.do("GET", at, ""), 401)
	nobody.expect(nobody.do("PUT", at, `{"people":false}`), 401)
	admin.expect(admin.do("PUT", "/api/v1/admin/faces", `{"model":"off"}`), 204)
	is(admin, choice{true, false}, choice{true, true})
	bob.expect(bob.do("PUT", at, `{"people":true,"texts":true}`), 204)
	is(bob, choice{true, false}, choice{true, true})
}
