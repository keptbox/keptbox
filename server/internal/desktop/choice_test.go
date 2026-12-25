package desktop_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// Only some files of a kept folder are synced. What this must never do is remove one of the others, on either side.

func (w *world) choose(c desktop.Choice) {
	w.t.Helper()
	w.engine()
	w.e.Guard = 1000 // its question is another test
	w.e.Choose(c)
}

// calm is quiet, with nothing to say either.
func (w *world) calm() {
	w.t.Helper()
	rep := w.sync()
	if rep.Uploaded+rep.Downloaded+rep.TrashedThere+rep.TrashedHere+rep.Moved+rep.Conflicts != 0 || len(rep.Problems) != 0 {
		w.t.Fatalf("not settled: %+v", rep)
	}
}

// settle is a pass, and a yes when it asks whether so many may go.
func (w *world) settle() {
	w.t.Helper()
	_, err := w.e.Sync(w.ctx)
	if errors.Is(err, desktop.ErrManyGone) {
		w.e.AllowManyGone = true
		_, err = w.e.Sync(w.ctx)
	}
	if err != nil {
		w.t.Fatal(err)
	}
}

var music = desktop.Choice{Mode: desktop.Only, Kinds: []string{desktop.Music}}

func TestOnlyMusicGoesAndComes(t *testing.T) {
	w := newWorld(t)
	w.write("Pop/one.mp3", "1")
	w.write("Pop/two.FLAC", "2")
	w.write("Pop/cover.jpg", "c")
	w.write("Papers/tax.pdf", "p")
	w.write("Papers/2026/more.pdf", "p")
	w.write("notes", "n")
	if err := os.MkdirAll(filepath.Join(w.local, "Empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	rock := w.mkdir(w.synced, "Rock")
	w.upload(rock, "three.m4a", "3")
	w.upload(rock, "sleeve.png", "s")
	w.upload(w.mkdir(w.synced, "Scans"), "page.pdf", "p")
	w.choose(music)
	if rep := w.sync(); rep.Uploaded != 2 || rep.Downloaded != 1 || len(rep.Problems) != 0 {
		t.Fatalf("%+v", rep)
	}
	// No folder comes of files that stay where they are; an empty one is a folder like any other.
	w.expect(w.there(), "Empty Pop Pop/one.mp3 Pop/two.FLAC Rock Rock/sleeve.png Rock/three.m4a Scans Scans/page.pdf")
	w.expect(w.here(), "Empty Papers Papers/2026 Papers/2026/more.pdf Papers/tax.pdf Pop Pop/cover.jpg Pop/one.mp3 Pop/two.FLAC Rock Rock/three.m4a notes")
	w.calm()
	// The first song in such a folder brings the folder, on both sides the one that is there.
	w.write("Papers/2026/song.mp3", "s")
	w.write("Scans/song.mp3", "s")
	w.sync()
	w.expect(w.there(), "Empty Papers Papers/2026 Papers/2026/song.mp3 Pop Pop/one.mp3 Pop/two.FLAC Rock Rock/sleeve.png Rock/three.m4a Scans Scans/page.pdf Scans/song.mp3")
	w.calm()
}

func TestAllButSomeKindsAndEndings(t *testing.T) {
	w := newWorld(t)
	for _, name := range []string{"a.mp4", "a.MKV", "a.iso", "a.tar.gz", "a.gz", "a.txt", "iso", ".iso", "b.iso.txt"} {
		w.write(name, name)
	}
	w.choose(desktop.Choice{Mode: desktop.AllBut, Kinds: []string{desktop.Videos}, Exts: []string{"iso", "tar.gz"}})
	w.sync()
	w.expect(w.there(), ".iso a.gz a.txt b.iso.txt iso")
	w.calm()
}

func TestHiddenFilesStayWhereTheyAre(t *testing.T) {
	w := newWorld(t)
	w.write(".env", "secret")
	w.write("code/.git/config", "g")
	w.write("code/.git/objects/ab", "g")
	w.write("code/main.go", "m")
	there := w.mkdir(w.synced, "there")
	w.upload(w.mkdir(there, ".cache"), "x", "x")
	w.upload(there, "y", "y")
	w.choose(desktop.Choice{NoHidden: true})
	w.sync()
	w.expect(w.there(), "code code/main.go there there/.cache there/.cache/x there/y")
	w.expect(w.here(), ".env code code/.git code/.git/config code/.git/objects code/.git/objects/ab code/main.go there there/y")
	w.calm()
}

// Chosen when all of it was synced already: from then on neither side follows the other in what is left aside.
func TestWhatIsLeftAsideLaterStaysOnBothSides(t *testing.T) {
	for _, restart := range []bool{false, true} {
		w := newWorld(t)
		for _, name := range []string{"d/one.mp3", "d/one.jpg", "d/two.jpg", "d/three.jpg", "d/same.jpg"} {
			w.write(name, name)
		}
		w.sync()
		w.same()
		w.choose(music)
		if !restart {
			w.calm()
		}
		// Also when these happen before the first pass with it: what the last one wrote down still knows them.
		if err := os.Remove(filepath.Join(w.local, "d/one.jpg")); err != nil {
			t.Fatal(err)
		}
		d := findChild(w, w.synced.ID, "d")
		two := findChild(w, d.ID, "two.jpg")
		if err := w.d.Trash(w.ctx, w.user.ID, two.ID, two.Rev); err != nil {
			t.Fatal(err)
		}
		w.write("d/three.jpg", "changed here")
		w.calm()
		w.expect(w.here(), "d d/one.mp3 d/same.jpg d/three.jpg d/two.jpg")
		w.expect(w.there(), "d d/one.jpg d/one.mp3 d/same.jpg d/three.jpg")
		if w.there()["d/three.jpg"] != "d/three.jpg" {
			t.Fatal("it was sent all the same")
		}
		// All of it again: as at the first pass, nothing is removed and both of two are kept.
		if restart {
			w.choose(desktop.Choice{})
		} else {
			w.e.Choose(desktop.Choice{})
		}
		rep := w.sync()
		if rep.TrashedHere+rep.TrashedThere != 0 || rep.Conflicts != 1 {
			t.Fatalf("%+v", rep)
		}
		w.sync()
		w.same()
		for _, name := range []string{"d/one.jpg", "d/two.jpg", "d/same.jpg"} {
			if got, _ := w.read(name); got != name {
				t.Fatalf("%s: %q", name, got)
			}
		}
		var both []string
		for p, content := range w.here() {
			if strings.HasPrefix(p, "d/three") {
				both = append(both, content)
			}
		}
		slices.Sort(both)
		if strings.Join(both, "|") != "changed here|d/three.jpg" {
			t.Fatalf("%q", both)
		}
	}
}

func TestAFolderDeletedHereLeavesWhatItNeverHadThere(t *testing.T) {
	w := newWorld(t)
	album := w.mkdir(w.synced, "Album")
	w.upload(album, "one.mp3", "1")
	w.upload(album, "cover.jpg", "c")
	disc := w.mkdir(album, "Disc 2")
	w.upload(disc, "two.mp3", "2")
	w.upload(disc, "back.jpg", "b")
	w.upload(w.mkdir(album, "Disc 3"), "three.mp3", "3")
	w.upload(w.synced, "stays.mp3", "s")
	w.choose(music)
	w.sync()
	if err := os.RemoveAll(filepath.Join(w.local, "Album")); err != nil {
		t.Fatal(err)
	}
	rep := w.sync()
	w.expect(w.there(), "Album Album/Disc 2 Album/Disc 2/back.jpg Album/cover.jpg stays.mp3")
	w.expect(w.here(), "stays.mp3")
	if len(rep.Problems) != 0 {
		t.Fatalf("%+v", rep.Problems)
	}
	w.calm()
	w.engine()
	w.e.Choose(music)
	w.calm()
	w.expect(w.here(), "stays.mp3")
}

func TestAFolderDeletedThereLeavesWhatItNeverHadHere(t *testing.T) {
	w := newWorld(t)
	w.write("Album/one.mp3", "1")
	w.write("Album/cover.jpg", "c")
	w.write("Album/Disc 2/two.mp3", "2")
	w.write("Album/Disc 2/back.jpg", "b")
	w.write("Album/Disc 3/three.mp3", "3")
	w.write("stays.mp3", "s")
	w.choose(music)
	w.sync()
	album := findChild(w, w.synced.ID, "Album")
	if err := w.d.Trash(w.ctx, w.user.ID, album.ID, album.Rev); err != nil {
		t.Fatal(err)
	}
	rep := w.sync()
	w.expect(w.here(), "Album Album/Disc 2 Album/Disc 2/back.jpg Album/cover.jpg stays.mp3")
	if len(rep.Problems) != 0 {
		t.Fatalf("%+v", rep.Problems)
	}
	w.calm()
	w.expect(w.there(), "stays.mp3") // it does not come up there again, empty
}

// Known as a folder from when all was synced, with nothing left in it to sync.
func TestAFolderWithNothingToSyncDeletedThere(t *testing.T) {
	w := newWorld(t)
	w.write("Art/cover.jpg", "c")
	if err := os.MkdirAll(filepath.Join(w.local, "Art/Empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	w.sync()
	w.choose(music)
	w.calm()
	art := findChild(w, w.synced.ID, "Art")
	if err := w.d.Trash(w.ctx, w.user.ID, art.ID, art.Rev); err != nil {
		t.Fatal(err)
	}
	w.sync()
	w.expect(w.here(), "Art Art/cover.jpg")
	w.calm()
	w.expect(w.there(), "")
}

// The choice counts from the moment it is made, not from the first pass that reached the server.
func TestLeftAsideBeforeTheServerIsAsked(t *testing.T) {
	w := newWorld(t)
	w.write("one.jpg", "1")
	w.write("one.mp3", "1")
	w.sync()
	w.choose(music)
	off, stop := context.WithCancel(w.ctx)
	stop()
	if _, err := w.e.Sync(off); err == nil {
		t.Fatal("no server, and no error")
	}
	if err := os.Remove(filepath.Join(w.local, "one.jpg")); err != nil { // to have the space, as it stays on the server
		t.Fatal(err)
	}
	w.choose(desktop.Choice{})
	if rep := w.sync(); rep.TrashedThere != 0 || rep.Downloaded != 1 {
		t.Fatalf("%+v", rep)
	}
	w.same()
}

// It asked whether so many files may go, and then they are left aside: there is nothing to answer.
func TestAQuestionAboutWhatIsLeftAside(t *testing.T) {
	w := newWorld(t)
	for i := range 60 {
		w.write(fmt.Sprintf("d/%d.jpg", i), fmt.Sprint(i))
	}
	w.write("one.mp3", "1")
	w.sync()
	for i := range 60 {
		os.Remove(filepath.Join(w.local, "d", fmt.Sprint(i, ".jpg")))
	}
	if _, err := w.e.Sync(w.ctx); !errors.Is(err, desktop.ErrManyGone) {
		t.Fatalf("no question: %v", err)
	}
	w.engine()
	w.e.Choose(music)
	w.calm()
	if n := len(w.there()); n != 62 {
		t.Fatalf("%d there", n)
	}
}

// A folder moved to another disk with a link in its place is not a folder deleted, whatever the link's name looks like.
func TestALinkInTheWayOfAFolder(t *testing.T) {
	w := newWorld(t)
	w.write("Live 1.2/one.mp3", "1")
	w.write("Plain/two.mp3", "2")
	w.write("three.mp3", "3")
	w.choose(music)
	w.sync()
	away := t.TempDir()
	for _, name := range []string{"Live 1.2", "Plain"} {
		if err := os.Rename(filepath.Join(w.local, name), filepath.Join(away, name)); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(away, "not mounted now", name), filepath.Join(w.local, name)); err != nil {
			t.Skip(err)
		}
	}
	w.settle()
	w.settle()
	w.expect(w.there(), "Live 1.2 Live 1.2/one.mp3 Plain Plain/two.mp3 three.mp3")
	if got := w.e.Mark("Plain"); got != desktop.MarkProblem { // it may be a folder that somebody expects to be synced
		t.Fatalf("%s", got)
	}
}

// Windows and macOS hide files without a dot in their name.
func TestHiddenByTheSystem(t *testing.T) {
	w := newWorld(t)
	w.write("d/plain.txt", "p")
	w.write("d/secret.txt", "s")
	w.write("d/Vault/in.txt", "i")
	w.sync()
	desktop.HideHere(t, "secret.txt", "Vault")
	w.choose(desktop.Choice{NoHidden: true})
	w.write("d/secret.txt", "changed here")
	w.write("d/Vault/new.txt", "n")
	w.calm()
	if got := w.e.Mark("d/Vault/in.txt"); got != desktop.MarkNone {
		t.Fatalf("in a hidden folder: %s", got)
	}
	d := findChild(w, w.synced.ID, "d")
	if err := w.d.Trash(w.ctx, w.user.ID, d.ID, d.Rev); err != nil {
		t.Fatal(err)
	}
	w.sync()
	w.expect(w.here(), "d d/Vault d/Vault/in.txt d/Vault/new.txt d/secret.txt")
	w.calm()
	w.expect(w.there(), "")
	// Shown again, they are files like any other: they go up, and are not taken for deleted there.
	desktop.HideHere(t)
	w.choose(desktop.Choice{})
	w.sync()
	w.same()
	w.expect(w.here(), "d d/Vault d/Vault/in.txt d/Vault/new.txt d/secret.txt")
}

// The same with the system's own mark on a real file, on the systems that have one.
func TestHiddenAsTheSystemMarksIt(t *testing.T) {
	w := newWorld(t)
	w.write("plain.txt", "p")
	w.write("secret.txt", "s")
	w.write("Vault/in.txt", "i")
	for _, name := range []string{"secret.txt", "Vault"} {
		if err := hide(filepath.Join(w.local, name)); err != nil {
			t.Skip(err)
		}
	}
	w.choose(desktop.Choice{NoHidden: true})
	w.sync()
	w.expect(w.there(), "plain.txt")
	w.calm()
	w.choose(desktop.Choice{})
	w.sync()
	w.same()
}

// What is left aside keeps its name: nothing is written over it, on either side.
func TestANameThatIsTakenByWhatIsLeftAside(t *testing.T) {
	w := newWorld(t)
	w.write("here", "a file without an ending")
	w.upload(w.mkdir(w.synced, "here"), "one.mp3", "1")
	w.write("there/two.mp3", "2")
	w.upload(w.synced, "there", "a file without an ending")
	w.write("three.mp3", "3")
	w.choose(music)
	for range 3 {
		w.settle()
	}
	w.expect(w.here(), "here there there/two.mp3 three.mp3")
	w.expect(w.there(), "here here/one.mp3 there three.mp3")
	if w.here()["here"] != "a file without an ending" || w.there()["there"] != "a file without an ending" {
		t.Fatal("written over")
	}
}

func TestAFolderRenamedTakesWhatIsLeftAsideAlong(t *testing.T) {
	w := newWorld(t)
	w.write("Old/one.mp3", "1")
	w.write("Old/cover.jpg", "c")
	w.write("Other/two.mp3", "2")
	w.sync()
	w.upload(findChild(w, w.synced.ID, "Other"), "sleeve.jpg", "s")
	w.choose(music)
	w.sync()
	if err := os.Rename(filepath.Join(w.local, "Other"), filepath.Join(w.local, "Else")); err != nil {
		t.Fatal(err)
	}
	old := findChild(w, w.synced.ID, "Old")
	name := "New"
	if _, err := w.d.Update(w.ctx, w.user.ID, old.ID, old.Rev, drive.Change{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if rep := w.sync(); rep.Moved != 2 || rep.TrashedHere+rep.TrashedThere != 0 {
		t.Fatalf("%+v", rep)
	}
	w.expect(w.here(), "Else Else/two.mp3 New New/cover.jpg New/one.mp3")
	w.expect(w.there(), "Else Else/sleeve.jpg Else/two.mp3 New New/cover.jpg New/one.mp3")
	w.calm()
}

// A folder left out goes from here, and what is left aside in it stays without a word each time.
func TestAFolderLeftOutKeepsWhatIsLeftAside(t *testing.T) {
	w := newWorld(t)
	w.write("Album/one.mp3", "1")
	w.write("Album/cover.jpg", "c")
	w.choose(music)
	w.sync()
	album := findChild(w, w.synced.ID, "Album")
	w.out(album)
	w.e.Choose(music)
	if rep := w.sync(); len(rep.Problems) != 0 {
		t.Fatalf("%+v", rep.Problems)
	}
	w.expect(w.here(), "Album Album/cover.jpg")
	w.expect(w.there(), "Album Album/one.mp3")
	w.calm()
}

// What was changed here is kept as a conflict copy, and that goes like the file it is of: its name keeps the whole ending chosen,
// also numbered.
func TestAConflictCopyIsOfWhatWasChosen(t *testing.T) {
	w := newWorld(t)
	w.write("archive.tar.gz", "base")
	w.sync()
	w.choose(desktop.Choice{Mode: desktop.Only, Exts: []string{"tar.gz"}})
	for i, words := range []string{"first here", "second here"} {
		w.write("archive.tar.gz", words)
		w.upload(w.synced, "archive.tar.gz", fmt.Sprintf("there %d", i))
		if rep := w.sync(); rep.Conflicts != 1 {
			t.Fatalf("%d: %+v", i, rep)
		}
	}
	const first, second = "archive (conflict, laptop, 2026-12-01 14.05).tar.gz", "archive (conflict, laptop, 2026-12-01 14.05) (2).tar.gz"
	for _, side := range []map[string]string{w.here(), w.there()} {
		if side[first] != "first here" || side[second] != "second here" || side["archive.tar.gz"] != "there 1" {
			t.Fatalf("%v", side)
		}
	}
	w.calm()
	for _, name := range []string{first, second} {
		if m := w.e.Mark(name); m != desktop.MarkConflict {
			t.Fatalf("%q is %q", name, m)
		}
	}
}

func TestNoMarkOnWhatIsLeftAside(t *testing.T) {
	w := newWorld(t)
	w.write("Pop/one.mp3", "1")
	w.write("Pop/cover.jpg", "c")
	w.write("Papers/tax.pdf", "p")
	w.choose(music)
	w.sync()
	for p, want := range map[string]string{"Pop/one.mp3": desktop.MarkKept, "Pop/cover.jpg": desktop.MarkNone, "Pop": desktop.MarkKept, "Papers": desktop.MarkNone, "Papers/tax.pdf": desktop.MarkNone, "": desktop.MarkKept} {
		if got := w.e.Mark(p); got != want {
			t.Errorf("%q: %s, not %s", p, got, want)
		}
	}
	w.write("Papers/new.mp3", "n")
	if got := w.e.Mark("Papers/new.mp3"); got != desktop.MarkGoing {
		t.Errorf("a new song: %s", got)
	}
}

func TestAChoiceAsTyped(t *testing.T) {
	c := desktop.Choice{Mode: desktop.Only, Kinds: []string{"music", "nonsense", "music"}, Exts: desktop.Endings(" .MP3, *.flac;tar.gz  mp3\n. , *.*, a/b, *")}.Clean()
	if fmt.Sprint(c) != fmt.Sprint(desktop.Choice{Mode: desktop.Only, Kinds: []string{"music"}, Exts: []string{"mp3", "flac", "tar.gz"}}) {
		t.Fatalf("%+v", c)
	}
	// Nothing chosen would leave everything aside: it is no choice.
	for _, c := range []desktop.Choice{{Mode: desktop.Only}, {Mode: desktop.AllBut, Kinds: []string{"nonsense"}}, {Mode: "other", Exts: []string{"mp3"}}, {}} {
		if !c.Clean().All() {
			t.Errorf("%+v leaves something aside", c)
		}
	}
	if (desktop.Choice{NoHidden: true}).Clean().All() {
		t.Error("hidden files are a choice of their own")
	}
}

// Whatever is done on both sides, in any order: nothing left aside is touched, and the rest is the same in the end.
func TestLeftAsideIsNeverTouched(t *testing.T) {
	n := int64(24)
	if testing.Short() {
		n = 6
	}
	for _, seed := range seeds(n) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rnd := rand.New(rand.NewSource(seed))
			w := newWorld(t)
			choice := []desktop.Choice{music, {Mode: desktop.AllBut, Exts: []string{"jpg"}, NoHidden: true}}[seed%2]
			aside := func(p string) bool {
				if strings.HasSuffix(p, ".jpg") {
					return true
				}
				return choice.NoHidden && (strings.HasPrefix(p, ".") || strings.Contains(p, "/."))
			}
			names := []string{"a.mp3", "b.mp3", "c.jpg", "d.jpg"}
			if choice.NoHidden {
				names = append(names, ".e.mp3")
			}
			dirs := []string{"", "x", "y", "x/z"}
			before := func(all map[string]string) map[string]string { // the files left aside
				out := map[string]string{}
				for p, content := range all {
					if aside(p) && content != "/" {
						out[p] = content
					}
				}
				return out
			}
			w.choose(choice)
			for step := range 40 {
				p := filepath.Join(dirs[rnd.Intn(len(dirs))], names[rnd.Intn(len(names))])
				full := filepath.Join(w.local, p)
				node := func(rel string) (id string, rev int64, ok bool) {
					at := w.synced
					for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
						kids, err := w.d.List(w.ctx, w.user.ID, at.ID)
						if err != nil {
							return "", 0, false
						}
						i := slices.IndexFunc(kids, func(n drive.Node) bool { return n.Name == part })
						if i < 0 {
							return "", 0, false
						}
						at = kids[i]
					}
					return at.ID, at.Rev, true
				}
				switch rnd.Intn(8) {
				case 0, 1, 2:
					w.write(p, fmt.Sprint("here ", step))
				case 3:
					os.Remove(full)
				case 4: // new there
					at := w.synced
					if d := filepath.ToSlash(filepath.Dir(p)); d != "." {
						for _, part := range strings.Split(d, "/") {
							at = w.mkdir(at, part)
						}
					}
					if _, _, ok := node(p); !ok {
						w.upload(at, filepath.Base(p), fmt.Sprint("there ", step))
					}
				case 5:
					if id, rev, ok := node(p); ok {
						w.d.Trash(w.ctx, w.user.ID, id, rev)
					}
				case 6: // a folder renamed here, with all in it
					os.Rename(filepath.Join(w.local, "y"), filepath.Join(w.local, "x", fmt.Sprint("y", step)))
				case 7:
					if id, rev, ok := node("x"); ok {
						name := fmt.Sprint("moved", step)
						w.d.Update(w.ctx, w.user.ID, id, rev, drive.Change{Name: &name})
					}
				}
				if rnd.Intn(3) != 0 {
					continue
				}
				here, there := before(w.here()), before(w.there())
				if rnd.Intn(4) == 0 {
					w.choose(choice) // the program starts again
				}
				w.settle()
				// Under the same content, wherever a folder that was renamed took them.
				if a, b := namesAndBytes(here), namesAndBytes(before(w.here())); a != b {
					t.Fatalf("step %d, here:\nwas %s\nis  %s", step, a, b)
				}
				if a, b := namesAndBytes(there), namesAndBytes(before(w.there())); a != b {
					t.Fatalf("step %d, there:\nwas %s\nis  %s", step, a, b)
				}
			}
			for range 4 {
				w.settle()
			}
			w.calm()
			kept := func(all map[string]string) string {
				var out []string
				for p, content := range all {
					if content != "/" && !aside(p) {
						out = append(out, p+"="+content)
					}
				}
				slices.Sort(out)
				return strings.Join(out, " ")
			}
			if a, b := kept(w.here()), kept(w.there()); a != b {
				t.Fatalf("not the same:\nhere  %s\nthere %s", a, b)
			}
		})
	}
}

func namesAndBytes(files map[string]string) string {
	var out []string
	for p, content := range files {
		out = append(out, filepath.Base(p)+"="+content)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func TestTheClientKeepsAChoice(t *testing.T) {
	w := newWorld(t)
	w.write("one.mp3", "1")
	w.write("one.jpg", "1")
	w.write(".two.mp3", "2")
	c, err := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	// Made with the folder: nothing else goes even once.
	if err := c.Keep(desktop.Pair{Local: w.local, RemoteID: w.synced.ID, RemotePath: "Laptop"}, nil, music); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	w.expect(w.there(), ".two.mp3 one.mp3")
	// Changed while it runs, and there after a start.
	hidden := desktop.Choice{Mode: desktop.AllBut, Exts: []string{".MP3"}, NoHidden: true}
	if err := c.SetChoice(w.synced.ID, hidden); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(w.local, "one.mp3"))
	c.Pass(w.ctx)
	w.expect(w.there(), ".two.mp3 one.jpg one.mp3")
	again, err := desktop.Open(c.SettingsFile())
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Settings().Files[w.synced.ID]; fmt.Sprint(got) != fmt.Sprint(hidden.Clean()) {
		t.Fatalf("kept as %+v", got)
	}
	if err := c.SetChoice("another", music); !errors.Is(err, desktop.ErrNoFolder) {
		t.Fatal(err)
	}
	// All of it again.
	if err := c.SetChoice(w.synced.ID, desktop.Choice{Mode: desktop.Only}); err != nil || len(c.Settings().Files) != 0 {
		t.Fatalf("%v %v", err, c.Settings().Files)
	}
	c.Pass(w.ctx)
	w.same()
	w.expect(w.here(), ".two.mp3 one.jpg one.mp3")
	// It goes with the folder.
	if err := c.SetChoice(w.synced.ID, music); err != nil {
		t.Fatal(err)
	}
	if err := c.Forget(w.synced.ID); err != nil || len(c.Settings().Files) != 0 {
		t.Fatalf("%v %v", err, c.Settings().Files)
	}
}

func TestNoChoiceWithFilesOnDemand(t *testing.T) {
	w := newWorld(t)
	c, err := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Keep(desktop.Pair{Local: w.local, RemoteID: w.synced.ID, RemotePath: "Laptop", OnDemand: true}, nil, music); err != nil {
		t.Fatal(err)
	}
	if err := c.SetChoice(w.synced.ID, music); err == nil || len(c.Settings().Files) != 0 {
		t.Fatalf("%v %v", err, c.Settings().Files)
	}
}
