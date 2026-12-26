package desktop_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// What a folder that goes both ways, or is only backed up, must stand without losing a file: a server restored at a bad moment, a listing
// that is not whole, a link in the folder's place, names and dates at the edge of what the server takes.

var ways = []bool{false, true} // whether it is only backed up

// backTo puts the server's records and files back to how they were when mark was the last entry of its journal: what was made since is
// gone there, and each of old is as it was, with this content.
func (w *world) backTo(mark int64, content string, old ...drive.Node) {
	w.t.Helper()
	at := filepath.Join(w.data, "files", "alice", "Laptop")
	kids, err := w.d.List(w.ctx, w.user.ID, w.synced.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	do := func(q string, args ...any) {
		w.t.Helper()
		if _, err := w.db.Exec(q, args...); err != nil {
			w.t.Fatal(q, err)
		}
	}
	for _, n := range kids {
		var first int64
		if err := w.db.QueryRow(`SELECT min(seq) FROM change_log WHERE node_id = ?`, n.ID).Scan(&first); err != nil {
			w.t.Fatal(err)
		}
		if first > mark {
			os.Remove(filepath.Join(at, n.Name))
			do(`DELETE FROM nodes WHERE id = ?`, n.ID)
		}
	}
	for _, n := range old {
		p, then := filepath.Join(at, n.Name), time.UnixMilli(n.Mtime)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			w.t.Fatal(err)
		}
		os.Chtimes(p, then, then)
		do(`DELETE FROM node_versions WHERE node_id = ?`, n.ID)
		do(`UPDATE nodes SET rev = ?, content_hash = ?, size = ?, mtime = ?, disk_mtime = ?, disk_ino = ? WHERE id = ?`,
			n.Rev, *n.ContentHash, n.Size, n.Mtime, then.UnixNano(), int64(desktop.FileID(p)), n.ID)
	}
	do(`DELETE FROM change_log WHERE seq > ?`, mark)
	w.numbersFrom(mark)
}

// numbersFrom makes the journal give the numbers after mark again, as a backup that is put back does.
func (w *world) numbersFrom(mark int64) {
	w.t.Helper()
	q := `UPDATE sqlite_sequence SET seq = ? WHERE name = 'change_log'`
	if dbtest.OnPostgres() {
		q = `SELECT setval(pg_get_serial_sequence('change_log', 'seq'), ?)`
	}
	if _, err := w.db.Exec(q, mark); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) mark() (seq int64) {
	w.t.Helper()
	if err := w.db.QueryRow(`SELECT max(seq) FROM change_log`).Scan(&seq); err != nil {
		w.t.Fatal(err)
	}
	return seq
}

// through sends the engine's requests through f.
func (w *world) through(f func(q *http.Request) (*http.Response, error)) {
	w.t.Helper()
	r, err := desktop.SignIn(w.ctx, w.url, "alice", "correct horse battery", "", &http.Client{Transport: roundTrip(f)})
	if err != nil {
		w.t.Fatal(err)
	}
	w.e.R = r
}

// The server restored to just before a pass has none of what the pass sent. It is sent again, and nothing goes from here.
func TestTheServerRestoredToJustBeforeAPass(t *testing.T) {
	for _, up := range ways {
		for _, stopped := range []bool{false, true} {
			t.Run(fmt.Sprintf("up=%v stopped=%v", up, stopped), func(t *testing.T) {
				w := newWorld(t)
				w.way(up)
				w.write("old.txt", "one")
				w.sync()
				w.sync()
				mark := w.mark()
				w.write("new.txt", "made after the backup")
				w.write("new2.txt", "made after the backup too")
				if stopped { // the pass that sent them did not come to its end
					ctx, cancel := context.WithCancel(w.ctx)
					for i := range 30 {
						w.write(fmt.Sprintf("x%02d.txt", i), fmt.Sprint(i))
					}
					w.e.Progress = func(done, all int) {
						if done == 20 {
							cancel()
						}
					}
					if _, err := w.e.Sync(ctx); err == nil {
						t.Fatal("it was not stopped")
					}
					cancel()
				} else {
					w.sync()
				}
				w.backTo(mark, "")
				w.way(up) // started anew
				w.e.Sync(w.ctx)
				w.write("other.txt", "makes the program look at the server")
				w.e.Sync(w.ctx)
				w.e.Sync(w.ctx)
				here, there := w.here(), w.there()
				for name, content := range map[string]string{"new.txt": "made after the backup", "new2.txt": "made after the backup too", "old.txt": "one"} {
					if here[name] != content || there[name] != content {
						t.Errorf("%s: here %q, there %q", name, here[name], there[name])
					}
				}
			})
		}
	}
}

// That the server went back is not forgotten when the pass that saw it could not go on.
func TestAServerThatWentBackAndDoesNotAnswer(t *testing.T) {
	for _, up := range ways {
		t.Run(fmt.Sprintf("up=%v", up), func(t *testing.T) {
			w := newWorld(t)
			w.way(up)
			w.write("old.txt", "one")
			w.sync()
			mark := w.mark()
			w.write("new.txt", "made after the backup")
			w.sync()
			w.sync()
			w.backTo(mark, "")
			broken := true
			w.through(func(q *http.Request) (*http.Response, error) {
				if broken && strings.HasSuffix(q.URL.Path, "/children") && q.Method == http.MethodGet {
					return &http.Response{StatusCode: 503, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}")), Request: q}, nil
				}
				return http.DefaultTransport.RoundTrip(q)
			})
			if _, err := w.e.Sync(w.ctx); err == nil {
				t.Fatal("no error")
			}
			broken = false
			w.e.Sync(w.ctx)
			w.e.Sync(w.ctx)
			if w.here()["new.txt"] == "" || w.there()["new.txt"] == "" {
				t.Errorf("here %v, there %v", w.here(), w.there())
			}
		})
	}
}

// A file the server lost a version of, and was renamed there since: its number is as high as it was, its bytes are not.
func TestAnOlderVersionUnderTheSameNumber(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "one")
	w.sync()
	mark, old := w.mark(), w.at("a.txt")
	w.write("a.txt", "two, newer")
	w.sync()
	w.sync()
	w.backTo(mark, "one", old)
	w.renameThere("a.txt", "b.txt")
	w.e.Sync(w.ctx)
	w.e.Sync(w.ctx)
	for side, all := range map[string]map[string]string{"here": w.here(), "there": w.there()} {
		found := false
		for _, content := range all {
			found = found || content == "two, newer"
		}
		if !found {
			t.Errorf("%s: %v", side, all)
		}
	}
}

// A link in the folder's place leads to another folder: nothing is listed through it, and nothing is deleted for it.
func TestALinkInTheFoldersPlace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights there")
	}
	for _, up := range ways {
		t.Run(fmt.Sprintf("up=%v", up), func(t *testing.T) {
			w := newWorld(t)
			w.way(up)
			for i := range 5 {
				w.write(fmt.Sprintf("%d.txt", i), fmt.Sprint(i))
			}
			w.sync()
			was, there := w.e.Known(), len(w.there())
			other := t.TempDir()
			os.Mkdir(filepath.Join(other, desktop.Kept), 0o700)
			os.WriteFile(filepath.Join(other, "0.txt"), []byte("0"), 0o600)
			if err := os.Rename(w.local, w.local+"-away"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(other, w.local); err != nil {
				t.Fatal(err)
			}
			if _, err := w.e.Sync(w.ctx); err == nil {
				t.Error("no word of it")
			}
			w.e.AllowManyGone = true
			w.e.Sync(w.ctx)
			if len(w.there()) != there || w.e.Known() != was {
				t.Errorf("there %v, known %d of %d", w.there(), w.e.Known(), was)
			}
			if left, _ := os.ReadDir(filepath.Join(other, desktop.Kept)); len(left) != 0 {
				t.Errorf("written into the other folder: %v", left)
			}
		})
	}
}

// Two files whose names differ only in their letters' size, with the same bytes, are two.
func TestTwoOfOneNameWithTheSameBytes(t *testing.T) {
	w := newWorld(t)
	w.write("Note.txt", "the same")
	w.write("note.txt", "the same")
	w.write("Album/a.txt", "the same")
	w.write("album/a.txt", "the same")
	if len(w.here()) != 6 {
		t.Skip("one name here")
	}
	for range 4 {
		w.e.Sync(w.ctx)
	}
	count := func(all map[string]string) (n int) {
		for _, content := range all {
			if content == "the same" {
				n++
			}
		}
		return n
	}
	if count(w.here()) != 4 || count(w.there()) != 4 {
		t.Errorf("here %v\nthere %v", w.here(), w.there())
	}
}

// The same folder on both sides, whose name differs in the size of its letters and nothing else, is not sent a second time.
func TestAFolderWrittenOtherwiseThere(t *testing.T) {
	for _, up := range ways {
		t.Run(fmt.Sprintf("up=%v", up), func(t *testing.T) {
			w := newWorld(t)
			w.way(up)
			there, err := w.d.Mkdir(w.ctx, w.user.ID, w.synced.ID, "Photos", false)
			if err != nil {
				t.Fatal(err)
			}
			trip, err := w.d.Mkdir(w.ctx, w.user.ID, there.ID, "Trip", false)
			if err != nil {
				t.Fatal(err)
			}
			for i := range 5 {
				name := fmt.Sprintf("%d.jpg", i)
				w.upload(there, name, "photo "+name)
				w.write("photos/"+name, "photo "+name)
			}
			w.upload(trip, "Sea.jpg", "the sea")
			w.write("photos/trip/sea.jpg", "the sea")
			w.upload(there, "Note.txt", "written there")
			w.write("photos/note.txt", "written here")
			for range 3 { // on a Mac the one waits for the other to have its new name
				if _, err := w.e.Sync(w.ctx); err != nil {
					t.Fatal(err)
				}
			}
			w.sync()
			if here, there := w.here(), w.there(); len(there) != 10 || !up && fmt.Sprint(here) != fmt.Sprint(there) {
				t.Errorf("here %v\nthere %v", w.here(), w.there())
			}
		})
	}
}

// Dates the server does not take (a clock that was wrong, a file from before 1970) do not keep a file from it.
func TestAFileOfAnImpossibleDate(t *testing.T) {
	for _, up := range ways {
		w := newWorld(t)
		w.way(up)
		for name, at := range map[string]time.Time{"future.txt": time.Now().Add(400 * 24 * time.Hour), "old.txt": time.Date(1965, 5, 1, 0, 0, 0, 0, time.UTC), "zero.txt": time.Unix(0, 0)} {
			w.write(name, name)
			if err := os.Chtimes(filepath.Join(w.local, name), at, at); err != nil {
				t.Fatal(err)
			}
		}
		w.sync()
		if there := w.there(); len(there) != 3 {
			t.Errorf("up=%v: %v", up, there)
		}
		if rep := w.sync(); rep.Uploaded+rep.Downloaded+rep.Conflicts != 0 {
			t.Errorf("not at rest: %+v", rep)
		}
	}
}

// A conflict of a file whose name is as long as names can be keeps both, as any other.
func TestAConflictOfALongName(t *testing.T) {
	w := newWorld(t)
	name := strings.Repeat("ü", 125) + ".txt"
	w.write(name, "one")
	w.sync()
	w.upload(w.synced, name, "two, there")
	w.write(name, "two, here")
	for range 3 {
		if _, err := w.e.Sync(w.ctx); err != nil && !errors.Is(err, desktop.ErrManyGone) {
			t.Fatal(err)
		}
	}
	for side, all := range map[string]map[string]string{"here": w.here(), "there": w.there()} {
		all := fmt.Sprint(all)
		if !strings.Contains(all, "two, here") || !strings.Contains(all, "two, there") {
			t.Errorf("%s: %s", side, all)
		}
	}
}

// A server that answers wrong is not believed: no pass ends well on it, none goes on for ever, and nothing is lost for it on either side.
func TestAServerThatAnswersWrong(t *testing.T) {
	type list struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	change := func(res *http.Response, f func(l *list)) *http.Response {
		var l list
		json.NewDecoder(res.Body).Decode(&l)
		res.Body.Close()
		f(&l)
		b, _ := json.Marshal(l)
		res.Body, res.ContentLength = io.NopCloser(bytes.NewReader(b)), int64(len(b))
		return res
	}
	for _, up := range ways {
		for name, wrong := range map[string]func(w *world, q *http.Request, res *http.Response) *http.Response{
			"a list cut short": func(w *world, q *http.Request, res *http.Response) *http.Response {
				if !strings.HasSuffix(q.URL.Path, "/children") || q.Method != http.MethodGet {
					return res
				}
				return change(res, func(l *list) { l.Items = l.Items[:min(1, len(l.Items))] })
			},
			"the same part again and again": func(w *world, q *http.Request, res *http.Response) *http.Response {
				if !strings.HasSuffix(q.URL.Path, "/children") || q.Method != http.MethodGet {
					return res
				}
				return change(res, func(l *list) {
					for i := len(l.Items); i < 5000; i++ {
						l.Items = append(l.Items, map[string]any{"id": fmt.Sprint("made-up-", i), "name": fmt.Sprint("made up ", i), "kind": "file", "rev": 1})
					}
					l.Total = 20000
				})
			},
			"a folder in itself": func(w *world, q *http.Request, res *http.Response) *http.Response {
				if !strings.HasSuffix(q.URL.Path, "/children") || q.Method != http.MethodGet {
					return res
				}
				return change(res, func(l *list) {
					l.Items = append(l.Items, map[string]any{"id": w.synced.ID, "name": "round", "kind": "dir", "rev": 1})
					l.Total++
				})
			},
			"changes without an end": func(w *world, q *http.Request, res *http.Response) *http.Response {
				if q.URL.Path != "/api/v1/changes" {
					return res
				}
				res.Body.Close()
				b := `{"changes":[],"cursor":1,"has_more":true}`
				res.Body, res.ContentLength = io.NopCloser(strings.NewReader(b)), int64(len(b))
				return res
			},
		} {
			t.Run(fmt.Sprintf("%s, up=%v", name, up), func(t *testing.T) {
				w := newWorld(t)
				w.way(up)
				for _, p := range []string{"a.txt", "b.txt", "d/c.txt", "e.txt"} {
					w.write(p, p)
				}
				w.sync()
				here := w.here()
				var asked atomic.Int32
				on := true
				w.through(func(q *http.Request) (*http.Response, error) {
					if asked.Add(1) > 200 && on {
						return nil, errors.New("it asks without an end")
					}
					res, err := http.DefaultTransport.RoundTrip(q)
					if err != nil || !on || res.StatusCode != http.StatusOK {
						return res, err
					}
					return wrong(w, q, res), nil
				})
				w.upload(w.synced, "new there.txt", "new there") // there is something to look for
				w.write("new here.txt", "new here")
				if _, err := w.e.Sync(w.ctx); err == nil || asked.Load() > 60 {
					t.Errorf("%v, asked %d times", err, asked.Load())
				}
				here["new here.txt"] = "new here"
				if fmt.Sprint(w.here()) != fmt.Sprint(here) {
					t.Errorf("here %v", w.here())
				}
				on = false
				w.sync()
				if there := w.there(); len(there) != 7 || there["new here.txt"] != "new here" {
					t.Errorf("there %v", there)
				}
			})
		}
	}
}

// A state file with nothing in it, or of a version after this one, is not taken for a first one.
func TestAStateThatIsNone(t *testing.T) {
	w := newWorld(t)
	for _, s := range []string{"null", "", "[]", `{"about":{"way":"up"},"files":{"a.txt":{"node":"x"}}}`} {
		if err := os.WriteFile(w.e.F.State, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := desktop.NewEngine(w.e.F, w.r); err == nil {
			t.Errorf("%q was taken", s)
		}
	}
	os.WriteFile(w.e.F.State, []byte(`{"a.txt":{"node":"x","rev":1}}`), 0o600)
	if e, err := desktop.NewEngine(w.e.F, w.r); err != nil || e.Known() != 1 {
		t.Errorf("the first kind: %v", err)
	}
}

// A folder and a file whose names differ only in the size of their letters cannot both be on the server: the one here gets another name,
// as with the very same name, and both go on.
func TestAFolderAndAFileOfOneName(t *testing.T) {
	for _, up := range ways {
		for name, begin := range map[string]func(w *world){
			"a file there": func(w *world) {
				w.upload(w.synced, "Notes", "the file")
				w.write("notes/in.txt", "the folder")
			},
			"a folder there": func(w *world) {
				n, err := w.d.Mkdir(w.ctx, w.user.ID, w.synced.ID, "Notes", false)
				if err != nil {
					w.t.Fatal(err)
				}
				w.upload(n, "in.txt", "the folder")
				w.write("notes", "the file")
			},
			"a file on both sides": func(w *world) {
				w.write("Notes", "the file")
				w.sync()
				if os.Mkdir(filepath.Join(w.local, "notes"), 0o755) != nil {
					w.t.Skip("one name on this disk")
				}
				w.write("notes/in.txt", "the folder")
			},
		} {
			t.Run(fmt.Sprintf("%s, up=%v", name, up), func(t *testing.T) {
				w := newWorld(t)
				w.way(up)
				begin(w)
				for range 3 {
					if _, err := w.e.Sync(w.ctx); err != nil {
						t.Fatal(err)
					}
				}
				rep := w.sync()
				here, there := fmt.Sprint(w.here()), fmt.Sprint(w.there())
				if len(rep.Problems) > 0 || !up && here != there || !strings.Contains(there, "the file") || !strings.Contains(there, "the folder") {
					t.Errorf("%v\nhere  %s\nthere %s", rep.Problems, here, there)
				}
			})
		}
	}
}

// What Windows says of a folder in OneDrive, as Go gives it: a folder, and irregular. It is kept like any other.
func TestWhatIsALink(t *testing.T) {
	for m, link := range map[fs.FileMode]bool{
		fs.ModeDir | 0o755: false, fs.ModeDir | fs.ModeIrregular | 0o777: false, // OneDrive's
		fs.ModeSymlink | 0o777: true, fs.ModeIrregular | 0o666: true, // a junction
		0o644: false,
	} {
		if desktop.LeadsAway(m) != link {
			t.Errorf("%v: %v", m, !link)
		}
	}
}

// Names that differ only in the size of their letters, on both sides at random, some with the same bytes. Nobody deletes anything, so
// neither side ever has fewer files after a pass, what was written last is on both, and in the end they are the same. Only of files with
// the same bytes one can go: when one is renamed there to the name that another one has here.
func TestNamesInOtherLettersAtRandom(t *testing.T) {
	for _, seed := range seeds(6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			w := newWorld(t)
			rnd := rand.New(rand.NewSource(seed))
			files := func(all map[string]string) (n, copies int, contents map[string]bool) {
				contents = map[string]bool{}
				for _, content := range all {
					contents[content] = true
					if content != "/" {
						n++
					}
					if content == "the same" {
						copies++
					}
				}
				return n, copies, contents
			}
			paths := []string{"a.txt", "A.txt", "d/x.txt", "D/x.txt", "d/X.txt", "D/e/y.txt", "d/E/y.txt", "D"}
			token := 0
			next := func() string {
				if token++; rnd.Intn(3) == 0 {
					return "the same"
				}
				return fmt.Sprintf("v%d", token)
			}
			for round := range 12 {
				wrote := map[string]bool{}
				for i := rnd.Intn(5); i >= 0; i-- {
					p, content := paths[rnd.Intn(len(paths)-1)], next()
					switch rnd.Intn(5) {
					case 0, 1:
						if os.MkdirAll(filepath.Dir(filepath.Join(w.local, p)), 0o755) == nil {
							w.write(p, content)
							wrote[content] = true
						}
					case 2: // renamed here
						to := paths[rnd.Intn(len(paths))]
						if _, err := os.Lstat(filepath.Join(w.local, to)); err != nil {
							os.MkdirAll(filepath.Dir(filepath.Join(w.local, to)), 0o755)
							os.Rename(filepath.Join(w.local, p), filepath.Join(w.local, to))
						}
					case 3: // written there
						dir, parts := w.synced, strings.Split(p, "/")
						ok := true
						for _, d := range parts[:len(parts)-1] {
							n, err := w.d.Mkdir(w.ctx, w.user.ID, dir.ID, d, true)
							if ok = err == nil; !ok {
								break // a file has that name
							}
							dir = n
						}
						if ok {
							w.upload(dir, parts[len(parts)-1], content)
							wrote[content] = true
						}
					case 4: // renamed there
						if n, ok := w.find(p); ok {
							name := []string{"a.txt", "A.txt", "x.txt", "X.txt", "d", "D"}[rnd.Intn(6)]
							w.d.Update(w.ctx, w.user.ID, n.ID, n.Rev, drive.Change{Name: &name})
						}
					}
				}
				here, copiesHere, nowHere := files(w.here())
				there, copiesThere, nowThere := files(w.there())
				var last string
				for pass := range 14 { // the whole server is listed again after ten
					rep, err := w.e.Sync(w.ctx)
					if errors.Is(err, desktop.ErrManyGone) { // a name that is taken there: sent anew, and the old one goes
						w.e.AllowManyGone = true
						rep, err = w.e.Sync(w.ctx)
					}
					if err != nil {
						t.Fatalf("round %d: %v", round, err)
					}
					if last = fmt.Sprint(rep.Problems); pass > 0 && fmt.Sprint(w.here()) == fmt.Sprint(w.there()) && rep.Uploaded+rep.Downloaded+rep.Moved+rep.TrashedHere+rep.TrashedThere == 0 {
						break
					}
				}
				h, copies, contentsHere := files(w.here())
				s, _, contentsThere := files(w.there())
				if h < here-max(0, copiesHere-copies) || s < there-max(0, copiesThere-copies) || fmt.Sprint(w.here()) != fmt.Sprint(w.there()) {
					t.Fatalf("round %d: %d files here, were %d; %d there, were %d %s\nhere  %v\nthere %v", round, h, here, s, there, last, w.here(), w.there())
				}
				for content := range wrote {
					if content == "the same" {
						continue // written over what was the same already, it is no change: the other side's goes on
					}
					if (nowHere[content] || nowThere[content]) && (!contentsHere[content] || !contentsThere[content]) {
						t.Fatalf("round %d: %q is gone\nhere  %v\nthere %v", round, content, w.here(), w.there())
					}
				}
			}
		})
	}
}
