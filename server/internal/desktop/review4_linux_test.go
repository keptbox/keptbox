package desktop

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/zeebo/blake3"
)

// A deletion through the view that could not be kept must come back in the view too, even when another
// open published the base while its save was being written.
func TestFailedUnlinkComesBackInView(t *testing.T) {
	e := viewEngine(t)
	for _, p := range []string{"a", "b"} {
		e.base[p] = Entry{NodeID: p, Online: true, Size: 1}
	}
	e.publish(false)
	if err := e.prepare(); err != nil {
		t.Fatal(err)
	}
	v := e.View()
	root := fuse.InHeader{NodeId: 1}
	var entry fuse.EntryOut
	if code := v.Lookup(nil, &root, "a", &entry); code != fuse.OK {
		t.Fatal(code)
	}
	started, resume := make(chan struct{}), make(chan struct{})
	first := true
	e.tempWriter = func(f *os.File) io.Writer {
		if strings.HasPrefix(filepath.Base(f.Name()), ".state-") && first {
			first = false
			close(started)
			<-resume
			return fullDisk{f}
		}
		return f
	}
	unlinked := make(chan fuse.Status, 1)
	go func() { unlinked <- v.Unlink(nil, &root, "a") }()
	<-started
	e.mu.Lock()
	e.publish(false) // as an open that finished meanwhile does
	e.mu.Unlock()
	if b, _ := e.node("a"); b.Online {
		t.Fatal("the test does not reach the case: the view still had a")
	}
	close(resume)
	if code := <-unlinked; code == fuse.OK {
		t.Fatal("the unlink was kept though its save failed")
	}
	if b, ok := e.node("a"); !ok || !b.Online {
		t.Fatalf("a is missing from the view after its deletion failed: %+v %v", b, ok)
	}
}

// A file the view shows ahead of the look follows the base: brought again, it is not shown as it was.
func TestViewFollowsTheBase(t *testing.T) {
	e := viewEngine(t)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.live("r.pdf", Entry{NodeID: "r", Online: true, Size: 1})
	gone := Entry{NodeID: "r", Size: 2, Virtual: true}
	if err := e.setEntries(map[string]*Entry{"r.pdf": &gone}); err != nil {
		t.Fatal(err)
	}
	if b, _ := e.node("r.pdf"); b.Online || b.Size != 2 {
		t.Fatalf("the view kept the old entry: %+v", b)
	}
	if err := e.setEntries(map[string]*Entry{"r.pdf": nil}); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.fresh.Load("r.pdf"); ok {
		t.Fatal("a removed entry stayed ahead of the look")
	}
}

// Undoing pins that could not be saved keeps what a move did to them meanwhile.
func TestUndonePinsKeepAMove(t *testing.T) {
	e := viewEngine(t)
	e.pins = map[string]bool{"a.txt": true, "x.txt": true}
	c := &change{pinned: true, pins: e.pins, set: map[string]bool{"a.txt": true, "x.txt": true, "b.txt": false}}
	e.pins = maps.Clone(c.set)
	e.rekey("x.txt", "b.txt") // the move, while the new pins were written: b.txt is the kept x.txt now
	e.unpin(c)
	if !e.pins["a.txt"] || !e.pins["b.txt"] {
		t.Fatalf("pins after the undo: %v", e.pins)
	}
	if _, ok := e.pins["x.txt"]; ok {
		t.Fatalf("the moved pin came back at its old name: %v", e.pins)
	}
}

// A window action that stops the pass does not wait for a download under the folder the pass makes.
func TestMkdirStopsWithThePass(t *testing.T) {
	e := viewEngine(t)
	e.mu.Lock()
	e.moving["Trips/video.mp4"] = make(chan struct{}) // an open that downloads, never ending here
	e.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	done := make(chan error, 1)
	go func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		_, err := e.mkdir(ctx, "root", "Trips", nil)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("mkdir went on after the pass stopped")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("mkdir kept waiting after the pass stopped")
	}
}

// A newer revision that could not move the copy here aside leaves the state saying the copy is here: the
// next pass must not take a real file for one that is online.
func TestArchiveThatCannotTrashPutsTheFileBack(t *testing.T) {
	e := viewEngine(t)
	p := e.abs("doc.txt")
	if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	sum := blake3.Sum256([]byte("hello"))
	b := Entry{NodeID: "d", Rev: 1, Hash: hex.EncodeToString(sum[:]), Size: 5, Ino: inode(fi), Ctime: ctime(fi), Mtime: fi.ModTime().UnixNano()}
	kept := e.abs(Kept)
	if err := os.MkdirAll(kept, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(kept, 0o500); err != nil { // the trash cannot be made
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(kept, 0o700) })
	e.mu.Lock()
	defer e.mu.Unlock()
	e.base["doc.txt"] = b
	want := &local{size: 5, mtime: fi.ModTime().UnixNano(), ino: inode(fi), ctime: ctime(fi)}
	if err := e.archive("doc.txt", want); err == nil {
		t.Fatal("the archive went on without a trash")
	}
	if _, err := os.Lstat(p); err != nil {
		t.Fatal("the file is gone:", err)
	}
	if got := e.base["doc.txt"]; got.Online || got != b {
		t.Fatalf("the base says %+v, not the file that is here", got)
	}
	if v, _ := e.node("doc.txt"); v.Online {
		t.Fatal("the view shows the file as online")
	}
	raw, err := os.ReadFile(e.F.State)
	if err != nil {
		t.Fatal(err)
	}
	var st state
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Online["doc.txt"]; ok {
		t.Fatalf("the state file has it online: %s", raw)
	}
}
