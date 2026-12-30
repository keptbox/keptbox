package desktop_test

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/keptbox/keptbox/server/internal/desktop"
)

// Only the transport changes. The listing and the bytes come from the real server.
type counted struct {
	gets    atomic.Int32
	offline atomic.Bool
	bad     string
}

func (c *counted) RoundTrip(req *http.Request) (*http.Response, error) {
	content := strings.HasSuffix(req.URL.Path, "/content")
	if content {
		c.gets.Add(1)
	}
	if c.offline.Load() {
		return nil, errors.New("offline")
	}
	res, err := http.DefaultTransport.RoundTrip(req)
	if err == nil && content && c.bad != "" {
		res.Body.Close()
		res.Body = io.NopCloser(strings.NewReader(c.bad))
	}
	return res, err
}

func demandWorld(t *testing.T) (*world, *counted) {
	w := newWorld(t)
	net := &counted{}
	w.r = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: net})
	w.e.R = w.r
	w.e.F.OnDemand = true
	return w, net
}

func TestOnlyOpeningBringsTheFile(t *testing.T) {
	w, net := demandWorld(t)
	docs, _ := w.d.Mkdir(w.ctx, w.user.ID, w.synced.ID, "docs", false)
	w.upload(docs, "file", "the words")
	w.upload(w.synced, "other", "unused")
	w.write("local", "mine")
	w.e.Guard = 1
	w.sync()
	w.sync()
	if w.e.Mark("docs/file") != desktop.MarkOnline || w.e.Mark("docs") != desktop.MarkOnline || len(w.here()) != 2 || net.gets.Load() != 0 || w.there()["local"] != "mine" {
		t.Fatalf("here %v, there %v, %d downloads", w.here(), w.there(), net.gets.Load())
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := w.e.Fetch(w.ctx, "docs/file"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if net.gets.Load() != 1 || w.here()["docs/file"] != "the words" || w.e.Mark("docs/file") != desktop.MarkKept {
		t.Fatal(w.here())
	}
	state, err := os.ReadFile(w.e.F.State)
	if err != nil {
		t.Fatal(err)
	}
	var old struct{ Base map[string]desktop.Entry }
	if err := jsonUnmarshal(state, &old); err != nil || old.Base["other"].NodeID != "" || old.Base["docs/file"].NodeID == "" {
		t.Fatalf("an older client would see a deletion: %s", state)
	}
	net.offline.Store(true)
	e, err := desktop.NewEngine(w.e.F, w.r)
	if err != nil {
		t.Fatal(err)
	}
	if e.Mark("other") != desktop.MarkOnline || e.Fetch(w.ctx, "other") == nil || e.Fetch(w.ctx, "docs/file") != nil {
		t.Fatal("offline cache")
	}
	w.e = e
	w.write("docs/file", "offline edit")
	net.offline.Store(false)
	w.sync()
	if w.there()["docs/file"] != "offline edit" {
		t.Fatal(w.there())
	}
	w.upload(docs, "file", "new there")
	w.sync()
	if w.e.Mark("docs/file") != desktop.MarkOnline || net.gets.Load() != 2 {
		t.Fatalf("stale file or eager download: %v", w.here())
	}
	if err := w.e.Fetch(w.ctx, "docs/file"); err != nil || w.here()["docs/file"] != "new there" {
		t.Fatalf("%v %v", err, w.here())
	}
}

func TestFailedOpenLeavesNoFile(t *testing.T) {
	w, net := demandWorld(t)
	w.upload(w.synced, "x", "hello")
	w.sync()
	for _, bad := range []string{"hel", "wrong", "longer than listed"} {
		net.bad = bad
		if err := w.e.Fetch(w.ctx, "x"); err == nil {
			t.Fatal("accepted", bad)
		}
		if _, ok := w.read("x"); ok {
			t.Fatal("installed a broken download")
		}
		if left, err := os.ReadDir(filepath.Join(w.local, desktop.Kept, "tmp")); err != nil || len(left) > 0 {
			t.Fatalf("%v %v", left, err)
		}
	}
	net.bad = ""
	w.e.SetBeforePlace(func(p string) { w.write(p, "new here") })
	if err := w.e.Fetch(w.ctx, "x"); err == nil || w.here()["x"] != "new here" {
		t.Fatal("overwrote a new file")
	}
	w.e.SetBeforePlace(nil)
	w.sync()
	if w.there()["x"] != "new here" {
		t.Fatal(w.there())
	}
}

func TestFolderChoicesAndFullSync(t *testing.T) {
	w, net := demandWorld(t)
	box, _ := w.d.Mkdir(w.ctx, w.user.ID, w.synced.ID, "box", false)
	sub, _ := w.d.Mkdir(w.ctx, w.user.ID, box.ID, "sub", false)
	w.upload(box, "first", "one")
	w.upload(sub, "second", "two")
	w.upload(w.synced, "other", "leave it")
	w.sync()
	if err := w.e.Keep(w.ctx, "box", true); err != nil {
		t.Fatal(err)
	}
	if net.gets.Load() != 2 || w.here()["box/sub/second"] != "two" {
		t.Fatal(w.here())
	}
	if err := w.e.Keep(w.ctx, "box/first", false); err != nil {
		t.Fatal(err)
	}
	w.e, _ = desktop.NewEngine(w.e.F, w.r)
	w.upload(sub, "third", "three")
	w.sync()
	if w.e.Mark("box/first") != desktop.MarkOnline || w.here()["box/sub/third"] != "three" || len(w.there()) != 6 {
		t.Fatalf("%v %v", w.here(), w.there())
	}
	if err := w.e.Keep(w.ctx, "box", false); err != nil {
		t.Fatal(err)
	}
	w.sync()
	if len(w.here()) != 2 || net.gets.Load() != 3 {
		t.Fatal(w.here())
	}
	w.e.F.OnDemand = false
	w.sync()
	w.same()
	if len(w.there()) != 6 {
		t.Fatal("lost files on switching back")
	}
}

func TestFreeChecksTheBytesOnBothSides(t *testing.T) {
	w, net := demandWorld(t)
	for _, p := range []string{"edited", "stale", "offline", "link", "safe"} {
		w.write(p, "test")
	}
	w.sync()
	p := filepath.Join(w.local, "edited")
	before, _ := os.Stat(p)
	w.write("edited", "edit")
	os.Chtimes(p, before.ModTime(), before.ModTime())
	w.upload(w.synced, "stale", "changed")
	os.Rename(filepath.Join(w.local, "link"), filepath.Join(w.local, "original"))
	os.Symlink(p, filepath.Join(w.local, "link"))
	for _, name := range []string{"edited", "stale", "link", "../bad", desktop.Kept, "offline"} {
		net.offline.Store(name == "offline")
		if err := w.e.Keep(w.ctx, name, false); err == nil {
			t.Fatalf("freed %s", name)
		}
	}
	net.offline.Store(false)
	if err := w.e.Keep(w.ctx, "", false); err == nil {
		t.Fatal("no error on unsafe files")
	}
	h := w.here()
	if h["edited"] != "edit" || h["stale"] != "test" || h["offline"] != "" || h["safe"] != "" || h["link"] != "edit" {
		t.Fatal(h)
	}
	if w.there()["safe"] != "test" {
		t.Fatal(w.there())
	}
}

func TestLinuxFileCallsWithoutMount(t *testing.T) {
	w, net := demandWorld(t)
	w.upload(w.synced, "a", "abc")
	w.upload(w.synced, "b", "xyz")
	w.sync()
	view := w.e.View()
	root := fuse.InHeader{NodeId: 1}
	var dir fuse.OpenOut
	if code := view.OpenDir(nil, &fuse.OpenIn{InHeader: root}, &dir); code != fuse.OK {
		t.Fatal(code)
	}
	list := fuse.NewDirEntryList(make([]byte, 4096), 0)
	code := view.ReadDir(nil, &fuse.ReadIn{InHeader: root, Fh: dir.Fh, Size: 4096}, list)
	view.ReleaseDir(&fuse.ReleaseIn{InHeader: root, Fh: dir.Fh})
	if code != fuse.OK || list.Offset != 4 || net.gets.Load() != 0 { // the two files, and "." and ".."
		t.Fatalf("readdir %v, %d entries", code, list.Offset)
	}
	var entry fuse.EntryOut
	if status := view.Lookup(nil, &root, "a", &entry); status != fuse.OK || entry.Size != 3 || net.gets.Load() != 0 {
		t.Fatalf("lookup %v %+v", status, entry)
	}
	header := fuse.InHeader{NodeId: entry.NodeId}
	var handle fuse.OpenOut
	if status := view.Open(nil, &fuse.OpenIn{InHeader: header, Flags: syscall.O_RDWR}, &handle); status != fuse.OK {
		t.Fatal(status)
	}
	var after fuse.EntryOut
	if code := view.Lookup(nil, &root, "a", &after); code != fuse.OK || after.Ino != entry.Ino {
		t.Fatal("opening changed the inode")
	}
	result, code := view.Read(nil, &fuse.ReadIn{InHeader: header, Fh: handle.Fh, Size: 3}, make([]byte, 3))
	if code != fuse.OK {
		t.Fatal(code)
	}
	data, code := result.Bytes(make([]byte, 3))
	result.Done()
	if code != fuse.OK || string(data) != "abc" {
		t.Fatalf("read %v %q", code, data)
	}
	if err := w.e.Keep(w.ctx, "a", false); err == nil {
		t.Fatal("freed an open file")
	}
	if n, status := view.Write(nil, &fuse.WriteIn{InHeader: header, Fh: handle.Fh, Size: 3}, []byte("new")); n != 3 || status != fuse.OK {
		t.Fatal(status)
	}
	view.Release(nil, &fuse.ReleaseIn{InHeader: header, Fh: handle.Fh})
	w.sync()
	if w.there()["a"] != "new" {
		t.Fatal(w.there())
	}
	if status := view.Rename(nil, &fuse.RenameIn{InHeader: root, Newdir: 1}, "b", "renamed"); status != fuse.OK {
		t.Fatal(status)
	}
	w.sync()
	if net.gets.Load() != 1 || w.there()["renamed"] != "xyz" {
		t.Fatal(w.there())
	}
	if status := view.Unlink(nil, &root, "renamed"); status != fuse.OK {
		t.Fatal(status)
	}
	w.approve()
	w.sync()
	if len(w.there()) != 1 {
		t.Fatal(w.there())
	}
}

func demandClient(t *testing.T, w *world) *desktop.Client {
	t.Helper()
	c, err := desktop.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	if err := c.ChooseMode(w.local, w.synced.ID, "Laptop", true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.SignOut(); err != nil {
			t.Error(err)
		}
	})
	return c
}

func TestDemandMenuAndSwitch(t *testing.T) {
	w := newWorld(t)
	w.upload(w.synced, "online", "hello")
	w.write("existing", "local")
	c := demandClient(t, w)
	other, _ := w.d.Mkdir(w.ctx, w.user.ID, w.root.ID, "Other", false)
	w.upload(other, "ordinary", "full")
	local := t.TempDir()
	if err := c.Choose(local, other.ID, "Other"); err != nil {
		t.Fatal(err)
	}
	c.WithoutMount(errors.New("cannot mount"))
	c.Pass(w.ctx)
	if c.Status().State != desktop.Trouble || len(w.here()) != 1 {
		t.Fatalf("mount failure: %v %v", c.Status(), w.here())
	}
	if b, _ := os.ReadFile(filepath.Join(local, "ordinary")); string(b) != "full" {
		t.Fatal("other pair stopped")
	}
	c.WithoutMount(nil)
	c.Pass(w.ctx)
	p := filepath.Join(w.local, "online")
	if c.Mark(p) != desktop.MarkOnline || len(c.Items(w.local)) != 3 || w.there()["existing"] != "local" {
		t.Fatalf("%v %v %v", c.Items(w.local), w.there(), c.Status())
	}
	if _, err := c.WebAddress(p, desktop.SeeVersions); err != nil {
		t.Fatal(err)
	}
	if n, size := c.Kept(); n != 2 || size != 9 {
		t.Fatalf("kept %d %d", n, size)
	}
	sock := shortSocket(t)
	l, err := desktop.Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(w.ctx)
	done := make(chan error, 1)
	go func() { done <- c.Serve(ctx, l) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	ask := func(op, p string) error { return desktop.AskAbout(sock, op, p, "") }
	if err := ask("keep", p); err != nil || c.Mark(p) != desktop.MarkKept || w.here()["online"] != "hello" {
		t.Fatalf("keep: %v %v", err, w.here())
	}
	if err := ask("free", w.local); err != nil || c.Mark(p) != desktop.MarkOnline || len(w.here()) != 0 {
		t.Fatalf("free: %v %v", err, w.here())
	}
	for _, bad := range []string{local, "online", w.local + "/../online", filepath.Join(w.local, desktop.Kept), "/etc/passwd"} {
		if ask("free", bad) == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if err := c.SetOnDemand(w.synced.ID, false); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	w.same()
	if len(w.here()) != 2 || ask("free", p) == nil {
		t.Fatal("switch to full sync")
	}
	if err := c.SetOnDemand(w.synced.ID, true); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	w.same()
	if !c.Settings().Folders[0].OnDemand || c.Settings().Folders[1].OnDemand {
		t.Fatal(c.Settings().Folders)
	}
}

func TestFilesOnDemandMounted(t *testing.T) {
	dev, err := os.OpenFile("/dev/fuse", os.O_RDWR, 0)
	if err != nil {
		t.Skip(err)
	}
	dev.Close()
	if _, err := exec.LookPath("fusermount3"); err != nil {
		if _, err := exec.LookPath("fusermount"); err != nil {
			t.Skip("no fusermount3 or fusermount here: mounting needs one")
		}
	}
	w, net := demandWorld(t)
	w.upload(w.synced, "a", "abc")
	w.write("before", "existing")
	c := demandClient(t, w)
	c.UseHTTP(&http.Client{Transport: net})
	c.Pass(w.ctx)
	if s := c.Status(); s.State != desktop.Idle {
		t.Fatal(s)
	}
	files, err := os.ReadDir(w.local)
	p := filepath.Join(w.local, "a")
	if err != nil || len(files) != 2 || net.gets.Load() != 0 {
		t.Fatalf("%v %v", files, err)
	}
	if fi, err := os.Stat(p); err != nil || fi.Size() != 3 || net.gets.Load() != 0 {
		t.Fatalf("%v %v", fi, err)
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != "abc" || net.gets.Load() != 1 {
		t.Fatalf("%q %v", b, err)
	}
	if err := os.WriteFile(p, []byte("here"), 0600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "saved edit", func() bool { c.Pass(w.ctx); time.Sleep(10 * time.Millisecond); return w.there()["a"] == "here" })
	if err := c.SetOnDemand(w.synced.ID, false); err != nil {
		t.Fatal(err)
	}
	w.same()
}

// "." and ".." are in every folder's list, as on a disk: a file manager takes from "." whether it may put something
// there, and a new folder, which has nothing else, was one it would not paste into.
func TestAFoldersListHasItselfAndTheOneAbove(t *testing.T) {
	dev, err := os.OpenFile("/dev/fuse", os.O_RDWR, 0)
	if err != nil {
		t.Skip(err)
	}
	dev.Close()
	if _, err := exec.LookPath("fusermount3"); err != nil {
		t.Skip("no fusermount3 here: mounting needs one")
	}
	w, net := demandWorld(t)
	w.upload(w.synced, "a", "abc")
	c := demandClient(t, w)
	c.UseHTTP(&http.Client{Transport: net})
	c.Pass(w.ctx)
	if s := c.Status(); s.State != desktop.Idle {
		t.Fatal(s)
	}
	made := filepath.Join(w.local, "made")
	if err := os.Mkdir(made, 0755); err != nil {
		t.Fatal(err)
	}
	inode := func(p string) uint64 {
		var st syscall.Stat_t
		if err := syscall.Stat(p, &st); err != nil {
			t.Fatal(err)
		}
		return st.Ino
	}
	for dir, want := range map[string]map[string]uint64{
		w.local: {".": 0, "..": 0, "a": inode(filepath.Join(w.local, "a")), "made": inode(made)},
		made:    {".": inode(made), "..": 0},
	} {
		got := map[string]uint64{}
		ds, errno := fs.NewLoopbackDirStream(dir)
		if errno != 0 {
			t.Fatal(errno)
		}
		for ds.HasNext() {
			d, errno := ds.Next()
			if _, twice := got[d.Name]; errno != 0 || twice {
				t.Fatal(d, errno)
			}
			if (d.Name == "." || d.Name == "..") && d.Mode&syscall.S_IFMT != syscall.S_IFDIR {
				t.Fatalf("%q is no folder: %o", d.Name, d.Mode)
			}
			if d.Ino == 1<<32-1 { // how FUSE says that it knows no number: the folder at the top has none
				d.Ino = 0
			}
			got[d.Name] = d.Ino
		}
		ds.Close()
		if !maps.Equal(got, want) {
			t.Fatalf("%s: %v, want %v", dir, got, want)
		}
	}
}

func TestOnlineRenameDeleteAndConflict(t *testing.T) {
	w, net := demandWorld(t)
	a := w.upload(w.synced, "old", "one")
	b := w.upload(w.synced, "gone", "two")
	w.sync()
	if _, err := w.r.Move(w.ctx, a.ID, w.synced.ID, "new", a.Rev); err != nil {
		t.Fatal(err)
	}
	if err := w.r.Trash(w.ctx, b.ID, b.Rev); err != nil {
		t.Fatal(err)
	}
	w.approve()
	w.sync()
	if net.gets.Load() != 0 || w.e.Mark("new") != desktop.MarkOnline || w.e.Mark("old") != "" || w.e.Mark("gone") != "" {
		t.Fatal("the listing did not follow the server")
	}
	if err := w.e.Fetch(w.ctx, "new"); err != nil {
		t.Fatal(err)
	}
	w.write("new", "edited here")
	w.upload(w.synced, "new", "edited there")
	if rep := w.sync(); rep.Conflicts != 1 || net.gets.Load() != 1 {
		t.Fatal(rep)
	}
	copy := "new (conflict, laptop, 2026-12-01 14.05)"
	if w.here()[copy] != "edited here" || w.there()[copy] != "edited here" || w.e.Mark("new") != desktop.MarkOnline {
		t.Fatalf("here %v, there %v", w.here(), w.there())
	}
	if err := w.e.Fetch(w.ctx, "new"); err != nil {
		t.Fatal(err)
	}
	w.same()
}

func TestNoFreeWithoutSavedState(t *testing.T) {
	w, _ := demandWorld(t)
	w.write("a", "the bytes")
	w.sync()
	w.e.F.State = filepath.Join(t.TempDir(), "missing", "state.json")
	if err := w.e.Keep(w.ctx, "a", false); err == nil || w.here()["a"] != "the bytes" {
		t.Fatal("lost a file when the state could not be written")
	}
}
