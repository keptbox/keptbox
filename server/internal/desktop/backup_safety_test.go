package desktop_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/names"
)

// Only backed up: what the server compares without the size of the letters stays apart, whatever comes together there.
func TestABackupKeepsNamesApart(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	w.write("Note.txt", "the same")
	w.write("note.txt", "the same")
	w.write("Album/a.txt", "the same")
	w.write("album/a.txt", "the same")
	os.Mkdir(filepath.Join(w.local, "Empty"), 0o755)
	os.Mkdir(filepath.Join(w.local, "empty"), 0o755)
	if len(w.here()) != 8 {
		t.Skip("one name here")
	}
	w.up()
	want := []string{"Note.txt=the same", "note (2).txt=the same", "Album=/", "Album/a.txt=the same", "album (2)=/", "album (2)/a.txt=the same", "Empty=/", "empty (2)=/"}
	w.has(slices.Clone(want)...)
	w.way(true)
	w.rest()
	w.write("note.txt", "changed") // one of the two alone
	w.write("album/a.txt", "changed too")
	w.up()
	want[1], want[5] = "note (2).txt=changed", "album (2)/a.txt=changed too"
	w.has(slices.Clone(want)...)

	// When the state is lost, the files are known again by their bytes, and are not there twice.
	w = newWorld(t)
	w.way(true)
	w.write("Note.txt", "one")
	w.write("note.txt", "two")
	w.up()
	was := w.there()
	os.Remove(w.e.F.State)
	w.way(true)
	w.up()
	if there := w.there(); len(there) != 2 || fmt.Sprint(there) != fmt.Sprint(was) {
		t.Errorf("%v, was %v", there, was)
	}
	w.rest()

	// The name of a folder is a file's there, in other letters, and its number is another folder's.
	w = newWorld(t)
	w.way(true)
	w.write("Box", "a file")
	w.write("other/in.txt", "in other")
	w.up()
	w.rm("Box")
	w.renameThere("other", "BOX (2)")
	w.write("box/in.txt", "in box")
	w.up()
	w.has("Box=a file", "BOX (2)=/", "BOX (2)/in.txt=in other", "box (3)=/", "box (3)/in.txt=in box")
	w.rest()
	w.mv("box", "BOX") // the same folder, and only its letters change
	w.up()
	w.write("BOX/new.txt", "new")
	w.up()
	w.rest()
	if there := w.there(); len(there) != 7 {
		t.Errorf("%v", there)
	}
}

// Taken names that are as long as names can be.
func TestABackupOfLongTakenNames(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	one, two := strings.Repeat("ü", 127), strings.Repeat("a", 251)+".txt"
	w.write(one, "a file")
	w.write(two+"/in.txt", "in a folder")
	w.up()
	w.rm(one)
	w.rm(two)
	w.up()
	w.write(one+"/in.txt", "now a folder")
	w.write(two, "now a file")
	w.up()
	w.has(one+"=a file", two+"=/", two+"/in.txt=in a folder", names.Numbered(one, 2, true)+"=/", names.Numbered(one, 2, true)+"/in.txt=now a folder", names.Numbered(two, 2, false)+"=now a file")
	w.rest()
}

// What the server says it made of a file that was sent is looked at before it is written down.
func TestABackupLooksAtTheAnswer(t *testing.T) {
	for name, wrong := range map[string]func(n map[string]any, other string){
		"no number":      func(n map[string]any, other string) { n["id"] = "" },
		"another folder": func(n map[string]any, other string) { n["parent_id"] = "another" },
		"another file":   func(n map[string]any, other string) { n["id"] = other },
		"a folder":       func(n map[string]any, other string) { n["kind"] = "dir" },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.way(true)
			w.write("a.txt", "a")
			w.up()
			other, sent := w.at("a.txt").ID, false
			w.write("b.txt", "b")
			w.through(func(q *http.Request) (*http.Response, error) {
				res, err := http.DefaultTransport.RoundTrip(q)
				if q.Method == http.MethodPatch {
					sent = true
				} else if sent && err == nil && q.Method == http.MethodGet && strings.HasPrefix(q.URL.Path, "/api/v1/nodes/") {
					sent = false
					n := map[string]any{}
					json.NewDecoder(res.Body).Decode(&n)
					wrong(n, other)
					b, _ := json.Marshal(n)
					res.Body, res.ContentLength = io.NopCloser(bytes.NewReader(b)), int64(len(b))
				}
				return res, err
			})
			if rep, err := w.e.Sync(w.ctx); err != nil || len(rep.Problems) != 1 {
				t.Errorf("%v %+v", err, rep)
			}
			w.up()
			w.has("a.txt=a", "b.txt=b")
			w.rest()
		})
	}
}

// A folder nothing can be written in is backed up like any other.
func TestABackupOfAFolderThatCannotBeWrittenIn(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("no such folder here")
	}
	w := newWorld(t)
	w.way(true)
	w.write("a.txt", "a")
	os.Chmod(w.local, 0o555)
	defer os.Chmod(w.local, 0o755)
	w.up()
	w.has("a.txt=a")
	w.rest()
	if left, _ := os.ReadDir(w.local); len(left) != 1 {
		t.Errorf("%v", left)
	}
}

// The way changed twice with no pass between: what was deleted here meanwhile stays there.
func TestTheWayChangedAndBackWithoutAPass(t *testing.T) {
	w := newWorld(t)
	c := w.client()
	for i := range 10 {
		w.write(fmt.Sprintf("%d.txt", i), fmt.Sprint(i))
	}
	if err := c.Keep(desktop.Pair{Local: w.local, RemoteID: w.synced.ID, RemotePath: "Laptop", Way: desktop.Both}, nil, desktop.Choice{}); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	w.same()
	for _, way := range []string{desktop.Up, desktop.Both} {
		if err := c.SetWay(w.synced.ID, way); err != nil {
			t.Fatal(err)
		}
		if way == desktop.Up {
			w.rm("3.txt")
		}
	}
	c.Pass(w.ctx)
	w.same()
	if len(w.there()) != 10 {
		t.Errorf("%v", w.there())
	}
	// Said again, nothing changes: a deletion is one.
	if err := c.SetWay(w.synced.ID, desktop.Both); err != nil {
		t.Fatal(err)
	}
	w.rm("4.txt")
	c.Pass(w.ctx)
	if len(w.there()) != 9 {
		t.Errorf("%v", w.there())
	}
}

// Deleted there and put back there, a file of a folder that goes both ways again is kept like the others.
func TestPutBackThereItIsKeptAgain(t *testing.T) {
	w := newWorld(t)
	c := w.client()
	w.write("a.txt", "a")
	w.write("b.txt", "b")
	old := time.Now().Add(-time.Minute)
	os.Chtimes(filepath.Join(w.local, "a.txt"), old, old)
	if err := c.Keep(desktop.Pair{Local: w.local, RemoteID: w.synced.ID, RemotePath: "Laptop", Way: desktop.Up}, nil, desktop.Choice{}); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	id := w.at("a.txt").ID
	w.trashThere("a.txt")
	w.write("c.txt", "it looks at the server for this")
	c.Pass(w.ctx)
	if files, _, _ := c.KeptIn(w.synced.ID); files != 2 {
		t.Errorf("%d files are kept, not 2", files)
	}
	if _, err := w.d.Restore(w.ctx, w.user.ID, id); err != nil {
		t.Fatal(err)
	}
	if err := c.SetWay(w.synced.ID, desktop.Both); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	if files, _, _ := c.KeptIn(w.synced.ID); files != 3 {
		t.Errorf("%d files are kept, not 3", files)
	}
}

// A folder here with nothing to back up in it makes none on the server beside a file of its name.
func TestABackupOfSomeFilesBesideAFileOfThatName(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	w.upload(w.synced, "photos", "a file there")
	w.choose(desktop.Choice{Mode: desktop.Only, Kinds: []string{desktop.Music}})
	w.e.F.UpOnly = true
	w.write("photos/a.jpg", "left aside")
	w.write("a.mp3", "a song")
	w.up()
	w.has("photos=a file there", "a.mp3=a song")
	w.rest()
}
