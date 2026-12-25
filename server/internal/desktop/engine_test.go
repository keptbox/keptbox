package desktop_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/disks"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// The engine against the real server in this process (ADR 0033): what it does to files is seen on both
// sides, as they are.

type world struct {
	t      *testing.T
	ctx    context.Context
	d      *drive.Drive
	user   auth.User
	root   drive.Node // the person's root on the server
	synced drive.Node // the server folder kept in sync
	local  string
	r      *desktop.Remote
	e      *desktop.Engine
	url    string
	db     *sql.DB
	data   string // the server's data folder: everything it keeps, files, versions and trash
}

func newWorld(t *testing.T) *world {
	t.Helper()
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir(), DiskRoots: diskRoots()}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	db := dbtest.Open(t, cfg.DBPath())
	if _, err := migrate.Run(ctx, db, migrate.Embedded(), cfg.BackupDir()); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := drive.New(db, cfg, log)
	u, err := auth.New(db).Setup(ctx, auth.NewUser{Username: "alice", Email: "alice@example.com", Password: "correct horse battery"},
		func(tx *sql.Tx, u auth.User) error { _, err := d.CreateRoot(ctx, tx, u.ID, u.Username); return err })
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.New(api.Deps{DB: db, Config: cfg, Log: log, Drive: d,
		Places: func(current string) []disks.Place { return []disks.Place{{Path: current, Current: true}} }}))
	t.Cleanup(srv.Close)
	r, err := desktop.SignIn(ctx, srv.URL, "alice", "correct horse battery", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	root, err := d.Root(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	synced, err := d.Mkdir(ctx, u.ID, root.ID, "Laptop", false)
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, ctx: ctx, d: d, user: u, root: root, synced: synced, local: t.TempDir(), r: r, url: srv.URL, db: db, data: cfg.DataDir}
	w.engine()
	return w
}

// engine starts the engine again from its saved state, as the program does when it starts.
func (w *world) engine() {
	w.t.Helper()
	e, err := desktop.NewEngine(desktop.Folder{Local: w.local, RemoteID: w.synced.ID, State: filepath.Join(w.t.TempDir(), "state.json"), Device: "laptop"}, w.r)
	if err != nil {
		w.t.Fatal(err)
	}
	if w.e != nil {
		e.F.State = w.e.F.State
		if e2, err := desktop.NewEngine(e.F, w.r); err == nil {
			e = e2
		}
	}
	e.Now = func() time.Time { return time.Date(2026, 12, 1, 14, 5, 0, 0, time.UTC) }
	w.e = e
}

func (w *world) approve() {
	w.t.Helper()
	if _, err := w.e.Sync(w.ctx); !errors.Is(err, desktop.ErrManyGone) {
		w.t.Fatalf("no review: %v", err)
	}
	w.e.AllowManyGone = true
}

func (w *world) sync() desktop.Report {
	w.t.Helper()
	rep, err := w.e.Sync(w.ctx)
	if err != nil {
		w.t.Fatalf("sync: %v", err)
	}
	for _, p := range rep.Problems {
		w.t.Errorf("problem: %s", p)
	}
	return rep
}

func (w *world) write(rel, content string) {
	w.t.Helper()
	p := filepath.Join(w.local, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
	// A later write must look changed even within the same clock tick.
	later := time.Now().Add(time.Duration(len(content)+1) * time.Second)
	os.Chtimes(p, later, later)
}

func (w *world) read(rel string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(w.local, filepath.FromSlash(rel)))
	return string(b), err == nil
}

// there is what the server holds in the synced folder: path to content ("/" for folders).
func (w *world) there() map[string]string {
	w.t.Helper()
	out := map[string]string{}
	var walk func(id, prefix string)
	walk = func(id, prefix string) {
		kids, err := w.d.List(w.ctx, w.user.ID, id)
		if errors.Is(err, drive.ErrNotFound) {
			return // gone while it was read: the client is at work beside the test
		}
		if err != nil {
			w.t.Fatal(err)
		}
		for _, n := range kids {
			p := strings.TrimPrefix(prefix+"/"+n.Name, "/")
			if n.IsDir() {
				out[p] = "/"
				walk(n.ID, p)
				continue
			}
			f, _, err := w.d.Open(w.ctx, w.user.ID, n.ID)
			if errors.Is(err, drive.ErrNotFound) {
				continue
			}
			if err != nil {
				w.t.Fatal(err)
			}
			b, _ := io.ReadAll(f)
			f.Close()
			out[p] = string(b)
		}
	}
	walk(w.synced.ID, "")
	return out
}

// here is what the folder on the computer holds, the engine's own folder left out.
func (w *world) here() map[string]string {
	out := map[string]string{}
	filepath.Walk(w.local, func(p string, fi os.FileInfo, err error) error {
		if err != nil || p == w.local {
			return nil
		}
		rel, _ := filepath.Rel(w.local, p)
		rel = filepath.ToSlash(rel)
		if rel == desktop.Kept || strings.HasPrefix(rel, desktop.Kept+"/") {
			return filepath.SkipDir
		}
		if fi.IsDir() {
			out[rel] = "/"
			return nil
		}
		b, _ := os.ReadFile(p)
		out[rel] = string(b)
		return nil
	})
	return out
}

func (w *world) same() {
	w.t.Helper()
	h, s := w.here(), w.there()
	if len(h) != len(s) {
		w.t.Fatalf("here %v\nthere %v", keys(h), keys(s))
	}
	for k, v := range h {
		if s[k] != v {
			w.t.Fatalf("%s: here %q, there %q", k, v, s[k])
		}
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (w *world) upload(parent drive.Node, name, content string) drive.Node {
	w.t.Helper()
	u, err := w.d.CreateUpload(w.ctx, w.user.ID, parent.ID, name, int64(len(content)), "replace")
	if err != nil {
		w.t.Fatal(err)
	}
	_, n, err := w.d.WriteUpload(w.ctx, w.user.ID, u.ID, 0, strings.NewReader(content))
	if err != nil || n == nil {
		w.t.Fatalf("%v %v", n, err)
	}
	return *n
}

func TestTheFirstPassMakesBothTheSame(t *testing.T) {
	w := newWorld(t)
	w.write("notes.txt", "from the laptop")
	w.write("Projects/plan.md", "the plan")
	w.write("Projects/Deep/a.txt", "deep")
	docs, _ := w.d.Mkdir(w.ctx, w.user.ID, w.synced.ID, "Docs", false)
	w.upload(docs, "letter.txt", "from the server")
	w.upload(w.synced, "same.txt", "the same on both")
	w.write("same.txt", "the same on both")
	rep := w.sync()
	if rep.Uploaded != 3 || rep.Downloaded != 1 || rep.Conflicts != 0 {
		t.Fatalf("%+v", rep)
	}
	w.same()
	// A second pass has nothing to do.
	if rep := w.sync(); rep.Uploaded+rep.Downloaded+rep.TrashedHere+rep.TrashedThere != 0 {
		t.Fatalf("again: %+v", rep)
	}
}

func TestAChangeOnOneSideGoesToTheOther(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "one")
	w.write("b.txt", "bee")
	w.sync()
	w.write("a.txt", "two, changed here")
	b := findChild(w, w.synced.ID, "b.txt")
	w.upload(w.synced, "b.txt", "bee, changed there")
	_ = b
	rep := w.sync()
	if rep.Uploaded != 1 || rep.Downloaded != 1 {
		t.Fatalf("%+v", rep)
	}
	w.same()
	// The server kept what was replaced, as an older version.
	a := findChild(w, w.synced.ID, "a.txt")
	if vs, _ := w.d.Versions(w.ctx, w.user.ID, a.ID); len(vs) != 1 {
		t.Fatalf("versions: %d", len(vs))
	}
}

func TestBothChangedKeepsBoth(t *testing.T) {
	w := newWorld(t)
	w.write("report.docx", "first")
	w.sync()
	w.write("report.docx", "the laptop's words")
	w.upload(w.synced, "report.docx", "the server's words")
	rep := w.sync()
	if rep.Conflicts != 1 {
		t.Fatalf("%+v", rep)
	}
	if ev := (desktop.Event{What: desktop.Conflicted, Path: "report.docx", To: "report (conflict, laptop, 2026-12-01 14.05).docx"}); !hasEvent(rep, ev) {
		t.Fatalf("%+v", rep.Recent)
	}
	w.same()
	h := w.here()
	if h["report.docx"] != "the server's words" || h["report (conflict, laptop, 2026-12-01 14.05).docx"] != "the laptop's words" {
		t.Fatalf("%v", h)
	}
	// Appearing on both sides at once, different: both kept too.
	w.write("new.txt", "here")
	w.upload(w.synced, "new.txt", "there")
	if rep := w.sync(); rep.Conflicts != 1 {
		t.Fatalf("%+v", rep)
	}
	w.same()
}

func TestDeletedHereGoesToTheServersTrash(t *testing.T) {
	w := newWorld(t)
	w.write("keep.txt", "keep")
	w.write("gone.txt", "gone")
	w.write("Old/x.txt", "x")
	w.sync()
	os.Remove(filepath.Join(w.local, "gone.txt"))
	os.RemoveAll(filepath.Join(w.local, "Old"))
	w.approve()
	rep := w.sync()
	if rep.TrashedThere < 2 {
		t.Fatalf("%+v", rep)
	}
	w.same()
	trash, _ := w.d.ListTrash(w.ctx, w.user.ID)
	names := map[string]bool{}
	for _, n := range trash {
		names[n.Name] = true
	}
	if !names["gone.txt"] || !names["Old"] {
		t.Fatalf("not in the server's trash: %v", names)
	}
}

func TestDeletedThereIsKeptHereInTheEnginesTrash(t *testing.T) {
	w := newWorld(t)
	w.write("keep.txt", "keep")
	w.write("gone.txt", "the words")
	w.sync()
	n := findChild(w, w.synced.ID, "gone.txt")
	if err := w.d.Trash(w.ctx, w.user.ID, n.ID, n.Rev); err != nil {
		t.Fatal(err)
	}
	w.approve()
	rep := w.sync()
	if rep.TrashedHere != 1 || !hasEvent(rep, desktop.Event{What: desktop.WentHere, Path: "gone.txt"}) {
		t.Fatalf("%+v", rep)
	}
	w.same()
	found := ""
	filepath.Walk(filepath.Join(w.local, desktop.Kept, "trash"), func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() && fi.Name() == "gone.txt" {
			b, _ := os.ReadFile(p)
			found = string(b)
		}
		return nil
	})
	if found != "the words" {
		t.Fatal("not kept in the engine's trash")
	}
}

// Deleted on one side while changed on the other: the change is kept.
func TestAChangeWinsOverADeletion(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "a")
	w.write("b.txt", "b")
	w.write("Box/c.txt", "c")
	w.sync()
	os.Remove(filepath.Join(w.local, "a.txt"))
	w.upload(w.synced, "a.txt", "a, changed there")
	b := findChild(w, w.synced.ID, "b.txt")
	w.d.Trash(w.ctx, w.user.ID, b.ID, b.Rev)
	w.write("b.txt", "b, changed here")
	// A folder deleted here while something in it changed there: it stays, with the change.
	os.RemoveAll(filepath.Join(w.local, "Box"))
	box := findChild(w, w.synced.ID, "Box")
	w.upload(box, "c.txt", "c, changed there")
	w.sync()
	w.same()
	h := w.here()
	if h["a.txt"] != "a, changed there" || h["b.txt"] != "b, changed here" || h["Box/c.txt"] != "c, changed there" {
		t.Fatalf("%v", h)
	}
}

func TestManyGoneAtOnceStopsAndAsks(t *testing.T) {
	w := newWorld(t)
	for i := 0; i < 80; i++ {
		w.write("photos/p"+string(rune('a'+i%26))+string(rune('a'+i/26))+".jpg", "x")
	}
	w.sync()
	os.RemoveAll(filepath.Join(w.local, "photos"))
	if _, err := w.e.Sync(w.ctx); !errors.Is(err, desktop.ErrManyGone) {
		t.Fatalf("went on: %v", err)
	}
	if got := len(w.there()); got != 81 {
		t.Fatalf("the server lost files: %d left", got)
	}
	w.e.AllowManyGone = true
	w.sync()
	w.same()
}

func TestLeftOutAndNotFollowed(t *testing.T) {
	w := newWorld(t)
	w.write("real.txt", "real")
	w.write("~$report.docx", "lock")
	w.write("download.crdownload", "half")
	w.write(".DS_Store", "mac")
	os.Symlink("/etc", filepath.Join(w.local, "link"))
	rep := w.sync()
	if rep.Uploaded != 1 {
		t.Fatalf("%+v", rep)
	}
	if s := w.there(); len(s) != 1 || s["real.txt"] != "real" {
		t.Fatalf("%v", s)
	}
}

func TestTheStateSurvivesARestart(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "a")
	w.sync()
	w.engine() // the program started again
	if rep := w.sync(); rep.Uploaded+rep.Downloaded+rep.Conflicts != 0 {
		t.Fatalf("did it again: %+v", rep)
	}
	os.Remove(filepath.Join(w.local, "a.txt"))
	w.approve()
	if rep := w.sync(); rep.TrashedThere != 1 {
		t.Fatalf("a deletion after a restart: %+v", rep)
	}
}

func findChild(w *world, parent, name string) drive.Node {
	w.t.Helper()
	kids, err := w.d.List(w.ctx, w.user.ID, parent)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, n := range kids {
		if n.Name == name {
			return n
		}
	}
	w.t.Fatalf("no %s", name)
	return drive.Node{}
}

// Something written here at the moment a file from the server takes its place is never written over.
func TestAFileWrittenHereMeanwhileIsNotWrittenOver(t *testing.T) {
	w := newWorld(t)
	w.upload(w.synced, "a.txt", "from the server")
	w.e.SetBeforePlace(func(rel string) {
		if rel == "a.txt" {
			w.write("a.txt", "written here at that moment")
		}
	})
	rep, err := w.e.Sync(w.ctx)
	if err != nil || len(rep.Problems) != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
	if got, _ := w.read("a.txt"); got != "written here at that moment" {
		t.Fatalf("written over: %q", got)
	}
	w.e.SetBeforePlace(nil)
	w.sync() // both kept
	h := w.here()
	if h["a.txt"] != "from the server" || h["a (conflict, laptop, 2026-12-01 14.05).txt"] != "written here at that moment" {
		t.Fatalf("%v", h)
	}
	w.same()
}

// Random histories (ADR 0033's main tool): changes on both sides between passes, in a small set of names
// so that they meet. After each pass both sides are the same, and nothing is reported wrong.
func TestRandomHistoriesEndTheSame(t *testing.T) {
	for _, seed := range seeds(6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			w := newWorld(t)
			rnd := rand.New(rand.NewSource(seed))
			paths := []string{"a.txt", "b.txt", "c.txt", "D/x.txt", "D/y.txt", "E/F/z.txt"}
			token := 0
			next := func() string { token++; return fmt.Sprintf("v%d", token) }
			for round := 0; round < 25; round++ {
				for i := rnd.Intn(4); i >= 0; i-- {
					p := paths[rnd.Intn(len(paths))]
					switch rnd.Intn(6) {
					case 0, 1: // written here
						w.write(p, next())
					case 2: // deleted here
						os.Remove(filepath.Join(w.local, filepath.FromSlash(p)))
					case 4: // renamed here, to another of the names
						to := paths[rnd.Intn(len(paths))]
						dst := filepath.Join(w.local, filepath.FromSlash(to))
						if _, err := os.Lstat(dst); err != nil {
							os.MkdirAll(filepath.Dir(dst), 0o755)
							os.Rename(filepath.Join(w.local, filepath.FromSlash(p)), dst)
						}
					case 5: // renamed there, in its folder
						parts := strings.Split(p, "/")
						dir := w.synced
						ok := true
						for _, d := range parts[:len(parts)-1] {
							n, found := child(w, dir.ID, d)
							if !found {
								ok = false
								break
							}
							dir = n
						}
						if ok {
							if n, found := child(w, dir.ID, parts[len(parts)-1]); found {
								name := next() + ".txt"
								w.d.Update(w.ctx, w.user.ID, n.ID, n.Rev, drive.Change{Name: &name})
							}
						}
					case 3: // written or deleted there
						dir := w.synced
						parts := strings.Split(p, "/")
						for _, d := range parts[:len(parts)-1] {
							n, err := w.d.Mkdir(w.ctx, w.user.ID, dir.ID, d, true)
							if err != nil {
								t.Fatal(err)
							}
							dir = n
						}
						if rnd.Intn(3) == 0 {
							if n, ok := child(w, dir.ID, parts[len(parts)-1]); ok {
								w.d.Trash(w.ctx, w.user.ID, n.ID, n.Rev)
							}
						} else {
							w.upload(dir, parts[len(parts)-1], next())
						}
					}
				}
				rep, err := w.e.Sync(w.ctx)
				if errors.Is(err, desktop.ErrManyGone) {
					w.e.AllowManyGone = true
					rep, err = w.e.Sync(w.ctx)
				}
				if err != nil {
					t.Fatalf("round %d: %v", round, err)
				}
				for _, p := range rep.Problems {
					t.Fatalf("round %d: %s", round, p)
				}
				w.same()
			}
		})
	}
}

func child(w *world, parent, name string) (drive.Node, bool) {
	kids, _ := w.d.List(w.ctx, w.user.ID, parent)
	for _, n := range kids {
		if n.Name == name {
			return n, true
		}
	}
	return drive.Node{}, false
}

// Two conflicts on one file within a minute: each conflict copy is kept, numbered, none written over.
func TestTwoConflictsInAMinuteKeepBothCopies(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "base")
	w.sync()
	for i, words := range []string{"first here", "second here"} {
		w.write("a.txt", words)
		w.upload(w.synced, "a.txt", fmt.Sprintf("there %d", i))
		if rep := w.sync(); rep.Conflicts != 1 {
			t.Fatalf("%d: %+v", i, rep)
		}
	}
	w.same()
	h := w.here()
	if h["a (conflict, laptop, 2026-12-01 14.05).txt"] != "first here" || h["a (conflict, laptop, 2026-12-01 14.05) (2).txt"] != "second here" {
		t.Fatalf("%v", h)
	}
}

// The same for names without an ending, a hidden file's among them: the number is no part of the time.
func TestConflictCopiesOfNamesWithoutAnEnding(t *testing.T) {
	w := newWorld(t)
	w.write("notes", "base")
	w.write(".env", "base")
	w.sync()
	for i, words := range []string{"first here", "second here"} {
		for _, name := range []string{"notes", ".env"} {
			w.write(name, words)
			w.upload(w.synced, name, fmt.Sprintf("there %d", i))
		}
		if rep := w.sync(); rep.Conflicts != 2 {
			t.Fatalf("%d: %+v", i, rep)
		}
	}
	w.same()
	h := w.here()
	for _, name := range []string{"notes", ".env"} {
		first := name + " (conflict, laptop, 2026-12-01 14.05)"
		if h[first] != "first here" || h[first+" (2)"] != "second here" {
			t.Fatalf("%v", h)
		}
		if m := w.e.Mark(first + " (2)"); m != desktop.MarkConflict {
			t.Fatalf("%q is %q", first+" (2)", m)
		}
	}
}

// A pass says which files it did what to, for the window's list of what happened.
func TestAPassSaysWhatItDidToWhich(t *testing.T) {
	w := newWorld(t)
	w.write("sent.txt", "here")
	w.upload(w.synced, "brought.txt", "there")
	w.write("gone.txt", "soon gone")
	if first := w.sync(); len(first.Recent) != 3 {
		t.Fatalf("%+v", first.Recent)
	}
	w.sync()
	os.Remove(filepath.Join(w.local, "gone.txt"))
	w.write("sent.txt", "changed here")
	rep := w.sync()
	want := map[desktop.Event]bool{{What: desktop.Sent, Path: "sent.txt"}: true, {What: desktop.WentThere, Path: "gone.txt"}: true}
	if len(rep.Recent) != len(want) {
		t.Fatalf("%+v", rep.Recent)
	}
	for _, ev := range rep.Recent {
		if !want[ev] {
			t.Fatalf("%+v", rep.Recent)
		}
	}
}

func hasEvent(rep desktop.Report, ev desktop.Event) bool {
	for _, e := range rep.Recent {
		if e == ev {
			return true
		}
	}
	return false
}
