package desktop_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// The findings of the review before the first release, 10: the desktop client.

// liar is a server that answers with any names it likes: the files of one folder.
type liar struct {
	files atomic.Value // []desktop.Node
	seq   atomic.Int64
}

func (l *liar) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.URL.Path == "/api/v1/changes":
		seq := l.seq.Load()
		fmt.Fprintf(w, `{"changes":[{"seq":%d,"node_id":"x","op":"update"}],"cursor":%d,"has_more":false}`, seq, seq)
	case strings.HasSuffix(r.URL.Path, "/nodes/root/children"):
		json.NewEncoder(w).Encode(map[string]any{"items": l.files.Load()})
	case strings.HasSuffix(r.URL.Path, "/children"):
		fmt.Fprint(w, `{"items":[]}`)
	case strings.HasSuffix(r.URL.Path, "/content"):
		fmt.Fprint(w, "from the server")
	default:
		http.Error(w, `{"error":{"code":"not_found","message":"no"}}`, 404)
	}
}

func (l *liar) holds(n ...desktop.Node) {
	l.files.Store(n)
	l.seq.Add(1)
}

func withLiar(t *testing.T) (*liar, *desktop.Engine, string) {
	t.Helper()
	l := &liar{}
	l.holds()
	srv := httptest.NewServer(l)
	t.Cleanup(srv.Close)
	local := filepath.Join(t.TempDir(), "home", "KeptBox")
	if err := os.MkdirAll(local, 0o755); err != nil {
		t.Fatal(err)
	}
	e, err := desktop.NewEngine(desktop.Folder{Local: local, RemoteID: "root", State: filepath.Join(t.TempDir(), "s.json"), Device: "laptop"}, desktop.NewRemote(srv.URL, "t", nil))
	if err != nil {
		t.Fatal(err)
	}
	return l, e, local
}

func TestNoNameFromTheServerLeadsOutOfTheFolder(t *testing.T) {
	l, e, local := withLiar(t)
	home := filepath.Dir(local)
	victim := filepath.Join(home, "Documents")
	os.MkdirAll(victim, 0o755)
	os.WriteFile(filepath.Join(victim, "mine.txt"), []byte("mine"), 0o600)
	pass := func() desktop.Report {
		rep, err := e.Sync(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}

	bad := []string{"../.config/autostart/x.desktop", "../evil", "..", "a/../../evil", "/tmp/evil", `..\evil`, "invoice‮fdp.exe", "CON", ""}
	var nodes []desktop.Node
	for i, n := range bad {
		nodes = append(nodes, desktop.Node{ID: fmt.Sprint("n", i), Name: n, Kind: "file", Size: 15, Rev: 1})
	}
	l.holds(append(nodes, desktop.Node{ID: "d", Name: "../Documents", Kind: "dir", Rev: 1}, desktop.Node{ID: "ok", Name: "fine.txt", Kind: "file", Size: 15, Rev: 1})...)
	rep := pass()
	if len(rep.Problems) != len(bad)+1 || rep.Downloaded != 1 {
		t.Fatalf("%d problems of %d, %d brought: %v", len(rep.Problems), len(bad)+1, rep.Downloaded, rep.Problems)
	}
	// Gone there, a folder outside must not be carried into the trash; a rename must not carry a file out.
	l.holds(desktop.Node{ID: "ok", Name: "../taken.txt", Kind: "file", Size: 15, Rev: 2})
	pass()
	left, _ := os.ReadDir(home)
	if len(left) != 2 {
		t.Fatalf("beside the folder: %v", left)
	}
	if b, _ := os.ReadFile(filepath.Join(victim, "mine.txt")); string(b) != "mine" {
		t.Fatal("a folder outside was touched")
	}

	// A state written by a version that let them in.
	st := filepath.Join(t.TempDir(), "old.json")
	os.WriteFile(st, []byte(`{"cursor":1,"base":{"../Documents":{"node":"d","rev":1,"dir":true}}}`), 0o600)
	e2, err := desktop.NewEngine(desktop.Folder{Local: local, RemoteID: "root", State: st}, e.R)
	if err != nil {
		t.Fatal(err)
	}
	l.holds()
	if _, err := e2.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatal("the old state led out of the folder")
	}
}

// at is a file at the top of the synced folder, as the server has it.
func (w *world) at(rel string) drive.Node {
	w.t.Helper()
	kids, err := w.d.List(w.ctx, w.user.ID, w.synced.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, n := range kids {
		if n.Name == rel {
			return n
		}
	}
	w.t.Fatal(rel, "is not on the server")
	return drive.Node{}
}

func TestAServerThatWentBackLosesNothingHere(t *testing.T) {
	for _, more := range []bool{false, true} { // whether something was done on the server since it went back
		w := newWorld(t)
		w.write("a.txt", "one")
		w.write("same.txt", "same")
		w.sync()
		old := w.at("a.txt")
		var mark int64
		if err := w.db.QueryRow(`SELECT max(seq) FROM change_log`).Scan(&mark); err != nil {
			t.Fatal(err)
		}
		w.write("a.txt", "two, newer")
		w.sync()
		w.write("new.txt", "made after the backup")
		w.sync()

		// The database as the backup has it. The content of the time is put back with it.
		now := w.at("a.txt")
		if err := os.WriteFile(filepath.Join(w.data, "files", "alice", "Laptop", "a.txt"), []byte("one"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(w.data, "files", "alice", "Laptop", "new.txt")); err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{
			fmt.Sprintf(`DELETE FROM change_log WHERE seq > %d`, mark),
			fmt.Sprintf(`UPDATE nodes SET rev = %d, content_hash = '%s', size = %d, mtime = %d WHERE id = '%s'`, old.Rev, *old.ContentHash, old.Size, old.Mtime, now.ID),
			`DELETE FROM nodes WHERE name = 'new.txt'`,
		} {
			if _, err := w.db.Exec(q); err != nil {
				t.Fatal(q, err)
			}
		}
		if more {
			for i := range 12 { // past where the journal was: only the entries themselves tell
				w.upload(w.synced, fmt.Sprintf("later %d.txt", i), "later")
			}
		}
		w.engine()
		rep, err := w.e.Sync(w.ctx)
		if err != nil {
			t.Fatal(err)
		}
		here, there := w.here(), w.there()
		if rep.TrashedHere != 0 || here["new.txt"] != "made after the backup" || there["new.txt"] != "made after the backup" {
			t.Fatalf("what the server lost (more %v): %+v\nhere %v\nthere %v", more, rep, here, there)
		}
		kept := false
		for p, text := range there {
			kept = kept || strings.HasPrefix(p, "a") && text == "two, newer" && here[p] == text
		}
		if !kept || rep.Conflicts != 1 {
			t.Fatalf("the newer text (more %v): %+v\nhere %v\nthere %v", more, rep, here, there)
		}
		if len(rep.Problems) != 1 || !strings.Contains(rep.Problems[0], "some time ago") {
			t.Fatalf("not said: %v", rep.Problems)
		}
		if rep := w.sync(); rep.Conflicts+rep.Downloaded+rep.Uploaded != 0 {
			t.Fatalf("not at rest after it: %+v", rep)
		}
	}
}

func TestADiskNotMountedIsNotEverythingDeleted(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "a")
	w.write("c/d.txt", "d")
	w.sync()
	away := w.local + " (away)"
	if err := os.Rename(w.local, away); err != nil {
		t.Fatal(err)
	}
	os.Mkdir(w.local, 0o755) // the empty folder a disk is mounted on
	if _, err := w.e.Sync(w.ctx); err == nil || !strings.Contains(err.Error(), "disk") {
		t.Fatalf("an empty folder in its place: %v", err)
	}
	if left, _ := os.ReadDir(w.local); len(left) != 0 {
		t.Fatalf("written into the empty folder: %v", left)
	}
	os.Remove(w.local)
	if _, err := w.e.Sync(w.ctx); err == nil {
		t.Fatal("no folder at all, and a pass was made")
	}
	if _, err := os.Lstat(w.local); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("the folder was made anew")
	}
	if n := len(w.there()); n != 3 {
		t.Fatalf("%d left on the server", n)
	}
	if err := os.Rename(away, w.local); err != nil { // the disk is back
		t.Fatal(err)
	}
	w.sync()
	w.same()
	// Emptied by the person, who says so.
	os.Remove(filepath.Join(w.local, "a.txt"))
	os.RemoveAll(filepath.Join(w.local, "c"))
	w.approve()
	if rep := w.sync(); rep.TrashedThere == 0 {
		t.Fatalf("asked and told, it still waits: %+v", rep)
	}
}

func TestAFolderThatCannotBeReadIsNotDeleted(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	w := newWorld(t)
	w.write("keep.txt", "keep")
	w.write("Box/a.txt", "a")
	w.write("Box/in/b.txt", "b")
	w.sync()
	box := filepath.Join(w.local, "Box")
	os.Chmod(box, 0)
	defer os.Chmod(box, 0o755)
	os.Remove(filepath.Join(w.local, "keep.txt")) // a real deletion still goes
	rep, err := w.e.Sync(w.ctx)
	if err != nil {
		t.Fatal(err)
	}
	there := w.there()
	if there["Box/a.txt"] != "a" || there["Box/in/b.txt"] != "b" || rep.TrashedThere != 1 || len(rep.Problems) == 0 {
		t.Fatalf("%+v\n%v", rep, there)
	}
	os.Chmod(box, 0o755)
	if rep := w.sync(); rep.Uploaded+rep.Downloaded+rep.TrashedThere != 0 {
		t.Fatalf("readable again: %+v", rep)
	}
	w.same()
}

func TestALinkInAFoldersPlaceIsNotFollowed(t *testing.T) {
	w := newWorld(t)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "mine.txt"), []byte("mine"), 0o600)
	if err := os.Symlink(outside, filepath.Join(w.local, "docs")); err != nil {
		t.Skip(err)
	}
	docs, err := w.d.Mkdir(w.ctx, w.user.ID, w.synced.ID, "docs", false)
	if err != nil {
		t.Fatal(err)
	}
	w.upload(docs, "x.txt", "from the server")
	w.upload(docs, "mine.txt", "the server's")
	for range 2 {
		rep, err := w.e.Sync(w.ctx)
		if err != nil || rep.Downloaded+rep.Uploaded+rep.TrashedThere != 0 || len(rep.Problems) != 1 {
			t.Fatalf("%+v %v", rep, err)
		}
	}
	left, _ := os.ReadDir(outside)
	if len(left) != 1 || len(w.there()) != 3 {
		t.Fatalf("outside %v, there %v", left, w.there())
	}
	// A folder kept before, replaced by a link: what it held is not deleted there.
	w.write("pictures/p.jpg", "p")
	w.e.Sync(w.ctx)
	os.RemoveAll(filepath.Join(w.local, "pictures"))
	os.Symlink(outside, filepath.Join(w.local, "pictures"))
	w.e.Sync(w.ctx)
	if w.there()["pictures/p.jpg"] != "p" {
		t.Fatal("deleted on the server for a link here")
	}
}

func TestASaveThatKeepsSizeAndTimeIsSent(t *testing.T) {
	w := newWorld(t)
	p := filepath.Join(w.local, "a.txt")
	now := time.Now().Truncate(2 * time.Second) // as a USB stick keeps it
	save := func(text string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, now, now)
	}
	save("aaaa")
	w.sync()
	save("bbbb")
	w.sync()
	if got := w.there()["a.txt"]; got != "bbbb" {
		t.Fatalf("the second save did not go: %q", got)
	}
}

func TestWhatAnEndedRunLeftIsTakenAway(t *testing.T) {
	w := newWorld(t)
	w.sync()
	left := filepath.Join(w.local, desktop.Kept, "tmp", "in-123")
	os.WriteFile(left, []byte("half of a film"), 0o600)
	w.sync()
	if _, err := os.Lstat(left); err == nil {
		t.Fatal("still there")
	}
}

func TestAServerThatNeverAnswersDoesNotHoldThePass(t *testing.T) {
	defer desktop.SetPatience(200*time.Millisecond, 200*time.Millisecond)()
	hold := make(chan struct{})
	var where atomic.Value
	where.Store("children")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/changes":
			fmt.Fprint(w, `{"changes":[],"cursor":0}`)
		case strings.HasSuffix(r.URL.Path, where.Load().(string)):
			if where.Load() == "content" { // some of it, then nothing
				w.Write([]byte("begin"))
				w.(http.Flusher).Flush()
			}
			select {
			case <-hold:
			case <-r.Context().Done():
			}
		default:
			json.NewEncoder(w).Encode(map[string]any{"items": []desktop.Node{{ID: "f", Name: "f.bin", Kind: "file", Size: 100, Rev: 1}}})
		}
	}))
	defer srv.Close()
	defer close(hold)
	e, err := desktop.NewEngine(desktop.Folder{Local: t.TempDir(), RemoteID: "root", State: filepath.Join(t.TempDir(), "s.json")}, desktop.NewRemote(srv.URL, "t", nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"children", "content"} {
		where.Store(w)
		type end struct {
			rep desktop.Report
			err error
		}
		done := make(chan end, 1)
		go func() {
			rep, err := e.Sync(context.Background())
			done <- end{rep, err}
		}()
		select {
		case d := <-done:
			if d.err == nil && len(d.rep.Problems) == 0 {
				t.Fatal(w, "nothing was said")
			}
		case <-time.After(10 * time.Second):
			t.Fatal(w, "the pass still waits")
		}
	}
}

// On a disk that does not tell large letters from small ones the new name is there already: the same file.
func TestANameThatDiffersOnlyInCase(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "photos"), filepath.Join(dir, "Photos")
	os.WriteFile(from, []byte("x"), 0o600)
	if err := os.Link(from, to); err != nil { // one file seen under both names, as there
		t.Skip(err)
	}
	between := to + ".keptbox-renaming"
	if err := os.WriteFile(between, []byte("unsent"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := desktop.RenameHere(from, to); !errors.Is(err, fs.ErrExist) {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(between); err != nil || string(b) != "unsent" {
		t.Fatal("overwrote an unrelated local file")
	}
	if err := os.Remove(between); err != nil {
		t.Fatal(err)
	}
	if err := desktop.RenameHere(from, to); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(to); err != nil || string(b) != "x" {
		t.Fatal(err)
	}
	if _, err := os.Lstat(from); err == nil {
		t.Fatal("still under the old name")
	}
	if _, err := os.Lstat(between); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("left a temporary name")
	}
	os.WriteFile(from, []byte("another"), 0o600)
	if err := desktop.RenameHere(to, from); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("another file has that name: %v", err)
	}
}
