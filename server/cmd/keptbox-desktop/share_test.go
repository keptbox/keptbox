package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// shareWorld is the program signed in at a server that takes files; fail are the names it refuses.
type shareWorld struct {
	u    *ui
	mu   sync.Mutex
	got  map[string]string // folder/name to content
	fail map[string]bool
	turn []func()      // what waits for the window's turn
	hold chan struct{} // an upload waits for it
}

func newShareWorld(t *testing.T, more string) *shareWorld {
	t.Helper()
	a := test.NewApp()
	was := taking.Load()
	w := &shareWorld{got: map[string]string{}, fail: map[string]bool{}}
	take(func(f func()) { w.mu.Lock(); defer w.mu.Unlock(); w.turn = append(w.turn, f) })
	t.Cleanup(func() { taking.Store(was); test.NewApp() })
	t.Setenv("HOME", t.TempDir())
	type up struct{ to, name string }
	ups := map[string]up{}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, q *http.Request) {
		p := strings.TrimPrefix(q.URL.Path, "/api/v1")
		if strings.HasPrefix(p, "/uploads/") && w.hold != nil {
			select {
			case <-w.hold:
			case <-q.Context().Done():
				return
			}
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		switch {
		case p == "/me":
			fmt.Fprint(rw, `{"root_id":"root"}`)
		case p == "/disks":
			fmt.Fprint(rw, `{"items":[]}`)
		case p == "/uploads":
			meta := map[string]string{}
			for _, kv := range strings.Split(q.Header.Get("Upload-Metadata"), ",") {
				k, v, _ := strings.Cut(kv, " ")
				b, _ := base64.StdEncoding.DecodeString(v)
				meta[k] = string(b)
			}
			if w.fail[meta["filename"]] {
				rw.WriteHeader(http.StatusInsufficientStorage)
				fmt.Fprint(rw, `{"error":{"code":"no_space","message":"There is not enough room."}}`)
				return
			}
			id := fmt.Sprint(len(ups))
			ups[id] = up{meta["parent_id"], meta["filename"]}
			rw.Header().Set("Location", "/api/v1/uploads/"+id)
			rw.WriteHeader(http.StatusCreated)
		case strings.HasPrefix(p, "/uploads/"):
			b, _ := io.ReadAll(q.Body)
			at := ups[strings.TrimPrefix(p, "/uploads/")]
			w.got[at.to+"/"+at.name] = string(b)
			rw.Header().Set("Kept-Node-Id", "n")
			rw.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(p, "/children") && q.Method == http.MethodPost:
			var in struct{ Name string }
			json.NewDecoder(q.Body).Decode(&in)
			json.NewEncoder(rw).Encode(map[string]any{"id": "d-" + in.Name, "name": in.Name, "kind": "dir"})
		case strings.HasSuffix(p, "/children"):
			fmt.Fprint(rw, `{"items":[{"id":"docs","name":"Documents","kind":"dir"}]}`)
		case p == "/nodes/gone":
			rw.WriteHeader(http.StatusNotFound)
			fmt.Fprint(rw, `{"error":{"code":"not_found","message":"Not found."}}`)
		case strings.HasPrefix(p, "/nodes/"):
			fmt.Fprintf(rw, `{"id":%q,"name":"x","kind":"dir"}`, strings.TrimPrefix(p, "/nodes/"))
		default:
			http.Error(rw, "{}", http.StatusNotFound)
		}
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	file := filepath.Join(t.TempDir(), "desktop.json")
	os.WriteFile(file, []byte(`{"server":"`+srv.URL+`","token":"t","username":"ada"`+more+`}`), 0o600)
	c, err := desktop.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	w.u = newUI(a, c)
	return w
}

// until runs the window's turns until the page says want.
func (w *shareWorld) until(t *testing.T, p *sharePage, want string) {
	t.Helper()
	for range 500 {
		w.turns()
		if strings.Contains(linesIn(p.w.Content()), want) || strings.Contains(p.wrong.said.Text, want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %q in %s (%s)", want, linesIn(p.w.Content()), p.wrong.said.Text)
}

func (w *shareWorld) turns() {
	w.mu.Lock()
	now := w.turn
	w.turn = nil
	w.mu.Unlock()
	for _, f := range now {
		f()
	}
}

func shareFile(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSharedFilesGoWhereThePersonSays(t *testing.T) {
	w := newShareWorld(t, "")
	a, b := shareFile(t, "a.txt", "aa"), shareFile(t, "b.txt", "b")
	p := w.u.share([]string{a, b})
	w.until(t, p, "a.txt")
	w.until(t, p, "3 B")
	w.until(t, p, T("My files"))
	if w.mu.Lock(); len(w.got) != 0 {
		t.Fatalf("sent before it was asked for: %v", w.got)
	}
	w.mu.Unlock()
	p.goesTo("docs", "My files / Documents")
	test.Tap(buttonIn(t, p.w.Content(), T("Upload"), 0))
	w.until(t, p, T("Uploaded"))
	if w.got["docs/a.txt"] != "aa" || w.got["docs/b.txt"] != "b" || len(w.got) != 2 {
		t.Fatalf("%v", w.got)
	}
	// The next time it is the same folder.
	next := w.u.share([]string{a})
	w.until(t, next, "My files / Documents")
	if next.to != "docs" {
		t.Errorf("to %q", next.to)
	}
}

func TestTheFolderOfLastTimeIsGone(t *testing.T) {
	w := newShareWorld(t, `,"send_to":{"id":"gone","path":"My files / Old"}`)
	p := w.u.share([]string{shareFile(t, "a.txt", "aa")})
	for range 300 {
		if w.turns(); p.to != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if p.to != "root" || strings.Contains(linesIn(p.w.Content()), "Old") {
		t.Fatalf("to %q: %s", p.to, linesIn(p.w.Content()))
	}
}

func TestWhatDidNotGoIsSaidAndSentAgain(t *testing.T) {
	w := newShareWorld(t, "")
	w.fail["big.bin"] = true
	p := w.u.share([]string{shareFile(t, "a.txt", "aa"), shareFile(t, "big.bin", "bbb")})
	w.until(t, p, T("My files"))
	w.until(t, p, "a.txt")
	test.Tap(buttonIn(t, p.w.Content(), T("Upload"), 0))
	w.until(t, p, "big.bin")
	w.until(t, p, TS("There is not enough room."))
	w.mu.Lock()
	delete(w.fail, "big.bin")
	delete(w.got, "root/a.txt")
	w.mu.Unlock()
	test.Tap(buttonIn(t, p.w.Content(), T("Try again"), 0))
	w.until(t, p, T("Uploaded")+"  ·  "+howMany(2))
	if w.got["root/big.bin"] != "bbb" || len(w.got) != 1 {
		t.Fatalf("%v", w.got)
	}
}

func TestStoppingWhatIsOnItsWay(t *testing.T) {
	w := newShareWorld(t, "")
	w.hold = make(chan struct{})
	p := w.u.share([]string{shareFile(t, "a.txt", "aa")})
	w.until(t, p, T("My files"))
	w.until(t, p, "2 B")
	test.Tap(buttonIn(t, p.w.Content(), T("Upload"), 0))
	w.until(t, p, fmt.Sprintf(T("%d of %d"), 0, 1))
	test.Tap(buttonIn(t, p.w.Content(), T("Cancel"), 0))
	for range 300 {
		if w.turns(); !p.goes {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if p.goes || p.shut || p.wrong.said.Text != "" {
		t.Fatalf("goes %v, shut %v, %q", p.goes, p.shut, p.wrong.said.Text)
	}
	close(w.hold) // and once more, from the same window
	test.Tap(buttonIn(t, p.w.Content(), T("Upload"), 0))
	w.until(t, p, T("Uploaded"))
	if w.got["root/a.txt"] != "aa" {
		t.Fatalf("%v", w.got)
	}
}

func TestClosingTheWindowDoesNotStopIt(t *testing.T) {
	w := newShareWorld(t, "")
	w.hold = make(chan struct{})
	p := w.u.share([]string{shareFile(t, "a.txt", "aa")})
	w.until(t, p, T("My files"))
	w.until(t, p, "2 B")
	test.Tap(buttonIn(t, p.w.Content(), T("Upload"), 0))
	p.close()
	close(w.hold)
	test.AssertNotificationSent(t, fyne.NewNotification(T("Uploaded"), howMany(1)+"  ·  "+T("My files")), func() {
		for range 300 {
			if w.turns(); p.done {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
	if w.got["root/a.txt"] != "aa" {
		t.Fatalf("%v", w.got)
	}
}

func TestSharingFirstNeedsASignIn(t *testing.T) {
	a := test.NewApp()
	t.Cleanup(func() { test.NewApp() })
	t.Setenv("HOME", t.TempDir())
	c, err := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	u := newUI(a, c)
	u.hidden = true
	if p := u.share([]string{"/x"}); p != nil || u.hidden {
		t.Fatal("no sign in asked")
	}
}

// The look of it: KEPT_DESK_LOOK.
func TestTheSharePageDraws(t *testing.T) {
	out := os.Getenv("KEPT_DESK_LOOK")
	for _, look := range []string{"light", "dark"} {
		w := newShareWorld(t, "")
		w.u.a.Settings().SetTheme(keptTheme{look: look})
		var chosen []string
		for _, n := range []string{"Beach at sunset.jpg", "Contract.pdf", "Holiday film.mp4", "Notes.txt", "Songs.zip", "Budget.xlsx"} {
			chosen = append(chosen, shareFile(t, n, strings.Repeat("x", 4000*len(n))))
		}
		w.fail["Budget.xlsx"] = true
		p := w.u.share(chosen)
		shot := func(name string) {
			if out == "" {
				return
			}
			p.w.Resize(fyne.NewSize(480, p.w.Content().MinSize().Height))
			p.w.Content().Refresh()
			p.w.Content().Refresh()
			savePNG(t, filepath.Join(out, name+"-"+look+".png"), p.w.Canvas().Capture())
		}
		w.until(t, p, T("My files"))
		w.until(t, p, "Contract.pdf")
		shot("share-1")
		p.sending(true)
		p.says(desktop.SendProgress{Done: 2, Sent: 90_000, Name: "Holiday film.mp4"})
		shot("share-2")
		p.sending(false)
		test.Tap(buttonIn(t, p.w.Content(), T("Upload"), 0))
		w.until(t, p, "Budget.xlsx")
		w.until(t, p, TS("There is not enough room."))
		shot("share-3")
		w.mu.Lock()
		w.fail = map[string]bool{}
		w.mu.Unlock()
		test.Tap(buttonIn(t, p.w.Content(), T("Try again"), 0))
		w.until(t, p, T("Uploaded"))
		shot("share-4")
	}
}

func savePNG(t *testing.T, name string, img image.Image) {
	t.Helper()
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}
