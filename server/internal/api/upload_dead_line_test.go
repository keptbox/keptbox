package api_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync"
	"testing"
	"time"
)

// deadLine is a write to an upload that stops in the middle with its connection still open: the phone lost
// its network without a word, and a proxy in between keeps the connection to the server.
type deadLine struct {
	pw     *io.PipeWriter
	status chan int
}

func startDeadLine(t *testing.T, c *client, loc, first string) *deadLine {
	t.Helper()
	pr, pw := io.Pipe()
	d := &deadLine{pw: pw, status: make(chan int, 1)}
	go func() {
		req, _ := http.NewRequest("PATCH", c.url+loc, pr)
		req.Header.Set("Tus-Resumable", "1.0.0")
		req.Header.Set("Content-Type", "application/offset+octet-stream")
		req.Header.Set("Upload-Offset", "0")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		res, err := c.c.Do(req)
		if err != nil {
			d.status <- 0
			return
		}
		res.Body.Close()
		d.status <- res.StatusCode
	}()
	t.Cleanup(func() { pw.CloseWithError(io.ErrUnexpectedEOF) })
	pw.Write([]byte(first))
	for end := time.Now().Add(5 * time.Second); offsetOf(c, loc) != fmt.Sprint(len(first)); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the first PATCH never arrived")
		}
	}
	return d
}

func offsetOf(c *client, loc string) string {
	return c.do("HEAD", loc, "", "Tus-Resumable", "1.0.0").Header.Get("Upload-Offset")
}

func patch(c *client, loc, body string, offset int) resp {
	return c.do("PATCH", loc, body, "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", fmt.Sprint(offset))
}

func quietClient(t *testing.T, quiet time.Duration) (*client, string) {
	srv, drv := newServerDrive(t, nil)
	drv.UploadQuiet = quiet
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	return c, c.setup()
}

func newUpload(c *client, root, name string, size int) string {
	return c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0",
		"Upload-Length", fmt.Sprint(size), "Upload-Metadata", meta("filename", name, "parent_id", root)), 201).Header.Get("Location")
}

// The phone's network came back, and its file was still held for the connection that was dead: every try was
// told 423 for as long as that connection stood.
func TestAnUploadGoesOnWhenItsConnectionDiedSilently(t *testing.T) {
	c, root := quietClient(t, 100*time.Millisecond)
	a, b := strings.Repeat("a", 64<<10), strings.Repeat("b", 64<<10)
	loc := newUpload(c, root, "photo.jpg", len(a+b))
	dead := startDeadLine(t, c, loc, a)
	time.Sleep(200 * time.Millisecond)
	c.expect(patch(c, loc, b, len(a)), 204)
	// The one before it was ended, and what it might still send goes nowhere.
	select {
	case got := <-dead.status:
		if got != http.StatusLocked {
			t.Errorf("the dead connection was told %d, not that another has the upload", got)
		}
	case <-time.After(5 * time.Second):
		t.Error("the dead connection is still held")
	}
	got := c.expect(c.do("GET", "/api/v1/nodes/"+childID(t, c, root, "photo.jpg")+"/content", ""), 200)
	if string(got.body) != a+b {
		t.Fatalf("content differs (%d bytes)", len(got.body))
	}
}

// One that still brings something is never cut off, however often another asks.
func TestAnUploadThatMovesIsNotTakenOver(t *testing.T) {
	c, root := quietClient(t, 400*time.Millisecond)
	const pieces = 12
	piece := strings.Repeat("a", 4<<10)
	loc := newUpload(c, root, "slow.bin", (pieces+1)*len(piece))
	slow := startDeadLine(t, c, loc, piece)
	for i := range pieces {
		time.Sleep(60 * time.Millisecond) // in all longer than it may be quiet
		if r := patch(c, loc, "xxxx", (i+1)*len(piece)); r.StatusCode != http.StatusLocked {
			t.Fatalf("after %d pieces: %d %s", i, r.StatusCode, r.body)
		}
		slow.pw.Write([]byte(piece))
	}
	slow.pw.Close()
	if got := <-slow.status; got != 204 {
		t.Fatalf("the slow one: %d", got)
	}
	got := c.expect(c.do("GET", "/api/v1/nodes/"+childID(t, c, root, "slow.bin")+"/content", ""), 200)
	if string(got.body) != strings.Repeat(piece, pieces+1) {
		t.Fatalf("content differs (%d bytes)", len(got.body))
	}
}

// Several that come at once after a dead one: one of them has it, and no byte is there twice.
func TestOnlyOneTakesOverFromADeadConnection(t *testing.T) {
	c, root := quietClient(t, 50*time.Millisecond)
	a, b := strings.Repeat("a", 32<<10), strings.Repeat("b", 32<<10)
	for round := range 10 {
		name := fmt.Sprintf("f%d.bin", round)
		loc := newUpload(c, root, name, len(a+b))
		startDeadLine(t, c, loc, a)
		time.Sleep(80 * time.Millisecond)
		var all sync.WaitGroup
		codes := make([]int, 6)
		for i := range codes {
			all.Go(func() { codes[i] = patch(c, loc, b, len(a)).StatusCode })
		}
		all.Wait()
		fine := 0
		for _, code := range codes {
			switch code {
			case 204:
				fine++
			case 423, 404, 409: // another had it, or had finished it
			default:
				t.Errorf("round %d: %v", round, codes)
			}
		}
		if fine != 1 {
			t.Fatalf("round %d: %d finished it: %v", round, fine, codes)
		}
		got := c.expect(c.do("GET", "/api/v1/nodes/"+childID(t, c, root, name)+"/content", ""), 200)
		if string(got.body) != a+b {
			t.Fatalf("round %d: content differs (%d bytes)", round, len(got.body))
		}
	}
}

// Cancelling works too: otherwise what was half sent stays for a week.
func TestAnUploadIsCancelledWhenItsConnectionDiedSilently(t *testing.T) {
	c, root := quietClient(t, 100*time.Millisecond)
	loc := newUpload(c, root, "photo.jpg", 128<<10)
	startDeadLine(t, c, loc, strings.Repeat("a", 64<<10))
	if r := c.do("DELETE", loc, "", "Tus-Resumable", "1.0.0"); r.StatusCode != http.StatusLocked && r.StatusCode != http.StatusNoContent {
		t.Fatalf("%d %s", r.StatusCode, r.body)
	} else if r.StatusCode == http.StatusLocked {
		time.Sleep(200 * time.Millisecond)
		c.expect(c.do("DELETE", loc, "", "Tus-Resumable", "1.0.0"), 204)
	}
	c.expect(c.do("HEAD", loc, "", "Tus-Resumable", "1.0.0"), 404)
}

// The same for someone who sends files through a link.
func TestALinksUploadGoesOnWhenItsConnectionDiedSilently(t *testing.T) {
	owner, root := quietClient(t, 100*time.Millisecond)
	box := owner.mkdir(root, "Inbox")
	l := owner.link(box.ID, `{"allow_upload":true}`)
	a := owner.anon()
	first, rest := strings.Repeat("a", 64<<10), strings.Repeat("b", 64<<10)
	loc := a.expect(a.do("POST", pub(l.Token, "/uploads"), "", "Tus-Resumable", "1.0.0", "Upload-Length", fmt.Sprint(len(first+rest)),
		"Upload-Metadata", meta("filename", "photo.jpg")), 201).Header.Get("Location")
	startDeadLine(t, a, loc, first)
	time.Sleep(200 * time.Millisecond)
	a.expect(patch(a, loc, rest, len(first)), 204)
	got := owner.expect(owner.do("GET", "/api/v1/nodes/"+childID(t, owner, box.ID, "photo.jpg")+"/content", ""), 200)
	if string(got.body) != first+rest {
		t.Fatalf("content differs (%d bytes)", len(got.body))
	}
}
