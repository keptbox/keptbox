package api_test

import (
	"bytes"
	"encoding/json"
	"image/jpeg"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"testing"
)

type songOf struct {
	Name string
	Song *struct {
		Title, Artist, Album, Folder string
		AlbumArtist                  string `json:"album_artist"`
		Track, Disc, Year            int
		Cover                        bool
		DurationMs                   int64 `json:"duration_ms"`
	}
}

// The music pages (ADR 0077): a list of songs says of each what the file says, the picture in the file is its
// picture everywhere, and it follows the file.
func TestSongsSayWhoPlaysThem(t *testing.T) {
	srv, d := newServerDrive(t, nil)
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()
	folder := c.mkdir(root, "Kaset")
	read := func(name string) string {
		b, err := os.ReadFile("../tags/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	tagged := c.tusUpload(folder.ID, "01.mp3", read("v24.mp3"))
	bare := c.tusUpload(root, "kayit.wav", "RIFF of no use")
	songs := func() map[string]songOf {
		var page struct{ Items []songOf }
		if err := json.Unmarshal(c.expect(c.do("GET", "/api/v1/files?type=audio&sort=name", ""), 200).body, &page); err != nil {
			t.Fatal(err)
		}
		out := map[string]songOf{}
		for _, x := range page.Items {
			out[x.Name] = x
		}
		return out
	}
	if got := songs()["01.mp3"]; got.Song != nil {
		t.Fatalf("known before it was read: %+v", got.Song)
	}
	index := func(want int) {
		t.Helper()
		if n, err := d.IndexSongs(t.Context()); err != nil || n != want {
			t.Fatalf("read %d, %v", n, err)
		}
	}
	index(2)
	index(0) // once each
	s := songs()["01.mp3"].Song
	if s == nil || s.Title != "Yaz Akşamı" || s.Artist != "Deniz Kaya" || s.Album != "Kıyı" || s.AlbumArtist != "Çeşitli" || s.Track != 3 || s.Disc != 2 || s.Year != 2024 || !s.Cover || s.Folder != "Kaset" {
		t.Fatalf("%+v", s)
	}
	if s.DurationMs < 290 || s.DurationMs > 370 {
		t.Fatalf("it plays 0.3 seconds, not %d ms", s.DurationMs)
	}
	if s := songs()["kayit.wav"].Song; s == nil || s.Title != "" || s.Cover || s.DurationMs != 0 {
		t.Fatalf("one that says nothing: %+v", s)
	}
	// Wherever the file is listed; the folder it lies in, which one with a shared file may not know, only in the list of all.
	c.expect(c.do("PUT", "/api/v1/nodes/"+tagged+"/favorite", ""), 204)
	for _, list := range []string{"/api/v1/nodes/" + folder.ID + "/children", "/api/v1/me/favorites", "/api/v1/search?q=01"} {
		var page struct{ Items []songOf }
		if err := json.Unmarshal(c.expect(c.do("GET", list, ""), 200).body, &page); err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 1 || page.Items[0].Song == nil || page.Items[0].Song.Title != "Yaz Akşamı" || page.Items[0].Song.Folder != "" {
			t.Fatalf("%s: %+v", list, page.Items)
		}
	}
	pic := c.expect(c.do("GET", "/api/v1/nodes/"+tagged+"/thumbnail?size=256", ""), 200)
	if _, err := jpeg.Decode(bytes.NewReader(pic.body)); err != nil {
		t.Fatalf("its picture: %v", err)
	}
	if r := c.do("GET", "/api/v1/nodes/"+bare+"/thumbnail?size=256", ""); r.StatusCode < 400 {
		t.Fatal("a picture of a song that has none")
	}
	// Other content under the same name: read again.
	c.tusUploadReplace(folder.ID, "01.mp3", strings.Replace(read("v24.mp3"), "Deniz", "Selin", 1))
	if s := songs()["01.mp3"].Song; s != nil {
		t.Fatalf("still said of what it was: %+v", s)
	}
	index(1)
	if s := songs()["01.mp3"].Song; s == nil || s.Artist != "Selin Kaya" {
		t.Fatalf("%+v", s)
	}
}
