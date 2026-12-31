package api_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// An upload link that takes some kinds of files only (ADR 0112).

const aPDF = "%PDF-1.7\n1 0 obj\nendobj\nstartxref\n9\n%%EOF\n"

func zipNamed(t *testing.T, names ...string) string {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, n := range names {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(w, "content of ", n)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// send sends a file through a link, in parts that end where cuts says, and returns the last status and what was said.
func (c *client) send(token, name, content string, cuts ...int) (int, string) {
	c.t.Helper()
	r := c.do("POST", pub(token, "/uploads"), "", "Tus-Resumable", "1.0.0", "Upload-Length", fmt.Sprint(len(content)), "Upload-Metadata", meta("filename", name))
	if r.StatusCode != 201 {
		return r.StatusCode, string(r.body)
	}
	from := 0
	for _, to := range append(cuts, len(content)) {
		if to == from {
			continue
		}
		p := c.do("PATCH", r.Header.Get("Location"), content[from:to], "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", fmt.Sprint(from))
		if p.StatusCode != 204 {
			// It can never be finished, and holds no room any more.
			c.expect(c.do("HEAD", r.Header.Get("Location"), "", "Tus-Resumable", "1.0.0"), 404)
			return p.StatusCode, string(p.body)
		}
		from = to
	}
	return 204, ""
}

func TestALinkTakesTheKindsItSays(t *testing.T) {
	owner := newClient(t)
	folder := owner.mkdir(owner.setup(), "Homework")
	l := owner.link(folder.ID, `{"allow_upload":true,"upload_types":[".PDF"]}`)
	a := owner.anon()

	if got := string(a.expect(a.do("GET", pub(l.Token, ""), ""), 200).body); !strings.Contains(got, `"upload_types":[".pdf"]`) {
		t.Fatalf("whoever sends is to know: %s", got)
	}
	wordless := zipNamed(t, "setup.exe", "readme.txt")
	for _, c := range []struct {
		name, content string
		status        int
		code          string
		cuts          []int
	}{
		{"mine.pdf", aPDF, 204, "", nil},
		{"MINE TOO.PDF", aPDF, 204, "", []int{1, 3, 9}},
		{"notes.zip", wordless, 415, "file_kind", nil},
		{"mine.pdf.exe", aPDF, 415, "file_kind", nil},
		{"mine", aPDF, 415, "file_kind", nil},
		{"mine.pdf ", aPDF, 400, "invalid_name", nil},
		{"mine.pdf.", aPDF, 400, "invalid_name", nil},
		{"mine.exe\u202efdp.pdf", aPDF, 400, "invalid_name", nil},
		{"mine.exe\x00.pdf", aPDF, 400, "invalid_name", nil},
		{"renamed.pdf", wordless, 415, "file_false", nil},
		{"renamed.pdf", wordless, 415, "file_false", []int{1, 2, 3}},
		{"program.pdf", "MZ\x90\x00\x03\x00\x00\x00", 415, "file_false", nil},
		{"both.pdf", "MZ\x90\x00" + aPDF, 415, "file_false", nil},
		{"page.pdf", "<script>alert(1)</script>", 415, "file_false", nil},
		{"empty.pdf", "", 415, "file_false", nil},
	} {
		st, said := a.send(l.Token, c.name, c.content, c.cuts...)
		if st != c.status || !strings.Contains(said, c.code) {
			t.Errorf("%q: %d %s, want %d %s", c.name, st, said, c.status, c.code)
		}
	}
	if st, _ := a.linkUpload(l.Token, "big.zip", 1<<30); st != 415 {
		t.Errorf("a name of another kind is refused before anything is sent: %d", st)
	}
	if got := owner.namesIn(folder.ID); strings.Join(got, "|") != "MINE TOO.PDF|mine.pdf" && strings.Join(got, "|") != "mine.pdf|MINE TOO.PDF" {
		t.Fatalf("in the folder: %q", got)
	}
	// It is a rule for strangers with the link: the owner puts there what they like.
	owner.tusUpload(folder.ID, "anything.zip", wordless)
}

// What the sender's program says of a file, in the upload or in the request, is not asked: only its name and what is in it.
func TestWhatTheSenderSaysOfAFileCountsForNothing(t *testing.T) {
	owner := newClient(t)
	folder := owner.mkdir(owner.setup(), "In")
	l := owner.link(folder.ID, `{"allow_upload":true,"upload_types":[".pdf"]}`)
	a := owner.anon()
	z := zipNamed(t, "setup.exe")
	start := func(size int, more ...string) resp {
		return a.do("POST", pub(l.Token, "/uploads"), "", append([]string{"Tus-Resumable", "1.0.0", "Upload-Length", fmt.Sprint(size)}, more...)...)
	}
	// It says of a zip that it is a PDF.
	a.expect(start(len(z), "Upload-Metadata", meta("filename", "a.zip", "filetype", "application/pdf", "type", "application/pdf"), "Content-Type", "application/pdf"), 415)
	at := a.expect(start(len(z), "Upload-Metadata", meta("filename", "a.pdf", "filetype", "application/pdf"), "Content-Type", "application/pdf"), 201).Header.Get("Location")
	a.expect(a.do("PATCH", at, z, "Tus-Resumable", "1.0.0", "Content-Type", "application/pdf", "Upload-Offset", "0"), 415)
	a.expect(a.do("HEAD", at, "", "Tus-Resumable", "1.0.0"), 200) // only the request was wrong
	a.expect(a.do("PATCH", at, z, tusBytes...), 415)
	a.expect(a.do("HEAD", at, "", "Tus-Resumable", "1.0.0"), 404)
	// It gives two names: whichever counts is the one the file gets.
	for _, two := range []string{meta("filename", "a.pdf") + "," + meta("filename", "b.zip"), meta("filename", "b.zip") + "," + meta("filename", "a.pdf")} {
		if r := start(len(aPDF), "Upload-Metadata", two); r.StatusCode == 201 {
			a.expect(a.do("PATCH", r.Header.Get("Location"), aPDF, tusBytes...), 204)
		}
	}
	for _, n := range owner.namesIn(folder.ID) {
		if !strings.HasSuffix(n, ".pdf") {
			t.Errorf("%q arrived", n)
		}
	}
	// It is told that the file is something, and goes on as another: the server's own word for it is by its name.
	st, said := a.send(l.Token, "mine.pdf", aPDF)
	if st != 204 {
		t.Fatal(st, said)
	}
}

// The first line of a PDF before a zip: it begins as the one and opens as the other.
func TestAFileOfTwoKindsIsRefused(t *testing.T) {
	owner := newClient(t)
	folder := owner.mkdir(owner.setup(), "In")
	l := owner.link(folder.ID, `{"allow_upload":true,"upload_types":[".pdf","media",".txt"]}`)
	a := owner.anon()
	z := zipNamed(t, "setup.exe")
	jpg := "\xff\xd8\xff\xe0\x00\x10JFIF\x00" + strings.Repeat("\x11", 5000) + "\xff\xd9"
	closing := "\n%%EOF\n"
	noted := z[:len(z)-2] + string([]byte{byte(len(closing)), 0}) + closing // the end of a PDF as the zip's comment
	for _, c := range []struct {
		name, content string
		status        int
	}{
		{"front.pdf", "%PDF-1.7\n" + z, 415}, {"all.pdf", aPDF + z, 415}, {"noted.pdf", "%PDF-1.7\n" + noted, 415},
		{"photo.jpg", jpg + z, 415}, {"photo.jpg", jpg + z + "\n--\n", 415}, {"note.txt", "Merhaba\n" + z, 415},
		{"photo.jpg", jpg, 204}, {"mine.pdf", aPDF, 204},
		{"attached.pdf", "%PDF-1.7\n1 0 obj\nstream\n" + z + "\nendstream\nendobj\ntrailer\nstartxref\n9\n%%EOF\n", 204}, // a zip attached to a PDF is part of it
		{"cut.pdf", "%PDF-1.7\n1 0 obj\n" + strings.Repeat("x", 9000), 415},                                              // and one that never ends is none
	} {
		if st, said := a.send(l.Token, c.name, c.content); st != c.status || st == 415 && !strings.Contains(said, "file_false") {
			t.Errorf("%s: %d %s, want %d", c.name, st, said, c.status)
		}
	}
}

// A film or an archive of gigabytes is not taken to its end first.
func TestAFalseFileIsRefusedAtItsBeginning(t *testing.T) {
	owner := newClient(t)
	folder := owner.mkdir(owner.setup(), "In")
	l := owner.link(folder.ID, `{"allow_upload":true,"upload_types":["media"],"max_upload_bytes":100000}`)
	a := owner.anon()
	junk := strings.Repeat("not a film. ", 8000)
	st, at := a.linkUpload(l.Token, "film.mp4", len(junk))
	if st != 201 {
		t.Fatal(st)
	}
	r := a.expect(a.do("PATCH", at, junk[:5000], "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"), 415)
	if !strings.Contains(string(r.body), "file_false") {
		t.Fatalf("%s", r.body)
	}
	a.expect(a.do("HEAD", at, "", "Tus-Resumable", "1.0.0"), 404)
	// Its room is free again.
	if st, said := a.send(l.Token, "real.mp4", "\x00\x00\x00\x18ftypisom"+strings.Repeat("\x00", 90000), 5000, 60000); st != 204 {
		t.Fatalf("%d %s", st, said)
	}
}

// One that sends all of it in one request is stopped at its beginning too: nothing more of it is kept, and it hears why.
func TestAFalseFileInOnePieceIsStoppedAtItsBeginning(t *testing.T) {
	owner := newClient(t)
	folder := owner.mkdir(owner.setup(), "In")
	l := owner.link(folder.ID, `{"allow_upload":true,"upload_types":[".pdf"]}`)
	a := owner.anon()
	const size = 20 << 20
	st, at := a.linkUpload(l.Token, "film.pdf", size)
	if st != 201 {
		t.Fatal(st)
	}
	ended := false
	begin := "\x00\x00\x00\x18ftypisom" + strings.Repeat("\x00", 1<<16)
	req, _ := http.NewRequest("PATCH", a.url+at, io.MultiReader(strings.NewReader(begin), &lateBody{
		Reader: strings.NewReader(strings.Repeat("\x00", size-len(begin))),
		meanwhile: func() {
			for i := 0; i < 100 && !ended; i++ {
				ended = a.do("HEAD", at, "", "Tus-Resumable", "1.0.0").StatusCode == 404
				time.Sleep(20 * time.Millisecond)
			}
		},
	}))
	req.ContentLength = size
	for i := 0; i+1 < len(tusBytes); i += 2 {
		req.Header.Set(tusBytes[i], tusBytes[i+1])
	}
	res, err := a.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	said, _ := io.ReadAll(res.Body)
	r := resp{res, said}
	if !ended {
		t.Error("it was still taken in after its beginning had arrived")
	}
	if r.StatusCode != 415 || !strings.Contains(string(r.body), "file_false") {
		t.Errorf("%d %s", r.StatusCode, r.body)
	}
}

// The connection broke before anybody looked at the beginning: that is made up for with the next part, not with the last.
func TestABeginningNotLookedAtYetIsLookedAtNext(t *testing.T) {
	owner := newClient(t)
	folder := owner.mkdir(owner.setup(), "In")
	l := owner.link(folder.ID, `{"allow_upload":true}`)
	a := owner.anon()
	_, at := a.linkUpload(l.Token, "a.pdf", 9000)
	part := func(from, n int) int {
		return a.do("PATCH", at, strings.Repeat("x", n), "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", fmt.Sprint(from)).StatusCode
	}
	if st := part(0, 5000); st != 204 {
		t.Fatal(st)
	}
	owner.expect(owner.do("PATCH", "/api/v1/links/"+l.ID, `{"upload_types":[".pdf"]}`), 200)
	if st := part(5000, 1); st != 415 {
		t.Errorf("%d", st)
	}
}

// The rule there is as the file arrives is the one that counts.
func TestAKindForbiddenMeanwhileDoesNotArrive(t *testing.T) {
	owner := newClient(t)
	folder := owner.mkdir(owner.setup(), "In")
	a := owner.anon()
	z := zipNamed(t, "a.txt")
	for name, c := range map[string]struct{ file, code string }{
		"its name": {"a.zip", "file_kind"}, "what it holds": {"a.pdf", "file_false"},
	} {
		l := owner.link(folder.ID, `{"allow_upload":true}`)
		only := func() {
			owner.expect(owner.do("PATCH", "/api/v1/links/"+l.ID, `{"upload_types":[".pdf"]}`), 200)
		}
		st, at := a.linkUpload(l.Token, c.file, len(z))
		if st != 201 {
			t.Fatal(st)
		}
		if r := a.late("PATCH", at, z, only, tusBytes...); r.StatusCode != 415 || !strings.Contains(string(r.body), c.code) {
			t.Errorf("%s: %d %s", name, r.StatusCode, r.body)
		}
	}
	if got := owner.namesIn(folder.ID); len(got) != 0 {
		t.Fatalf("in the folder: %q", got)
	}
}

func TestADocumentIsLookedInto(t *testing.T) {
	owner := newClient(t)
	folder := owner.mkdir(owner.setup(), "In")
	l := owner.link(folder.ID, `{"allow_upload":true,"upload_types":["documents"]}`)
	a := owner.anon()
	for _, c := range []struct {
		name, content string
		status        int
	}{
		{"letter.docx", zipNamed(t, "[Content_Types].xml", "_rels/.rels", "word/document.xml"), 204},
		{"locked.docx", "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1" + strings.Repeat("\x00", 600), 204}, // one with a password
		{"table.ods", zipNamed(t, "mimetype", "content.xml"), 204}, {"locked.odt", zipNamed(t, "mimetype", "META-INF/manifest.xml", "encrypted-package"), 204},
		{"note.txt", "Merhaba", 204},
		{"archive.docx", zipNamed(t, "setup.exe"), 415}, {"archive.doc", zipNamed(t, "setup.exe"), 415}, {"site.pages", zipNamed(t, "index.html"), 415},
		{"broken.docx", "PK\x03\x04 and nothing more", 415},
		{"macros.docm", zipNamed(t, "word/document.xml", "word/vbaProject.bin"), 415},
		{"photo.jpg", "\xff\xd8\xff\xe0", 415},
	} {
		if st, said := a.send(l.Token, c.name, c.content); st != c.status {
			t.Errorf("%s: %d %s, want %d", c.name, st, said, c.status)
		}
	}
}

// Two changes at once: the one written last tells of the link as it is, not as it was when that change began. Which of the two answers comes in last says
// nothing of that: on one processor the other's may be on its way for longer.
func TestAChangeTellsOfTheLinkAsItIs(t *testing.T) {
	owner := newClient(t)
	folder := owner.mkdir(owner.setup(), "In")
	l := owner.link(folder.ID, `{"allow_upload":true,"upload_types":[".pdf"]}`)
	for range 5 {
		owner.expect(owner.do("PATCH", "/api/v1/links/"+l.ID, `{"upload_types":[".pdf"],"password":""}`), 200)
		answers := make(chan string, 2)
		var wg sync.WaitGroup
		for i, change := range []string{`{"password":"a long password"}`, `{"upload_types":null}`} { // a password takes a while
			wg.Add(1)
			go func() {
				defer wg.Done()
				time.Sleep(time.Duration(i) * 10 * time.Millisecond)
				answers <- string(owner.do("PATCH", "/api/v1/links/"+l.ID, change).body)
			}()
		}
		wg.Wait()
		both := func(got string) bool {
			return strings.Contains(got, `"upload_types":null`) && strings.Contains(got, `"has_password":true`)
		}
		if one, other := <-answers, <-answers; !both(one) && !both(other) {
			t.Fatalf("neither tells of both changes: %s and %s", one, other)
		}
	}
}

func TestALinkForMusicTakesMusic(t *testing.T) {
	owner := newClient(t)
	folder := owner.mkdir(owner.setup(), "Songs")
	l := owner.link(folder.ID, `{"allow_upload":true,"upload_types":["audio"]}`)
	a := owner.anon()
	for _, c := range []struct {
		name, content string
		status        int
	}{
		{"song.mp3", "ID3\x03\x00" + strings.Repeat("\x11", 9000), 204}, {"voice.m4a", "\x00\x00\x00\x18ftypM4A ", 204}, {"old.amr", "#!AMR\n\x3c", 204},
		{"photo.jpg", "\xff\xd8\xff\xe0", 415}, {"letter.pdf", aPDF, 415}, {"zip.mp3", zipNamed(t, "setup.exe"), 415},
		{"tagged.mp3", "ID3\x03\x00" + strings.Repeat("\x11", 9000) + zipNamed(t, "setup.exe"), 415},
	} {
		if st, said := a.send(l.Token, c.name, c.content); st != c.status {
			t.Errorf("%s: %d %s, want %d", c.name, st, said, c.status)
		}
	}
}

func TestTheKindsOfALinkAreSetAndTakenBack(t *testing.T) {
	owner := newClient(t)
	root := owner.setup()
	folder := owner.mkdir(root, "In")
	for _, bad := range []string{
		`{"allow_download":true,"upload_types":[".pdf"]}`, `{"allow_upload":true,"upload_types":["pdf"]}`,
		`{"allow_upload":true,"upload_types":[".p df"]}`, `{"allow_upload":true,"upload_types":["*"]}`, `{"allow_upload":true,"upload_types":".pdf"}`,
	} {
		owner.expect(owner.do("POST", "/api/v1/nodes/"+folder.ID+"/links", bad), 400)
	}
	l := owner.link(folder.ID, `{"allow_download":true,"allow_upload":true}`)
	path := "/api/v1/links/" + l.ID
	now := func(change, want string) {
		t.Helper()
		if got := string(owner.expect(owner.do("PATCH", path, change), 200).body); !strings.Contains(got, `"upload_types":`+want) {
			t.Fatalf("answer to %s: %s", change, got)
		}
		if got := string(owner.expect(owner.do("GET", "/api/v1/nodes/"+folder.ID+"/links", ""), 200).body); !strings.Contains(got, `"upload_types":`+want) {
			t.Fatalf("after %s: %s", change, got)
		}
	}
	now(`{"name":"x"}`, `null`)
	now(`{"upload_types":["media",".STL",".stl"]}`, `["media",".stl"]`)
	now(`{"name":"y"}`, `["media",".stl"]`)
	now(`{"upload_types":[]}`, `null`)
	now(`{"upload_types":["documents"]}`, `["documents"]`)
	now(`{"upload_types":null}`, `null`)
	now(`{"upload_types":[".pdf"]}`, `[".pdf"]`)
	owner.expect(owner.do("PATCH", path, `{"upload_types":[".."]}`), 400)
	owner.expect(owner.do("PATCH", path, `{"allow_upload":false,"upload_types":[".pdf"]}`), 400)
	// With the uploads the rule goes too, as their limit does: nothing is left that comes back unseen.
	now(`{"allow_upload":false}`, `null`)
	owner.expect(owner.do("PATCH", path, `{"upload_types":[".pdf"]}`), 400)
	now(`{"allow_upload":true}`, `null`)
	// Behind a password, nothing of it is told before.
	now(`{"upload_types":[".pdf"],"password":"open sesame"}`, `[".pdf"]`)
	a := owner.anon()
	if got := string(a.expect(a.do("GET", pub(l.Token, ""), ""), 401).body); strings.Contains(got, "pdf") {
		t.Fatal(got)
	}
}
