package api_test

import (
	"bufio"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/api"
)

// Half a sentence on a connection, or an answer that nobody takes, does not hold it for good, unless it is somebody who may.
func TestAStrangerDoesNotHoldAConnectionForGood(t *testing.T) {
	api.HurryStrangers(t, 300*time.Millisecond, time.Second)
	c := newClient(t)
	root := c.setup()
	login, secret, _ := c.appPassword("a program")
	upload := c.begun(10, "filename", "slow.txt", "parent_id", root)
	_, sent := c.anon().linkUpload(c.link(c.mkdir(root, "Shared").ID, `{"allow_upload":true}`).Token, "a.txt", 10)
	say := func(words string) (net.Conn, *bufio.Reader) {
		t.Helper()
		k, err := net.Dial("tcp", strings.TrimPrefix(c.url, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { k.Close() })
		if _, err := io.WriteString(k, words); err != nil {
			t.Fatal(err)
		}
		return k, bufio.NewReader(k)
	}
	// ends says whether the server lets go of the connection; what it says before that does not matter.
	ends := func(k net.Conn, within time.Duration) bool {
		k.SetReadDeadline(time.Now().Add(within))
		_, err := io.Copy(io.Discard, k)
		return !errors.Is(err, os.ErrDeadlineExceeded)
	}
	for what, words := range map[string]string{
		"a sign-in":            "POST /api/v1/auth/login HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 500\r\n\r\n{\"login\"",
		"one in pieces":        "POST /api/v1/auth/login HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nTransfer-Encoding: chunked\r\n\r\n5\r\n{\"log",
		"signed in, he says":   "POST /api/v1/nodes/x/children HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer no\r\nContent-Length: 500\r\n\r\n{",
		"WebDAV":               "PROPFIND /dav/ HTTP/1.1\r\nHost: x\r\nAuthorization: Basic eDp5\r\nContent-Length: 500\r\n\r\n<",
		"a link that is none":  "POST /api/v1/public/abcdefgh/unlock HTTP/1.1\r\nHost: x\r\nContent-Length: 500\r\n\r\n{",
		"an address not there": "POST /api/v1/nothing HTTP/1.1\r\nHost: x\r\nContent-Length: 500\r\n\r\n{",
	} {
		if k, _ := say(words); !ends(k, 5*time.Second) {
			t.Errorf("%s: still held", what)
		}
	}
	// Asks for the page again and again and takes nothing, until it no longer gets on; the time counts from there. The system's own buffers stay
	// as they are: with a very small one the two ends could lose each other's packets, and the server waited for a request, not for its answer
	// to be taken (GitHub's machines, 2026-12-28). For a connection that only waits, kept has ReadHeaderTimeout and IdleTimeout.
	k, _ := say("")
	err := error(nil)
	for err == nil {
		k.SetWriteDeadline(time.Now().Add(30 * time.Second))
		_, err = io.WriteString(k, "GET /favicon.svg HTTP/1.1\r\nHost: x\r\n\r\n")
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		t.Error("an answer nobody takes: still held")
	}

	// Who may takes their time: in the middle of a file, and on a connection on which a stranger's request came before.
	session, basic := "Cookie: kept_session="+c.cookie(), "Authorization: Basic "+base64.StdEncoding.EncodeToString([]byte(login+":"+secret))
	const tus = "Tus-Resumable: 1.0.0\r\nUpload-Offset: 0\r\nContent-Type: application/offset+octet-stream"
	for what, ask := range map[string][4]string{
		"an upload":                {"PATCH " + upload, session + "\r\n" + tus, "12345", "67890"},
		"an upload through a link": {"PATCH " + sent, tus, "12345", "67890"},
		"WebDAV":                   {"PUT /dav/slow-dav.txt", basic, "12345", "67890"},
		"a new folder":             {"POST /api/v1/nodes/" + root + "/children", session + "\r\nSec-Fetch-Site: same-origin", `{"name":"slow",`, `"kind":"dir"}`},
	} {
		k, answers := say("GET /api/v1/health HTTP/1.1\r\nHost: x\r\n\r\n")
		if res, err := http.ReadResponse(answers, nil); err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("%s: %v", what, err)
		} else {
			io.Copy(io.Discard, res.Body)
		}
		fmt.Fprintf(k, "%s HTTP/1.1\r\nHost: x\r\n%s\r\nContent-Length: %d\r\n\r\n%s", ask[0], ask[1], len(ask[2])+len(ask[3]), ask[2])
		time.Sleep(1300 * time.Millisecond)
		io.WriteString(k, ask[3])
		k.SetReadDeadline(time.Now().Add(5 * time.Second))
		res, err := http.ReadResponse(answers, nil)
		if err != nil || res.StatusCode/100 != 2 {
			t.Errorf("%s, slowly: %v %v", what, res, err)
		}
	}
	// And so does what they fetch.
	big := c.tusUpload(root, "film.bin", strings.Repeat("a film, paused. ", 1<<20))
	k, answers := say("GET /api/v1/nodes/" + big + "/content HTTP/1.1\r\nHost: x\r\n" + session + "\r\n\r\n")
	time.Sleep(1500 * time.Millisecond)
	k.SetReadDeadline(time.Now().Add(20 * time.Second))
	res, err := http.ReadResponse(answers, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := io.Copy(io.Discard, res.Body); err != nil || n != 16<<20 {
		t.Errorf("a film paused for a while: %d bytes, %v", n, err)
	}
}
