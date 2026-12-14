package api_test

import (
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/faces"
	"github.com/keptbox/keptbox/server/internal/machine"
	"github.com/keptbox/keptbox/server/internal/preview"
)

// People through the API (K1711, ADR 0039): the owner's alone, by their own routes; faces put in by the
// drive as the helper would.

func TestPeopleThroughTheAPI(t *testing.T) {
	prev := preview.New(filepath.Join(t.TempDir(), "thumbs"), 2, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv, drv := newServerDeps(t, nil, func(d *api.Deps) {
		d.FacesOn = new(atomic.Bool)
		d.FacesOn.Store(true)
		d.Preview = prev
	})
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()
	var me struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	c.expect(c.do("GET", "/api/v1/me", ""), 200).json(&me)
	ctx := context.Background()

	face := make([]float32, drive.FaceSize)
	for i := range face {
		face[i] = float32(i%7) - 3
	}
	ids := []string{}
	for i := range 3 {
		id := c.tusUpload(root, fmt.Sprintf("p%d.png", i), pngBytes(400, 300))
		ids = append(ids, id)
		n, err := drv.Get(ctx, me.User.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		f, _, err := drv.Open(ctx, me.User.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := prev.Prepare(ctx, fmt.Sprintf("%s-%d", n.ID, n.Rev), f); err != nil {
			t.Fatal(err)
		}
		f.Close()
		if err := drv.SaveFaces(ctx, n, []drive.FoundFace{{Box: [4]float64{0.4, 0.3, 0.2, 0.3}, Score: 0.9, Embedding: face}}); err != nil {
			t.Fatal(err)
		}
	}

	var list struct {
		Available bool           `json:"available"`
		Items     []drive.Person `json:"items"`
	}
	c.expect(c.do("GET", "/api/v1/people", ""), 200).json(&list)
	if !list.Available || len(list.Items) != 1 || list.Items[0].Photos != 3 {
		t.Fatalf("people: %+v", list)
	}
	person := list.Items[0]
	var photos struct{ Items []node }
	c.expect(c.do("GET", "/api/v1/people/"+person.ID+"/photos", ""), 200).json(&photos)
	if len(photos.Items) != 3 {
		t.Fatalf("their photos: %d", len(photos.Items))
	}
	c.expect(c.do("PATCH", "/api/v1/people/"+person.ID, `{"name":"Esra"}`), 204)
	c.expect(c.do("GET", "/api/v1/people", ""), 200).json(&list)
	if list.Items[0].Name != "Esra" {
		t.Fatalf("named: %+v", list.Items)
	}
	pic := c.expect(c.do("GET", "/api/v1/faces/"+person.CoverID+"/picture", ""), 200)
	if _, err := jpeg.Decode(bytes.NewReader(pic.body)); err != nil {
		t.Fatalf("the face's picture: %v", err)
	}

	// Someone else: none of it is there.
	_, other, _ := c.addUser("stranger", "")
	other.expect(other.do("GET", "/api/v1/people/"+person.ID+"/photos", ""), 404)
	other.expect(other.do("PATCH", "/api/v1/people/"+person.ID, `{"name":"x"}`), 404)
	other.expect(other.do("GET", "/api/v1/faces/"+person.CoverID+"/picture", ""), 404)
	other.expect(other.do("DELETE", "/api/v1/people/"+person.ID+"/photos/"+ids[0], ""), 404)
	var theirs struct{ Items []drive.Person }
	other.expect(other.do("GET", "/api/v1/people", ""), 200).json(&theirs)
	if len(theirs.Items) != 0 {
		t.Fatalf("another sees: %+v", theirs.Items)
	}

	// A photo wrongly in them comes out.
	c.expect(c.do("DELETE", "/api/v1/people/"+person.ID+"/photos/"+ids[0], ""), 204)
	c.expect(c.do("GET", "/api/v1/people/"+person.ID+"/photos", ""), 200).json(&photos)
	if len(photos.Items) != 2 {
		t.Fatalf("after one out: %d", len(photos.Items))
	}
	c.expect(c.do("PATCH", "/api/v1/people/"+person.ID, `{"name":"two\nlines"}`), 400)
}

func TestPeopleWithoutTheHelper(t *testing.T) {
	c := newClient(t)
	c.setup()
	var list struct {
		Available bool `json:"available"`
	}
	c.expect(c.do("GET", "/api/v1/people", ""), 200).json(&list)
	if list.Available {
		t.Fatal("no helper, yet available")
	}
}

// The face model is the administrator's choice (K1716): light or ArcFace, nothing else, by no one else.
func TestTheAdministratorChoosesTheFaceModel(t *testing.T) {
	opencv := "4.14.0"
	srv, _ := newServerDeps(t, nil, func(d *api.Deps) {
		d.FacesOn = new(atomic.Bool)
		d.FacesOn.Store(true)
		d.FacesOpenCV = new(atomic.Pointer[string])
		d.FacesOpenCV.Store(&opencv)
	})
	jar, _ := cookiejar.New(nil)
	admin := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	admin.setup()
	var got struct {
		Available bool   `json:"available"`
		OpenCV    string `json:"opencv"`
		Model     string `json:"model"`
		// The choice for this machine's memory (the owner, 2026-12-09).
		Recommended string `json:"recommended"`
		Memory      int64  `json:"memory"`
	}
	admin.expect(admin.do("GET", "/api/v1/admin/faces", ""), 200).json(&got)
	if !got.Available || got.OpenCV != "4.14.0" || got.Model != "light" {
		t.Fatalf("at first: %+v", got)
	}
	if got.Memory != machine.Memory() || got.Recommended != faces.Recommended(got.Memory) {
		t.Fatalf("recommended: %+v", got)
	}
	admin.expect(admin.do("PUT", "/api/v1/admin/faces", `{"model":"arcface"}`), 204)
	admin.expect(admin.do("GET", "/api/v1/admin/faces", ""), 200).json(&got)
	if got.Model != "arcface" {
		t.Fatalf("chosen: %+v", got)
	}
	admin.expect(admin.do("PUT", "/api/v1/admin/faces", `{"model":"big"}`), 400)
	// Off: People answers none, saying so, until it is on again (the owner, 2026-12-09).
	admin.expect(admin.do("PUT", "/api/v1/admin/faces", `{"model":"off"}`), 204)
	var people struct {
		Available, Off bool
		Items          []any
	}
	admin.expect(admin.do("GET", "/api/v1/people", ""), 200).json(&people)
	if people.Available || !people.Off || len(people.Items) != 0 {
		t.Fatalf("off: %+v", people)
	}
	admin.expect(admin.do("PUT", "/api/v1/admin/faces", `{"model":"arcface"}`), 204)
	people.Available, people.Off = false, false
	admin.expect(admin.do("GET", "/api/v1/people", ""), 200).json(&people)
	if !people.Available || people.Off {
		t.Fatalf("on again: %+v", people)
	}
	_, member, _ := admin.addUser("member", "")
	member.expect(member.do("GET", "/api/v1/admin/faces", ""), 403)
	member.expect(member.do("PUT", "/api/v1/admin/faces", `{"model":"light"}`), 403)
	admin.expect(admin.do("GET", "/api/v1/admin/faces", ""), 200).json(&got)
	if got.Model != "arcface" {
		t.Fatalf("changed by a refused request: %+v", got)
	}
}
