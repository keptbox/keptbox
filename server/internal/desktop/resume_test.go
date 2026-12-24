package desktop_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// wire watches the uploads on their way to the server, and cuts the line in the middle of one.
type wire struct {
	mu      sync.Mutex
	begun   int     // uploads begun
	from    []int64 // where each piece sent began
	sent    int64   // bytes of files that went
	cutAt   int64   // cut the first request after this many bytes; 0 never
	cut     func()  // runs as it is cut
	refuse  int     // the status every question about an upload is answered with; 0 asks the server
	dropped []string
}

type cutBody struct {
	io.ReadCloser
	w *wire
}

func (b cutBody) Read(p []byte) (int, error) {
	b.w.mu.Lock()
	at, sent, cut := b.w.cutAt, b.w.sent, b.w.cut
	b.w.mu.Unlock()
	if at > 0 && sent >= at {
		if cut != nil {
			cut()
		}
		time.Sleep(200 * time.Millisecond) // the server has what came
		return 0, errors.New("the line was cut")
	}
	if len(p) > 64<<10 {
		p = p[:64<<10]
	}
	n, err := b.ReadCloser.Read(p)
	b.w.mu.Lock()
	b.w.sent += int64(n)
	b.w.mu.Unlock()
	return n, err
}

func (w *wire) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasPrefix(r.URL.Path, "/api/v1/uploads") {
		w.mu.Lock()
		switch r.Method {
		case http.MethodPost:
			w.begun++
		case http.MethodDelete:
			w.dropped = append(w.dropped, r.URL.Path)
		case http.MethodHead:
			if w.refuse != 0 {
				w.mu.Unlock()
				return &http.Response{StatusCode: w.refuse, Body: http.NoBody, Header: http.Header{}, Request: r}, nil
			}
		case http.MethodPatch:
			at, _ := strconv.ParseInt(r.Header.Get("Upload-Offset"), 10, 64)
			w.from = append(w.from, at)
			r = r.Clone(r.Context())
			r.Body = cutBody{r.Body, w}
		}
		w.mu.Unlock()
	}
	return http.DefaultTransport.RoundTrip(r)
}

func (w *wire) heal() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cutAt, w.begun, w.sent, w.from = 0, 0, 0, nil
}

const mb = 1 << 20

func big(n int, seed byte) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i>>8) ^ byte(i) ^ seed
	}
	return string(b)
}

var bigTime = time.Now().Add(-24 * time.Hour).Truncate(time.Second)

// writeBig writes big.bin, each time a second newer. world.write dates a file later by its size: too far ahead for these.
func writeBig(w *world, content string) {
	w.t.Helper()
	p := filepath.Join(w.local, "big.bin")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
	bigTime = bigTime.Add(time.Second)
	os.Chtimes(p, bigTime, bigTime)
}

// halfSent sends big.bin and stops in the middle, as the program quit there, and starts the engine again.
func halfSent(t *testing.T, size int) (*world, *wire) {
	t.Helper()
	w, line := newWorld(t), &wire{}
	w.r = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: line})
	w.engine()
	writeBig(w, big(size, 0))
	ctx, quit := context.WithCancel(w.ctx)
	line.cutAt, line.cut = int64(size)/2, quit
	w.e.Sync(ctx)
	if ctx.Err() == nil || len(w.there()) != 0 {
		t.Fatal("not cut in the middle")
	}
	line.heal()
	w.engine()
	return w, line
}

// A big file cut off by the program's end goes on from where it was, in the next run.
func TestABigUploadGoesOnAfterTheProgramStartsAgain(t *testing.T) {
	w, line := halfSent(t, 24*mb)
	w.sync()
	w.same()
	if line.begun != 0 || len(line.from) == 0 || line.from[0] < 8*mb || line.sent > 16*mb {
		t.Fatalf("began again: %d begun, from %v, %d bytes", line.begun, line.from, line.sent)
	}
	// And it is forgotten: another file of that name begins anew.
	line.heal()
	writeBig(w, big(24*mb, 9))
	w.sync()
	w.same()
	if line.begun != 1 || line.from[0] != 0 {
		t.Fatalf("%d begun, from %v", line.begun, line.from)
	}
}

// Changed while it was cut off, it is another file: sent from its beginning, and the half on the server let go.
func TestAChangedFileDoesNotGoOnFromTheOldOne(t *testing.T) {
	w, line := halfSent(t, 24*mb)
	writeBig(w, big(24*mb, 5))
	w.sync()
	w.same()
	if line.begun != 1 || line.from[0] != 0 || len(line.dropped) != 1 {
		t.Fatalf("%d begun, from %v, %d dropped", line.begun, line.from, len(line.dropped))
	}
}

// The same bytes under a newer time are the same file: only the time is another, and it must arrive too.
func TestAFileTouchedMeanwhileArrivesWithItsNewTime(t *testing.T) {
	w, line := halfSent(t, 24*mb)
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(filepath.Join(w.local, "big.bin"), at, at); err != nil {
		t.Fatal(err)
	}
	w.sync()
	w.same()
	if got := findChild(w, w.synced.ID, "big.bin"); got.Mtime != at.UnixMilli() {
		t.Fatalf("%d there, %d here, %d begun", got.Mtime, at.UnixMilli(), line.begun)
	}
}

// The server let the upload go (a week passed): it begins again. The server not answering is not that:
// the place is kept for the next pass.
func TestAnUploadTheServerForgotBeginsAgain(t *testing.T) {
	w, line := halfSent(t, 24*mb)
	line.refuse = 503
	rep, _ := w.e.Sync(w.ctx)
	if len(rep.Problems) == 0 || line.begun != 0 || len(line.from) != 0 {
		t.Fatalf("%v, %d begun, from %v", rep.Problems, line.begun, line.from)
	}
	line.refuse = 0
	w.sync()
	if line.begun != 0 || line.from[0] == 0 {
		t.Fatalf("%d begun, from %v", line.begun, line.from)
	}
	w.same()

	w, line = halfSent(t, 24*mb)
	line.refuse = 404
	rep, err := w.e.Sync(w.ctx)
	if err != nil || len(rep.Problems) != 0 || line.begun != 1 || line.from[0] != 0 {
		t.Fatalf("%v %v, %d begun, from %v", err, rep.Problems, line.begun, line.from)
	}
	w.same()
}

// A replacement goes on too, but never over what somebody else changed there meanwhile.
func TestAReplacementCutOffDoesNotOverwriteANewerOne(t *testing.T) {
	w, line := newWorld(t), &wire{}
	w.r = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: line})
	w.engine()
	w.write("big.bin", "first")
	w.sync()
	writeBig(w, big(24*mb, 0))
	ctx, quit := context.WithCancel(w.ctx)
	line.cutAt, line.cut = 12*mb, quit
	w.e.Sync(ctx)
	line.heal()
	other := desktop.NewRemote(w.url, w.r.Token(), nil)
	n := findChild(w, w.synced.ID, "big.bin")
	if _, err := other.Upload(w.ctx, w.synced.ID, "big.bin", strings.NewReader("theirs"), 6, time.Now(), &desktop.Entry{NodeID: n.ID, Rev: n.Rev}); err != nil {
		t.Fatal(err)
	}
	w.engine()
	w.sync()
	w.sync()
	w.same()
	there := w.there()
	if there["big.bin"] != "theirs" || len(there) != 2 {
		t.Fatalf("%d there, %d bytes", len(there), len(there["big.bin"]))
	}
	for name, content := range there {
		if name != "big.bin" && content != big(24*mb, 0) {
			t.Fatalf("mine is lost: %s", name)
		}
	}
}

// Renamed there and back meanwhile, the file is at a newer revision with the same bytes: the half sent against
// the old one is not gone on with, for the server would refuse it at its end, and mine would become a conflict.
func TestAReplacementCutOffIsSentAgainstTheRevisionThereNow(t *testing.T) {
	w, line := newWorld(t), &wire{}
	w.r = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: line})
	w.engine()
	w.write("big.bin", "first")
	w.sync()
	writeBig(w, big(24*mb, 0))
	ctx, quit := context.WithCancel(w.ctx)
	line.cutAt, line.cut = 12*mb, quit
	w.e.Sync(ctx)
	line.heal()
	n := findChild(w, w.synced.ID, "big.bin")
	away, err := w.r.Move(w.ctx, n.ID, w.synced.ID, "other.bin", n.Rev)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.r.Move(w.ctx, n.ID, w.synced.ID, "big.bin", away.Rev); err != nil {
		t.Fatal(err)
	}
	w.engine()
	w.sync()
	w.same()
	if there := w.there(); len(there) != 1 || line.begun != 1 || line.from[0] != 0 {
		t.Fatalf("%v there, %d begun, from %v", keys(there), line.begun, line.from)
	}
}

// The work a pass tells of ends with all of it done, never beyond, and nothing counted twice.
func TestTheWorkAddsUp(t *testing.T) {
	w := newWorld(t)
	for i := range 6 {
		os.WriteFile(filepath.Join(w.local, strconv.Itoa(i)+".txt"), []byte(strings.Repeat("x", 10*i)), 0o644)
	}
	w.upload(w.synced, "there.txt", "from there")
	var last desktop.Work
	steps := 0
	w.e.Work = func(k desktop.Work) {
		if k == (desktop.Work{}) {
			return // the pass's end
		}
		if k.FilesDone != steps || k.FilesDone > k.Files || k.BytesDone > k.Bytes {
			t.Errorf("step %d: %+v", steps, k)
		}
		steps++
		last = k
	}
	w.sync()
	if last != (desktop.Work{Files: 7, FilesDone: 7, Bytes: 160, BytesDone: 160}) {
		t.Fatalf("%+v", last)
	}
}
