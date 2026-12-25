//go:build windows

// Package onwindows tries the sync engine on Windows' own files against a real server (ADR 0086). The server does not
// run on Windows, so the tests beside the engine, which start one, cannot either: tools/desktop-windows_test.sh starts
// one, and says where in KEPT_TRY_SERVER.
package onwindows

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/winfs"
)

type world struct {
	*testing.T
	r      *desktop.Remote
	e      *desktop.Engine
	folder string // on the server
	local  string
}

// One sign-in for all of them: a server takes ten a minute for an account, and these tests are quicker than that.
var signedIn = sync.OnceValues(func() (*desktop.Remote, error) {
	return desktop.SignIn(context.Background(), os.Getenv("KEPT_TRY_SERVER"), "alice", "correct horse battery", "", nil)
})

func begin(t *testing.T) *world {
	t.Helper()
	if os.Getenv("KEPT_TRY_SERVER") == "" {
		t.Skip("no KEPT_TRY_SERVER")
	}
	r, err := signedIn()
	if err != nil {
		t.Fatal(err)
	}
	root, err := r.Root(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	n, err := r.Mkdir(t.Context(), root, strings.ReplaceAll(t.Name(), "/", " ")+time.Now().Format(" 150405.000000"))
	if err != nil {
		t.Fatal(err)
	}
	w := &world{T: t, r: r, folder: n.ID, local: t.TempDir()}
	w.e, err = desktop.NewEngine(desktop.Folder{Local: w.local, RemoteID: n.ID, State: filepath.Join(t.TempDir(), "state.json"), Device: "pc"}, r)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *world) sync() desktop.Report {
	w.Helper()
	rep, err := w.e.Sync(w.Context())
	if err != nil {
		w.Fatal(err)
	}
	return rep
}

// clean is a pass nothing goes wrong in.
func (w *world) clean() desktop.Report {
	w.Helper()
	rep := w.sync()
	if len(rep.Problems) > 0 {
		w.Fatal(rep.Problems)
	}
	return rep
}

func (w *world) abs(rel string) string { return filepath.Join(w.local, filepath.FromSlash(rel)) }

func (w *world) write(rel, content string) {
	w.Helper()
	if err := os.MkdirAll(filepath.Dir(w.abs(rel)), 0o755); err != nil {
		w.Fatal(err)
	}
	if err := os.WriteFile(w.abs(rel), []byte(content), 0o644); err != nil {
		w.Fatal(err)
	}
}

func (w *world) here(rel, want string) {
	w.Helper()
	if b, err := os.ReadFile(w.abs(rel)); err != nil || string(b) != want {
		w.Fatalf("%s here: %q %v, not %q", rel, b, err, want)
	}
}

func (w *world) goneHere(rel string) {
	w.Helper()
	if _, err := os.Lstat(w.abs(rel)); !errors.Is(err, fs.ErrNotExist) {
		w.Fatalf("%s is still here: %v", rel, err)
	}
}

// node is the server's at rel, or one without an ID.
func (w *world) node(rel string) desktop.Node {
	w.Helper()
	at := desktop.Node{ID: w.folder}
	for name := range strings.SplitSeq(rel, "/") {
		kids, err := w.r.Children(w.Context(), at.ID)
		if err != nil {
			w.Fatal(err)
		}
		at = desktop.Node{}
		for _, k := range kids {
			if k.Name == name {
				at = k
			}
		}
		if at.ID == "" {
			return at
		}
	}
	return at
}

func (w *world) there(rel, want string) {
	w.Helper()
	n := w.node(rel)
	if n.ID == "" {
		w.Fatalf("%s is not on the server", rel)
	}
	var b bytes.Buffer
	if err := w.r.Download(w.Context(), n.ID, &b); err != nil || b.String() != want {
		w.Fatalf("%s there: %q %v, not %q", rel, b.String(), err, want)
	}
}

// put writes a file on the server, as someone else would: over the one there.
func (w *world) put(rel, content string) {
	w.Helper()
	var was *desktop.Entry
	if n := w.node(rel); n.ID != "" {
		was = &desktop.Entry{NodeID: n.ID, Rev: n.Rev}
	}
	if _, err := w.r.Upload(w.Context(), w.folder, rel, strings.NewReader(content), int64(len(content)), time.Now(), was); err != nil {
		w.Fatal(err)
	}
}

func TestBothWays(t *testing.T) {
	w := begin(t)
	deep := strings.Repeat("a folder with a rather long name/", 9) + "Çağrı İşleri 日本語.txt"
	w.write("Belgeler/ağustos.txt", "from here")
	w.write(deep, "far down")
	w.write("empty.txt", "")
	w.clean()
	w.there("Belgeler/ağustos.txt", "from here")
	w.there(deep, "far down")
	w.there("empty.txt", "")
	w.put("Müzik.txt", "from there")
	w.clean()
	w.here("Müzik.txt", "from there")
	w.write("Müzik.txt", "changed here, and longer")
	w.put("empty.txt", "changed there")
	w.clean()
	w.there("Müzik.txt", "changed here, and longer")
	w.here("empty.txt", "changed there")
	if rep := w.clean(); rep.Uploaded+rep.Downloaded+rep.Moved+rep.Conflicts+rep.TrashedHere+rep.TrashedThere != 0 {
		t.Fatalf("nothing changed, and still: %+v", rep)
	}
	a, err := windows.GetFileAttributes(windows.StringToUTF16Ptr(w.abs(desktop.Kept)))
	if err != nil || a&windows.FILE_ATTRIBUTE_HIDDEN == 0 {
		t.Errorf("KeptBox's own folder is not hidden: %x %v", a, err)
	}
}

func TestBothChangedLosesNeither(t *testing.T) {
	w := begin(t)
	w.write("a.txt", "one")
	w.clean()
	w.write("a.txt", "what was written here")
	w.put("a.txt", "what was written there, at the same time")
	if rep := w.clean(); rep.Conflicts != 1 {
		t.Fatalf("%+v", rep)
	}
	w.clean()
	var have []string
	entries, _ := os.ReadDir(w.local)
	for _, e := range entries {
		if b, err := os.ReadFile(w.abs(e.Name())); err == nil {
			have = append(have, string(b))
			w.there(e.Name(), string(b))
		}
	}
	all := strings.Join(have, "|")
	if len(have) != 2 || !strings.Contains(all, "written here") || !strings.Contains(all, "written there") {
		t.Fatal(have)
	}
}

func TestRenamesAreFollowed(t *testing.T) {
	w := begin(t)
	w.write("old/report.txt", "the same file")
	w.write("case.txt", "small letters")
	w.clean()
	file, dir, small := w.node("old/report.txt").ID, w.node("old").ID, w.node("case.txt").ID
	// By a name between: Wine does not rename a file to its own name in other letters, as Windows does.
	for _, r := range [][2]string{{"old", "new"}, {"case.txt", "between.txt"}, {"between.txt", "Case.txt"}} {
		if err := os.Rename(w.abs(r[0]), w.abs(r[1])); err != nil {
			t.Fatal(err)
		}
	}
	if entries, _ := os.ReadDir(w.local); !slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == "Case.txt" }) {
		t.Fatalf("this system did not rename it: %v", entries)
	}
	rep := w.clean()
	if w.node("new").ID != dir || w.node("new/report.txt").ID != file || w.node("Case.txt").ID != small || rep.TrashedThere != 0 {
		t.Fatalf("sent again and not renamed: %+v", rep)
	}
	// And the other way, also only in its letters.
	n := w.node("Case.txt")
	if _, err := w.r.Move(t.Context(), n.ID, w.folder, "CASE.txt", n.Rev); err != nil {
		t.Fatal(err)
	}
	w.clean()
	entries, _ := os.ReadDir(w.local)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if got := strings.Join(names, " "); got != desktop.Kept+" CASE.txt new" {
		t.Fatal(got)
	}
	w.here("CASE.txt", "small letters")
}

func TestDeletingGoesToATrash(t *testing.T) {
	w := begin(t)
	for _, n := range []string{"stays.txt", "here.txt", "there.txt", "locked for writing.txt"} {
		w.write(n, "in "+n)
	}
	for i := range 20 { // three gone of a few are asked about first
		w.write(fmt.Sprintf("more/%d.txt", i), "more")
	}
	if err := os.Chmod(w.abs("locked for writing.txt"), 0o444); err != nil {
		t.Fatal(err)
	}
	w.clean()
	if err := os.Remove(w.abs("here.txt")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"there.txt", "locked for writing.txt"} {
		n := w.node(name)
		if err := w.r.Trash(t.Context(), n.ID, n.Rev); err != nil {
			t.Fatal(err)
		}
	}
	w.clean()
	if w.node("here.txt").ID != "" {
		t.Fatal("here.txt is still on the server")
	}
	w.goneHere("there.txt")
	w.goneHere("locked for writing.txt")
	kept := map[string]bool{}
	filepath.WalkDir(w.abs(desktop.Kept+"/trash"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			kept[string(b)] = true
		}
		return nil
	})
	if !kept["in there.txt"] || !kept["in locked for writing.txt"] {
		t.Fatalf("not in the trash here: %v", kept)
	}
	w.here("stays.txt", "in stays.txt")
}

func TestReadOnlyIsReplaced(t *testing.T) {
	w := begin(t)
	w.write("fixed.txt", "first")
	w.clean()
	if err := os.Chmod(w.abs("fixed.txt"), 0o444); err != nil {
		t.Fatal(err)
	}
	w.put("fixed.txt", "second, from there")
	w.clean()
	w.here("fixed.txt", "second, from there")
}

// Word and Outlook hold a file so that nobody else reads or moves it.
func TestAFileHeldByAnotherProgram(t *testing.T) {
	w := begin(t)
	w.write("open.docx", "first")
	w.write("new.docx", "never seen before")
	w.clean()
	w.write("open.docx", "written in Word")
	w.put("new.docx", "changed there meanwhile")
	var held []windows.Handle
	for _, n := range []string{"open.docx", "new.docx"} {
		h, err := windows.CreateFile(windows.StringToUTF16Ptr(w.abs(n)), windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, h)
	}
	w.sync() // may say so, must do nothing to either
	for _, h := range held {
		windows.CloseHandle(h)
	}
	w.here("open.docx", "written in Word")
	w.here("new.docx", "never seen before")
	w.there("open.docx", "first")
	w.there("new.docx", "changed there meanwhile")
	w.clean()
	w.there("open.docx", "written in Word")
	w.here("new.docx", "changed there meanwhile")
}

// A junction is what Windows has for a link to a folder, and leads anywhere.
func TestAJunctionIsNotFollowed(t *testing.T) {
	w := begin(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "private.txt"), []byte("not in the folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.write("a.txt", "a")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", w.abs("link"), outside).CombinedOutput(); err != nil && os.Symlink(outside, w.abs("link")) != nil {
		t.Skipf("no junctions here: %s", out)
	}
	w.sync()
	if w.node("link").ID != "" {
		t.Fatal("the junction was sent")
	}
	w.sync()
	if b, err := os.ReadFile(filepath.Join(outside, "private.txt")); err != nil || string(b) != "not in the folder" {
		t.Fatalf("outside: %q %v", b, err)
	}
}

// A junction in the place of the kept folder leads to another one: nothing goes through it, and nothing counts as deleted.
func TestAJunctionInTheFoldersPlace(t *testing.T) {
	w := begin(t)
	w.write("a.txt", "a")
	w.write("in/b.txt", "b")
	w.clean()
	elsewhere := t.TempDir()
	if err := os.WriteFile(filepath.Join(elsewhere, "private.txt"), []byte("not in the folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(w.local, w.local+"-away"); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", w.local, elsewhere).CombinedOutput(); err != nil && os.Symlink(elsewhere, w.local) != nil {
		t.Skipf("no junctions here: %s", out)
	}
	w.e.AllowManyGone = true
	for range 2 {
		if _, err := w.e.Sync(w.Context()); err == nil {
			t.Fatal("a pass over a junction")
		}
	}
	w.there("a.txt", "a")
	w.there("in/b.txt", "b")
	if all, err := os.ReadDir(elsewhere); err != nil || len(all) != 1 {
		t.Fatalf("where it leads: %v %v", all, err)
	}
}

// Windows does not tell large letters from small ones, and nor does the server: the same folder in other letters is not sent again.
func TestAFolderInOtherLetters(t *testing.T) {
	w := begin(t)
	w.write("elsewhere/Trip/Sea.jpg", "the sea")
	w.clean()
	trip := w.node("elsewhere")
	name := "Photos"
	if _, err := w.r.Move(w.Context(), trip.ID, w.folder, name, trip.Rev); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(w.abs("elsewhere")); err != nil {
		t.Fatal(err)
	}
	var err error
	if w.e, err = desktop.NewEngine(desktop.Folder{Local: w.local, RemoteID: w.folder, State: filepath.Join(t.TempDir(), "state.json"), Device: "pc"}, w.r); err != nil {
		t.Fatal(err)
	}
	w.write("photos/trip/sea.jpg", "the sea")
	for range 4 {
		w.clean()
	}
	w.there("Photos/Trip/Sea.jpg", "the sea")
	w.here("Photos/Trip/Sea.jpg", "the sea")
	kids, err := w.r.Children(w.Context(), w.node("Photos/Trip").ID)
	if err != nil || len(kids) != 1 {
		t.Fatalf("%v %v", kids, err)
	}
	if all, err := os.ReadDir(w.abs("Photos/Trip")); err != nil || len(all) != 1 || all[0].Name() != "Sea.jpg" {
		t.Fatalf("here: %v %v", all, err)
	}
}

func TestADriveThatIsNotThereDeletesNothing(t *testing.T) {
	w := begin(t)
	w.write("a.txt", "a")
	w.clean()
	away := w.local + "-away"
	if err := os.Rename(w.local, away); err != nil {
		t.Fatal(err)
	}
	for _, empty := range []bool{false, true} { // a USB stick pulled out, and another in its place
		if empty {
			if err := os.Mkdir(w.local, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := w.e.Sync(context.Background()); err == nil {
			t.Fatalf("a pass over a folder that is not the one (%v)", empty)
		}
		w.there("a.txt", "a")
	}
}

// The state is written over while a virus scanner looks at it.
func TestTheStateIsKept(t *testing.T) {
	w := begin(t)
	w.write("a.txt", "a")
	w.clean()
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(w.e.F.State), windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(300*time.Millisecond, func() { windows.CloseHandle(h) })
	w.write("b.txt", "b")
	w.clean()
	e, err := desktop.NewEngine(w.e.F, w.r)
	if err != nil {
		t.Fatal(err)
	}
	w.e = e
	if rep := w.clean(); rep.Uploaded+rep.Downloaded+rep.Conflicts != 0 {
		t.Fatalf("begun again: %+v", rep)
	}
}

func TestStartsWithWindows(t *testing.T) {
	was := desktop.StartsWithTheComputer()
	t.Cleanup(func() { desktop.SetStartWithTheComputer(was, os.Args[0]) })
	for _, on := range []bool{true, false} {
		if err := desktop.SetStartWithTheComputer(on, `C:\Program Files\KeptBox\KeptBox.exe`); err != nil || desktop.StartsWithTheComputer() != on {
			t.Fatalf("%v: %v %v", on, err, desktop.StartsWithTheComputer())
		}
	}
	if free, total, err := winfs.Space(t.TempDir()); err != nil || free <= 0 || total < free {
		t.Fatal(free, total, err)
	}
}
