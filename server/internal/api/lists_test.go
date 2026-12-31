package api_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/config"
)

// A picture made before is served without its file (ADR 0052), and only to whom the file would be: the check
// is the same, each way a picture is reached. Here the files themselves are gone from the disk, so that what
// is answered comes from the kept picture alone.
func TestKeptPicturesKeepTheirDoors(t *testing.T) {
	var data string
	srv := newServerWith(t, func(c *config.Config) { data = c.DataDir })
	jar, _ := cookiejar.New(nil)
	owner := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := owner.setup()
	_, member, _ := owner.addUser("member", "")
	_, stranger, _ := owner.addUser("stranger", "")
	box := owner.mkdir(root, "Box")
	other := owner.mkdir(root, "Other")
	photo := owner.tusUpload(box.ID, "photo.png", pngBytes(900, 600))
	outside := owner.tusUpload(other.ID, "outside.png", pngBytes(900, 600))
	var album struct {
		ID string `json:"id"`
	}
	owner.expect(owner.do("POST", "/api/v1/albums", fmt.Sprintf(`{"name":"Trip","items":[%q]}`, photo)), 201).json(&album)
	owner.expect(owner.do("POST", "/api/v1/albums/"+album.ID+"/members", `{"username":"member"}`), 204)
	link := owner.link(box.ID, `{"allow_download":true}`)
	looksOnly := owner.link(box.ID, `{"allow_download":false,"allow_upload":true}`)
	anon := owner.anon()

	own, gone := "/api/v1/nodes/%s/thumbnail?size=768", "/api/v1/trash/%s/thumbnail?size=768"
	inAlbum := "/api/v1/albums/" + album.ID + "/items/%s/thumbnail?size=768"
	inLink := pub(link.Token, "/nodes/%s/thumbnail?size=768")
	for _, id := range []string{photo, outside} { // made now
		owner.expect(owner.do("GET", fmt.Sprintf(own, id), ""), 200)
	}
	for _, f := range []string{"Box/photo.png", "Other/outside.png"} {
		matches, _ := filepath.Glob(filepath.Join(data, "files", "*", f))
		if len(matches) != 1 {
			t.Fatalf("%s: %v", f, matches)
		}
		if err := os.Rename(matches[0], filepath.Join(t.TempDir(), "away")); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(c *client, path, id string, want int) {
		t.Helper()
		// The smaller one nobody asked for before: it is made out of the one there is.
		for _, at := range []string{path, strings.Replace(path, "size=768", "size=256", 1)} {
			r := c.do("GET", fmt.Sprintf(at, id), "")
			if r.StatusCode != want {
				t.Errorf("%s: %d, want %d", fmt.Sprintf(at, id), r.StatusCode, want)
			}
			if want != 200 && r.Header.Get("Content-Type") == "image/jpeg" {
				t.Errorf("%s: a picture with %d", at, r.StatusCode)
			}
		}
	}
	ask(owner, own, photo, 200)
	ask(member, inAlbum, photo, 200)
	ask(anon, inLink, photo, 200)

	ask(stranger, own, photo, 404)
	ask(member, own, photo, 404)       // the album is no way to the file itself
	ask(stranger, inAlbum, photo, 404) // not a member
	ask(member, inAlbum, outside, 404) // not in the album
	ask(anon, own, photo, 401)         // not signed in
	ask(anon, inLink, outside, 404)    // not in the link's folder
	ask(owner, gone, photo, 400)       // not in the trash
	if r := anon.do("GET", pub(looksOnly.Token, "/nodes/"+photo+"/thumbnail?size=768"), ""); r.StatusCode == 200 {
		t.Error("a link that gives no files gives a picture")
	}

	// Out of the album, then in the trash by the folder above it, then for good.
	owner.expect(owner.do("DELETE", "/api/v1/albums/"+album.ID+"/items/"+photo, ""), 204)
	ask(member, inAlbum, photo, 404)
	owner.expect(owner.do("POST", "/api/v1/albums/"+album.ID+"/items", fmt.Sprintf(`{"items":[%q]}`, photo)), 200)
	ask(member, inAlbum, photo, 200)
	owner.expect(owner.do("DELETE", "/api/v1/nodes/"+box.ID, "", "If-Match", owner.rev(box.ID)), 204)
	ask(owner, own, photo, 404)
	ask(member, inAlbum, photo, 404)
	ask(anon, inLink, photo, 404)
	ask(owner, gone, photo, 200) // where the trash shows it
	ask(stranger, gone, photo, 404)
	owner.expect(owner.do("DELETE", "/api/v1/trash/"+box.ID, ""), 204)
	ask(owner, gone, photo, 404)
	ask(owner, own, photo, 404)
}

// The server's own lists go over the line as gzip, to those who read it; a person's files never do.
func TestListsGoZipped(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	text := strings.Repeat("the same line again\n", 500)
	id := c.tusUpload(root, "notes.txt", text)
	for i := range 40 {
		c.mkdir(root, fmt.Sprintf("Folder number %02d", i))
	}
	list := "/api/v1/nodes/" + root + "/children"
	plain := c.expect(c.do("GET", list, "", "Accept-Encoding", "identity"), 200)
	if plain.Header.Get("Content-Encoding") != "" || !json.Valid(plain.body) {
		t.Fatalf("not asked for: %v", plain.Header)
	}
	zipped := c.expect(c.do("GET", list, "", "Accept-Encoding", "br;q=1, gzip"), 200)
	if zipped.Header.Get("Content-Encoding") != "gzip" || !strings.Contains(zipped.Header.Get("Vary"), "Accept-Encoding") || len(zipped.body)*4 > len(plain.body) {
		t.Fatalf("%d of %d bytes, %v", len(zipped.body), len(plain.body), zipped.Header)
	}
	gz, err := gzip.NewReader(bytes.NewReader(zipped.body))
	if err != nil {
		t.Fatal(err)
	}
	if back, err := io.ReadAll(gz); err != nil || !bytes.Equal(back, plain.body) {
		t.Fatalf("not the same list: %v", err)
	}
	for path, accept := range map[string]string{
		list:                                  "gzip;q=0",
		"/api/v1/nodes/" + id:                 "gzip", // too small to gain
		"/api/v1/nodes/" + id + "/content":    "gzip",
		"/api/v1/nodes/" + id + "/text":       "gzip",
		"/api/v1/nodes/" + id + "/content?dl": "gzip",
	} {
		if r := c.expect(c.do("GET", path, "", "Accept-Encoding", accept), 200); r.Header.Get("Content-Encoding") != "" {
			t.Errorf("%s with %q came zipped", path, accept)
		}
	}
	part := c.do("GET", "/api/v1/nodes/"+id+"/content", "", "Accept-Encoding", "gzip", "Range", "bytes=4-7")
	if part.StatusCode != 206 || string(part.body) != "same" {
		t.Fatalf("a range: %d %q", part.StatusCode, part.body)
	}
}

// An album comes in parts when asked to, the newest first, and whole for who does not ask (an older app).
func TestAlbumsComeInParts(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	ids := []string{}
	for i := range 5 {
		ids = append(ids, fmt.Sprintf("%q", c.tusUpload(root, fmt.Sprintf("p%d.png", i), pngBytes(4+i, 4))))
	}
	var album struct {
		ID string `json:"id"`
	}
	c.expect(c.do("POST", "/api/v1/albums", fmt.Sprintf(`{"name":"Trip","items":[%s]}`, strings.Join(ids, ","))), 201).json(&album)
	type list struct {
		Items []struct {
			ID    string `json:"id"`
			Mtime int64  `json:"mtime"`
		} `json:"items"`
		More  *bool `json:"more"`
		Total *int  `json:"total"`
	}
	get := func(q string) (l list) {
		c.expect(c.do("GET", "/api/v1/albums/"+album.ID+"/items"+q, ""), 200).json(&l)
		return l
	}
	whole := get("")
	if len(whole.Items) != 5 || whole.More != nil {
		t.Fatalf("whole: %+v", whole)
	}
	seen := []string{}
	for offset, want := range map[int]bool{0: true, 2: true, 4: false} {
		l := get(fmt.Sprintf("?limit=2&offset=%d", offset))
		if l.More == nil || *l.More != want || *l.Total != 5 {
			t.Errorf("from %d: more %v, total %v", offset, l.More, l.Total)
		}
		for i, n := range l.Items {
			if n.ID != whole.Items[offset+i].ID {
				t.Errorf("from %d: another order", offset)
			}
			seen = append(seen, n.ID)
		}
	}
	if len(seen) != 5 {
		t.Errorf("%d of 5", len(seen))
	}
	c.expect(c.do("GET", "/api/v1/albums/"+album.ID+"/items?limit=0", ""), 400)
	c.expect(c.do("GET", "/api/v1/albums/"+album.ID+"/items?limit=2&offset=-1", ""), 400)
}
