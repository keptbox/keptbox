package api_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"
)

func TestEditingAPhotoMakesANewVersionOfIt(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	img := image.NewRGBA(image.Rect(0, 0, 60, 40))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	img.Set(3, 3, color.RGBA{200, 0, 0, 255})
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	id := c.tusUpload(root, "photo.jpg", b.String())
	at := "/api/v1/nodes/" + id
	type file struct {
		ID, Name    string
		Rev, Mtime  int64
		Size        int64
		ContentHash string `json:"content_hash"`
		EditedFrom  *int64 `json:"edited_from"`
	}
	var before, turned file
	c.expect(c.do("GET", at, ""), 200).json(&before)
	match := fmt.Sprintf(`"%d"`, before.Rev)
	size := func() image.Point {
		t.Helper()
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(c.expect(c.do("GET", at+"/content", ""), 200).body))
		if err != nil {
			t.Fatal(err)
		}
		return image.Pt(cfg.Width, cfg.Height)
	}

	c.expect(c.do("POST", at+"/edit", `{"turns":1}`), 428)
	c.expect(c.do("POST", at+"/edit", `{}`, "If-Match", match), 400)
	c.expect(c.do("POST", at+"/edit", `{"crop":{"x":0.5,"y":0,"w":0.9,"h":1}}`, "If-Match", match), 400)
	c.expect(c.do("POST", at+"/edit", `{"turns":1}`, "If-Match", match), 200).json(&turned)
	if turned.ID != id || turned.Name != "photo.jpg" || turned.Rev == before.Rev || turned.Mtime != before.Mtime {
		t.Fatalf("before %+v, after %+v", before, turned)
	}
	from := func(want int64) {
		t.Helper()
		var now file
		c.expect(c.do("GET", at, ""), 200).json(&now)
		if got := now.EditedFrom; want == 0 && got != nil || want != 0 && (got == nil || *got != want) {
			t.Fatalf("edited from %v, not %d", got, want)
		}
	}
	from(before.Size)
	if turned.EditedFrom == nil || *turned.EditedFrom != before.Size {
		t.Fatal("the answer to the edit does not say so")
	}
	// Whoever still looks at the one before is told, and nothing is made of it.
	c.expect(c.do("POST", at+"/edit", `{"turns":1}`, "If-Match", match), 412)

	c.expect(c.do("POST", at+"/edit", `{"turns":0,"crop":{"x":0,"y":0,"w":0.5,"h":0.5}}`, "If-Match", fmt.Sprintf(`"%d"`, turned.Rev)), 200)
	from(before.Size) // as it came, not as it was before this one
	if got := size(); got != image.Pt(20, 30) {
		t.Fatalf("a quarter of it, turned: %v", got)
	}
	// The photo as it was is among the versions, and comes back whole.
	var v struct {
		Items []struct {
			ID   string
			Size int64
		}
	}
	c.expect(c.do("GET", at+"/versions", ""), 200).json(&v)
	if len(v.Items) != 2 {
		t.Fatalf("versions %+v", v.Items)
	}
	found := false
	for _, x := range v.Items {
		found = found || string(c.expect(c.do("GET", at+"/versions/"+x.ID+"/content", ""), 200).body) == b.String()
	}
	if !found {
		t.Fatal("the original is not among the versions")
	}
	// Each of them has its own small picture, to choose by: turned once on top, lying as it came below.
	for i, want := range []image.Point{{40, 60}, {60, 40}} {
		r := c.expect(c.do("GET", at+"/versions/"+v.Items[i].ID+"/thumbnail?size=256", ""), 200)
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(r.body))
		if err != nil || image.Pt(cfg.Width, cfg.Height) != want {
			t.Fatalf("version %d: %v, %v", i, cfg, err)
		}
	}
	c.expect(c.do("GET", at+"/versions/none/thumbnail", ""), 404)
	_, stranger, _ := c.addUser("stranger", "")
	stranger.expect(stranger.do("GET", at+"/versions/"+v.Items[0].ID+"/thumbnail", ""), 404)

	// Taken back, it is where it was in the timeline: not at today.
	var now, back file
	c.expect(c.do("GET", at, ""), 200).json(&now)
	c.expect(c.do("POST", at+"/versions/"+v.Items[0].ID+"/restore", "", "If-Match", fmt.Sprintf(`"%d"`, now.Rev)), 200).json(&back)
	if back.Mtime != before.Mtime {
		t.Fatalf("taken back, its date went from %d to %d", before.Mtime, back.Mtime)
	}

	from(before.Size) // the turned one
	c.expect(c.do("POST", at+"/versions/"+v.Items[1].ID+"/restore", "", "If-Match", fmt.Sprintf(`"%d"`, back.Rev)), 200).json(&back)
	from(0)
	// Other content in its place is another photo.
	c.expect(c.do("POST", at+"/edit", `{"turns":1}`, "If-Match", fmt.Sprintf(`"%d"`, back.Rev)), 200).json(&back)
	from(before.Size)
	c.tusUploadReplace(root, "photo.jpg", b.String()+"other")
	c.expect(c.do("GET", at, ""), 200).json(&back)
	from(0)

	text := c.tusUpload(root, "note.jpg", "not a picture")
	c.expect(c.do("POST", "/api/v1/nodes/"+text+"/edit", `{"turns":1}`, "If-Match", `"1"`), 415)
	c.expect(c.do("POST", "/api/v1/nodes/"+root+"/edit", `{"turns":1}`, "If-Match", `"1"`), 400)
	var list struct{ Items []file }
	c.expect(c.do("GET", "/api/v1/nodes/"+root+"/children", ""), 200).json(&list)
	if len(list.Items) != 2 {
		t.Fatalf("something was left behind: %+v", list.Items)
	}
	a := c.anon()
	a.expect(a.do("POST", at+"/edit", `{"turns":1}`, "If-Match", `"3"`), 401)
	if strings.Contains(string(c.expect(c.do("GET", at, ""), 200).body), "upload") {
		t.Fatal("unexpected")
	}
}
