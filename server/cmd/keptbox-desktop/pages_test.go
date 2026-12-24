package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// The tests read English, whatever the machine speaks.
func inEnglish(t *testing.T) {
	was := language
	language = "en"
	t.Cleanup(func() { language = was })
}

// A pass that only looks, every half a minute, does not flash "Syncing"; one with work, or a long one, shows.
func TestAPassThatFindsNothingIsNotShown(t *testing.T) {
	u := &ui{}
	now := time.Now()
	u.calm(desktop.Status{State: desktop.Idle, Last: now})
	look := desktop.Status{State: desktop.Syncing, Last: now, Done: 5, Total: 900}
	if got := u.calm(look); got.State != desktop.Idle {
		t.Fatal("flashed", got.State)
	}
	work := look
	work.Work = desktop.Work{Files: 1, Bytes: 10}
	if got := u.calm(work); got.State != desktop.Syncing {
		t.Fatal("work hidden")
	}
	u.busySince = now.Add(-4 * time.Second)
	if got := u.calm(look); got.State != desktop.Syncing {
		t.Fatal("a long pass hidden")
	}
	// The first pass of all, and the one after a pause, are what the person waits for.
	first := &ui{}
	if got := first.calm(desktop.Status{State: desktop.Syncing}); got.State != desktop.Syncing {
		t.Fatal("the first pass hidden")
	}
	u.calm(desktop.Status{State: desktop.Paused, Last: now})
	if got := u.calm(look); got.State != desktop.Syncing {
		t.Fatal("paused shown while it syncs")
	}
}

func TestTimesForPeople(t *testing.T) {
	inEnglish(t)
	now := time.Date(2026, 12, 22, 14, 30, 0, 0, time.Local)
	for ago, want := range map[time.Duration]string{0: "just now", 59 * time.Second: "just now", 5 * time.Minute: "5 min ago", 3 * time.Hour: "11:30",
		15 * time.Hour: "yesterday 23:30", 40 * time.Hour: "20.12.2026"} {
		if got := when(now.Add(-ago), now); got != want {
			t.Errorf("%v ago: %q, not %q", ago, got, want)
		}
	}
	for d, want := range map[time.Duration]string{0: "", 20 * time.Second: "less than a minute left", 7 * time.Minute: "about 7 min left", 5 * time.Hour: "about 5 h left", 72 * time.Hour: "about 3 days left"} {
		if got := howLong(d); got != want {
			t.Errorf("%v: %q, not %q", d, got, want)
		}
	}
}

func TestTheActivityIsFilteredByKindAndName(t *testing.T) {
	inEnglish(t)
	now := time.Date(2026, 12, 22, 14, 30, 0, 0, time.Local)
	ev := func(what, p, to string, ago time.Duration) desktop.Happened {
		return desktop.Happened{Event: desktop.Event{What: what, Path: p, To: to}, At: now.Add(-ago)}
	}
	all := []desktop.Happened{ev(desktop.Sent, "Photos/İstanbul.jpg", "", 0), ev(desktop.WentHere, "a.txt", "", time.Hour), ev(desktop.WentThere, "b.txt", "", 24*time.Hour), ev(desktop.Renamed, "c.txt", "Budget.xlsx", 72*time.Hour)}
	show := func(filter, find string) string {
		var out []string
		for _, r := range activityRows(all, filter, find, now) {
			if h, ok := r.(desktop.Happened); ok {
				out = append(out, h.Path)
			} else {
				out = append(out, "["+r.(string)+"]")
			}
		}
		return strings.Join(out, " ")
	}
	for _, c := range [][3]string{
		{"", "", "[Today] Photos/İstanbul.jpg a.txt [Yesterday] b.txt [19.12.2026] c.txt"},
		{"gone", "", "[Today] a.txt [Yesterday] b.txt"},
		{desktop.Sent, "", "[Today] Photos/İstanbul.jpg"},
		{"", " budget ", "[19.12.2026] c.txt"}, // by its new name too
		{desktop.Sent, "a.txt", ""},
	} {
		if got := show(c[0], c[1]); got != c[2] {
			t.Errorf("%q %q: %s", c[0], c[1], got)
		}
	}
}

func TestAReasonIsSaidWithoutItsCode(t *testing.T) {
	inEnglish(t)
	for in, want := range map[string]string{"412 stale: the item was changed by someone else": "the item was changed by someone else", "507 quota_exceeded: full": "full",
		"500 : oops": "oops", "Not enough disk space.": "Not enough disk space.", "404 files: were found": "were found", "2026 report: late": "2026 report: late"} {
		if got := reason(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

// The menu and the tray offer the pauses; paused, both offer to go on.
func TestPausingFromTheWindow(t *testing.T) {
	inEnglish(t)
	a := test.NewApp()
	defer test.NewApp()
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	u := newUI(a, c)
	u.over.Store(true) // the client's states are not drawn: they are shown by hand here, and the test's window has no thread of its own for both
	u.statusPage(desktop.Status{State: desktop.Idle, Last: time.Now()})
	m := u.pauseMenu()
	if len(m.Items) != 4 || m.Items[1].Label != "For 8 hours" {
		t.Fatalf("%d", len(m.Items))
	}
	m.Items[3].Action()
	if s := c.Settings(); !s.Paused || s.PausedUntil != 0 {
		t.Fatalf("%+v", s)
	}
	u.statusPage(desktop.Status{State: desktop.Paused, Last: time.Now()})
	if u.status.pause.Text != "Resume" || !u.status.sync.Hidden {
		t.Fatal(u.status.pause.Text)
	}
	test.Tap(u.status.pause)
	for end := time.Now().Add(5 * time.Second); c.Settings().Paused; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still paused")
		}
	}
	u.statusPage(desktop.Status{State: desktop.Idle, Last: time.Now()})
	if u.status.pause.Text != "Pause" || u.status.sync.Hidden {
		t.Fatal(u.status.pause.Text)
	}
}

// Many files: the window lists some, the count is of all.
func TestThousandsOfProblemsDoNotFillTheWindow(t *testing.T) {
	inEnglish(t)
	a := test.NewApp()
	defer test.NewApp()
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	u := newUI(a, c)
	st := desktop.Status{State: desktop.Trouble, Last: time.Now()}
	for i := range 3000 {
		st.Failures = append(st.Failures, desktop.Failure{Pair: desktop.Pair{Local: "/home/ada"}, Path: fmt.Sprint(i), Reason: "Disk full"})
	}
	u.statusPage(st)
	if n := len(u.status.problems.Objects); n != problemsShown || !strings.Contains(u.status.said.Text, "3000") {
		t.Fatal(n, u.status.said.Text)
	}
}

// While the program ends, its last pass still says how it went: nothing is drawn for it, for the window and the
// tray are gone (it crashed there, before the folders on demand were let go).
func TestNothingIsDrawnOnceItEnds(t *testing.T) {
	inEnglish(t)
	a := test.NewApp()
	defer test.NewApp()
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	u := newUI(a, c)
	was := u.page
	u.page = "as it was" // refresh would set it
	c.Pause(true)
	if u.page != was {
		t.Fatal("a change is not drawn while it runs")
	}
	u.page = "as it was"
	u.over.Store(true)
	c.Pause(false)
	if u.page != "as it was" {
		t.Fatal("drawn after the end")
	}
}

func TestTheKeysWork(t *testing.T) {
	test.NewApp().Settings().SetTheme(keptTheme{})
	defer test.NewApp()
	pressed, on := 0, false
	b := button("Go", "", "main", func() { pressed++ })
	b.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	b.TypedRune(' ')
	b.Disable()
	b.TypedRune(' ')
	test.Tap(b)
	s := newToggle(false, func(v bool) { on = v })
	s.TypedRune(' ')
	if pressed != 2 || !on || !s.On {
		t.Fatal(pressed, on)
	}
	s.Disable()
	test.Tap(s)
	if !s.On {
		t.Fatal("a switch out of use moved")
	}
}

func TestTextIsCutAndWrappedToItsRoom(t *testing.T) {
	test.NewApp().Settings().SetTheme(keptTheme{})
	defer test.NewApp()
	long := "A very long name of a file that does not fit.docx"
	cut := fit(long, 120, 14, fyne.TextStyle{})
	if !strings.HasSuffix(cut, "…") || fyne.MeasureText(cut, 14, fyne.TextStyle{}).Width > 121 {
		t.Fatal(cut)
	}
	if fit("short", 120, 14, fyne.TextStyle{}) != "short" {
		t.Fatal("cut without need")
	}
	in := "/home/ada/" + strings.Repeat("deep/", 40) + " and some words after it"
	lines := wrap(in, 200, 14)
	for _, l := range lines {
		if fyne.MeasureText(l, 14, fyne.TextStyle{}).Width > 200 {
			t.Error("too wide", l)
		}
	}
	if got := strings.ReplaceAll(strings.Join(lines, ""), " ", ""); got != strings.ReplaceAll(in, " ", "") {
		t.Fatal("letters lost", got)
	}
	if len(wrap("", 10, 14)) != 1 || len(wrap("W", 1, 14)) != 1 {
		t.Fatal("no line, or no end")
	}
}

// Through every page with the side menu, as a person goes: each builds, says what it should and takes a setting.
func TestGoingThroughThePages(t *testing.T) {
	inEnglish(t)
	a := test.NewApp()
	defer test.NewApp()
	file := filepath.Join(t.TempDir(), "desktop.json")
	os.WriteFile(file, []byte(`{"server":"https://box.example","token":"t","username":"ada","folders":[{"local":"/home/ada/KeptBox","remote_id":"n1","remote_path":"My files"}]}`), 0o600)
	c, err := desktop.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	u := newUI(a, c)
	if m := u.w.Content().MinSize(); m.Width > 760 || m.Height > 520 {
		t.Errorf("the window cannot be made small: %v", m)
	}
	for tab, want := range []string{tabOverview: "Sync now", tabActivity: "Both versions kept", tabFolders: "Add a folder", tabSettings: "Sign out"} {
		test.Tap(u.status.nav[tab])
		if u.tab != tab || !u.status.nav[tab].Chosen {
			t.Fatalf("not on page %d", tab)
		}
		if find(u.w.Content(), func(o fyne.CanvasObject) bool { b, ok := o.(*btn); return ok && b.Text == want }) == nil {
			t.Errorf("page %d has no %q", tab, want)
		}
		if m := u.w.Content().MinSize(); m.Width > 760 {
			t.Errorf("page %d is too wide: %v", tab, m)
		}
	}
	// On the settings: a limit, and dark.
	set := func(option string) {
		s := find(u.w.Content(), func(o fyne.CanvasObject) bool {
			s, ok := o.(*widget.Select)
			return ok && slices.Contains(s.Options, option)
		})
		if s == nil {
			t.Fatalf("nothing to choose %q in", option)
		}
		s.(*widget.Select).SetSelected(option)
	}
	set("2 MB/s")
	if s := c.Settings(); s.UpLimit != 2000 || s.DownLimit != 0 {
		t.Fatalf("%+v", s)
	}
	set("Dark")
	if a.Preferences().String("look") != "dark" || theme.Color(cPage) != hex(0x131314) {
		t.Fatal("not dark")
	}
	// What a file of the activity offers: gone ones only their folder.
	h := desktop.Happened{Event: desktop.Event{What: desktop.Sent, Path: "a.txt"}, Local: "/home/ada/KeptBox"}
	if n := len(u.fileMenu(h).Items); n < 2 {
		t.Errorf("%d entries", n)
	}
	h.What = desktop.WentHere
	if n := len(u.fileMenu(h).Items); n != 1 {
		t.Errorf("%d entries for a file that is gone", n)
	}
}

// find is the first object in o, however deep, that fits.
func find(o fyne.CanvasObject, fits func(fyne.CanvasObject) bool) fyne.CanvasObject {
	if fits(o) {
		return o
	}
	var in []fyne.CanvasObject
	switch v := o.(type) {
	case *fyne.Container:
		in = v.Objects
	case *container.Scroll:
		in = []fyne.CanvasObject{v.Content}
	case *tapRow:
		in = []fyne.CanvasObject{v.in}
	}
	for _, o := range in {
		if got := find(o, fits); got != nil {
			return got
		}
	}
	return nil
}

// A newer version is a card in the side menu: an AppImage is installed on a click and started again on the next; any
// other opens the release's page. Nothing happens by itself.
func TestANewVersionIsOffered(t *testing.T) {
	inEnglish(t)
	a := test.NewApp()
	defer test.NewApp()
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	u := newUI(a, c)
	u.ups = &desktop.Updates{Image: "/home/ada/KeptBox.AppImage"}
	labels := func() string {
		var all []string
		for _, o := range test.LaidOutObjects(u.newsCard()) {
			if b, is := o.(*btn); is {
				all = append(all, b.Text)
			}
		}
		return strings.Join(all, ",")
	}
	if got := labels(); got != "" {
		t.Fatal("offered with nothing new: ", got)
	}
	u.newVersion(&desktop.Update{Version: "9.1.0", Page: "https://example.org/9.1.0"})
	if got := labels(); got != "Download" {
		t.Fatal(got)
	}
	u.newVersion(&desktop.Update{Version: "9.2.0", Install: true})
	if got := labels(); got != "Install" || u.again != "" {
		t.Fatal(got, u.again)
	}
	u.news.going = true
	u.newVersion(&desktop.Update{Version: "9.3.0", Install: true}) // told while the other is on its way
	if got := labels(); got != "Installing…" || u.news.of.Version != "9.2.0" {
		t.Fatal(got, u.news.of.Version)
	}
	u.news.going, u.news.ready = false, true
	if got := labels(); got != "Start again" {
		t.Fatal(got)
	}
	u.startAgain()
	if u.again != "/home/ada/KeptBox.AppImage" {
		t.Fatal(u.again)
	}
}

func TestWhichKeptBoxItIs(t *testing.T) {
	for _, c := range [][3]string{{"0.9.0", "abc1234", "0.9.0 (abc1234)"}, {"0.9.0", "unknown", "0.9.0"}, {"abc1234", "abc1234", "abc1234"}, {"abc1234-dirty", "abc1234", "abc1234-dirty"}} {
		if got := built(c[0], c[1]); got != c[2] {
			t.Errorf("%v: %s", c, got)
		}
	}
}

// Each system has words of its own for a server that is not there: Windows says "actively refused". The person reads ours.
func TestAServerThatIsNotThere(t *testing.T) {
	want := T("The server cannot be reached. Check its address.")
	for _, err := range []error{
		&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("No connection could be made because the target machine actively refused it.")},
		&net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "getaddrinfow: No such host is known.", Name: "x"}},
		&net.DNSError{Err: "no such host", Name: "x"},
		&net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset by peer")},
		io.EOF,
	} {
		if got := said(&url.Error{Op: "Get", URL: "http://x", Err: err}); got != want {
			t.Errorf("%v: %q", err, got)
		}
	}
	if got := said(&url.Error{Op: "Get", URL: "http://x", Err: errors.New("tls: bad certificate")}); got == want {
		t.Error("a server that answers badly is not a server that is not there")
	}
}
