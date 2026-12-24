package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"slices"
	"testing"
)

// Albums of songs (ADR 0094): one's own choice of songs, in one's own order, apart from the albums of photos, whose
// apps from before must not meet them.
func TestMusicAlbums(t *testing.T) {
	srv, d := newServerDrive(t, nil)
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()
	_, member, _ := c.addUser("member", "")
	folder := c.mkdir(root, "Kaset")
	raw, err := os.ReadFile("../tags/testdata/v24.mp3")
	if err != nil {
		t.Fatal(err)
	}
	b, a, z := c.tusUpload(folder.ID, "b.mp3", "ID3 b"), c.tusUpload(folder.ID, "a.mp3", string(raw)), c.tusUpload(folder.ID, "z.mp3", "ID3 z")
	photo := c.tusUpload(folder.ID, "beach.jpg", "a photo")
	if _, err := d.IndexSongs(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Left out of Music: chosen by hand, it is in the album all the same. Nor do the folders of Photos matter.
	c.expect(c.do("PUT", "/api/v1/me/excluded/audio", fmt.Sprintf(`{"folders":[%q]}`, folder.ID)), 200)
	c.expect(c.do("PUT", "/api/v1/me/excluded/media", fmt.Sprintf(`{"folders":[%q]}`, folder.ID)), 200)

	type album struct {
		ID, Name, Kind string
		Count          int
		CoverID        *string `json:"cover_id"`
		Covers         []string
	}
	var made album
	c.expect(c.do("POST", "/api/v1/albums", fmt.Sprintf(`{"name":"For the road","kind":"music","items":[%q,%q,%q]}`, z, a, photo)), 201).json(&made)
	if made.Kind != "music" || made.Count != 2 {
		t.Fatalf("made: %+v (a photo does not go in)", made)
	}
	if made.CoverID == nil || *made.CoverID != a || !slices.Equal(made.Covers, []string{a}) {
		t.Fatalf("its picture is that of the song that has one: %+v", made)
	}
	var res struct{ Added, Skipped int }
	c.expect(c.do("POST", "/api/v1/albums/"+made.ID+"/items", fmt.Sprintf(`{"items":[%q,%q]}`, b, a)), 200).json(&res)
	if res.Added != 1 {
		t.Fatalf("one was in already: %+v", res)
	}
	type item struct {
		ID, Name string
		Song     *struct{ Title, Folder string }
	}
	items := func(who *client) (names []string, all []item) {
		t.Helper()
		var page struct{ Items []item }
		who.expect(who.do("GET", "/api/v1/albums/"+made.ID+"/items", ""), 200).json(&page)
		for _, it := range page.Items {
			names = append(names, it.Name)
		}
		return names, page.Items
	}
	names, all := items(c)
	if want := []string{"z.mp3", "a.mp3", "b.mp3"}; !slices.Equal(names, want) {
		t.Fatalf("in the order they were put in: %v", names)
	}
	if all[1].Song == nil || all[1].Song.Title == "" || all[1].Song.Folder != "Kaset" {
		t.Fatalf("what the song says: %+v", all[1].Song)
	}

	list := func(who *client, query string) (names []string) {
		t.Helper()
		var page struct{ Items []album }
		if err := json.Unmarshal(who.expect(who.do("GET", "/api/v1/albums"+query, ""), 200).body, &page); err != nil {
			t.Fatal(err)
		}
		for _, x := range page.Items {
			names = append(names, x.Name)
		}
		return names
	}
	c.expect(c.do("POST", "/api/v1/albums", fmt.Sprintf(`{"name":"Holiday","items":[%q,%q]}`, photo, a)), 201).json(&album{})
	if got := list(c, ""); !slices.Equal(got, []string{"Holiday"}) {
		t.Fatalf("the albums of photos: %v", got)
	}
	if got := list(c, "?kind=music"); !slices.Equal(got, []string{"For the road"}) {
		t.Fatalf("the albums of songs: %v", got)
	}
	c.expect(c.do("GET", "/api/v1/albums?kind=films", ""), 400)
	c.expect(c.do("POST", "/api/v1/albums", `{"name":"x","kind":"films"}`), 400)

	// Arranged by its owner; one that is not named keeps its place after them, and a stranger's word does nothing.
	c.expect(c.do("PUT", "/api/v1/albums/"+made.ID+"/order", fmt.Sprintf(`{"items":[%q,%q,"nonsense",%q]}`, b, a, photo)), 204)
	if names, _ := items(c); !slices.Equal(names, []string{"b.mp3", "a.mp3", "z.mp3"}) {
		t.Fatalf("arranged: %v", names)
	}
	member.expect(member.do("PUT", "/api/v1/albums/"+made.ID+"/order", fmt.Sprintf(`{"items":[%q]}`, z)), 404)

	// Shared: it plays for the other, who is not told which folder the song lies in, and does not arrange it.
	c.expect(c.do("POST", "/api/v1/albums/"+made.ID+"/members", `{"username":"member"}`), 204)
	member.expect(member.do("PUT", "/api/v1/albums/"+made.ID+"/order", fmt.Sprintf(`{"items":[%q]}`, z)), 403)
	if got := list(member, ""); len(got) != 0 {
		t.Fatalf("an app that knows only photos: %v", got)
	}
	names, all = items(member)
	if len(names) != 3 || all[1].Song == nil || all[1].Song.Folder != "" {
		t.Fatalf("to the member: %v %+v", names, all[1].Song)
	}
	if got := string(member.expect(member.do("GET", "/api/v1/albums/"+made.ID+"/items/"+b+"/content", ""), 200).body); got != "ID3 b" {
		t.Fatalf("content: %q", got)
	}
	member.expect(member.do("GET", "/api/v1/nodes/"+b+"/content", ""), 404)
}
