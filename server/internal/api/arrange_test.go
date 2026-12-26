package api_test

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func (c *client) photo(parent, name, album, content string, taken time.Time) string {
	c.t.Helper()
	kv := []string{"filename", name, "parent_id", parent, "mtime", fmt.Sprint(taken.UnixMilli())}
	if album != "" {
		kv = append(kv, "album", album)
	}
	r := c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", fmt.Sprint(len(content)), "Upload-Metadata", meta(kv...)), 201)
	r = c.expect(c.do("PATCH", r.Header.Get("Location"), content, "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"), 204)
	return r.Header.Get("Kept-Node-Id")
}

// The phone's photos lie together by year, and are put into folders of their albums: what the upload said of each is known.
func TestPhotosArePutInOrder(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	photos := c.mkdir(root, "Photos")
	year := c.mkdir(photos.ID, "2026")
	day := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	c.photo(year.ID, "a.jpg", "Camera", "a", day)
	c.photo(year.ID, "b.jpg", "WhatsApp Images", "b", day)
	c.photo(year.ID, "c.jpg", "", "c", day) // from before it was said
	in := fmt.Sprintf(`"from":[{"id":%q,"into":%q}],"albums":["Camera","WhatsApp Images"],"album":true,"date":"yyyy/MM","offset":180`, year.ID, photos.ID)
	var plan drive.ArrangePlan
	c.expect(c.do("POST", "/api/v1/photos/arrange", `{"plan":true,`+in+`}`), 200).json(&plan)
	if len(plan.Folders) != 1 || plan.Folders[0].Files != 2 || plan.Folders[0].Unknown != 1 || len(plan.Examples) != 1 || plan.Examples[0].To != "Camera/2026/12/a.jpg" {
		t.Fatalf("planned %+v", plan)
	}
	if got := c.namesIn(year.ID); len(got) != 3 {
		t.Fatalf("asking changed something: %v", got)
	}
	goOn := held(t)
	var asked workAnswer
	c.expect(c.do("POST", "/api/v1/photos/arrange", `{"background":true,`+in+`}`), 202).json(&asked)
	if w := asked.Work; w.Kind != "arrange" || w.State != "running" || w.Folder != "Photos" {
		t.Fatalf("asked: %+v", w)
	}
	goOn()
	if end := c.over(asked.Work.ID); end.Work.State != "done" || end.Work.Went != 2 || end.Work.Refused != 0 || len(end.Moved) != 0 {
		t.Fatalf("over: %+v", end)
	}
	if got := strings.Join(append(c.namesIn(photos.ID), c.namesIn(year.ID)...), " "); got != "2026 Camera WhatsApp Images c.jpg" {
		t.Fatalf("now: %s", got)
	}
}

func TestPuttingPhotosInOrderIsOnesOwnAlone(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	mine := c.mkdir(root, "Mine")
	c.photo(mine.ID, "a.jpg", "Camera", "a", time.Now())
	_, bob, bobs := c.addUser("bob", "")
	theirs := bob.mkdir(bobs, "Theirs")
	for name, x := range map[string]struct {
		body string
		want int
	}{
		"nothing named":           {`{"from":[]}`, 400},
		"no way to name a folder": {fmt.Sprintf(`{"from":[{"id":%q,"into":%q}],"date":"yyyy/../.."}`, theirs.ID, bobs), 400},
		"no clock":                {fmt.Sprintf(`{"from":[{"id":%q,"into":%q}],"offset":100000}`, theirs.ID, bobs), 400},
		"an album out of it":      {fmt.Sprintf(`{"from":[{"id":%q,"into":%q,"album":"../x"}],"album":true}`, theirs.ID, bobs), 400},
		"from another's folder":   {fmt.Sprintf(`{"from":[{"id":%q,"into":%q}]}`, mine.ID, bobs), 404},
		"into another's folder":   {fmt.Sprintf(`{"from":[{"id":%q,"into":%q}]}`, theirs.ID, mine.ID), 404},
	} {
		for _, plan := range []string{"", `"plan":true,`} {
			if r := bob.do("POST", "/api/v1/photos/arrange", "{"+plan+x.body[1:]); r.StatusCode != x.want {
				t.Errorf("%s, %q: %d %s", name, plan, r.StatusCode, r.body)
			}
		}
	}
	if r := c.anon().do("POST", "/api/v1/photos/arrange", `{"from":[]}`); r.StatusCode != 401 {
		t.Errorf("not signed in: %d", r.StatusCode)
	}
	if got := c.namesIn(mine.ID); len(got) != 1 || got[0] != "a.jpg" {
		t.Fatalf("it is not where it was: %v", got)
	}
	// An album's name goes into a folder's name later.
	bad := "filename " + base64.StdEncoding.EncodeToString([]byte("x.jpg")) + ",parent_id " + base64.StdEncoding.EncodeToString([]byte(root)) + ",album " + base64.StdEncoding.EncodeToString([]byte("../x"))
	c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "1", "Upload-Metadata", bad), 400)
}

// What was on the server before the phone came to send it: the phone says which album it is of, and only of one's own.
func TestAPhoneSaysWhichAlbumPhotosAreOf(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	photos := c.mkdir(root, "Photos")
	id := c.photo(photos.ID, "a.jpg", "", "a", time.Now())
	_, bob, _ := c.addUser("bob", "")
	say := func(c *client, body string, want int) (noted int) {
		var got struct {
			Noted int `json:"noted"`
		}
		if r := c.expect(c.do("POST", "/api/v1/photos/phone-albums", body), want); want == 200 {
			r.json(&got)
		}
		return got.Noted
	}
	body := fmt.Sprintf(`{"albums":{"Camera":[%q]}}`, id)
	say(c.anon(), body, 401)
	say(c, `{"albums":{"a/b":[]}}`, 400)
	say(c, `{"albums":{"Camera":[`+strings.Repeat(`"x",`, drive.MaxPhoneAlbums)+`"x"]}}`, 400)
	if n := say(bob, body, 200); n != 0 {
		t.Fatalf("bob said it of %d", n)
	}
	if n := say(c, body, 200); n != 1 {
		t.Fatalf("said of %d", n)
	}
	c.expect(c.do("POST", "/api/v1/photos/arrange", fmt.Sprintf(`{"from":[{"id":%q,"into":%q}],"album":true}`, photos.ID, photos.ID)), 200)
	if got := c.namesIn(photos.ID); len(got) != 1 || got[0] != "Camera" {
		t.Fatalf("now: %v", got)
	}
}
