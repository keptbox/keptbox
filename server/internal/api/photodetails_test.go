package api_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"testing"
)

// tinyJPEG is a JPEG of w × h whose EXIF names its camera.
func tinyJPEG(camera string, w, h uint16) string {
	var tiff bytes.Buffer
	le := binary.LittleEndian
	tiff.WriteString("II")
	binary.Write(&tiff, le, uint16(42))
	binary.Write(&tiff, le, uint32(8))
	binary.Write(&tiff, le, uint16(1))
	binary.Write(&tiff, le, uint16(0x010f))
	binary.Write(&tiff, le, uint16(2))
	binary.Write(&tiff, le, uint32(len(camera)+1))
	binary.Write(&tiff, le, uint32(8+2+12+4))
	binary.Write(&tiff, le, uint32(0))
	tiff.WriteString(camera + "\x00")
	var b bytes.Buffer
	b.Write([]byte{0xff, 0xd8})
	seg := func(kind byte, body []byte) {
		b.Write([]byte{0xff, kind})
		binary.Write(&b, binary.BigEndian, uint16(len(body)+2))
		b.Write(body)
	}
	seg(0xe1, append([]byte("Exif\x00\x00"), tiff.Bytes()...))
	frame := []byte{8, 0, 0, 0, 0, 1, 1, 0x11, 0}
	binary.BigEndian.PutUint16(frame[1:], h)
	binary.BigEndian.PutUint16(frame[3:], w)
	seg(0xc0, frame)
	seg(0xda, []byte{1, 1, 0, 0, 0x3f, 0})
	b.Write([]byte{0, 0xff, 0xd9})
	return b.String()
}

type detailsJSON struct {
	Make   string `json:"make"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// A photo's details open to exactly those who may open the photo, through the same routes.
func TestPhotoDetailsFollowAccess(t *testing.T) {
	e := newAlbum(t)
	o, m, s := e.owner, e.member, e.stranger
	pics := rootOf(o)
	photo := o.tusUpload(pics, "camera.jpg", tinyJPEG("KeptCam", 1200, 800))
	o.expect(o.do("POST", "/api/v1/albums/"+e.album+"/items", fmt.Sprintf(`{"items":[%q]}`, photo)), 200)

	var d detailsJSON
	o.expect(o.do("GET", "/api/v1/nodes/"+photo+"/details", ""), 200).json(&d)
	if d.Make != "KeptCam" || d.Width != 1200 || d.Height != 800 {
		t.Fatalf("details: %+v", d)
	}
	a := "/api/v1/albums/" + e.album + "/items/"
	d = detailsJSON{}
	m.expect(m.do("GET", a+photo+"/details", ""), 200).json(&d)
	if d.Make != "KeptCam" {
		t.Fatalf("through the album: %+v", d)
	}
	m.expect(m.do("GET", "/api/v1/nodes/"+photo+"/details", ""), 404) // the album, not the file's own route
	m.expect(m.do("GET", a+e.private+"/details", ""), 404)
	s.expect(s.do("GET", "/api/v1/nodes/"+photo+"/details", ""), 404)
	s.expect(s.do("GET", a+photo+"/details", ""), 404)
	o.expect(o.do("GET", "/api/v1/nodes/nonsense/details", ""), 404)
	// What is not a picture says nothing, and is no error.
	if got := string(o.expect(o.do("GET", "/api/v1/nodes/"+e.doc+"/details", ""), 200).body); got != "{}\n" && got != "{}" {
		t.Fatalf("a document's details: %q", got)
	}
	// Out in the trash, gone from here too.
	o.trash(photo)
	o.expect(o.do("GET", "/api/v1/nodes/"+photo+"/details", ""), 404)
	m.expect(m.do("GET", a+photo+"/details", ""), 404)
}

// How a song is written down stands on the page of the one that plays (issue #4), also for who has it through an album.
func TestASongSaysHowItIsWritten(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	_, member, _ := c.addUser("member", "")
	raw, err := os.ReadFile("../tags/testdata/fine.flac")
	if err != nil {
		t.Fatal(err)
	}
	song := c.tusUpload(root, "fine.flac", string(raw))
	false1 := c.tusUpload(root, "letter.mp3", "Dear all, this is no song.")
	var made struct{ ID string }
	c.expect(c.do("POST", "/api/v1/albums", fmt.Sprintf(`{"name":"Road","kind":"music","items":[%q]}`, song)), 201).json(&made)
	c.expect(c.do("POST", "/api/v1/albums/"+made.ID+"/members", `{"username":"member"}`), 204)
	const want = `{"sound":{"format":"FLAC","sample_rate":96000,"bits":24}}`
	for who, body := range map[string][]byte{
		"the owner":              c.expect(c.do("GET", "/api/v1/nodes/"+song+"/details", ""), 200).body,
		"a member, by the album": member.expect(member.do("GET", "/api/v1/albums/"+made.ID+"/items/"+song+"/details", ""), 200).body,
	} {
		if got := strings.TrimSpace(string(body)); got != want {
			t.Errorf("%s: %s", who, got)
		}
	}
	if got := strings.TrimSpace(string(c.expect(c.do("GET", "/api/v1/nodes/"+false1+"/details", ""), 200).body)); got != "{}" {
		t.Errorf("a letter called a song: %s", got)
	}
	member.expect(member.do("GET", "/api/v1/nodes/"+song+"/details", ""), 404)
}

// An album shows up to four of its items, the chosen cover first; an empty one none, as a list.
func TestAlbumCovers(t *testing.T) {
	o := newClient(t)
	root := o.setup()
	var ids []string
	for i := range 6 {
		ids = append(ids, o.tusUpload(root, fmt.Sprintf("p%d.jpg", i), tinyJPEG("C", 10, 10)))
	}
	items := fmt.Sprintf(`[%q,%q,%q,%q,%q,%q]`, ids[0], ids[1], ids[2], ids[3], ids[4], ids[5])
	var a struct {
		ID      string   `json:"id"`
		CoverID *string  `json:"cover_id"`
		Covers  []string `json:"covers"`
	}
	o.expect(o.do("POST", "/api/v1/albums", `{"name":"Many","items":`+items+`}`), 201).json(&a)
	if len(a.Covers) != 4 || a.CoverID == nil || a.Covers[0] != *a.CoverID {
		t.Fatalf("covers: %+v", a)
	}
	o.expect(o.do("PATCH", "/api/v1/albums/"+a.ID, fmt.Sprintf(`{"cover_id":%q}`, ids[2])), 200).json(&a)
	seen := map[string]bool{}
	for _, id := range a.Covers {
		seen[id] = true
	}
	if len(a.Covers) != 4 || a.Covers[0] != ids[2] || len(seen) != 4 {
		t.Fatalf("with a chosen cover: %+v", a.Covers)
	}
	var two struct {
		Covers []string `json:"covers"`
	}
	o.expect(o.do("POST", "/api/v1/albums", fmt.Sprintf(`{"name":"Two","items":[%q,%q]}`, ids[0], ids[1])), 201).json(&two)
	if len(two.Covers) != 2 {
		t.Fatalf("two items: %+v", two.Covers)
	}
	body := string(o.expect(o.do("POST", "/api/v1/albums", `{"name":"Empty"}`), 201).body)
	if !bytes.Contains([]byte(body), []byte(`"covers":[]`)) {
		t.Fatalf("an empty album: %s", body)
	}
}
