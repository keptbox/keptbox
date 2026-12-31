package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// all of kind T that is shown in o.
func shownIn[T fyne.CanvasObject](o fyne.CanvasObject) []T {
	var got []T
	for _, in := range test.LaidOutObjects(o) {
		if v, ok := in.(T); ok && v.Visible() {
			got = append(got, v)
		}
	}
	return got
}

func linesIn(o fyne.CanvasObject) string {
	said := []string{}
	for _, l := range shownIn[*line](o) {
		said = append(said, l.Text)
	}
	return strings.Join(said, "|")
}

func buttonIn(t *testing.T, o fyne.CanvasObject, label string, nth int) *btn {
	t.Helper()
	for _, b := range shownIn[*btn](o) {
		if b.Text == label {
			if nth == 0 {
				return b
			}
			nth--
		}
	}
	t.Fatalf("no button %q", label)
	return nil
}

func TestPlacesAsTheWebShowsThem(t *testing.T) {
	limit := int64(5_000)
	all := placesOf("root", 9_000, []desktop.Disk{
		{NodeID: "a", Name: "Films", Online: true, Write: true, Free: 100_000, Limit: &limit, Used: 1_000},
		{NodeID: "b", Name: "Family", Online: true, Free: 1, Owner: "eve"},
		{NodeID: "c", Name: "Old", Write: true},
	})
	want := []place{
		{id: "root", name: T("My files"), note: strings.Replace(T("%s free"), "%s", "9 kB", 1)},
		{id: "a", name: "Films", note: strings.Replace(T("%s free"), "%s", "4 kB", 1), disk: true},
		{id: "b", name: "Family", note: strings.Replace(T("From %s"), "%s", "eve", 1) + "  ·  " + T("You can only read it"), disk: true, off: true},
		{id: "c", name: "Old", note: T("Not connected"), disk: true, off: true},
	}
	if !slices.Equal(all, want) {
		t.Fatalf("%+v", all)
	}
}

// chooseWorld is the page to choose folders, for a server that keeps what it is asked to make.
func chooseWorld(t *testing.T, another bool, places func(got func([]place, error))) (*ui, func() []string) {
	t.Helper()
	a := test.NewApp()
	t.Cleanup(func() { test.NewApp() })
	t.Setenv("HOME", t.TempDir())
	var mu sync.Mutex
	var made []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		id := strings.Split(strings.TrimPrefix(q.URL.Path, "/api/v1/nodes/"), "/")[0]
		switch {
		case q.Method == http.MethodPost:
			var in struct{ Name string }
			json.NewDecoder(q.Body).Decode(&in)
			mu.Lock()
			made = append(made, id+"/"+in.Name)
			made := "new" + strings.Repeat("+", len(made)-1)
			mu.Unlock()
			json.NewEncoder(w).Encode(map[string]any{"id": made, "name": in.Name, "kind": "dir"})
		case strings.HasSuffix(q.URL.Path, "/children"):
			in := map[string][]map[string]any{"root": {{"id": "docs", "name": "Documents", "kind": "dir"}, {"id": "big", "name": "Films", "kind": "dir"}, {"id": "n", "name": "note.txt", "kind": "file"}},
				"big":  {{"id": "west", "name": "Westerns", "kind": "dir"}},
				"arch": {{"id": "before", "name": fmt.Sprintf(T("%s backup"), "ada-laptop"), "kind": "dir"}}, "before": {{"id": "desk", "name": "Desktop", "kind": "dir"}},
				"desk": {{"id": "x", "name": "x.txt", "kind": "file"}}}[id]
			json.NewEncoder(w).Encode(map[string]any{"items": append([]map[string]any{}, in...)})
		case q.URL.Path == "/api/v1/me/vault":
			w.Write([]byte(`{"header":null,"revision":0}`))
		case strings.HasPrefix(q.URL.Path, "/api/v1/nodes/"):
			json.NewEncoder(w).Encode(map[string]any{"id": id, "name": id, "kind": "dir"})
		default:
			http.Error(w, "{}", http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	file := filepath.Join(t.TempDir(), "desktop.json")
	os.WriteFile(file, []byte(`{"server":"`+srv.URL+`","token":"t","username":"ada","device":"ada-laptop"}`), 0o600)
	c, err := desktop.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	u := newUI(a, c)
	u.w.Resize(fyne.NewSize(940, 1400))
	u.over.Store(true) // the client's states are not drawn: the test's window has no thread of its own, and they would be drawn beside the test, or the next
	u.places = places
	u.w.SetContent(u.choosePage(another))
	return u, func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(made) }
}

func rowNamed(t *testing.T, o fyne.CanvasObject, name string) *tapRow {
	t.Helper()
	for _, r := range shownIn[*tapRow](o) {
		if strings.HasPrefix(linesIn(r), name) {
			return r
		}
	}
	t.Fatalf("no row %q in %s", name, linesIn(o))
	return nil
}

func disksOf(d ...desktop.Disk) func(got func([]place, error)) {
	return func(got func([]place, error)) { got(placesOf("root", 9_000, d), nil) }
}

func TestAComputersFolderIsMadeOnTheDiskChosen(t *testing.T) {
	big, away := desktop.Disk{NodeID: "big", Name: "Films", Online: true, Write: true}, desktop.Disk{NodeID: "old", Name: "Old", Write: true}
	u, made := chooseWorld(t, false, disksOf(big, away))
	page := u.w.Content()
	device := u.c.Settings().Device
	if !strings.Contains(linesIn(page), newFolderIn(place{}, device)) {
		t.Fatal(linesIn(page))
	}
	rowNamed(t, page, "Old").Tapped(nil) // not connected: nothing changes
	if strings.Contains(linesIn(page), newFolderIn(place{name: "Old", disk: true}, device)) {
		t.Fatal("a disk that is away was chosen")
	}
	rowNamed(t, page, "Films").Tapped(nil)
	if !strings.Contains(linesIn(page), newFolderIn(place{name: "Films", disk: true}, device)) {
		t.Fatal(linesIn(page))
	}
	buttonIn(t, page, T("Start syncing"), 0).Tapped(nil)
	got := kept(u, 1)
	if len(got) != 1 || got[0].RemotePath != "Films / "+device || !slices.Equal(made(), []string{"big/" + device}) {
		t.Fatalf("%+v, made %v", got, made())
	}
}

func TestOneDiskIsNotAsked(t *testing.T) {
	u, _ := chooseWorld(t, false, disksOf())
	if s := linesIn(u.w.Content()); strings.Contains(s, T("Disk on the server")) {
		t.Fatal(s)
	}
	if buttonIn(t, u.w.Content(), T("Start syncing"), 0).Disabled() {
		t.Fatal("cannot start")
	}
}

// Until the server said which disks there are, nothing starts: the folder would go to a place nobody chose.
func TestNothingStartsBeforeTheDisksAreKnown(t *testing.T) {
	var asked atomic.Bool
	u, _ := chooseWorld(t, false, func(got func([]place, error)) {
		if !asked.Swap(true) { // it asks again in three seconds, when this test is long over: no answer then
			got(nil, errors.New("cut"))
		}
	})
	if !buttonIn(t, u.w.Content(), T("Start syncing"), 0).Disabled() {
		t.Fatal("starts without knowing the disks")
	}
}

// The disks are places of their own, not folders in My files; and all of My files does not bring a whole disk with it unasked.
func TestWalkingMyFilesBesideADisk(t *testing.T) {
	all := placesOf("root", 1, []desktop.Disk{{NodeID: "big", Name: "Films", Online: true, Write: true}})
	k := newWalk(all[0], all)
	k.fill([]desktop.Node{{ID: "d", Name: "Documents", Kind: "dir"}, {ID: "big", Name: "Films", Kind: "dir"}, {ID: "f", Name: "a.txt", Kind: "file"}})
	if len(k.inside) != 1 || k.inside[0].ID != "d" || !slices.Equal(k.held, []desktop.Out{{ID: "big", Path: "Films"}}) {
		t.Fatalf("%+v %+v", k.inside, k.held)
	}
	k.trail = append(k.trail, named{"d", "Documents"})
	k.fill(nil)
	if k.path() != T("My files")+" / Documents" || len(k.held) != 0 {
		t.Fatal(k.path(), k.held)
	}
	if on := newWalk(all[1], all); on.path() != "Films" || on.at().id != "big" {
		t.Fatal(on.path())
	}
}

// until waits for what comes from the server.
// window is the work waiting for the window's turn, which here is the test's: until does it.
var window = make(chan func(), 1000)

// taking gets that work. inWindow has one value for all the tests, as work of one is read beside the next.
var taking atomic.Pointer[func(work func())]

func take(it func(work func())) { taking.Store(&it) }

func init() {
	take(func(work func()) { window <- work })
	inWindow = func(work func()) { (*taking.Load())(work) }
}

func until(t *testing.T, what string, yes func() bool) {
	t.Helper()
	for range 300 {
		for {
			select {
			case work := <-window:
				work()
				continue
			default:
			}
			break
		}
		if yes() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("not there: " + what)
}

// Another folder: walked to in the disk chosen, or made there; and all of My files leaves the disk on the server.
func TestPickingAFolderInThePlaceChosen(t *testing.T) {
	u, made := chooseWorld(t, true, disksOf(desktop.Disk{NodeID: "big", Name: "Films", Online: true, Write: true}))
	page := u.w.Content()
	over := func() fyne.CanvasObject { return u.w.Canvas().Overlays().Top() }
	shows := func(s string) func() bool {
		return func() bool { return over() != nil && strings.Contains(linesIn(over()), s) }
	}
	choose := func() {
		for _, b := range shownIn[*widget.Button](over()) {
			if b.Text == T("Choose this folder") {
				until(t, "the folder's list", func() bool { return !b.Disabled() })
				b.Tapped(nil)
			}
		}
	}
	pick := buttonIn(t, page, T("Choose…"), 1)
	pick.Tapped(nil)
	until(t, "Documents", shows("Documents"))
	if s := linesIn(over()); strings.Contains(s, "Films") || strings.Contains(s, "note.txt") {
		t.Fatal(s)
	}
	if out := os.Getenv("KEPT_DESK_LOOK"); out != "" {
		u.w.Resize(fyne.NewSize(940, 660))
		f, _ := os.Create(filepath.Join(out, "6b-server-folder.png"))
		png.Encode(f, u.w.Canvas().Capture())
		f.Close()
		u.w.Resize(fyne.NewSize(940, 1400))
	}
	choose()
	if s := linesIn(page); !strings.Contains(s, "“Films”") { // left on the server, and said so
		t.Fatal(s)
	}
	rowNamed(t, page, "Films").Tapped(nil)
	if s := linesIn(page); strings.Contains(s, "“Films”") { // what was picked in My files is not kept for the disk
		t.Fatal(s)
	}
	pick.Tapped(nil)
	until(t, "Westerns", shows("Westerns"))
	buttonIn(t, over(), T("New folder"), 0).Tapped(nil)
	test.Type(shownIn[*widget.Entry](over())[0], "Laptop")
	for _, b := range shownIn[*widget.Button](over()) {
		if b.Text == T("Create") {
			b.Tapped(nil)
		}
	}
	until(t, "the new folder", shows("Films / Laptop"))
	choose()
	if s := linesIn(page); !strings.Contains(s, "Films / Laptop") || !slices.Equal(made(), []string{"big/Laptop"}) {
		t.Fatal(s, made())
	}
}

// chosen has a folder of the server chosen in the window's own dialog, as a person does: into it by its row, then the button.
func chosen(t *testing.T, u *ui, i int) {
	t.Helper()
	buttonIn(t, u.w.Content(), T("Choose…"), 1).Tapped(nil)
	top := u.w.Canvas().Overlays().Top()
	for _, b := range shownIn[*widget.Button](top) {
		if b.Text == T("Choose this folder") { // it can be pressed once the folder's list has come
			until(t, "the folder's list", func() bool { return !b.Disabled() })
			shownIn[*widget.List](top)[0].OnSelected(i)
			until(t, "the list of the one in it", func() bool { return !b.Disabled() })
			b.OnTapped()
			return
		}
	}
	t.Fatal("no button to choose the folder")
}

// seenIn is linesIn without what is in a hidden part.
func seenIn(o fyne.CanvasObject) string {
	if !o.Visible() {
		return ""
	}
	switch o := o.(type) {
	case *line:
		return o.Text + "|"
	case *container.Scroll:
		return seenIn(o.Content)
	case *fyne.Container:
		all := ""
		for _, in := range o.Objects {
			all += seenIn(in)
		}
		return all
	}
	return ""
}

// The folders in a chosen folder are asked about only when it has any, and the row says what happens with them (the owner,
// 2026-12-24: "All folders are on this computer", before anything had come, told nothing).
func TestTheFoldersInAChosenFolderAreAskedAboutWhenThereAreSome(t *testing.T) {
	u, _ := chooseWorld(t, false, disksOf())
	chosen(t, u, 0) // Documents: nothing in it
	if s := seenIn(u.w.Content()); strings.Contains(s, T("Folders in it")) || !strings.Contains(s, "Documents") {
		t.Fatal(s)
	}
	u, _ = chooseWorld(t, false, disksOf())
	chosen(t, u, 1) // Films has Westerns
	if s := seenIn(u.w.Content()); !strings.Contains(s, T("Folders in it")) || !strings.Contains(s, T("All of them come to this computer")) {
		t.Fatal(s)
	}
}

// What was chosen stays when the window is closed and opened again, or something is told meanwhile: the page was made anew,
// and "Start syncing" then began with another folder than the one chosen.
func TestTheChoiceStaysWhileThePageIsOpen(t *testing.T) {
	u, _ := chooseWorld(t, false, disksOf())
	u.refresh()
	u.w.SetContent(u.choosePage(false))
	chosen(t, u, 1)
	u.hidden = true
	u.show()
	if s := linesIn(u.w.Content()); !strings.Contains(s, "Films") {
		t.Fatalf("the choice is gone: %s", s)
	}
}

// Two empty folders kept the same look as if nothing happened (the owner, 2026-12-24): the overview says it, and what to do.
func TestEmptyFoldersSayWhatToDo(t *testing.T) {
	a := test.NewApp()
	defer test.NewApp()
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	u := newUI(a, c)
	s := desktop.Settings{Folders: []desktop.Pair{{Local: "/home/ada/KeptBox", RemoteID: "r"}}}
	st := desktop.Status{State: desktop.Idle, Last: time.Now()}
	if w := describe(st, s, 0, 0); w.title != T("Sync is on. There are no files yet") || !strings.Contains(w.said, "/home/ada/KeptBox") {
		t.Fatalf("%+v", w)
	}
	if w := describe(desktop.Status{State: desktop.Idle}, s, 0, 0); w.title == T("Sync is on. There are no files yet") {
		t.Fatal("said before anything was looked at")
	}
	if w := describe(st, s, 3, 100); w.title != T("All kept") {
		t.Fatalf("%+v", w)
	}
	u.page = desktop.Idle
	u.buildStatus()
	u.showOverview(st, s)
	if u.status.open.Hidden {
		t.Fatal("no button to open the folder")
	}
	u.showOverview(desktop.Status{State: desktop.Syncing, Last: time.Now()}, s)
	if !u.status.open.Hidden {
		t.Fatal("the button stays")
	}
}

// painted is every paragraph the window really draws: what is wrapped in a type of ours is laid out, and never drawn.
func painted(o fyne.CanvasObject) string {
	all := ""
	for _, p := range shownIn[*para](o) {
		all += p.Text + "|"
	}
	return all
}

// What went wrong was laid out as an empty gap and never drawn, on every page (the owner, 2026-12-24: "it goes up for a
// moment and comes down again").
func TestWhatWentWrongIsDrawn(t *testing.T) {
	u, _ := chooseWorld(t, false, func(got func([]place, error)) { got(nil, errors.New("the wire is cut")) })
	if s := painted(u.w.Content()); !strings.Contains(s, "the wire is cut") {
		t.Fatalf("choosing: %s", s)
	}
	for name, page := range map[string]fyne.CanvasObject{"signing in": u.signInPage("that went wrong")} {
		u.w.SetContent(page)
		if s := painted(u.w.Content()); !strings.Contains(s, "that went wrong") {
			t.Fatalf("%s: %s", name, s)
		}
	}
}

// A folder of the server that is kept already is said to be so when it is chosen, not after "Start syncing".
func TestAFolderKeptAlreadyIsSaidAtOnce(t *testing.T) {
	u, _ := chooseWorld(t, true, disksOf())
	here := t.TempDir()
	if err := u.c.ChooseWithout(here, "docs", "My files / Documents", false, nil); err != nil {
		t.Fatal(err)
	}
	u.adding = true
	u.w.SetContent(u.choosePage(true))
	chosen(t, u, 0) // Documents
	page := u.w.Content()
	if s := painted(page); !strings.Contains(s, here) || !buttonIn(t, page, T("Start syncing"), 0).Disabled() {
		t.Fatalf("not said: %s", s)
	}
	if out := os.Getenv("KEPT_DESK_LOOK"); out != "" {
		u.w.Resize(fyne.NewSize(700, 700))
		u.w.Content().Refresh()
		u.w.Content().Refresh()
		f, _ := os.Create(filepath.Join(out, "6c-kept-already.png"))
		png.Encode(f, u.w.Canvas().Capture())
		f.Close()
	}
	chosen(t, u, 1) // Films
	if s := painted(u.w.Content()); strings.Contains(s, here) {
		t.Fatalf("said of another: %s", s)
	}
}
