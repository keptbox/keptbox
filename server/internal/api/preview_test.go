package api_test

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/preview"
)

func pngBytes(w, h int) string {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 99, 255})
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.String()
}

func zipString(files map[string]string) string {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, c := range files {
		f, _ := w.Create(name)
		f.Write([]byte(c))
	}
	w.Close()
	return b.String()
}

func TestThumbnail(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "photo.png", pngBytes(800, 400))

	r := c.expect(c.do("GET", "/api/v1/nodes/"+id+"/thumbnail", ""), 200)
	if r.Header.Get("Content-Type") != "image/jpeg" || r.Header.Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("headers: %v", r.Header)
	}
	img, err := jpeg.Decode(bytes.NewReader(r.body))
	if err != nil || img.Bounds().Dx() != 256 || img.Bounds().Dy() != 128 {
		t.Fatalf("thumbnail: %v %v", err, img)
	}
	big := c.expect(c.do("GET", "/api/v1/nodes/"+id+"/thumbnail?size=1024", ""), 200)
	if im, _ := jpeg.Decode(bytes.NewReader(big.body)); im.Bounds().Dx() != 800 {
		t.Fatal("large size should not upscale past the original")
	}

	// A versioned URL can be cached for ever; a stale version cannot.
	var n node
	c.expect(c.do("GET", "/api/v1/nodes/"+id, ""), 200).json(&n)
	v := c.do("GET", fmt.Sprintf("/api/v1/nodes/%s/thumbnail?v=%d", id, n.Rev), "")
	if !strings.Contains(v.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("versioned URL: %q", v.Header.Get("Cache-Control"))
	}
	old := c.do("GET", "/api/v1/nodes/"+id+"/thumbnail?v=999", "")
	if strings.Contains(old.Header.Get("Cache-Control"), "immutable") {
		t.Fatal("wrong version must not be cached for ever")
	}

	// Conditional requests are answered without sending the image again.
	etag := r.Header.Get("ETag")
	c.expect(c.do("GET", "/api/v1/nodes/"+id+"/thumbnail", "", "If-None-Match", etag), 304)

	c.expect(c.do("GET", "/api/v1/nodes/"+id+"/thumbnail?size=77", ""), 400)
}

func TestThumbnailOfNonImageAndBomb(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	txt := c.tusUpload(root, "notes.txt", "plain text")
	c.expect(c.do("GET", "/api/v1/nodes/"+txt+"/thumbnail", ""), 415)

	var e struct{ Error struct{ Code string } }
	c.do("GET", "/api/v1/nodes/"+txt+"/thumbnail", "").json(&e)
	if e.Error.Code != "no_preview" {
		t.Fatalf("code %q", e.Error.Code)
	}

	// A valid PNG header that claims 60000×60000 pixels: refused for its size, not for being broken.
	bomb := c.tusUpload(root, "bomb.png", bombPNG(60000, 60000))
	r := c.expect(c.do("GET", "/api/v1/nodes/"+bomb+"/thumbnail", ""), 413)
	var be struct{ Error struct{ Code string } }
	r.json(&be)
	if be.Error.Code != "too_large_to_preview" {
		t.Fatalf("code %q", be.Error.Code)
	}
}

// Refused already, it is not handed on to the program for films because its name says it is one.
func TestATooLargePictureNamedAFilmIsNotGivenToFFmpeg(t *testing.T) {
	dir := t.TempDir()
	started, program := filepath.Join(dir, "started"), filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(program, []byte("#!/bin/sh\ntouch '"+started+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	made := preview.New(filepath.Join(dir, "thumbs"), 2, slog.New(slog.DiscardHandler))
	made.UseHelpers(program, "", "")
	srv, _ := newServerDeps(t, nil, func(d *api.Deps) { d.Preview = made })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	id := c.tusUpload(c.setup(), "bomb.mp4", bombPNG(60000, 60000))
	c.expect(c.do("GET", "/api/v1/nodes/"+id+"/thumbnail", ""), 413)
	if _, err := os.Stat(started); err == nil {
		t.Error("the program was started for it")
	}
}

func bombPNG(w, h uint32) string {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 2
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	binary.Write(&b, binary.BigEndian, uint32(13))
	chunk := append([]byte("IHDR"), ihdr...)
	b.Write(chunk)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.String()
}

// A vault item is never offered for editing, in its folder or moved out of it: an editor would write plain text
// over sealed bytes (review rev-editor2 finding 3, 2026-12-20). Text is still shown, as it was.
func TestTextInTheVaultIsNotOfferedForEditing(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	folder := c.mkdir(root, "KeptBox Vault").ID
	inside := c.tusUpload(folder, "plain.txt", "plain text in the vault's folder")
	item := c.tusUpload(folder, "item.kbv", "bytes that happen to be text")
	plain := c.tusUpload(root, "notes.txt", "an ordinary note")
	c.expect(c.do("PUT", "/api/v1/me/vault", `{"header":"one","revision":0}`), 200)
	c.expect(c.do("PUT", "/api/v1/me/vault/items/"+item, `{"meta":"m"}`), 204)
	var n struct{ Rev int64 }
	c.expect(c.do("GET", "/api/v1/nodes/"+item, ""), 200).json(&n)
	c.expect(c.do("PATCH", "/api/v1/nodes/"+item, fmt.Sprintf(`{"parent_id":%q}`, root), "If-Match", fmt.Sprint(n.Rev)), 200)
	for _, id := range []string{inside, item} {
		if r := c.expect(c.do("GET", "/api/v1/nodes/"+id+"/text", ""), 200); r.Header.Get("Kept-Can-Edit") != "" {
			t.Fatalf("%s: a vault item was offered for editing", id)
		}
	}
	if r := c.expect(c.do("GET", "/api/v1/nodes/"+plain+"/text", ""), 200); r.Header.Get("Kept-Can-Edit") != "true" {
		t.Fatal("an ordinary note lost its Edit")
	}
}

func TestTextPreview(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "script.go", "\xEF\xBB\xBFpackage main\r\n\n// héllo\r")
	r := c.expect(c.do("GET", "/api/v1/nodes/"+id+"/text", ""), 200)
	if string(r.body) != "package main\r\n\n// héllo\r" || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("%q %s", r.body, r.Header.Get("Content-Type"))
	}
	if !strings.Contains(r.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatal("text must be sandboxed")
	}
	if r.Header.Get("Kept-UTF8-BOM") != "true" || r.Header.Get("Kept-Can-Edit") != "true" {
		t.Fatalf("text headers: %v", r.Header)
	}
	bin := c.tusUpload(root, "data.bin", "\x00\x01\x02\x03binary")
	c.expect(c.do("GET", "/api/v1/nodes/"+bin+"/text", ""), 415)

	// An HTML file is shown as text, never as a page.
	html := c.tusUpload(root, "page.html", "<script>alert(1)</script>")
	h := c.expect(c.do("GET", "/api/v1/nodes/"+html+"/text", ""), 200)
	if !strings.HasPrefix(h.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("html served as %s", h.Header.Get("Content-Type"))
	}
}

func TestArchiveListingAndEntryDownload(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "bundle.zip", zipString(map[string]string{"docs/readme.md": "# hello", "../../etc/passwd": "root"}))

	var l struct {
		Format  string
		Entries []struct {
			Path string
			Size int64
			Dir  bool
		}
		Truncated bool
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+id+"/archive", ""), 200).json(&l)
	if l.Format != "zip" || len(l.Entries) != 2 {
		t.Fatalf("%+v", l)
	}

	r := c.expect(c.do("GET", "/api/v1/nodes/"+id+"/archive/entry?path=docs/readme.md", ""), 200)
	if string(r.body) != "# hello" {
		t.Fatalf("%q", r.body)
	}
	if cd := r.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") || !strings.Contains(cd, "readme.md") {
		t.Fatalf("disposition %q", cd)
	}
	if r.Header.Get("Content-Type") != "application/octet-stream" || !strings.Contains(r.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatal("entry must be a sandboxed download")
	}

	// A hostile entry name only ever yields a harmless file name.
	e := c.expect(c.do("GET", "/api/v1/nodes/"+id+"/archive/entry?path=../../etc/passwd", ""), 200)
	if cd := e.Header.Get("Content-Disposition"); strings.Contains(cd, "..") || strings.Contains(cd, "/") {
		t.Fatalf("unsafe file name in %q", cd)
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+id+"/archive/entry?path=missing", ""), 404)
	c.expect(c.do("GET", "/api/v1/nodes/"+id+"/archive/entry", ""), 400)

	txt := c.tusUpload(root, "plain.txt", "x")
	c.expect(c.do("GET", "/api/v1/nodes/"+txt+"/archive", ""), 415)
	bad := c.tusUpload(root, "broken.zip", "not really a zip")
	c.expect(c.do("GET", "/api/v1/nodes/"+bad+"/archive", ""), 415)
}

func TestPreviewsRequireSignInAndOwnership(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "a.png", pngBytes(10, 10))
	c.expect(c.do("POST", "/api/v1/auth/logout", ""), 204)
	for _, p := range []string{"thumbnail", "text", "archive", "archive/entry?path=x"} {
		c.expect(c.do("GET", "/api/v1/nodes/"+id+"/"+p, ""), 401)
	}
}

// Thumbnails of items in the trash: only for their owner, only for what is
// in the trash.
func TestTrashThumbnail(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, bob, root := admin.addUser("bob", "")
	id := bob.tusUpload(root, "photo.png", pngBytes(40, 30))
	bob.expect(bob.do("GET", "/api/v1/trash/"+id+"/thumbnail", ""), 400) // not in the trash yet
	var n node
	bob.expect(bob.do("GET", "/api/v1/nodes/"+id, ""), 200).json(&n)
	bob.expect(bob.do("DELETE", "/api/v1/nodes/"+id, "", "If-Match", fmt.Sprint(n.Rev)), 204)

	r := bob.expect(bob.do("GET", "/api/v1/trash/"+id+"/thumbnail", ""), 200)
	if r.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("type %q", r.Header.Get("Content-Type"))
	}
	admin.expect(admin.do("GET", "/api/v1/trash/"+id+"/thumbnail", ""), 404) // someone else's
	bob.anon().expect(bob.anon().do("GET", "/api/v1/trash/"+id+"/thumbnail", ""), 401)
}

// Browsing, the storage report and the activity list show a person their own
// files only.
func TestBrowseReportAndActivityAreYourOwn(t *testing.T) {
	admin := newClient(t)
	adminRoot := admin.setup()
	_, bob, root := admin.addUser("bob", "")
	bob.tusUpload(root, "photo.png", pngBytes(4, 3))
	admin.tusUpload(adminRoot, "secret-admin.png", pngBytes(4, 3))

	body := string(bob.expect(bob.do("GET", "/api/v1/files?type=images", ""), 200).body)
	if !strings.Contains(body, "photo.png") || strings.Contains(body, "secret-admin") {
		t.Fatalf("files: %s", body)
	}
	bob.expect(bob.do("GET", "/api/v1/files?type=nonsense", ""), 400)
	for _, q := range []string{"sort=nonsense", "min_size=-1", "min_size=x", "older_than_days=-1", "older_than_days=99999999999"} {
		bob.expect(bob.do("GET", "/api/v1/files?"+q, ""), 400)
	}
	bob.expect(bob.do("GET", "/api/v1/files?sort=size&min_size=1&older_than_days=30", ""), 200)
	for _, p := range []string{"/api/v1/me/storage", "/api/v1/activity"} {
		if b := string(bob.expect(bob.do("GET", p, ""), 200).body); !strings.Contains(b, "photo.png") || strings.Contains(b, "secret-admin") {
			t.Fatalf("%s: %s", p, b)
		}
		bob.anon().expect(bob.anon().do("GET", p, ""), 401)
	}
	// One kind at a time, and only the kinds there are.
	if b := string(bob.expect(bob.do("GET", "/api/v1/activity?ops=trash,restore", ""), 200).body); strings.Contains(b, "photo.png") {
		t.Fatalf("only trash: %s", b)
	}
	for _, q := range []string{"ops=nonsense", "ops=create,", "ops=create%27%20OR%201=1"} {
		bob.expect(bob.do("GET", "/api/v1/activity?"+q, ""), 400)
	}
}

// Folders left out of a kind's list: one's own only, and only kinds there are.
func TestTypeExclusionsThroughTheAPI(t *testing.T) {
	admin := newClient(t)
	adminRoot := admin.setup()
	_, bob, root := admin.addUser("bob", "")
	rec := bob.mkdir(root, "Recordings").ID
	bob.tusUpload(rec, "call.mp3", "ID3 call")
	bob.tusUpload(root, "song.mp3", "ID3 song")
	if b := string(bob.expect(bob.do("PUT", "/api/v1/me/excluded/audio", `{"folders":["`+rec+`"]}`), 200).body); !strings.Contains(b, "Recordings") {
		t.Fatalf("set: %s", b)
	}
	if b := string(bob.expect(bob.do("GET", "/api/v1/files?type=audio", ""), 200).body); strings.Contains(b, "call.mp3") || !strings.Contains(b, "song.mp3") {
		t.Fatalf("audio: %s", b)
	}
	if b := string(bob.expect(bob.do("GET", "/api/v1/me/excluded/audio", ""), 200).body); !strings.Contains(b, `"disks":{}`) {
		t.Fatalf("no disk said for a folder on none: %s", b)
	}
	if b := string(bob.expect(bob.do("GET", "/api/v1/me/excluded/audio", ""), 200).body); !strings.Contains(b, "Recordings") {
		t.Fatalf("get: %s", b)
	}
	bob.expect(bob.do("GET", "/api/v1/me/excluded/secrets", ""), 400)
	bob.expect(bob.do("PUT", "/api/v1/me/excluded/audio", `{"folders":["`+adminRoot+`"]}`), 404)
	if b := string(admin.expect(admin.do("GET", "/api/v1/me/excluded/audio", ""), 200).body); strings.Contains(b, "Recordings") {
		t.Fatalf("another's: %s", b)
	}
	bob.anon().expect(bob.anon().do("GET", "/api/v1/me/excluded/audio", ""), 401)
}

// Folders suggested for Photos: an answer for one's own, an empty one for another kind, none for a kind
// there is not or for no one (the choosing is tested in drive).
func TestSuggestedFoldersThroughTheAPI(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, bob, _ := admin.addUser("bob", "")
	if b := string(bob.expect(bob.do("GET", "/api/v1/me/included/media/suggested", ""), 200).body); !strings.Contains(b, `"items":[]`) {
		t.Fatalf("nothing yet: %s", b)
	}
	if b := string(bob.expect(bob.do("GET", "/api/v1/me/included/documents/suggested", ""), 200).body); !strings.Contains(b, `"items":[]`) {
		t.Fatalf("documents: %s", b)
	}
	bob.expect(bob.do("GET", "/api/v1/me/included/secrets/suggested", ""), 400)
	bob.anon().expect(bob.anon().do("GET", "/api/v1/me/included/media/suggested", ""), 401)
}

// Inside an archive, pictures and sound can be shown; anything that could run
// stays a download, whatever is asked for.
func TestArchiveEntriesInline(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "a.zip", zipString(map[string]string{"p.png": pngBytes(4, 3), "evil.html": "<script>alert(1)</script>", "evil.svg": "<svg onload=alert(1)>", "x.PNG.html": "<b>"}))
	get := func(name, query string) resp {
		return c.expect(c.do("GET", "/api/v1/nodes/"+id+"/archive/entry?path="+name+query, ""), 200)
	}
	if r := get("p.png", "&inline=1"); r.Header.Get("Content-Type") != "image/png" || r.Header.Get("Content-Disposition") != "inline" || !strings.Contains(r.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("picture: %v", r.Header)
	}
	if r := get("p.png", ""); !strings.HasPrefix(r.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("without asking: %v", r.Header)
	}
	for _, name := range []string{"evil.html", "evil.svg", "x.PNG.html"} {
		r := get(name, "&inline=1")
		if r.Header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(r.Header.Get("Content-Disposition"), "attachment") {
			t.Fatalf("%s: %v", name, r.Header)
		}
	}
}

// What is left is the person's own: the rest of a quota, or the disk when there is none.
func TestStorageReportSaysWhatIsLeft(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	var report struct {
		Free    *int64 `json:"free_bytes"`
		Total   *int64 `json:"total_bytes"`
		Quota   bool   `json:"quota"`
		Limited bool   `json:"limited_by_disk"`
	}
	read := func(c *client) {
		t.Helper()
		report.Free, report.Total, report.Quota, report.Limited = nil, nil, false, false
		if err := json.Unmarshal(c.expect(c.do("GET", "/api/v1/me/storage", ""), 200).body, &report); err != nil {
			t.Fatal(err)
		}
	}
	read(admin)
	if report.Free == nil || report.Total == nil || *report.Free <= 0 || *report.Free > *report.Total {
		t.Fatalf("no quota: %+v", report)
	}
	_, bob, root := admin.addUser("bob", `,"quota_bytes":1000`)
	bob.tusUpload(root, "a.txt", strings.Repeat("x", 300))
	read(bob)
	if report.Free == nil || *report.Free != 700 || *report.Total != 1000 || !report.Quota || report.Limited {
		t.Fatalf("quota: free %v total %v %+v", report.Free, report.Total, report)
	}
	// A share bigger than what the disk has left: the disk's room is what is free, and it says so,
	// so that the app does not draw the difference as something else taking the room.
	_, carol, croot := admin.addUser("carol", `,"quota_bytes":4611686018427387904`)
	carol.tusUpload(croot, "a.txt", "x")
	read(carol)
	if report.Free == nil || *report.Free >= 4611686018427387904-1 || *report.Total != 4611686018427387904 || !report.Quota || !report.Limited {
		t.Fatalf("share above the disk: free %v total %v %+v", report.Free, report.Total, report)
	}
}

// A player moves through a song or film in an archive by asking for ranges.
func TestArchiveEntriesComeInRanges(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	body := strings.Repeat("0123456789", 100_000)
	id := c.tusUpload(root, "a.zip", zipString(map[string]string{"song.wav": body}))
	url := "/api/v1/nodes/" + id + "/archive/entry?path=song.wav&inline=1"
	size := len(body)

	for _, tc := range []struct {
		name, header string
		from, to     int // the bytes that must arrive
	}{
		{"start", "bytes=0-9", 0, 10},
		{"middle", "bytes=500003-500012", 500003, 500013},
		{"to the end", "bytes=999990-", 999990, size},
		{"last bytes", "bytes=-7", size - 7, size},
		{"past the end is cut", "bytes=999995-2000000", 999995, size},
	} {
		r := c.expect(c.do("GET", url, "", "Range", tc.header), 206)
		if got := string(r.body); got != body[tc.from:tc.to] {
			t.Fatalf("%s: %d bytes: %.20q", tc.name, len(got), got)
		}
		want := fmt.Sprintf("bytes %d-%d/%d", tc.from, tc.to-1, size)
		if r.Header.Get("Content-Range") != want || r.Header.Get("Content-Type") != "audio/wav" || !strings.Contains(r.Header.Get("Content-Security-Policy"), "sandbox") {
			t.Fatalf("%s: %v", tc.name, r.Header)
		}
	}

	c.expect(c.do("GET", url, "", "Range", fmt.Sprintf("bytes=%d-", size)), 416)
	c.expect(c.do("GET", url, "", "Range", "bytes=nonsense"), 416)
	// Whole files, for what cannot be answered as asked.
	for _, headers := range [][]string{
		{},
		{"Range", "bytes=5-6,0-1"},
		{"Range", "bytes=0-1", "If-Range", `"another-version"`},
	} {
		r := c.expect(c.do("GET", url, "", headers...), 200)
		if string(r.body) != body || r.Header.Get("Accept-Ranges") != "bytes" {
			t.Fatalf("%v: %d bytes, %v", headers, len(r.body), r.Header)
		}
	}
	// What can run stays a download in a range too.
	evil := c.tusUpload(root, "b.zip", zipString(map[string]string{"evil.html": "<script>alert(1)</script>"}))
	r := c.expect(c.do("GET", "/api/v1/nodes/"+evil+"/archive/entry?path=evil.html&inline=1", "", "Range", "bytes=0-7"), 206)
	if r.Header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(r.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("evil: %v", r.Header)
	}
}

// A listing is kept for the same revision only.
func TestArchiveListingFollowsTheFile(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "a.zip", zipString(map[string]string{"one.txt": "1"}))
	c.expect(c.do("GET", "/api/v1/nodes/"+id+"/archive", ""), 200)
	if b := string(c.expect(c.do("GET", "/api/v1/nodes/"+id+"/archive", ""), 200).body); !strings.Contains(b, "one.txt") {
		t.Fatalf("second time: %s", b)
	}
	r := c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", fmt.Sprint(len(zipString(map[string]string{"two.txt": "2"}))),
		"Upload-Metadata", meta("filename", "a.zip", "parent_id", root, "on_conflict", "replace")), 201)
	c.expect(c.do("PATCH", r.Header.Get("Location"), zipString(map[string]string{"two.txt": "2"}), "Tus-Resumable", "1.0.0",
		"Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"), 204)
	if b := string(c.expect(c.do("GET", "/api/v1/nodes/"+id+"/archive", ""), 200).body); !strings.Contains(b, "two.txt") || strings.Contains(b, "one.txt") {
		t.Fatalf("after a new version: %s", b)
	}
}

func jpegBytes(w, h int) string {
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil)
	return b.String()
}

// A browser sends the picture of a video or PDF. That picture is untrusted
// input: only its pixels may end up on the server, only for its owner's file,
// and only for the version it shows.
func TestThumbnailFromTheBrowser(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "film.mp4", "not really a film")
	var n node
	c.expect(c.do("GET", "/api/v1/nodes/"+id, ""), 200).json(&n)
	url := fmt.Sprintf("/api/v1/nodes/%s/thumbnail?rev=%d", id, n.Rev)
	c.expect(c.do("GET", "/api/v1/nodes/"+id+"/thumbnail", ""), 415)

	// Refused: anything but a reasonable JPEG.
	for name, body := range map[string]string{
		"no picture":   "<script>alert(1)</script>",
		"PNG":          pngBytes(10, 10),
		"empty":        "",
		"huge pixels":  jpegBytes(3000, 10),
		"cut off JPEG": jpegBytes(100, 100)[:200],
	} {
		if r := c.do("PUT", url, body); r.StatusCode != 415 {
			t.Errorf("%s: status %d", name, r.StatusCode)
		}
	}
	c.expect(c.do("PUT", url, jpegBytes(50, 50)+strings.Repeat("x", 3<<20)), 413)

	// Wrong version, someone else's file, a file the server reads itself.
	c.expect(c.do("PUT", fmt.Sprintf("/api/v1/nodes/%s/thumbnail?rev=%d", id, n.Rev+1), jpegBytes(50, 50)), 409)
	c.expect(c.do("PUT", "/api/v1/nodes/"+id+"/thumbnail", jpegBytes(50, 50)), 409)
	_, stranger, _ := c.addUser("stranger", "")
	stranger.expect(stranger.do("PUT", url, jpegBytes(50, 50)), 404)
	photo := c.tusUpload(root, "photo.png", pngBytes(20, 20))
	var p node
	c.expect(c.do("GET", "/api/v1/nodes/"+photo, ""), 200).json(&p)
	c.expect(c.do("PUT", fmt.Sprintf("/api/v1/nodes/%s/thumbnail?rev=%d", photo, p.Rev), jpegBytes(50, 50)), 415)

	// Accepted: what comes back is a new JPEG, without what was attached to it.
	marker := "<html><script>alert(document.cookie)</script>"
	c.expect(c.do("PUT", url, jpegBytes(600, 300)+marker), 204)
	for size, width := range map[int]int{256: 256, 1024: 600} {
		r := c.expect(c.do("GET", fmt.Sprintf("/api/v1/nodes/%s/thumbnail?size=%d", id, size), ""), 200)
		if r.Header.Get("Content-Type") != "image/jpeg" || !strings.Contains(r.Header.Get("Content-Security-Policy"), "sandbox") {
			t.Fatalf("headers: %v", r.Header)
		}
		if bytes.Contains(r.body, []byte("alert")) {
			t.Fatal("bytes from the client were kept")
		}
		if img, err := jpeg.Decode(bytes.NewReader(r.body)); err != nil || img.Bounds().Dx() != width {
			t.Fatalf("size %d: %v", size, err)
		}
	}

	c.expect(c.do("POST", "/api/v1/auth/logout", ""), 204)
	c.expect(c.do("PUT", url, jpegBytes(50, 50)), 401)
}

// A Blender file has the small picture that Blender put into it, through a link as well; one without says so (ADR 0111).
func TestABlenderFileHasThePictureInIt(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	le := binary.LittleEndian
	block := func(code string, body []byte) string {
		b := append([]byte(code), make([]byte, 20)...)
		le.PutUint32(b[4:], uint32(len(body)))
		return string(b) + string(body)
	}
	pic := le.AppendUint32(le.AppendUint32(nil, 128), 64)
	pic = append(pic, bytes.Repeat([]byte{200, 0, 0, 255}, 128*64)...)
	id := c.tusUpload(root, "Scene.BLEND", "BLENDER-v405"+block("REND", make([]byte, 72))+block("TEST", pic)+block("GLOB", make([]byte, 50)))
	for _, size := range []int{256, 768} { // the second is made with the first one there
		r := c.expect(c.do("GET", fmt.Sprintf("/api/v1/nodes/%s/thumbnail?size=%d", id, size), ""), 200)
		img, err := jpeg.Decode(bytes.NewReader(r.body))
		if err != nil || img.Bounds().Dx() != 128 || img.Bounds().Dy() != 64 {
			t.Fatalf("%d: %v", size, err)
		}
		if r, g, _, _ := img.At(60, 30).RGBA(); r>>8 < 180 || g>>8 > 20 {
			t.Fatalf("%d: not its colour: %d %d", size, r>>8, g>>8)
		}
	}
	none := c.tusUpload(root, "none.blend", "BLENDER-v405"+block("REND", make([]byte, 72))+block("GLOB", make([]byte, 50)))
	c.expect(c.do("GET", "/api/v1/nodes/"+none+"/thumbnail", ""), 415)
	other := c.tusUpload(root, "scene.bin", "BLENDER-v405"+block("REND", make([]byte, 72))+block("TEST", pic))
	c.expect(c.do("GET", "/api/v1/nodes/"+other+"/thumbnail", ""), 415)
}

// The photos of an iPhone: its app reads them, the server cannot (ADR 0088). 3D models: the browser draws them (ADR 0111). By the name's ending alone, so that a
// picture the server reads itself is never replaced under another type.
func TestAPhoneGivesAHeicItsPicture(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	for name, want := range map[string]int{"IMG_1.HEIC": 204, "b.heif": 204, "c.avif": 204, "cube.glb": 204, "cube.GLTF": 204, "cube.obj": 204, "cube.stl": 204, "scene.blend": 415, "d.jpg": 415, "heic": 415, "e.heic.txt": 415} {
		id := c.tusUpload(root, name, "\x00\x00\x00\x18ftypheic")
		var n node
		c.expect(c.do("GET", "/api/v1/nodes/"+id, ""), 200).json(&n)
		if r := c.do("PUT", fmt.Sprintf("/api/v1/nodes/%s/thumbnail?rev=%d", id, n.Rev), jpegBytes(1600, 1200)); r.StatusCode != want {
			t.Errorf("%s: status %d, want %d", name, r.StatusCode, want)
		}
		if want == 204 {
			if img, err := jpeg.Decode(bytes.NewReader(c.expect(c.do("GET", "/api/v1/nodes/"+id+"/thumbnail?size=2048", ""), 200).body)); err != nil || img.Bounds().Dx() != 1600 {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}

// A film that came without a picture (by WebDAV, a folder backup, the web) gets one from ffmpeg when the
// server has it (K115).
func TestAFilmGetsAPictureOnTheServer(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg here")
	}
	path := filepath.Join(t.TempDir(), "clip.mp4")
	if out, err := exec.Command(ffmpeg, "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=320x240:rate=10", "-t", "2", "-pix_fmt", "yuv420p", path).CombinedOutput(); err != nil {
		t.Skipf("this ffmpeg cannot make a test film: %v %s", err, out)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "VID-20241006-WA0020.mp4", string(body))
	r := c.expect(c.do("GET", "/api/v1/nodes/"+id+"/thumbnail", ""), 200)
	img, err := jpeg.Decode(bytes.NewReader(r.body))
	if err != nil || img.Bounds().Dx() != 256 {
		t.Fatalf("picture: %v %v", err, img)
	}
}
