package api_test

import (
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func TestPhotosToCleanUp(t *testing.T) {
	srv, d := newServerDrive(t, nil)
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()
	_, bob, _ := c.addUser("bob", "")
	ids := map[string]string{}
	add := func(name string) { ids[name] = c.tusUpload(root, name, "not a real picture: "+name) } // taken when its name says
	add("IMG_20260501_100000.jpg")
	add("IMG_20260501_100001.jpg")
	add("IMG_20260502_100000.jpg")
	add("Screenshot_1.jpg")
	looks := map[string]*drive.PhotoLook{"IMG_20260501_100000.jpg": {Hash: 1, Sharp: 600}, "IMG_20260501_100001.jpg": {Hash: 1, Sharp: 900}, "IMG_20260502_100000.jpg": {Hash: 1 << 40, Sharp: 50}, "Screenshot_1.jpg": nil}
	if _, err := d.IndexPhotos(t.Context()); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); len(looks) > 0 && time.Now().Before(deadline); {
		nodes, err := d.PhotosToPrepare(t.Context(), 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range nodes {
			if err := d.MarkPrepared(t.Context(), n, nil); err != nil {
				t.Fatal(err)
			}
			if err := d.SaveLooks(t.Context(), []drive.Node{n}, []*drive.PhotoLook{looks[n.Name]}); err != nil {
				t.Fatal(err)
			}
			delete(looks, n.Name)
		}
	}
	type totals struct{ Similar, Blurred, Screenshots struct{ Count int } }
	var got totals
	c.expect(c.do("GET", "/api/v1/me/clean-photos", ""), 200).json(&got)
	if got.Similar.Count != 1 || got.Blurred.Count != 1 || got.Screenshots.Count != 1 {
		t.Fatalf("%+v", got)
	}
	var similar struct {
		Groups []struct {
			Best  string
			Items []struct{ ID string }
		}
		Total int
		More  bool
	}
	c.expect(c.do("GET", "/api/v1/me/clean-photos?kind=similar", ""), 200).json(&similar)
	if len(similar.Groups) != 1 || similar.Groups[0].Best != ids["IMG_20260501_100001.jpg"] || len(similar.Groups[0].Items) != 2 || similar.Groups[0].Items[0].ID != ids["IMG_20260501_100000.jpg"] || similar.More {
		t.Fatalf("%+v", similar)
	}
	var list struct {
		Items []struct{ ID string }
		More  bool
	}
	c.expect(c.do("GET", "/api/v1/me/clean-photos?kind=blurred&offset=5", ""), 200).json(&list)
	if len(list.Items) != 0 || list.More {
		t.Fatalf("past the end: %+v", list)
	}

	// Somebody else sees nothing of it, and cannot say that it stays.
	var others totals
	bob.expect(bob.do("GET", "/api/v1/me/clean-photos", ""), 200).json(&others)
	if others != (totals{}) {
		t.Fatalf("%+v", others)
	}
	keep := fmt.Sprintf(`{"ids":[%q]}`, ids["IMG_20260502_100000.jpg"])
	var kept struct{ Kept int }
	bob.expect(bob.do("POST", "/api/v1/me/clean-photos/keep", keep), 200).json(&kept)
	if kept.Kept != 0 {
		t.Fatal("somebody else kept it")
	}
	c.expect(c.do("POST", "/api/v1/me/clean-photos/keep", keep), 200).json(&kept)
	c.expect(c.do("GET", "/api/v1/me/clean-photos?kind=blurred", ""), 200).json(&list)
	if kept.Kept != 1 || len(list.Items) != 0 {
		t.Fatalf("%+v %+v", kept, list)
	}

	for _, bad := range []string{"?kind=all", "?kind=similar&limit=501", "?kind=similar&offset=-1", "?kind=blurred&limit=x"} {
		c.expect(c.do("GET", "/api/v1/me/clean-photos"+bad, ""), 400)
	}
	c.expect(c.do("POST", "/api/v1/me/clean-photos/keep", `{"ids":[]}`), 400)
	c.expect(c.do("POST", "/api/v1/me/clean-photos/keep", `{"ids":["`+strings.Repeat(`x","`, 1000)+`x"]}`), 400)
}
