package desktop_test

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/keptbox/keptbox/server/internal/desktop"
)

func TestFreeReadsServerDisk(t *testing.T) {
	w, _ := demandWorld(t)
	w.write("photo", "original")
	w.sync()
	// The database still has the uploaded hash and length.
	if err := os.WriteFile(filepath.Join(w.data, "files", "alice", "Laptop", "photo"), []byte("damaged!"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, duplicate := range []bool{false, true} {
		if duplicate {
			w.write("photo", "original")
			w.sync()
			w.upload(w.root, "other", "original")
		}
		if err := w.e.Keep(w.ctx, "photo", false); err == nil || w.here()["photo"] != "original" || w.e.Mark("photo") != desktop.MarkKept {
			t.Errorf("duplicate %v: freed despite damage: %v, %v", duplicate, err, w.here())
		}
	}
}

func TestFreeLeavesEmptyFile(t *testing.T) {
	w, _ := demandWorld(t)
	w.write("empty", "")
	w.sync()
	if err := w.e.Keep(w.ctx, "", false); err != nil {
		t.Fatal(err)
	}
	if _, exists := w.read("empty"); !exists {
		t.Fatal("removed without verification")
	}
}

func TestViewKeepsSafetyCopies(t *testing.T) {
	w, _ := demandWorld(t)
	w.write("synced", "original")
	w.sync()
	w.write("unsent", "local")
	view := w.e.View()
	root := fuse.InHeader{NodeId: 1}
	for _, name := range []string{"synced", "unsent"} {
		if code := view.Unlink(nil, &root, name); code != fuse.OK {
			t.Fatal(code)
		}
	}
	w.approve()
	w.sync()
	w.sync()
	if code := view.Lookup(nil, &root, desktop.Kept, &fuse.EntryOut{}); code != fuse.ENOENT {
		t.Fatal("engine files exposed", code)
	}
	// The owner's decision (ADR 0063): the copy of a file the server holds whole in its trash goes; the
	// only copy of a file that never reached the server stays.
	if got, ok := w.read(".keptbox/trash/2026-12-01T14.05.00/synced"); ok {
		t.Fatal("a copy the server has confirmed still takes space", got)
	}
	if got, _ := w.read(".keptbox/trash/2026-12-01T14.05.00/unsent"); got != "local" {
		t.Fatal("unsent", got)
	}
}

func TestInterruptedFreeIsReported(t *testing.T) {
	w, _ := demandWorld(t)
	w.write("a", "original")
	w.sync()
	if err := w.e.Keep(w.ctx, "a", false); err != nil {
		t.Fatal(err)
	}
	const held = ".keptbox/free-123/a"
	w.write(held, "possibly unsent")
	e, err := desktop.NewEngine(w.e.F, w.r)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := e.Sync(w.ctx)
	if err != nil || !strings.Contains(strings.Join(rep.Problems, " "), ".keptbox/free-123") || !strings.Contains(strings.Join(rep.Problems, " "), "Quit") {
		t.Errorf("no recovery instructions: %v %v", rep, err)
	}
	if got, _ := w.read(held); got != "possibly unsent" {
		t.Fatal("lost recovery file")
	}
}

func TestRenameWithoutHardLinks(t *testing.T) {
	w, _ := demandWorld(t)
	w.write("old", "unpublished")
	w.write("new", "replacement")
	view := w.e.ViewWithLink(func(string, string) error { return syscall.EPERM })
	input := fuse.RenameIn{InHeader: fuse.InHeader{NodeId: 1}, Newdir: 1}
	if code := view.Rename(nil, &input, "new", "old"); code != fuse.OK {
		t.Fatal(code)
	}
	if got, _ := w.read(".keptbox/trash/2026-12-01T14.05.00/old"); got != "unpublished" || w.here()["old"] != "replacement" {
		t.Fatal(got, w.here())
	}
	w.write("new", "third")
	entry := lookupFile(t, view, "old")
	header := fuse.InHeader{NodeId: entry.NodeId}
	var h fuse.OpenOut
	if code := view.Open(nil, &fuse.OpenIn{InHeader: header, Flags: syscall.O_RDWR}, &h); code != fuse.OK {
		t.Fatal(code)
	}
	if code := view.Rename(nil, &input, "new", "old"); code != fuse.Status(syscall.EBUSY) {
		t.Error("overwrote open file", code)
	}
	view.Release(nil, &fuse.ReleaseIn{InHeader: header, Fh: h.Fh})
	w.e.FillDisk(false)
	if code := view.Rename(nil, &input, "new", "old"); code != fuse.Status(syscall.ENOSPC) || w.here()["old"] != "replacement" || w.here()["new"] != "third" {
		t.Fatal(code, w.here())
	}
}

func lookupFile(t *testing.T, view fuse.RawFileSystem, name string) fuse.EntryOut {
	t.Helper()
	var out fuse.EntryOut
	if code := view.Lookup(nil, &fuse.InHeader{NodeId: 1}, name, &out); code != fuse.OK {
		t.Fatal(name, code)
	}
	return out
}

func TestViewIdentityAfterSync(t *testing.T) {
	w, _ := demandWorld(t)
	w.write("new", "hello")
	w.write("save.tmp", "replacement")
	view := w.e.View()
	before := lookupFile(t, view, "new")
	w.sync()
	after := lookupFile(t, view, "new")
	if before.Ino != after.Ino || before.NodeId != after.NodeId {
		t.Fatal("upload changed identity", before.Ino, after.Ino)
	}
	temp := lookupFile(t, view, "save.tmp")
	if code := view.Rename(nil, &fuse.RenameIn{InHeader: fuse.InHeader{NodeId: 1}, Newdir: 1}, "save.tmp", "new"); code != fuse.OK {
		t.Fatal(code)
	}
	w.sync()
	if got := lookupFile(t, view, "new"); got.Ino != temp.Ino || got.Ino == before.Ino {
		t.Fatal("replacement changed identity again", got.Ino)
	}
}

func TestViewOnlineErrors(t *testing.T) {
	w, net := demandWorld(t)
	w.upload(w.synced, "a", "contents")
	w.sync()
	view := w.e.View()
	a := lookupFile(t, view, "a")
	header := fuse.InHeader{NodeId: a.NodeId}
	root := fuse.InHeader{NodeId: 1}
	if code := view.Rename(nil, &fuse.RenameIn{InHeader: root, Newdir: 1}, "a", "x.tmp"); code != fuse.Status(syscall.EINVAL) {
		t.Error("ignored target", code)
	}
	var dir fuse.EntryOut
	if code := view.Mkdir(nil, &fuse.MkdirIn{InHeader: root, Mode: 0700}, "new", &dir); code != fuse.OK {
		t.Fatal(code)
	}
	rename := fuse.RenameIn{InHeader: root, Newdir: dir.NodeId}
	if code := view.Rename(nil, &rename, "a", "a"); code != fuse.Status(syscall.EAGAIN) {
		t.Fatal("before parent sync", code)
	}
	net.offline.Store(true)
	open := func() fuse.Status { return view.Open(nil, &fuse.OpenIn{InHeader: header}, &fuse.OpenOut{}) }
	if code := open(); code != fuse.Status(syscall.EHOSTUNREACH) {
		t.Error("offline", code)
	}
	net.offline.Store(false)
	net.bad = "bad"
	if code := open(); code != fuse.EIO {
		t.Error("bad content", code)
	}
	net.bad = ""
	w.e.Space(0, 1000000)
	if code := open(); code != fuse.Status(syscall.ENOSPC) {
		t.Error("no space", code)
	}
	w.e.Space(2000000000, 3000000000)
	var in fuse.SetAttrIn
	in.InHeader = header
	in.Valid = fuse.FATTR_MODE
	in.Mode = 0700
	if code := view.SetAttr(nil, &in, &fuse.AttrOut{}); code != fuse.OK || lookupFile(t, view, "a").Mode&0777 != 0700 {
		t.Error("chmod", code)
	}
	w.sync()
	if err := w.e.Keep(w.ctx, "a", false); err != nil {
		t.Fatal(err)
	}
	if code := view.Rename(nil, &rename, "a", "a"); code != fuse.OK {
		t.Fatal("retry after parent sync", code)
	}
}

func TestViewRawFilename(t *testing.T) {
	w, _ := demandWorld(t)
	const name = "caf\xe9.jpg"
	w.write(name, "contents")
	view := w.e.View()
	a := lookupFile(t, view, name)
	header := fuse.InHeader{NodeId: a.NodeId}
	var h fuse.OpenOut
	if code := view.Open(nil, &fuse.OpenIn{InHeader: header}, &h); code != fuse.OK {
		t.Fatal(code)
	}
	view.Release(nil, &fuse.ReleaseIn{InHeader: header, Fh: h.Fh})
}

func TestFreeRestoresLocalPermissions(t *testing.T) {
	w, _ := demandWorld(t)
	w.write("script", "original")
	if err := os.Chmod(filepath.Join(w.local, "script"), 0755); err != nil {
		t.Fatal(err)
	}
	w.sync()
	for _, changed := range []bool{false, true} {
		if err := w.e.Keep(w.ctx, "script", false); err != nil {
			t.Fatal(err)
		}
		e, err := desktop.NewEngine(w.e.F, w.r)
		if err != nil {
			t.Fatal(err)
		}
		w.e = e
		want := uint32(0755)
		if changed {
			w.upload(w.synced, "script", "different")
			want = 0600
		}
		w.sync()
		view := w.e.View()
		if mode := lookupFile(t, view, "script").Mode & 0777; mode != want {
			t.Errorf("online mode %o, want %o", mode, want)
		}
		if err := e.Fetch(w.ctx, "script"); err != nil {
			t.Fatal(err)
		}
		if mode := lookupFile(t, view, "script").Mode & 0777; mode != want {
			t.Errorf("local mode %o, want %o", mode, want)
		}
	}
}

func TestFreeNeedsFreshVerification(t *testing.T) {
	w, _ := demandWorld(t)
	w.write("local", "abc")
	w.sync()
	for _, body := range []string{
		`{"items":[]}`,
		`{"items":[{"id":"other","size":3,"sha256":"bad"}]}`,
		`{"items":[{"size":3,"sha256":"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"}]}`,
		`{"items":`,
	} {
		verified := false
		w.e.R = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: intercept(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/api/v1/files/verify" {
				return http.DefaultTransport.RoundTrip(r)
			}
			var q struct {
				Known bool
				Items []struct {
					SHA256 string
					Size   int64
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&q); err != nil || r.Method != "POST" || q.Known || len(q.Items) != 1 || q.Items[0].Size != 3 || q.Items[0].SHA256 != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
				t.Errorf("bad verification request %v, %v", q, err)
			}
			verified = true
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})})
		if err := w.e.Keep(w.ctx, "local", false); err == nil || !verified || w.here()["local"] != "abc" {
			t.Fatal(body, err)
		}
	}
}
