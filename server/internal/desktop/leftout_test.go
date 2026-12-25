package desktop_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/drive"
)

func (w *world) mkdir(parent drive.Node, name string) drive.Node {
	w.t.Helper()
	n, err := w.d.Mkdir(w.ctx, w.user.ID, parent.ID, name, true)
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

// out starts the engine again with these folders left out.
func (w *world) out(nodes ...drive.Node) {
	w.engine()
	var all []desktop.Out
	for _, n := range nodes {
		all = append(all, desktop.Out{ID: n.ID, Path: n.Name})
	}
	w.e.LeaveOut(all)
}

func (w *world) quiet() {
	w.t.Helper()
	if rep := w.sync(); rep.Uploaded+rep.Downloaded+rep.TrashedThere+rep.TrashedHere+rep.Moved+rep.Conflicts != 0 {
		w.t.Fatalf("not settled: %+v", rep)
	}
}

func (w *world) expect(where map[string]string, want string) {
	w.t.Helper()
	if got := strings.Join(keys(where), " "); got != want {
		w.t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// videos is a kept folder with Videos in it, the same on both sides.
func videos(t *testing.T) (*world, drive.Node) {
	t.Helper()
	w := newWorld(t)
	w.write("a.txt", "a")
	w.write("Videos/one.mp4", "one")
	w.write("Videos/old/two.mp4", "two")
	w.write("Videos/old/none", "")
	w.sync()
	w.same()
	return w, findChild(w, w.synced.ID, "Videos")
}

const allThere = "Videos Videos/old Videos/old/none Videos/old/two.mp4 Videos/one.mp4 a.txt"

func TestAFolderLeftOutGoesFromHereAndStaysThere(t *testing.T) {
	w, v := videos(t)
	w.out(v)
	rep := w.sync()
	w.expect(w.here(), "a.txt")
	w.expect(w.there(), allThere)
	if rep.TrashedThere != 0 || rep.TrashedHere != 0 || !hasEvent(rep, desktop.Event{What: desktop.LeftHere, Path: "Videos", Dir: true}) {
		t.Fatalf("%+v", rep)
	}
	if left, _ := filepath.Glob(filepath.Join(w.local, desktop.Kept, "*-*")); len(left) != 0 {
		t.Fatalf("still taking space: %v", left)
	}
	w.quiet()
	// New things there stay there, also after the program starts again.
	w.upload(v, "three.mp4", "three")
	w.out(v)
	w.quiet()
	w.expect(w.here(), "a.txt")
	// The rest goes on being synced.
	w.write("b.txt", "b")
	w.sync()
	w.expect(w.here(), "a.txt b.txt")
	// Taken back, all of it comes.
	w.out()
	if rep := w.sync(); rep.Downloaded != 4 || rep.TrashedThere != 0 {
		t.Fatalf("%+v", rep)
	}
	w.same()
	w.quiet()
	w.expect(w.here(), "Videos Videos/old Videos/old/none Videos/old/two.mp4 Videos/one.mp4 Videos/three.mp4 a.txt b.txt")
}

func TestLeftOutFromTheStartNothingOfItComes(t *testing.T) {
	w := newWorld(t)
	v := w.mkdir(w.synced, "Videos")
	w.upload(w.mkdir(v, "old"), "two.mp4", "two")
	w.upload(w.synced, "a.txt", "a")
	var asked atomic.Int32
	w.r = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: asks(func(r *http.Request) {
		if strings.Contains(r.URL.Path, v.ID) {
			asked.Add(1)
		}
	})})
	w.out(v)
	if rep := w.sync(); rep.Downloaded != 1 || asked.Load() != 0 {
		t.Fatalf("%+v, looked into %d times", rep, asked.Load())
	}
	w.expect(w.here(), "a.txt")
	w.quiet()
}

// What is only here goes to the server before it goes from here.
func TestALeavingFolderSendsWhatItHasFirst(t *testing.T) {
	w, v := videos(t)
	w.write("Videos/new/n.txt", "never sent")
	w.write("Videos/one.mp4", "changed here")
	w.upload(v, "there.txt", "new there")
	w.out(v)
	var work desktop.Work
	w.e.Work = func(k desktop.Work) { work.Files = max(work.Files, k.Files) }
	w.sync()
	if work.Files != 2 { // what stays there is no work to do
		t.Fatalf("%+v", work)
	}
	w.expect(w.here(), "a.txt")
	there := w.there()
	if there["Videos/new/n.txt"] != "never sent" || there["Videos/one.mp4"] != "changed here" || there["Videos/there.txt"] != "new there" {
		t.Fatalf("%v", there)
	}
	w.quiet()
}

// Changed on both sides: both are on the server before anything goes.
func TestALeavingFolderKeepsBothOfAConflict(t *testing.T) {
	w, v := videos(t)
	w.write("Videos/one.mp4", "changed here")
	w.upload(v, "one.mp4", "changed there")
	w.out(v)
	w.sync()
	w.sync()
	w.expect(w.here(), "a.txt")
	got := map[string]bool{}
	for _, c := range w.there() {
		got[c] = true
	}
	if !got["changed here"] || !got["changed there"] {
		t.Fatalf("%v", w.there())
	}
}

// A file the server cannot read back as it is stays here, and so does its folder.
func TestAFileTheServerLostStaysHere(t *testing.T) {
	w, v := videos(t)
	damaged := 0
	filepath.Walk(filepath.Join(w.data, "files"), func(p string, fi os.FileInfo, err error) error {
		if err == nil && fi.Name() == "two.mp4" {
			was := fi.ModTime()
			os.WriteFile(p, []byte("tw0"), 0o600)
			os.Chtimes(p, was, was)
			damaged++
		}
		return nil
	})
	if damaged != 1 {
		t.Fatalf("%d damaged", damaged)
	}
	w.out(v)
	rep, err := w.e.Sync(w.ctx)
	if err != nil || !strings.Contains(strings.Join(rep.Problems, "\n"), "Videos/old/two.mp4") {
		t.Fatalf("%v %v", err, rep.Problems)
	}
	w.expect(w.here(), "Videos Videos/old Videos/old/two.mp4 a.txt")
	if w.here()["Videos/old/two.mp4"] != "two" {
		t.Fatal("not the good copy")
	}
}

// More files of one size than the server looks through are read back instead.
func TestManyFilesOfOneSizeLeaveToo(t *testing.T) {
	w := newWorld(t)
	for i := range 40 {
		w.write(fmt.Sprintf("V/f%02d", i), fmt.Sprintf("%04d", i))
	}
	w.sync()
	w.out(findChild(w, w.synced.ID, "V"))
	w.sync()
	w.expect(w.here(), "")
	if len(w.there()) != 41 {
		t.Fatalf("%v", w.there())
	}
}

// What the server never had keeps the folder here.
func TestWhatIsNotSyncedStaysWithItsFolder(t *testing.T) {
	w, v := videos(t)
	os.Symlink("/etc/hostname", filepath.Join(w.local, "Videos/old/link"))
	os.WriteFile(filepath.Join(w.local, "Videos/~$draft.docx"), []byte("lock"), 0o600)
	w.out(v)
	rep, err := w.e.Sync(w.ctx)
	if err != nil || len(rep.Problems) != 1 || !strings.HasPrefix(rep.Problems[0], "Videos: ") {
		t.Fatalf("%v %v", err, rep.Problems)
	}
	if _, err := os.Lstat(filepath.Join(w.local, "Videos/old/link")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(w.local, "Videos/~$draft.docx")); err != nil {
		t.Fatal(err)
	}
	w.expect(w.there(), allThere)
	os.Remove(filepath.Join(w.local, "Videos/old/link"))
	os.Remove(filepath.Join(w.local, "Videos/~$draft.docx"))
	w.sync()
	w.expect(w.here(), "a.txt")
}

// Once it has left, a folder of its name here is something else: not sent, not removed, and said.
func TestAFolderMadeInTheLeftOnesPlaceIsNotTouched(t *testing.T) {
	w, v := videos(t)
	w.out(v)
	w.sync()
	w.write("Videos/mine.txt", "mine")
	w.write("Videos/one.mp4", "another")
	os.Rename(filepath.Join(w.local, "a.txt"), filepath.Join(w.local, "Videos", "a.txt")) // moved in there
	w.e.Guard = 10
	for range 2 {
		rep, err := w.e.Sync(w.ctx)
		if err != nil || len(rep.Problems) != 1 || !strings.Contains(rep.Problems[0], "not kept on this computer") {
			t.Fatalf("%v %v", err, rep.Problems)
		}
	}
	w.expect(w.here(), "Videos Videos/a.txt Videos/mine.txt Videos/one.mp4")
	if w.there()["Videos/one.mp4"] != "one" {
		t.Fatalf("%v", w.there())
	}
	if m := w.e.Mark("Videos"); m != desktop.MarkProblem {
		t.Fatalf("mark %q", m)
	}
	// Under another name it is synced.
	os.Rename(filepath.Join(w.local, "Videos"), filepath.Join(w.local, "Mine"))
	w.sync()
	if there := w.there(); there["Mine/mine.txt"] != "mine" || there["Mine/a.txt"] != "a" || there["Mine/one.mp4"] != "another" {
		t.Fatalf("%v", there)
	}
	w.quiet()
}

// Deleting the folder around it here does not take the one left out from the server.
func TestDeletingAroundAFolderLeftOut(t *testing.T) {
	w := newWorld(t)
	w.write("A/B/V/film", "film")
	w.write("A/B/note", "note")
	w.write("x", "x")
	w.sync()
	b := findChild(w, findChild(w, w.synced.ID, "A").ID, "B")
	v := findChild(w, b.ID, "V")
	for _, leaving := range []bool{false, true} { // in the middle of leaving, and after it
		t.Run(fmt.Sprint(leaving), func(t *testing.T) {
			w.t = t
			w.out()
			w.sync()
			if !leaving {
				w.out(v)
				w.sync()
			}
			os.RemoveAll(filepath.Join(w.local, "A"))
			w.out(v)
			w.e.Guard = 10
			w.sync()
			w.quiet()
			if there := w.there(); there["A/B/V/film"] != "film" || there["A/B/note"] != "" {
				t.Fatalf("%v", there)
			}
			w.expect(w.here(), "A A/B x")
			w.write("A/B/note", "note")
			w.sync()
		})
	}
}

// It is known by what it is, not by its name.
func TestAFolderLeftOutIsFollowed(t *testing.T) {
	w := newWorld(t)
	w.write("A/V/film", "film")
	w.write("A/n", "n")
	w.sync()
	a := findChild(w, w.synced.ID, "A")
	v := findChild(w, a.ID, "V")
	w.out(v)
	w.sync()
	films := "Films"
	if _, err := w.d.Update(w.ctx, w.user.ID, v.ID, v.Rev, drive.Change{Name: &films}); err != nil {
		t.Fatal(err)
	}
	w.quiet()
	w.expect(w.here(), "A A/n")
	os.Rename(filepath.Join(w.local, "A"), filepath.Join(w.local, "B")) // the folder around it, here
	w.sync()
	w.quiet()
	w.expect(w.here(), "B B/n")
	w.expect(w.there(), "B B/Films B/Films/film B/n")
	// What moves out of it on the server comes.
	film := findChild(w, v.ID, "film")
	if _, err := w.d.Update(w.ctx, w.user.ID, film.ID, film.Rev, drive.Change{ParentID: &w.synced.ID}); err != nil {
		t.Fatal(err)
	}
	w.sync()
	w.expect(w.here(), "B B/n film")
}

// Deleted on the server, it is nothing here.
func TestAFolderLeftOutDeletedThere(t *testing.T) {
	w, v := videos(t)
	w.out(v)
	w.sync()
	if err := w.d.Trash(w.ctx, w.user.ID, v.ID, findChild(w, w.synced.ID, "Videos").Rev); err != nil {
		t.Fatal(err)
	}
	w.quiet()
	w.expect(w.here(), "a.txt")
}

// The person deletes the folder here themselves while it is leaving: that is what leaving is.
func TestDeletingALeavingFolderHereDeletesNothingThere(t *testing.T) {
	w, v := videos(t)
	os.RemoveAll(filepath.Join(w.local, "Videos"))
	w.out(v)
	w.sync()
	w.expect(w.there(), allThere)
	w.out()
	w.sync()
	w.same()
	w.expect(w.here(), allThere)
}

// The power goes after the files went and before that was written down: nothing is deleted there, whatever
// is chosen after.
func TestAnOldStateNeverTurnsLeavingIntoDeleting(t *testing.T) {
	for _, back := range []bool{false, true} {
		t.Run(fmt.Sprint(back), func(t *testing.T) {
			w, v := videos(t)
			w.out(v)
			ctx, stop := context.WithCancel(w.ctx)
			var before []byte
			w.e.Progress = func(done, total int) {
				if done == 1 && before == nil { // the choice is written down, nothing went yet
					before, _ = os.ReadFile(w.e.F.State)
				}
			}
			w.e.Sync(ctx)
			stop()
			w.expect(w.here(), "a.txt")
			os.WriteFile(w.e.F.State, before, 0o600)
			if back {
				w.out()
			} else {
				w.out(v)
			}
			w.sync()
			w.quiet()
			w.expect(w.there(), allThere)
			if back {
				w.same()
			} else {
				w.expect(w.here(), "a.txt")
			}
		})
	}
}

// Stopped in the middle, it goes on.
func TestLeavingGoesOnWhereItStopped(t *testing.T) {
	w := newWorld(t)
	for i := range 30 {
		w.write(fmt.Sprintf("V/f%02d", i), fmt.Sprintf("file %d", i))
	}
	w.sync()
	v := findChild(w, w.synced.ID, "V")
	ctx, stop := context.WithCancel(w.ctx)
	var seen atomic.Int32
	w.r = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: asks(func(r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/files/verify") {
			if seen.Add(1) == 10 {
				stop()
			}
		}
	})})
	w.out(v)
	if _, err := w.e.Sync(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	w.r = desktop.NewRemote(w.url, w.r.Token(), nil)
	w.out(v)
	w.sync()
	w.expect(w.here(), "")
	if len(w.there()) != 31 {
		t.Fatalf("%v", keys(w.there()))
	}
}

type asks func(*http.Request)

func (f asks) RoundTrip(r *http.Request) (*http.Response, error) {
	f(r)
	return http.DefaultTransport.RoundTrip(r)
}

// A file saved while the server is asked about it is not taken.
func TestAFileSavedWhileItLeavesStays(t *testing.T) {
	w, v := videos(t)
	w.r = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: asks(func(r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/files/verify") {
			os.WriteFile(filepath.Join(w.local, "Videos/one.mp4"), []byte("0ne"), 0o644)
		}
	})})
	w.out(v)
	w.e.Sync(w.ctx)
	if w.here()["Videos/one.mp4"] != "0ne" {
		t.Fatalf("%v", w.here())
	}
	w.r = desktop.NewRemote(w.url, w.r.Token(), nil)
	w.out(v)
	w.sync()
	w.expect(w.here(), "a.txt")
	if w.there()["Videos/one.mp4"] != "0ne" {
		t.Fatalf("%v", w.there())
	}
}

func TestTheClientLeavesOutAndTakesBack(t *testing.T) {
	w := newWorld(t)
	v := w.mkdir(w.synced, "Videos")
	w.upload(v, "one.mp4", "one")
	w.upload(w.synced, "a.txt", "a")
	c, err := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	out := []desktop.Out{{ID: v.ID, Path: "Videos"}}
	if err := c.ChooseWithout(w.local, w.synced.ID, "Laptop", false, out); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	w.expect(w.here(), "a.txt")
	if err := c.SetLeftOut(w.synced.ID, nil); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	w.expect(w.here(), "Videos Videos/one.mp4 a.txt")
	if err := c.SetLeftOut(w.synced.ID, out); err != nil {
		t.Fatal(err)
	}
	if again, err := desktop.Open(c.SettingsFile()); err != nil || len(again.Settings().LeftOut[w.synced.ID]) != 1 {
		t.Fatalf("%v, not kept", err)
	}
	c.Pass(w.ctx)
	w.expect(w.here(), "a.txt")
	if err := c.SetLeftOut("another", out); !errors.Is(err, desktop.ErrNoFolder) {
		t.Fatal(err)
	}
	if err := c.Forget(w.synced.ID); err != nil || len(c.Settings().LeftOut) != 0 {
		t.Fatalf("%v %v", err, c.Settings().LeftOut)
	}
	w.expect(w.there(), "Videos Videos/one.mp4 a.txt")
}

// Turned to files on demand, all of it is shown, and nothing was deleted there.
func TestFilesOnDemandShowsWhatWasLeftOut(t *testing.T) {
	w := newWorld(t)
	v := w.mkdir(w.synced, "Videos")
	w.upload(v, "one.mp4", "one")
	c, err := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	if err := c.ChooseWithout(w.local, w.synced.ID, "Laptop", false, []desktop.Out{{ID: v.ID, Path: "Videos"}}); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	if err := c.SetOnDemand(w.synced.ID, true); err != nil {
		t.Fatal(err)
	}
	if out := c.Settings().LeftOut; len(out) != 0 {
		t.Fatalf("%v", out)
	}
	if err := c.SetLeftOut(w.synced.ID, []desktop.Out{{ID: v.ID, Path: "Videos"}}); err == nil || len(c.Settings().LeftOut) != 0 {
		t.Fatal("left out with files on demand")
	}
	if err := c.SetOnDemand(w.synced.ID, false); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	w.expect(w.here(), "Videos Videos/one.mp4")
}

// The list to choose from says where the folders are now, and forgets those that are not there any more.
func TestWhereTheFoldersLeftOutAreNow(t *testing.T) {
	w := newWorld(t)
	a, b, gone, away := w.mkdir(w.synced, "A"), w.mkdir(w.synced, "B"), w.mkdir(w.synced, "Gone"), w.mkdir(w.synced, "Away")
	v := w.mkdir(a, "V")
	c, err := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	var out []desktop.Out
	for p, n := range map[string]drive.Node{"A/V": v, "Gone": gone, "Away": away} {
		out = append(out, desktop.Out{ID: n.ID, Path: p})
	}
	if err := c.ChooseWithout(w.local, w.synced.ID, "Laptop", false, out); err != nil {
		t.Fatal(err)
	}
	films := "Films"
	if _, err := w.d.Update(w.ctx, w.user.ID, v.ID, v.Rev, drive.Change{Name: &films, ParentID: &b.ID}); err != nil {
		t.Fatal(err)
	}
	if err := w.d.Trash(w.ctx, w.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}
	if _, err := w.d.Update(w.ctx, w.user.ID, away.ID, away.Rev, drive.Change{ParentID: &w.root.ID}); err != nil {
		t.Fatal(err)
	}
	now, err := c.LeftOutNow(w.ctx, w.synced.ID)
	if err != nil || len(now) != 1 || now[0] != (desktop.Out{ID: v.ID, Path: "B/Films"}) {
		t.Fatalf("%v %v", now, err)
	}
}

// Everything at random: changes on both sides, folders left out and taken back at any moment, passes cut
// off. Nothing made is ever lost, and a folder left out loses nothing on the server.
func TestLeavingOutAtRandomLosesNothing(t *testing.T) {
	for _, seed := range seeds(6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			w := newWorld(t)
			rnd := rand.New(rand.NewSource(seed))
			top := []string{"A", "B", "A/C", "B/D"}
			made, dropped := map[string]bool{}, map[string]bool{}
			token := 0
			var out []drive.Node
			for round := range 60 {
				for range 1 + rnd.Intn(3) {
					dir := top[rnd.Intn(len(top))]
					p := filepath.Join(w.local, dir, fmt.Sprint("f", rnd.Intn(3)))
					switch rnd.Intn(6) {
					case 0, 1:
						token++
						v := fmt.Sprintf("v%03d", token)
						if b, err := os.ReadFile(p); err == nil {
							dropped[string(b)] = true
						}
						os.MkdirAll(filepath.Dir(p), 0o755)
						if os.WriteFile(p, []byte(v), 0o644) == nil {
							made[v] = true
							at := time.Now().Add(time.Duration(token) * time.Second)
							os.Chtimes(p, at, at)
						}
					case 2:
						if b, err := os.ReadFile(p); err == nil {
							dropped[string(b)] = true
							os.Remove(p)
						}
					case 3:
						to := filepath.Join(w.local, top[rnd.Intn(len(top))], fmt.Sprint("m", round))
						b, err := os.ReadFile(to)
						if os.Rename(p, to) == nil && err == nil && p != to {
							dropped[string(b)] = true // moved over another one
						}
					case 4: // on the server
						parent := w.synced
						for _, d := range strings.Split(dir, "/") {
							parent = w.mkdir(parent, d)
						}
						token++
						v := fmt.Sprintf("v%03d", token)
						w.upload(parent, fmt.Sprint("f", rnd.Intn(3)), v)
						made[v] = true
					}
				}
				if rnd.Intn(3) == 0 {
					out = nil
					for _, dir := range top {
						n, ok := w.synced, true
						for _, d := range strings.Split(dir, "/") {
							if ok {
								n, ok = child(w, n.ID, d)
							}
						}
						if ok && rnd.Intn(3) == 0 {
							out = append(out, n)
						}
					}
				}
				w.out(out...)
				ctx, stop := context.WithCancel(w.ctx)
				if rnd.Intn(4) == 0 {
					time.AfterFunc(time.Duration(rnd.Intn(30))*time.Millisecond, stop)
				}
				w.e.AllowManyGone = true
				w.e.Guard = 1000
				w.e.Sync(ctx)
				stop()
			}
			w.out()
			w.e.Guard = 1000
			for range 4 {
				w.e.Sync(w.ctx)
			}
			w.same()
			// Every content is on a side, in a version, or in a trash, unless the person dropped it.
			kept := map[string]bool{}
			for _, root := range []string{w.local, w.data} {
				filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
					if err == nil && fi.Mode().IsRegular() && fi.Size() == 4 {
						b, _ := os.ReadFile(p)
						kept[string(b)] = true
					}
					return nil
				})
			}
			for v := range made {
				if !kept[v] && !dropped[v] {
					t.Errorf("%s is lost", v)
				}
			}
		})
	}
}
