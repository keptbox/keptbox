package desktop_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// A folder that is only backed up (ADR 0106). What this must never do is change anything here, or take anything away on the server.

// way starts the engine again, as the program does when the direction is chosen: only up, or both ways.
func (w *world) way(up bool) {
	w.t.Helper()
	w.engine()
	w.e.F.UpOnly = up
}

func (w *world) rm(rel string) {
	w.t.Helper()
	if err := os.RemoveAll(filepath.Join(w.local, rel)); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) mv(from, to string) {
	w.t.Helper()
	os.MkdirAll(filepath.Dir(filepath.Join(w.local, to)), 0o755)
	if err := os.Rename(filepath.Join(w.local, from), filepath.Join(w.local, to)); err != nil {
		w.t.Fatal(err)
	}
}

// find is what is at rel on the server.
func (w *world) find(rel string) (drive.Node, bool) {
	w.t.Helper()
	at := w.synced
	for _, part := range strings.Split(rel, "/") {
		kids, err := w.d.List(w.ctx, w.user.ID, at.ID)
		if err != nil {
			return at, false
		}
		i := slices.IndexFunc(kids, func(n drive.Node) bool { return n.Name == part })
		if i < 0 {
			return at, false
		}
		at = kids[i]
	}
	return at, true
}

func (w *world) trashThere(rel string) {
	w.t.Helper()
	n, ok := w.find(rel)
	if !ok {
		w.t.Fatal(rel, "is not on the server")
	}
	if err := w.d.Trash(w.ctx, w.user.ID, n.ID, n.Rev); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) renameThere(rel, name string) {
	w.t.Helper()
	n, ok := w.find(rel)
	if !ok {
		w.t.Fatal(rel, "is not on the server")
	}
	if _, err := w.d.Update(w.ctx, w.user.ID, n.ID, n.Rev, drive.Change{Name: &name}); err != nil {
		w.t.Fatal(err)
	}
}

// has fails unless the server's folder is exactly this, "path=content", folders with "/".
func (w *world) has(want ...string) {
	w.t.Helper()
	var got []string
	for p, content := range w.there() {
		got = append(got, p+"="+content)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		w.t.Fatalf("on the server\ngot  %q\nwant %q", got, want)
	}
}

// touched is everything about the folder here that a pass could change.
func (w *world) touched() map[string]string {
	out := map[string]string{}
	filepath.WalkDir(w.local, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			w.t.Fatal(err)
		}
		if d.Name() == desktop.Kept {
			return filepath.SkipDir
		}
		if p == w.local {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			w.t.Fatal(err)
		}
		said := fi.Mode().String()
		if !fi.IsDir() {
			b, _ := os.ReadFile(p)
			said += fmt.Sprint(" ", fi.ModTime().UnixNano(), " ", string(b))
		}
		out[p] = said
		return nil
	})
	return out
}

// ever is all the server holds, by node: each folder, and each content of a file, now or before.
func (w *world) ever() map[string]bool {
	w.t.Helper()
	out := map[string]bool{}
	var walk func(id string)
	walk = func(id string) {
		kids, err := w.d.List(w.ctx, w.user.ID, id)
		if err != nil {
			w.t.Fatal(err)
		}
		for _, n := range kids {
			if n.IsDir() {
				out[n.ID] = true
				walk(n.ID)
				continue
			}
			out[n.ID+" "+*n.ContentHash] = true
			old, err := w.d.Versions(w.ctx, w.user.ID, n.ID)
			if err != nil {
				w.t.Fatal(err)
			}
			for _, v := range old {
				out[n.ID+" "+v.ContentHash] = true
			}
		}
	}
	walk(w.synced.ID)
	return out
}

// up is a pass of a folder that is only backed up, with what no such pass may ever do looked for after it.
func (w *world) up() desktop.Report {
	w.t.Helper()
	here, there := w.touched(), w.ever()
	rep := w.sync()
	now := w.touched()
	for p, was := range here {
		if now[p] != was {
			w.t.Fatalf("changed here: %s\nwas %q\nis  %q", p, was, now[p])
		}
	}
	if len(now) != len(here) {
		w.t.Fatalf("came here: %d, was %d", len(now), len(here))
	}
	after := w.ever()
	for what := range there {
		if !after[what] {
			w.t.Fatalf("gone from the server: %s\n%v", what, keys(w.there()))
		}
	}
	if rep.Downloaded+rep.TrashedHere+rep.TrashedThere+rep.Conflicts != 0 {
		w.t.Fatalf("more than a backup: %+v", rep)
	}
	return rep
}

func (w *world) rest() {
	w.t.Helper()
	if rep := w.up(); rep.Uploaded+rep.Moved != 0 {
		w.t.Fatalf("not at rest: %+v", rep)
	}
}

func TestABackupGoesOneWay(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	w.write("a.txt", "a")
	w.write("d/b.txt", "b")
	os.Mkdir(filepath.Join(w.local, "empty"), 0o755)
	w.up()
	w.has("a.txt=a", "d=/", "d/b.txt=b", "empty=/")
	w.rest()

	// Changed here: a new version, the old one kept.
	w.write("a.txt", "a again")
	w.up()
	w.has("a.txt=a again", "d=/", "d/b.txt=b", "empty=/")
	if old, _ := w.d.Versions(w.ctx, w.user.ID, w.at("a.txt").ID); len(old) != 1 {
		t.Fatalf("its versions: %v", old)
	}

	// Deleted here: it stays there. Also a whole folder, and all of them.
	w.rm("a.txt")
	w.rm("d")
	w.rm("empty")
	w.up()
	w.has("a.txt=a again", "d=/", "d/b.txt=b", "empty=/")
	w.rest()

	// Made again here: a new version of what is there.
	w.write("a.txt", "a, once more")
	w.up()
	w.has("a.txt=a, once more", "d=/", "d/b.txt=b", "empty=/")

	// Added there: it does not come.
	w.upload(w.synced, "theirs.txt", "theirs")
	w.upload(w.mkdir(w.synced, "their folder"), "x.txt", "x")
	w.up()
	w.expect(w.here(), "a.txt")
	w.rest()
}

func TestABackupLeavesWhatHappensThereAlone(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	for _, p := range []string{"changed.txt", "deleted.txt", "d/one.txt", "d/two.txt", "renamed.txt", "f/three.txt"} {
		w.write(p, p)
	}
	w.up()
	id := w.at("renamed.txt").ID

	w.upload(w.synced, "changed.txt", "changed there")
	w.trashThere("deleted.txt")
	w.trashThere("d")
	w.renameThere("renamed.txt", "new name.txt")
	w.renameThere("f", "g")
	w.engine()
	w.e.F.UpOnly = true
	theirs := []string{"changed.txt=changed there", "new name.txt=renamed.txt", "g=/", "g/three.txt=f/three.txt"}
	w.rest() // the first after a start looks at the server, if something changed there
	w.rest()
	w.has(theirs...)
	for p, want := range map[string]string{"deleted.txt": desktop.MarkNone, "d": desktop.MarkNone, "d/one.txt": desktop.MarkNone,
		"renamed.txt": desktop.MarkKept, "f/three.txt": desktop.MarkKept, "changed.txt": desktop.MarkKept, "": desktop.MarkKept} {
		if got := w.e.Mark(p); got != want {
			t.Errorf("the mark of %q: %q, want %q", p, got, want)
		}
	}

	// Changed here, each goes: over what changed there, again when it was deleted there, and to where it is now.
	for _, p := range []string{"changed.txt", "deleted.txt", "d/one.txt", "renamed.txt", "f/three.txt"} {
		w.write(p, p+" changed here")
	}
	w.write("f/new.txt", "new in f")
	w.up()
	w.has("changed.txt=changed.txt changed here", "deleted.txt=deleted.txt changed here", "d=/", "d/one.txt=d/one.txt changed here",
		"new name.txt=renamed.txt changed here", "g=/", "g/three.txt=f/three.txt changed here", "g/new.txt=new in f")
	if w.at("new name.txt").ID != id {
		t.Error("the file renamed there is another one now")
	}
	if got := w.e.Mark("deleted.txt"); got != desktop.MarkKept {
		t.Errorf("sent again, its mark is %q", got)
	}
	w.rest()
}

func TestABackupTakesOverAFolderThatIsThere(t *testing.T) {
	w := newWorld(t)
	d := w.mkdir(w.synced, "d")
	w.upload(d, "same.txt", "the same")
	same, _ := w.find("d/same.txt")
	w.upload(d, "other.txt", "older")
	w.upload(d, "only there.txt", "x")
	w.write("d/same.txt", "the same")
	w.write("d/other.txt", "as it is here")
	w.way(true)
	if rep := w.up(); rep.Uploaded != 1 {
		t.Fatalf("%+v", rep)
	}
	w.has("d=/", "d/same.txt=the same", "d/other.txt=as it is here", "d/only there.txt=x")
	if n, _ := w.find("d/same.txt"); n.Rev != same.Rev {
		t.Error("the same bytes were sent again")
	}
	w.rest()
}

func TestABackupWhenANameIsTaken(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	w.write("x", "a file")
	w.write("y/in.txt", "in a folder")
	w.up()
	w.rm("x")
	w.rm("y")
	w.up()
	w.write("x/deep/in.txt", "now a folder")
	w.write("y", "now a file")
	w.up()
	want := []string{"x=a file", "x (2)=/", "x (2)/deep=/", "x (2)/deep/in.txt=now a folder", "y=/", "y/in.txt=in a folder", "y (2)=now a file"}
	w.has(want...)
	w.rest()
	w.way(true)
	w.rest()
	w.has(want...)

	// The name of one is the other's there: each stays its own.
	w = newWorld(t)
	w.way(true)
	w.write("one.txt", "one")
	w.up()
	w.renameThere("one.txt", "two.txt")
	w.write("two.txt", "two")
	w.up()
	w.has("two.txt=one", "two (2).txt=two")
	w.write("one.txt", "one, changed")
	w.write("two.txt", "two, changed")
	w.up()
	w.has("two.txt=one, changed", "two (2).txt=two, changed")
	w.rest()

	// The same with folders: they are two, and what is in them does not come together.
	w = newWorld(t)
	w.way(true)
	w.write("b/same.txt", "in b")
	w.up()
	w.renameThere("b", "a")
	w.write("a/same.txt", "in a")
	w.write("c.txt", "c")
	w.up()
	w.has("a=/", "a/same.txt=in b", "a (2)=/", "a (2)/same.txt=in a", "c.txt=c")
	w.write("b/new.txt", "new in b")
	w.write("a/new.txt", "new in a")
	w.up()
	w.has("a=/", "a/same.txt=in b", "a/new.txt=new in b", "a (2)=/", "a (2)/same.txt=in a", "a (2)/new.txt=new in a", "c.txt=c")
	w.rest()

	// Gone here, it is nobody's: a new one of that name goes on where it is, whichever name comes first.
	for _, names := range [][2]string{{"a", "z"}, {"z", "a"}} {
		w = newWorld(t)
		w.way(true)
		was, now := names[0], names[1]
		w.write(was+"/x.txt", "x")
		w.write(was+".txt", "before")
		w.up()
		w.renameThere(was, now)
		w.renameThere(was+".txt", now+".txt")
		w.rm(was)
		w.rm(was + ".txt")
		w.write(now+"/y.txt", "y")
		w.write(now+".txt", "after")
		w.up()
		w.has(now+"=/", now+"/x.txt=x", now+"/y.txt=y", now+".txt=after")
		w.rest()
	}
}

// Two folders whose names differ only in their letters' size are two on this computer's disk, if it has both.
func TestABackupOfNamesThatDifferInCapitals(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	w.write("Photos/a.txt", "in Photos")
	w.write("photos/a.txt", "in photos")
	w.write("Note.txt", "Note")
	w.write("note.txt", "note")
	if len(w.here()) != 6 {
		t.Skip("one name here")
	}
	w.up()
	var got []string
	for _, content := range w.there() {
		if content != "/" {
			got = append(got, content)
		}
	}
	slices.Sort(got)
	if strings.Join(got, "|") != "Note|in Photos|in photos|note" {
		t.Fatalf("%v", w.there())
	}
	was := len(w.there())
	w.write("photos/b.txt", "b")
	w.write("note.txt", "note, changed")
	w.up()
	if there := w.there(); len(there) != was+1 {
		t.Fatalf("%v", there)
	}
	w.rest()
}

func TestABackupFollowsARenameHere(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	w.write("a.txt", "a")
	w.write("d/b.txt", "b")
	w.write("d/e/c.txt", "c")
	w.up()
	a, d := w.at("a.txt").ID, w.at("d").ID
	w.upload(w.at("d"), "theirs.txt", "theirs")
	w.mv("a.txt", "new/a2.txt")
	w.mv("d", "D2")
	w.write("D2/b.txt", "b, changed")
	if rep := w.up(); rep.Moved != 2 || rep.Uploaded != 1 {
		t.Fatalf("%+v", rep)
	}
	w.has("new=/", "new/a2.txt=a", "D2=/", "D2/b.txt=b, changed", "D2/e=/", "D2/e/c.txt=c", "D2/theirs.txt=theirs")
	if n, _ := w.find("new/a2.txt"); n.ID != a || w.at("D2").ID != d {
		t.Fatal("sent as new ones")
	}
	w.rest()
}

// Many disks give the identity of what was deleted to the next new file. The deleted one is still to stay under its name.
func TestANewFileInThePlaceOfADeletedOne(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	w.write("old.txt", "old text")
	w.write("old/f.txt", "same length")
	w.write("old/g.txt", "g")
	w.up()
	w.rest()
	when := func(rel string) time.Time {
		fi, err := os.Stat(filepath.Join(w.local, rel))
		if err != nil {
			t.Fatal(err)
		}
		return fi.ModTime()
	}
	file, in := when("old.txt"), when("old/f.txt")
	w.rm("old.txt")
	w.rm("old")
	// As long as the old ones, and as old: only the bytes tell.
	w.write("new.txt", "new text")
	w.write("new/f.txt", "SAME LENGTH")
	os.Chtimes(filepath.Join(w.local, "new.txt"), file, file)
	os.Chtimes(filepath.Join(w.local, "new/f.txt"), in, in)

	// The disk of whoever runs this may not do it, so the state says it did.
	b, err := os.ReadFile(w.e.F.State)
	if err != nil {
		t.Fatal(err)
	}
	st := map[string]any{}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	if err := d.Decode(&st); err != nil {
		t.Fatal(err)
	}
	for old, now := range map[string]string{"old.txt": "new.txt", "old": "new", "old/f.txt": "new/f.txt"} {
		st["sent"].(map[string]any)[old].(map[string]any)["ino"] = desktop.FileID(filepath.Join(w.local, now))
	}
	b, _ = json.Marshal(st)
	if err := os.WriteFile(w.e.F.State, b, 0o600); err != nil {
		t.Fatal(err)
	}
	w.way(true)
	if rep := w.up(); rep.Moved != 0 {
		t.Fatalf("%+v", rep)
	}
	w.has("old.txt=old text", "old=/", "old/f.txt=same length", "old/g.txt=g", "new.txt=new text", "new=/", "new/f.txt=SAME LENGTH")
}

func TestABackupGoesOnAfterAStop(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	for i := range 12 {
		w.write(fmt.Sprintf("d%d/f.txt", i), fmt.Sprint("f", i))
	}
	w.up()
	w.rm("d1")
	w.write("d2/f.txt", "changed while it was closed")
	w.mv("d3", "d33")
	w.trashThere("d4")
	w.way(true)
	w.up()
	there := w.there()
	if there["d1/f.txt"] != "f1" || there["d2/f.txt"] != "changed while it was closed" || there["d33/f.txt"] != "f3" || there["d3/f.txt"] != "" || there["d4/f.txt"] != "" {
		t.Fatalf("%v", there)
	}
	w.rest()
}

// The state is lost, or the folder was forgotten and is added again.
func TestABackupThatStartsAnew(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	w.write("a.txt", "a")
	w.write("b.txt", "b")
	w.write("c.txt", "c")
	w.up()
	w.rm("a.txt")
	w.write("b.txt", "b2")
	w.trashThere("c.txt")
	if err := os.Remove(w.e.F.State); err != nil {
		t.Fatal(err)
	}
	w.way(true)
	w.up()
	w.has("a.txt=a", "b.txt=b2", "c.txt=c")
	w.rest()
}

func TestABackupOfAServerThatWentBack(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	w.write("a.txt", "one")
	w.write("same.txt", "same")
	w.write("unwanted.txt", "deleted there")
	w.up()
	w.trashThere("unwanted.txt")
	w.write("same.txt", "same again")
	w.up()
	old := w.at("a.txt")
	var mark int64
	if err := w.db.QueryRow(`SELECT max(seq) FROM change_log`).Scan(&mark); err != nil {
		t.Fatal(err)
	}
	w.write("a.txt", "two, newer")
	w.write("new.txt", "made after the backup")
	w.up()
	w.up() // its own changes are in the server's journal: this one has read them
	at := filepath.Join(w.data, "files", "alice", "Laptop")
	if err := os.WriteFile(filepath.Join(at, "a.txt"), []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	then := time.UnixMilli(old.Mtime) // the backup's files have their times
	os.Chtimes(filepath.Join(at, "a.txt"), then, then)
	os.Remove(filepath.Join(at, "new.txt"))
	for _, q := range []string{
		fmt.Sprintf(`DELETE FROM change_log WHERE seq > %d`, mark),
		fmt.Sprintf(`UPDATE nodes SET rev = %d, content_hash = '%s', size = %d, mtime = %d WHERE id = '%s'`, old.Rev, *old.ContentHash, old.Size, old.Mtime, old.ID),
		`DELETE FROM nodes WHERE name = 'new.txt'`,
		fmt.Sprintf(`UPDATE nodes SET disk_mtime = %d, disk_ino = %d WHERE id = '%s'`, then.UnixNano(), int64(desktop.FileID(filepath.Join(at, "a.txt"))), old.ID),
		fmt.Sprintf(`DELETE FROM node_versions WHERE node_id = '%s'`, old.ID),
	} {
		if _, err := w.db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	here := w.touched()
	rep, err := w.e.Sync(w.ctx)
	if err != nil || len(rep.Problems) != 1 || !strings.Contains(rep.Problems[0], "some time ago") {
		t.Fatalf("%v %+v", err, rep)
	}
	if fmt.Sprint(w.touched()) != fmt.Sprint(here) {
		t.Fatal("changed here")
	}
	w.has("a.txt=two, newer", "new.txt=made after the backup", "same.txt=same again")
	w.rest()
}

func TestABackupAsksNothingAndDeletesNothing(t *testing.T) {
	w := newWorld(t)
	for i := range 120 {
		w.write(fmt.Sprintf("d/%d.txt", i), fmt.Sprint(i))
	}
	w.sync() // in sync until now, with a question open
	w.rm("d")
	if _, err := w.e.Sync(w.ctx); err != desktop.ErrManyGone {
		t.Fatal(err)
	}
	w.way(true)
	w.up()
	if n := len(w.there()); n != 121 {
		t.Fatalf("%d there", n)
	}
	w.write("d/new.txt", "new")
	w.up()
	w.trashThere("d")
	w.rest()
	w.expect(w.here(), "d d/new.txt")
	w.way(false) // and the old question is not asked now
	w.sync()
	w.same()
}

func TestABackupDoesNotLookAtTheServerForNothing(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	w.write("d/a.txt", "long enough")
	w.up()
	for i := range desktop.FullListingEvery + 2 {
		w.upload(w.synced, "theirs.txt", fmt.Sprint(i))
		if rep := w.up(); rep.Listed {
			t.Fatalf("pass %d listed the server for a change that does not come", i)
		}
	}
	// It is looked at again as soon as something here is to go: that name is taken since.
	w.write("theirs.txt", "mine")
	if rep := w.up(); !rep.Listed || rep.Uploaded != 1 {
		t.Fatalf("%+v", rep)
	}
	w.has("d=/", "d/a.txt=long enough", "theirs.txt=mine")

	// And once in a while, for the marks, when something changed there.
	w.up() // reads of its own change
	back := desktop.UpListsEvery(0)
	defer back()
	if rep := w.up(); !rep.Listed {
		t.Fatal("not looked at after an hour")
	}
	w.trashThere("d/a.txt")
	if rep := w.up(); !rep.Listed || w.e.Mark("d/a.txt") != desktop.MarkNone {
		t.Fatalf("%+v", rep)
	}
	if rep := w.up(); rep.Listed {
		t.Fatal("looked at again, with nothing changed there")
	}
	back()
	// The folder itself deleted there is said at once.
	n, err := w.d.Get(w.ctx, w.user.ID, w.synced.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.d.Trash(w.ctx, w.user.ID, n.ID, n.Rev); err != nil {
		t.Fatal(err)
	}
	if _, err := w.e.Sync(w.ctx); !desktop.IsStatus(err, 404) {
		t.Fatalf("the folder is gone there, and nothing is said: %v", err)
	}
}

func TestABackupOfSomeFiles(t *testing.T) {
	w := newWorld(t)
	w.choose(music)
	w.e.F.UpOnly = true
	w.write("a.mp3", "a")
	w.write("b.jpg", "b")
	w.write("pictures/c.jpg", "c")
	w.up()
	w.has("a.mp3=a")
	w.choose(desktop.Choice{})
	w.e.F.UpOnly = true
	w.up()
	w.has("a.mp3=a", "b.jpg=b", "pictures=/", "pictures/c.jpg=c")
	w.choose(music)
	w.e.F.UpOnly = true
	w.rm("b.jpg")
	w.rm("a.mp3")
	w.up()
	w.has("a.mp3=a", "b.jpg=b", "pictures=/", "pictures/c.jpg=c")
	w.rest()
}

func TestWhatCannotBeReadHereIsNotDeleted(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	w.write("d/a.txt", "a")
	w.write("b.txt", "b")
	w.up()
	w.rm("d")
	if err := os.Symlink(t.TempDir(), filepath.Join(w.local, "d")); err != nil {
		t.Skip(err)
	}
	w.up()
	w.has("b.txt=b", "d=/", "d/a.txt=a")
}

// A folder that cannot be looked into for a while: what is known of it stays known. Else what was deleted there would go again.
func TestAFolderOutOfReachForAWhile(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	w.write("d/a.txt", "long enough")
	w.write("b.txt", "long enough too")
	w.up()
	w.trashThere("d/a.txt")
	w.write("c.txt", "so that the server is looked at")
	w.up()
	away := filepath.Join(t.TempDir(), "d")
	if err := os.Rename(filepath.Join(w.local, "d"), away); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(away, filepath.Join(w.local, "d")); err != nil {
		t.Skip(err)
	}
	w.up()
	w.write("c.txt", "once more, looked at")
	w.up()
	os.Remove(filepath.Join(w.local, "d"))
	if err := os.Rename(away, filepath.Join(w.local, "d")); err != nil {
		t.Fatal(err)
	}
	w.up()
	w.has("b.txt=long enough too", "c.txt=once more, looked at", "d=/")
}

// Deleted here and put back later, as out of this computer's own trash: it is new to the backup, and goes.
func TestPutBackHereItGoesAgain(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	w.write("a.txt", "long enough")
	w.write("b.txt", "long enough too")
	w.up()
	w.up()
	away := filepath.Join(t.TempDir(), "a.txt")
	if err := os.Rename(filepath.Join(w.local, "a.txt"), away); err != nil {
		t.Fatal(err)
	}
	if rep := w.up(); rep.Listed {
		t.Error("the server was listed for a deletion here, which changes nothing there")
	}
	w.trashThere("a.txt")
	w.rest()
	if err := os.Rename(away, filepath.Join(w.local, "a.txt")); err != nil {
		t.Fatal(err)
	}
	w.up()
	w.has("a.txt=long enough", "b.txt=long enough too")
}

// Changing the direction deletes nothing: what is different by then is put together as at the first pass.
func TestFromABackupToBothWays(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	for _, p := range []string{"same.txt", "deleted here.txt", "deleted there.txt", "changed there.txt", "changed here.txt", "late.txt", "renamed there.txt", "d/e.txt"} {
		w.write(p, p)
	}
	w.up()
	w.rm("deleted here.txt")
	w.trashThere("deleted there.txt")
	w.trashThere("d")
	w.upload(w.synced, "changed there.txt", "their text")
	w.upload(w.synced, "only there.txt", "x")
	w.renameThere("renamed there.txt", "their name.txt")
	w.up()
	// After the last pass of the backup, before the first of the other way.
	w.rm("late.txt")
	w.write("changed here.txt", "changed here, later")
	w.way(false)
	rep := w.sync()
	if rep.TrashedHere+rep.TrashedThere != 0 || rep.Conflicts != 1 {
		t.Fatalf("%+v", rep)
	}
	w.sync()
	w.same()
	copyOf := "changed there (conflict, laptop, 2026-12-01 14.05).txt"
	w.has("same.txt=same.txt", "deleted here.txt=deleted here.txt", "deleted there.txt=deleted there.txt", "changed there.txt=their text",
		copyOf+"=changed there.txt", "changed here.txt=changed here, later", "late.txt=late.txt", "only there.txt=x",
		"renamed there.txt=renamed there.txt", "their name.txt=renamed there.txt", "d=/", "d/e.txt=d/e.txt")
	// From here on it goes both ways, also after a start.
	w.way(false)
	w.rm("same.txt")
	w.trashThere("late.txt")
	w.sync()
	w.same()
	if _, here := w.read("late.txt"); here {
		t.Fatal("still here")
	}
	if _, there := w.find("same.txt"); there {
		t.Fatal("still there")
	}
}

// An older version of the program knows nothing of the direction. It must not take the folder for one kept in sync, where what is
// missing on one side is deleted on the other.
func TestAnOlderVersionDoesNotStartOnABackup(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	w.write("a.txt", "a")
	w.up()
	b, err := os.ReadFile(w.e.F.State)
	if err != nil {
		t.Fatal(err)
	}
	// As 0.10.2 reads it.
	var st struct {
		Base map[string]desktop.Entry `json:"base"`
	}
	if err := json.Unmarshal(b, &st); err != nil || st.Base != nil {
		t.Fatalf("it finds a base: %v %v", err, st.Base)
	}
	var first map[string]desktop.Entry
	if err := json.Unmarshal(b, &first); err == nil {
		t.Fatal("it takes it for the first version's")
	}
	w.way(true)
	w.rest()
}

// Anything at all on both sides, and back and forth between the two directions.
func TestABackupNeverTakesAnythingAway(t *testing.T) {
	n := int64(32)
	if testing.Short() {
		n = 6
	}
	for _, seed := range seeds(n) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rnd := rand.New(rand.NewSource(seed))
			w := newWorld(t)
			w.way(true)
			up := true
			names, dirs := []string{"a", "b.txt", "c.txt", "d"}, []string{"", "x", "y", "x/z", "d"}
			gone := map[string]bool{} // contents that somebody took away or wrote over on the server
			takes := func(rel string) {
				for p, content := range w.there() {
					if p == rel || strings.HasPrefix(p, rel+"/") {
						gone[content] = true
					}
				}
			}
			for step := range 60 {
				p := path.Join(dirs[rnd.Intn(len(dirs))], names[rnd.Intn(len(names))])
				full := filepath.Join(w.local, p)
				switch rnd.Intn(11) {
				case 0, 1, 2:
					if fi, err := os.Stat(full); err == nil && fi.IsDir() {
						break
					}
					if os.MkdirAll(filepath.Dir(full), 0o755) == nil {
						w.write(p, fmt.Sprint("here ", step))
					}
				case 3:
					os.RemoveAll(full)
				case 4:
					w.rm(dirs[1+rnd.Intn(4)])
				case 5: // renamed here
					to := filepath.Join(w.local, dirs[rnd.Intn(len(dirs))], fmt.Sprint("r", rnd.Intn(4)))
					if _, err := os.Lstat(to); err != nil {
						os.Rename(full, to)
					}
				case 6:
					if to := filepath.Join(w.local, "y", fmt.Sprint("x", step)); rnd.Intn(2) == 0 {
						os.Rename(filepath.Join(w.local, "x"), to)
					}
				case 7: // new there, or a new content
					at, ok := w.synced, true
					if d := path.Dir(p); d != "." {
						at, ok = w.find(d)
					}
					if n, taken := w.find(p); ok && at.IsDir() && !(taken && n.IsDir()) {
						takes(p)
						w.upload(at, path.Base(p), fmt.Sprint("there ", step))
					}
				case 8:
					if n, ok := w.find(p); ok {
						takes(p)
						w.d.Trash(w.ctx, w.user.ID, n.ID, n.Rev)
					}
				case 9: // renamed there, also to a name that is another's here
					if n, ok := w.find(p); ok {
						name := names[rnd.Intn(len(names))]
						w.d.Update(w.ctx, w.user.ID, n.ID, n.Rev, drive.Change{Name: &name})
					}
				case 10:
					if n, ok := w.find(dirs[1+rnd.Intn(4)]); ok {
						name := fmt.Sprint("moved", rnd.Intn(5))
						w.d.Update(w.ctx, w.user.ID, n.ID, n.Rev, drive.Change{Name: &name})
					}
				}
				if rnd.Intn(3) != 0 {
					continue
				}
				if seed%2 == 1 && rnd.Intn(4) == 0 {
					// The other direction: whatever either side has is still there after it, and both are the same.
					here, there := w.here(), w.ever()
					was := up
					up = !up
					w.way(up)
					w.e.Guard = 1000
					if was {
						for range 3 {
							w.settle()
						}
						w.same()
						now := map[string]bool{}
						for _, content := range w.here() {
							now[content] = true
						}
						for p, content := range here {
							if !now[content] {
								t.Fatalf("step %d: %s (%q) went from here when the direction changed\n%v", step, p, content, w.here())
							}
						}
						after := w.ever()
						for what := range there {
							if !after[what] {
								t.Fatalf("step %d: %s went from the server when the direction changed\n%v", step, what, w.there())
							}
						}
						gone = map[string]bool{}
						continue
					}
				} else if rnd.Intn(4) == 0 {
					w.way(up)
					w.e.Guard = 1000
				}
				if !up {
					w.settle()
					continue
				}
				w.up()
				now := map[string]bool{}
				for _, content := range w.there() {
					now[content] = true
				}
				for p, content := range w.here() {
					if content != "/" && !now[content] && !gone[content] {
						t.Fatalf("step %d: %s (%q) is not backed up\nhere  %v\nthere %v", step, p, content, w.here(), w.there())
					}
					if mark := w.e.Mark(p); content != "/" && now[content] && !gone[content] && mark != desktop.MarkKept && !strings.Contains(p, "(conflict") {
						t.Fatalf("step %d: %s is backed up, and its mark is %q", step, p, mark)
					}
				}
				w.rest()
			}
		})
	}
}

func (w *world) client() *desktop.Client {
	w.t.Helper()
	c, err := desktop.Open(filepath.Join(w.t.TempDir(), "desktop.json"))
	if err != nil {
		w.t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		w.t.Fatal(err)
	}
	return c
}

func TestTheClientKeepsTheWay(t *testing.T) {
	w := newWorld(t)
	c := w.client()
	w.write("a.txt", "a")
	w.write("b.txt", "b")
	videos := w.mkdir(w.synced, "Videos")
	pair := desktop.Pair{Local: w.local, RemoteID: w.synced.ID, RemotePath: "Laptop", Way: desktop.Up}
	if err := c.Keep(pair, []desktop.Out{{ID: videos.ID, Path: "Videos"}}, desktop.Choice{}); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	if n := c.Settings(); n.Folders[0].Way != desktop.Up || len(n.LeftOut) != 0 {
		t.Fatalf("%+v", n)
	}
	w.rm("a.txt")
	w.write("Videos/mine.mp4", "a folder here with the name of one that would have been left out")
	c.Pass(w.ctx)
	w.expect(w.there(), "Videos Videos/mine.mp4 a.txt b.txt")
	w.expect(w.here(), "Videos Videos/mine.mp4 b.txt")

	// After a start it is still so.
	c, err := desktop.Open(c.SettingsFile())
	if err != nil {
		t.Fatal(err)
	}
	w.rm("b.txt")
	c.Pass(w.ctx)
	w.expect(w.there(), "Videos Videos/mine.mp4 a.txt b.txt")

	// Both ways: what is only there comes.
	if err := c.SetWay(w.synced.ID, desktop.Both); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	w.same()
	w.expect(w.here(), "Videos Videos/mine.mp4 a.txt b.txt")
	w.rm("a.txt")
	c.Pass(w.ctx)
	w.expect(w.there(), "Videos Videos/mine.mp4 b.txt")

	// And only up again, with a folder left out before: that is no longer so.
	if err := c.SetLeftOut(w.synced.ID, []desktop.Out{{ID: videos.ID, Path: "Videos"}}); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	w.expect(w.here(), "b.txt")
	if err := c.SetWay(w.synced.ID, desktop.Up); err != nil || len(c.Settings().LeftOut) != 0 {
		t.Fatalf("%v %+v", err, c.Settings())
	}
	w.write("Videos/new.mp4", "new")
	w.rm("b.txt")
	c.Pass(w.ctx)
	w.expect(w.here(), "Videos Videos/new.mp4")
	w.expect(w.there(), "Videos Videos/mine.mp4 Videos/new.mp4 b.txt")
	if err := c.SetWay("another", desktop.Up); err != desktop.ErrNoFolder {
		t.Fatal(err)
	}
}

// An older version of the program was used for a while, and wrote the settings without the way: the folder is still only backed up.
func TestTheWayIsNotLostWithTheSettings(t *testing.T) {
	w := newWorld(t)
	c := w.client()
	w.write("a.txt", "a")
	if err := c.Keep(desktop.Pair{Local: w.local, RemoteID: w.synced.ID, RemotePath: "Laptop", Way: desktop.Up}, nil, desktop.Choice{}); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	file := c.SettingsFile()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	old := map[string]any{}
	if err := json.Unmarshal(b, &old); err != nil {
		t.Fatal(err)
	}
	delete(old["folders"].([]any)[0].(map[string]any), "way")
	b, _ = json.Marshal(old)
	os.WriteFile(file, b, 0o600)
	if c, err = desktop.Open(file); err != nil {
		t.Fatal(err)
	}
	w.rm("a.txt")
	c.Pass(w.ctx)
	w.expect(w.there(), "a.txt")
	if again, err := desktop.Open(file); err != nil || again.Settings().Folders[0].Way != desktop.Up {
		t.Fatalf("%v %+v", err, again.Settings().Folders)
	}
	// A folder from before there was a choice goes both ways, as it did.
	w = newWorld(t)
	c = w.client()
	for _, p := range []string{"a.txt", "c.txt", "d.txt", "e.txt"} { // enough that one may go without a question
		w.write(p, p)
	}
	if err := c.Choose(w.local, w.synced.ID, "Laptop"); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	w.rm("a.txt")
	w.write("b.txt", "b")
	c.Pass(w.ctx)
	w.expect(w.there(), "b.txt c.txt d.txt e.txt")
}

func TestNoBackupWithFilesOnDemand(t *testing.T) {
	w := newWorld(t)
	c := w.client()
	if err := c.Keep(desktop.Pair{Local: w.local, RemoteID: w.synced.ID, RemotePath: "Laptop", OnDemand: true, Way: desktop.Up}, nil, desktop.Choice{}); err != nil {
		t.Fatal(err)
	}
	if got := c.Settings().Folders[0].Way; got != desktop.Both {
		t.Fatal(got)
	}
	if err := c.SetWay(w.synced.ID, desktop.Up); err == nil || c.Settings().Folders[0].Way != desktop.Both {
		t.Fatalf("%v %+v", err, c.Settings().Folders)
	}
}

// What happens on the server is nothing to a computer whose folders are only backed up: it does not even look.
func TestABackupIsNotWokenByTheServer(t *testing.T) {
	for _, way := range []string{desktop.Up, desktop.Both} {
		w := newWorld(t)
		c := w.client()
		c.Interval = time.Hour
		w.write("a.txt", "a")
		if err := c.Keep(desktop.Pair{Local: w.local, RemoteID: w.synced.ID, RemotePath: "Laptop", Way: way}, nil, desktop.Choice{}); err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithCancel(w.ctx)
		done := make(chan struct{})
		go func() { defer close(done); c.Run(ctx) }()
		wait := func(what string, is func() bool) {
			t.Helper()
			for range 100 {
				if is() {
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Fatal(way, what)
		}
		wait("the file goes", func() bool { return w.there()["a.txt"] == "a" })
		time.Sleep(1500 * time.Millisecond) // what its own change brought about is over
		was := c.Status().Last
		w.upload(w.synced, "theirs.txt", "theirs")
		time.Sleep(1800 * time.Millisecond)
		if looked := c.Status().Last != was; looked != (way == desktop.Both) {
			t.Errorf("%s: looked for it: %v", way, looked)
		}
		w.write("b.txt", "b") // and what happens here goes as ever
		wait("the next file goes", func() bool { return w.there()["b.txt"] == "b" })
		stop()
		<-done
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(q *http.Request) (*http.Response, error) { return f(q) }

// The answer to an upload is lost, and by the next pass the file here is as it was before it. What is there is not a change somebody made.
func TestASendCutOffAndTheFilePutBack(t *testing.T) {
	w := newWorld(t)
	w.way(true)
	w.write("a.txt", "as it was")
	w.up()
	w.up()
	var cut atomic.Bool
	r, err := desktop.SignIn(w.ctx, w.url, "alice", "correct horse battery", "", &http.Client{Transport: roundTrip(func(q *http.Request) (*http.Response, error) {
		res, err := http.DefaultTransport.RoundTrip(q)
		if err == nil && q.Method == http.MethodPatch && cut.CompareAndSwap(true, false) {
			res.Body.Close()
			res.StatusCode, res.Body = http.StatusBadRequest, io.NopCloser(strings.NewReader(`{"error":{"code":"cut","message":"cut"}}`))
		}
		return res, err
	})})
	if err != nil {
		t.Fatal(err)
	}
	w.e.R = r
	w.write("a.txt", "changed for a moment")
	cut.Store(true)
	if rep, err := w.e.Sync(w.ctx); err != nil || len(rep.Problems) != 1 || w.there()["a.txt"] != "changed for a moment" {
		t.Fatalf("%v %+v %v", err, rep, w.there())
	}
	w.write("a.txt", "as it was")
	w.up()
	w.has("a.txt=as it was")
	w.rest()
}
