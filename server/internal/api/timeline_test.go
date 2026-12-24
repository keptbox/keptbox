package api_test

import (
	"net/http"
	"net/http/cookiejar"
	"testing"
)

type timelineAnswer struct {
	Months []struct {
		Month, Tag string
		Count      int
		Items      []struct {
			ID       string
			Favorite bool
			TakenAt  int64 `json:"taken_at"`
		}
	}
}

func TestTimelineForAPhoneThatKeepsTheList(t *testing.T) {
	srv, d := newServerDrive(t, nil)
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()
	_, bob, _ := c.addUser("bob", "")
	may := c.tusUpload(root, "IMG_20260501_100000.jpg", "a") // taken when its name says
	june := c.tusUpload(root, "IMG_20260601_100000.jpg", "b")
	c.tusUpload(root, "VID_20260601_100000.mp4", "v")
	if _, err := d.IndexPhotos(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.expect(c.do("PUT", "/api/v1/nodes/"+may+"/favorite", ""), 204)
	get := func(who *client, query string) (got timelineAnswer) {
		t.Helper()
		who.expect(who.do("GET", "/api/v1/me/timeline?type=images"+query, ""), 200).json(&got)
		return got
	}
	all := get(c, "")
	if len(all.Months) != 2 || all.Months[0].Month != "2026-06" || all.Months[1].Month != "2026-05" || all.Months[0].Count != 1 || all.Months[0].Tag == "" || all.Months[0].Items != nil {
		t.Fatalf("%+v", all)
	}
	full := get(c, "&month=2026-05&month=2026-06&month=1999-01")
	if len(full.Months) != 2 || full.Months[0].Items[0].ID != june || full.Months[1].Items[0].ID != may || !full.Months[1].Items[0].Favorite || full.Months[1].Items[0].TakenAt == 0 || full.Months[1].Tag != all.Months[1].Tag {
		t.Fatalf("%+v", full)
	}
	if one := get(c, "&month=2026-05"); len(one.Months) != 1 || one.Months[0].Month != "2026-05" {
		t.Fatalf("%+v", one)
	}
	if got := get(bob, ""); len(got.Months) != 0 {
		t.Fatalf("someone else's photos: %+v", got)
	}
	if got := get(bob, "&month=2026-05"); len(got.Months) != 0 {
		t.Fatalf("someone else's photos: %+v", got)
	}
	for _, q := range []string{"", "?type=audio", "?type=x"} {
		c.expect(c.do("GET", "/api/v1/me/timeline"+q, ""), 400)
	}
	var none *http.Response = func() *http.Response { r, _ := http.Get(srv.URL + "/api/v1/me/timeline?type=images"); return r }()
	if none.Body.Close(); none.StatusCode != 401 {
		t.Fatal(none.StatusCode)
	}
}
