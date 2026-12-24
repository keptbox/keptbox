package desktop_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/keptbox/keptbox/server/internal/desktop"
)

func TestViewDuringTransfer(t *testing.T) {
	for _, op := range []string{"upload", "keep", "free", "open"} {
		t.Run(op, func(t *testing.T) {
			w, _ := demandWorld(t)
			w.write("z-here", "local bytes")
			w.upload(w.synced, "cloud", "data")
			w.sync()
			if op == "upload" || op == "free" {
				w.write("large", "contents")
			}
			if op == "free" {
				w.sync()
			}
			view := w.e.View()
			root := fuse.InHeader{NodeId: 1}
			lookup := func(name string) fuse.InHeader {
				var out fuse.EntryOut
				if code := view.Lookup(nil, &root, name, &out); code != fuse.OK {
					t.Fatal(code)
				}
				return fuse.InHeader{NodeId: out.NodeId}
			}
			here, cloud := lookup("z-here"), lookup("cloud")
			var once sync.Once
			started, resume := make(chan struct{}), make(chan struct{})
			w.e.R = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: intercept(func(r *http.Request) (*http.Response, error) {
				if strings.HasSuffix(r.URL.Path, "/content") || r.Method == "PATCH" || strings.HasSuffix(r.URL.Path, "/verify") {
					once.Do(func() { close(started) })
					select {
					case <-resume:
					case <-r.Context().Done():
						return nil, r.Context().Err()
					}
				}
				return http.DefaultTransport.RoundTrip(r)
			})})
			done := make(chan error, 1)
			go func() {
				switch op {
				case "upload":
					_, err := w.e.Sync(w.ctx)
					done <- err
				case "keep":
					done <- w.e.Keep(w.ctx, "cloud", true)
				case "free":
					done <- w.e.Keep(w.ctx, "large", false)
				case "open":
					var h fuse.OpenOut
					code := view.Open(nil, &fuse.OpenIn{InHeader: cloud}, &h)
					if code != fuse.OK {
						done <- syscall.Errno(code)
						return
					}
					view.Release(nil, &fuse.ReleaseIn{InHeader: cloud, Fh: h.Fh})
					done <- nil
				}
			}()
			select {
			case <-started:
			case err := <-done:
				t.Fatal("no transfer", err)
			case <-time.After(5 * time.Second):
				close(resume)
				t.Fatal("no request")
			}
			local := make(chan fuse.Status, 1)
			go func() {
				var h fuse.OpenOut
				if code := view.Open(nil, &fuse.OpenIn{InHeader: here}, &h); code != fuse.OK {
					local <- code
					return
				}
				view.Release(nil, &fuse.ReleaseIn{InHeader: here, Fh: h.Fh})
				var change fuse.SetAttrIn
				change.InHeader = here
				change.Valid = fuse.FATTR_SIZE
				change.Size = 3
				if code := view.SetAttr(nil, &change, &fuse.AttrOut{}); code != fuse.OK {
					local <- code
					return
				}
				var created fuse.CreateOut
				if code := view.Create(nil, &fuse.CreateIn{InHeader: root, Mode: 0600, Flags: syscall.O_RDWR}, "draft", &created); code != fuse.OK {
					local <- code
					return
				}
				view.Release(nil, &fuse.ReleaseIn{InHeader: fuse.InHeader{NodeId: created.NodeId}, Fh: created.Fh})
				if code := view.Rename(nil, &fuse.RenameIn{InHeader: root, Newdir: 1}, "draft", "saved"); code != fuse.OK {
					local <- code
					return
				}
				local <- view.Unlink(nil, &root, "saved")
			}()
			select {
			case code := <-local:
				if code != fuse.OK {
					t.Error(code)
				}
			case <-time.After(time.Second):
				t.Error("local file calls blocked until transfer ends")
				close(resume)
				<-done
				<-local
				return
			}
			close(resume)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if w.here()["z-here"] != "loc" || w.there()["z-here"] != "local bytes" {
				t.Fatal("pass acted on an old listing")
			}
			w.sync()
			if w.there()["z-here"] != "loc" {
				t.Fatal("edit missed on next pass")
			}
		})
	}
}

func TestQuitCancelsKeep(t *testing.T) {
	w := newWorld(t)
	w.upload(w.synced, "cloud", "data")
	c := demandClient(t, w)
	c.WithoutMount(nil)
	var once sync.Once
	started, resume := make(chan struct{}), make(chan struct{})
	c.UseHTTP(&http.Client{Transport: intercept(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/content") {
			once.Do(func() { close(started) })
			select {
			case <-resume:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		return http.DefaultTransport.RoundTrip(r)
	})})
	c.Pass(w.ctx)
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	kept := make(chan error, 1)
	go func() { kept <- c.SetKept(w.ctx, w.local, true) }()
	select {
	case <-started:
	case err := <-kept:
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		close(resume)
		t.Fatal("no download")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Error("quit waited for keep")
		close(resume)
		<-done
	}
	if err := <-kept; err == nil {
		t.Error("keep wasn't cancelled")
	}
}

func TestTruncateOnlineWithoutDownload(t *testing.T) {
	w, net := demandWorld(t)
	w.upload(w.synced, "old", "contents")
	w.sync()
	net.offline.Store(true)
	view := w.e.View()
	var entry fuse.EntryOut
	if code := view.Lookup(nil, &fuse.InHeader{NodeId: 1}, "old", &entry); code != fuse.OK {
		t.Fatal(code)
	}
	var in fuse.SetAttrIn
	in.NodeId = entry.NodeId
	in.Valid = fuse.FATTR_SIZE
	if code := view.SetAttr(nil, &in, &fuse.AttrOut{}); code != fuse.OK || net.gets.Load() != 0 {
		t.Fatal(code, net.gets.Load())
	}
	if data, ok := w.read("old"); !ok || data != "" {
		t.Fatal("no empty file")
	}
	net.offline.Store(false)
	w.sync()
	if data, ok := w.there()["old"]; !ok || data != "" {
		t.Fatal("truncate wasn't sent")
	}
}

func TestOnlineDuringBatch(t *testing.T) {
	for _, op := range []string{"sync", "keep", "free"} {
		t.Run(op, func(t *testing.T) {
			w, _ := demandWorld(t)
			w.upload(w.synced, "z", "online")
			a := w.upload(w.synced, "a", "another")
			w.write("here", "local")
			w.sync()
			w.write("first", "send")
			view := w.e.View()
			z := lookupFile(t, view, "z")
			started, resume := make(chan struct{}), make(chan struct{})
			var once sync.Once
			w.e.R = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: intercept(func(r *http.Request) (*http.Response, error) {
				if r.Method == "PATCH" || strings.HasSuffix(r.URL.Path, "/verify") || op == "keep" && strings.HasSuffix(r.URL.Path, "/content") && strings.Contains(r.URL.Path, "/"+a.ID+"/") {
					once.Do(func() { close(started); <-resume })
				}
				return http.DefaultTransport.RoundTrip(r)
			})})
			done := make(chan error, 1)
			go func() {
				switch op {
				case "sync":
					_, err := w.e.Sync(w.ctx)
					done <- err
				case "keep":
					done <- w.e.Keep(w.ctx, "a", true)
				case "free":
					done <- w.e.Keep(w.ctx, "here", false)
				}
			}()
			select {
			case <-started:
			case err := <-done:
				t.Fatal(err)
			case <-time.After(5 * time.Second):
				t.Fatal("no transfer")
			}
			opened := make(chan fuse.Status, 1)
			go func() {
				var h fuse.OpenOut
				header := fuse.InHeader{NodeId: z.NodeId}
				code := view.Open(nil, &fuse.OpenIn{InHeader: header}, &h)
				if code == fuse.OK {
					view.Release(nil, &fuse.ReleaseIn{InHeader: header, Fh: h.Fh})
				}
				opened <- code
			}()
			select {
			case code := <-opened:
				if code != fuse.OK {
					t.Error(code)
				}
			case <-time.After(time.Second):
				t.Error("online name waited for unrelated transfer")
				close(resume)
				<-done
				<-opened
				return
			}
			close(resume)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			e, err := desktop.NewEngine(w.e.F, w.r)
			if err != nil {
				t.Fatal(err)
			}
			if e.Mark("z") != desktop.MarkKept || w.here()["z"] != "online" {
				t.Error("pass undid open")
			}
			if op == "free" && e.Mark("here") != desktop.MarkOnline {
				t.Error("concurrent save lost free")
			}
		})
	}
}

func TestKeepSkipsRenamedFolder(t *testing.T) {
	w, _ := demandWorld(t)
	ids := map[string]string{}
	for _, name := range []string{"first", "second"} {
		dir, err := w.d.Mkdir(w.ctx, w.user.ID, w.synced.ID, name, false)
		if err != nil {
			t.Fatal(err)
		}
		file := w.upload(dir, "photo", "image")
		ids["/api/v1/nodes/"+file.ID+"/content"] = name
	}
	w.sync()
	v := w.e.View()
	renamed := ""
	w.e.R = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: intercept(func(r *http.Request) (*http.Response, error) {
		if name := ids[r.URL.Path]; name != "" && renamed == "" {
			renamed = "first"
			if name == "first" {
				renamed = "second"
			}
			if code := v.Rename(nil, &fuse.RenameIn{InHeader: fuse.InHeader{NodeId: 1}, Newdir: 1}, renamed, "moved"); code != fuse.OK {
				t.Fatal(code)
			}
		}
		return http.DefaultTransport.RoundTrip(r)
	})})
	if err := w.e.Keep(w.ctx, "", true); err != nil {
		t.Fatal(err)
	}
	if renamed == "" {
		t.Fatal("no download")
	}
	if _, ok := w.here()[renamed]; ok {
		t.Fatal("Keep recreated", renamed)
	}
	w.sync()
	if w.here()["moved/photo"] != "image" {
		t.Fatal(w.here())
	}
}
