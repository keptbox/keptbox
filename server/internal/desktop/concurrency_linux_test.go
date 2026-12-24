package desktop

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse"
)

func viewEngine(t *testing.T) *Engine {
	t.Helper()
	e, err := NewEngine(Folder{Local: t.TempDir(), State: filepath.Join(t.TempDir(), "state"), OnDemand: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestTransferWaitsForOwnPath(t *testing.T) {
	e := viewEngine(t)
	v := e.View()
	root := fuse.InHeader{NodeId: 1}
	start := func(p string) (chan struct{}, chan struct{}) {
		resume, started, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		go func() {
			e.mu.Lock()
			defer close(done)
			defer e.mu.Unlock()
			e.transfer(p, func() error { close(started); <-resume; return nil })
		}()
		<-started
		return resume, done
	}
	a, adone := start("a/file")
	b, bdone := start("b")
	mkdir := func(p string) <-chan fuse.Status {
		done := make(chan fuse.Status, 1)
		go func() { done <- v.Mkdir(nil, &fuse.MkdirIn{InHeader: root, Mode: 0700}, p, &fuse.EntryOut{}) }()
		return done
	}
	x, y := mkdir("a"), mkdir("b")
	select {
	case <-x:
		t.Error("first reservation lost")
	case <-y:
		t.Error("second reservation lost")
	case <-time.After(50 * time.Millisecond):
	}
	close(a)
	<-adone
	select {
	case code := <-x:
		if code != fuse.OK {
			t.Error(code)
		}
	case <-y:
		t.Error("wrong waiter woke")
	case <-time.After(time.Second):
		t.Error("first waiter stuck")
	}
	close(b)
	<-bdone
	select {
	case code := <-y:
		if code != fuse.OK {
			t.Error(code)
		}
	case <-time.After(time.Second):
		t.Error("second waiter stuck")
	}
}

type viewTransport func(*http.Request) (*http.Response, error)

func (f viewTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUnrelatedOnlineOpen(t *testing.T) {
	for _, op := range []string{"download", "journal", "listing", "move", "copy", "state"} {
		t.Run(op, func(t *testing.T) {
			e := viewEngine(t)
			for _, p := range []string{"a", "b"} {
				e.base[p] = Entry{NodeID: p, Online: true, Size: 1}
			}
			e.publish(false)
			if err := e.prepare(); err != nil {
				t.Fatal(err)
			}
			v := e.ViewWithLink(func(string, string) error { return syscall.EPERM })
			root := fuse.InHeader{NodeId: 1}
			started, resume := make(chan struct{}), make(chan struct{})
			pause := func() { close(started); <-resume }
			e.tempWriter = func(f *os.File) io.Writer {
				if op == "copy" && strings.Contains(f.Name(), "/trash/") || op == "state" && strings.HasPrefix(filepath.Base(f.Name()), ".state-") {
					select {
					case <-started:
					default:
						pause()
					}
				}
				return f
			}
			e.R = NewRemote("http://test", "", &http.Client{Transport: viewTransport(func(r *http.Request) (*http.Response, error) {
				p := r.URL.Path
				if op == "download" && strings.HasSuffix(p, "/a/content") || op == "journal" && strings.HasSuffix(p, "/changes") || op == "listing" && strings.HasSuffix(p, "/children") || op == "move" && r.Method == "PATCH" {
					pause()
				}
				body := "x"
				if !strings.HasSuffix(p, "/content") {
					body = `{"id":"` + filepath.Base(p) + `","size":1,"items":[{"name":"a","id":"a","size":1},{"name":"b","id":"b","size":1}]}`
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})})
			if op == "copy" {
				for _, p := range []string{"old", "new"} {
					if err := os.WriteFile(e.abs(p), []byte(p), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			var entry fuse.EntryOut
			if code := v.Lookup(nil, &root, "b", &entry); code != fuse.OK {
				t.Fatal(code)
			}
			done := make(chan error, 1)
			go func() {
				switch op {
				case "download":
					done <- e.Fetch(context.Background(), "a")
				case "journal", "listing":
					_, err := e.Sync(context.Background())
					done <- err
				case "move", "copy":
					from, to := "a", "moved"
					if op == "copy" {
						from, to = "new", "old"
					}
					if code := v.Rename(nil, &fuse.RenameIn{InHeader: root, Newdir: 1}, from, to); code != fuse.OK {
						done <- syscall.Errno(code)
					} else {
						done <- nil
					}
				case "state":
					e.mu.Lock()
					err := e.save()
					e.mu.Unlock()
					done <- err
				}
			}()
			select {
			case <-started:
			case err := <-done:
				t.Fatal("didn't pause", err)
			case <-time.After(3 * time.Second):
				t.Fatal("no pause")
			}
			opened := make(chan fuse.Status, 1)
			go func() {
				h := fuse.InHeader{NodeId: entry.NodeId}
				var out fuse.OpenOut
				code := v.Open(nil, &fuse.OpenIn{InHeader: h}, &out)
				if code == fuse.OK {
					v.Release(nil, &fuse.ReleaseIn{InHeader: h, Fh: out.Fh})
				}
				opened <- code
			}()
			select {
			case code := <-opened:
				if code != fuse.OK {
					t.Error(code)
				}
			case <-time.After(time.Second):
				t.Error("unrelated open blocked")
				close(resume)
				<-done
				<-opened
				return
			}
			close(resume)
			if err := <-done; err != nil {
				t.Error(err)
			}
			restarted, err := NewEngine(e.F, e.R)
			if err != nil {
				t.Fatal(err)
			}
			if restarted.base["b"].Online || restarted.base["b"].NodeID != "b" {
				t.Error("concurrent state write lost the open")
			}
		})
	}
}

func TestWindowInterruptsPass(t *testing.T) {
	for _, op := range []string{"add", "resolve", "forget"} {
		t.Run(op, func(t *testing.T) {
			c, err := Open(filepath.Join(t.TempDir(), "settings"))
			if err != nil {
				t.Fatal(err)
			}
			started, resume := make(chan struct{}), make(chan struct{})
			c.remote = NewRemote("http://test", "", &http.Client{Transport: viewTransport(func(r *http.Request) (*http.Response, error) {
				if strings.HasSuffix(r.URL.Path, "/changes") {
					close(started)
					select {
					case <-resume:
					case <-r.Context().Done():
						return nil, r.Context().Err()
					}
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			})})
			c.s.Folders = []Pair{{Local: t.TempDir(), RemoteID: "a"}}
			review := &DeletionReview{}
			e := viewEngine(t)
			e.review = review
			c.engines["b"] = e
			var trouble bool
			c.OnChange(func(s Status) {
				if s.State == Trouble || len(s.Failures) > 0 || strings.Contains(s.Err, "canceled") {
					trouble = true
				}
			})
			finished := make(chan struct{})
			go func() { c.Pass(t.Context()); close(finished) }()
			<-started
			action := make(chan error, 1)
			local := t.TempDir()
			go func() {
				switch op {
				case "add":
					action <- c.Choose(local, "new", "new")
				case "resolve":
					action <- c.ResolveDeletions("b", review, true)
				case "forget":
					action <- c.Forget("a")
				}
			}()
			select {
			case err := <-action:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(time.Second):
				t.Error("window waited for pass")
				close(resume)
				<-action
			}
			<-finished
			if trouble || c.Status().State == Syncing {
				t.Error("interruption reported", c.Status())
			}
		})
	}
}

func TestTruncateAndCopyModes(t *testing.T) {
	e := viewEngine(t)
	mode := os.FileMode(0755)
	for _, p := range []string{"real", "script"} {
		e.base[p] = Entry{Online: true, NodeID: p, LocalMode: &mode}
	}
	e.publish(false)
	for _, p := range []string{"real", "new", "old"} {
		if err := os.WriteFile(e.abs(p), []byte("contents"), mode); err != nil {
			t.Fatal(err)
		}
	}
	v := e.ViewWithLink(func(string, string) error { return syscall.EPERM })
	root := fuse.InHeader{NodeId: 1}
	check := func(p string, size int64) {
		fi, err := os.Stat(e.abs(p))
		if err != nil || fi.Mode().Perm() != mode || fi.Size() != size {
			t.Error(p, fi, err)
		}
	}
	for _, p := range []string{"script", "real"} {
		var out fuse.EntryOut
		if code := v.Lookup(nil, &root, p, &out); code != fuse.OK {
			t.Fatal(code)
		}
		var in fuse.SetAttrIn
		in.NodeId = out.NodeId
		in.Valid = fuse.FATTR_SIZE
		if code := v.SetAttr(nil, &in, &fuse.AttrOut{}); code != fuse.OK {
			t.Error(p, code)
		}
		check(p, 0)
	}
	if code := v.Rename(nil, &fuse.RenameIn{InHeader: root, Newdir: 1}, "new", "old"); code != fuse.OK {
		t.Fatal(code)
	}
	matches, _ := filepath.Glob(e.abs(".keptbox/trash/*/old"))
	if len(matches) != 1 {
		t.Fatal(matches)
	}
	check(relOf(e.F.Local, matches[0]), int64(len("contents")))
}

func TestRemoveOnlyShownCopies(t *testing.T) {
	e := viewEngine(t)
	e.F.RemoteID = "a"
	c, err := Open(filepath.Join(t.TempDir(), "settings"))
	if err != nil {
		t.Fatal(err)
	}
	c.s.Folders = []Pair{{Local: e.F.Local, RemoteID: "a", OnDemand: true}}
	c.engines["a"] = e
	v := e.View()
	unlink := func(p string) {
		if err := os.WriteFile(e.abs(p), []byte("only"), 0600); err != nil {
			t.Fatal(err)
		}
		if code := v.Unlink(nil, &fuse.InHeader{NodeId: 1}, p); code != fuse.OK {
			t.Fatal(code)
		}
	}
	unlink("first")
	shown := c.SafetyCopies(e.F.Local)
	if len(shown.Paths()) != 1 || shown.Bytes() != 4 {
		t.Fatal(shown)
	}
	unlink("later")
	if err := c.RemoveCopies(shown); err != nil {
		t.Fatal(err)
	}
	left := c.SafetyCopies(e.F.Local)
	if len(left.Paths()) != 1 || filepath.Base(left.Paths()[0]) != "later" {
		t.Fatal(left)
	}
	name := e.abs(left.Paths()[0])
	if err := os.WriteFile(name, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if c.RemoveCopies(left) == nil {
		t.Fatal("accepted stale confirmation")
	}
	if got, _ := os.ReadFile(name); string(got) != "changed" {
		t.Fatal("lost edit")
	}
	victim := filepath.Join(t.TempDir(), "later")
	if err := os.WriteFile(victim, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(name)
	if err := os.Rename(dir, dir+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(victim), dir); err != nil {
		t.Fatal(err)
	}
	if c.RemoveCopies(left) == nil {
		t.Fatal("followed a link")
	}
	if got, _ := os.ReadFile(victim); string(got) != "outside" {
		t.Fatal("touched unrelated file")
	}
}

func TestWhyVerificationKeptFile(t *testing.T) {
	for _, why := range []string{"2 minutes", "16", "duplicate"} {
		r := NewRemote("http://test", "", &http.Client{Transport: viewTransport(func(req *http.Request) (*http.Response, error) {
			body := `{"items":[]}`
			switch why {
			case "2 minutes":
				return nil, context.DeadlineExceeded
			case "duplicate":
				if strings.HasSuffix(req.URL.Path, "/content") {
					return nil, io.ErrUnexpectedEOF
				}
				body = `{"items":[{"sha256":"sum","size":4,"id":"other"}]}`
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})})
		if err := r.verifyCopy(t.Context(), Node{Size: 4, ID: "file"}, "sum"); err == nil || !strings.Contains(strings.ToLower(err.Error()), why) {
			t.Errorf("missing %q: %v", why, err)
		}
	}
}

func TestConcurrentOpensRespectReserve(t *testing.T) {
	e := viewEngine(t)
	e.Space(1_000_000_001, 2_000_000_000)
	for _, p := range []string{"one", "two"} {
		e.base[p] = Entry{Online: true, NodeID: p, Size: 1}
	}
	started, resume := make(chan struct{}), make(chan struct{})
	e.R = NewRemote("http://test", "", &http.Client{Transport: viewTransport(func(r *http.Request) (*http.Response, error) {
		p := r.URL.Path
		if strings.HasSuffix(p, "/one/content") {
			close(started)
			<-resume
		}
		body := "x"
		if !strings.HasSuffix(p, "/content") {
			body = `{"id":"` + filepath.Base(p) + `","size":1}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})})
	done := make(chan error, 1)
	go func() { done <- e.Fetch(t.Context(), "one") }()
	<-started
	if err := e.Fetch(t.Context(), "two"); err != errReserve {
		t.Error("spent reserve", err)
	}
	close(resume)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestTrashRestoredDuringCheck(t *testing.T) {
	e := viewEngine(t)
	if err := os.WriteFile(e.abs("sent"), []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	const hash = "6437b3ac38465133ffb63b75273a8db548c558465d79db03fd359c6cd5bd9d85"
	e.base["sent"] = Entry{Hash: hash, Size: 3, NodeID: "n"}
	if err := e.trash("sent"); err != nil {
		t.Fatal(err)
	}
	restored := false
	e.R = NewRemote("http://test", "", &http.Client{Transport: viewTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"items":[]}`
		if strings.HasSuffix(r.URL.Path, "/verify") {
			restored = true
			body = `{"items":[{"id":"n","size":3,"sha256":"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"}]}`
		} else if !restored {
			body = `{"items":[{"id":"n","size":3,"kind":"file","content_hash":"` + hash + `"}]}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})})
	e.mu.Lock()
	e.cleanCopies(t.Context())
	e.mu.Unlock()
	if !restored || len(e.copies.files) != 1 {
		t.Error("live reply treated as trash proof", restored, e.copies.files)
	}
}

func TestWindowChoiceLeavesOpenRunning(t *testing.T) {
	c, err := Open(filepath.Join(t.TempDir(), "settings"))
	if err != nil {
		t.Fatal(err)
	}
	e := viewEngine(t)
	c.engines["folder"] = e
	e.review = &DeletionReview{}
	ctx, done := c.workContext(t.Context())
	defer done()
	if err := c.ResolveDeletions("folder", e.review, false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
		t.Error("canceled an unrelated mount request")
	case <-time.After(50 * time.Millisecond):
	}
}
