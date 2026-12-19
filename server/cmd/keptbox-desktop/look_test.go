package main

import (
	"encoding/xml"
	"fmt"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// The window's pages drawn without a screen, light and dark, into KEPT_DESK_LOOK when it is set: to look
// at them. Without it they are still drawn, which checks that each page builds.
func TestThePagesDraw(t *testing.T) {
	out := os.Getenv("KEPT_DESK_LOOK")
	a := test.NewApp()
	defer test.NewApp()
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		dir := t.TempDir()
		settings := filepath.Join(dir, "desktop.json")
		c, err := desktop.Open(settings)
		if err != nil {
			t.Fatal(err)
		}
		a.Settings().SetTheme(test.NewTheme())
		u := newUI(a, c)
		a.Settings().SetTheme(fixed{keptTheme{}, variant})
		u.w.Resize(fyne.NewSize(460, 640))
		shot := func(name string) {
			if out == "" {
				return
			}
			img := u.w.Canvas().Capture()
			f, err := os.Create(filepath.Join(out, name+"-"+map[fyne.ThemeVariant]string{theme.VariantLight: "light", theme.VariantDark: "dark"}[variant]+".png"))
			if err != nil {
				t.Fatal(err)
			}
			png.Encode(f, img)
			f.Close()
		}
		u.refresh()
		shot("1-sign-in")
		u.w.SetContent(u.frame(u.codePage("https://box.example", "ada", "secret"))) // two-step sign-in (K1813)
		shot("1b-code")
		u.page, u.built = desktop.Choosing, false
		u.w.SetContent(u.frame(u.choosePage(false)))
		shot("2-choose")
		// Signed in with two pairs (K1806).
		two := filepath.Join(dir, "two.json")
		os.WriteFile(two, []byte(`{"server":"https://box.example","token":"t","username":"ada","folders":[`+
			`{"local":"/home/ada/KeptBox","remote_id":"n1","remote_path":"My files / ada-laptop","on_demand":true},`+
			`{"local":"/home/ada/Documents/Thesis","remote_id":"n2","remote_path":"My files / Thesis"}]}`), 0o600)
		c2, err := desktop.Open(two)
		if err != nil {
			t.Fatal(err)
		}
		u = newUI(a, c2)
		a.Settings().SetTheme(fixed{keptTheme{}, variant})
		u.w.Resize(fyne.NewSize(460, 640))
		u.refresh()
		shot("3-up-to-date")
		u.statusPage(desktop.Status{State: desktop.Syncing, Doing: "/home/ada/KeptBox", Done: 1200, Total: 13000})
		shot("3b-syncing")
		at := time.Date(2026, 12, 1, 14, 5, 0, 0, time.Local)
		u.statusPage(desktop.Status{State: desktop.Idle, Last: at, Report: desktop.Report{Uploaded: 2, Downloaded: 1, Conflicts: 1}, Recent: []desktop.Happened{
			{Event: desktop.Event{What: desktop.Conflicted, Path: "Thesis/chapter 2.docx", To: "Thesis/chapter 2 (conflict, ada-laptop, 2026-12-01 14.05).docx"}, Local: "/home/ada/Documents", At: at},
			{Event: desktop.Event{What: desktop.Sent, Path: "notes.md"}, Local: "/home/ada/KeptBox", At: at},
			{Event: desktop.Event{What: desktop.Brought, Path: "Photos/beach.jpg"}, Local: "/home/ada/KeptBox", At: at},
			{Event: desktop.Event{What: desktop.Renamed, Path: "draft.txt", To: "final.txt"}, Local: "/home/ada/KeptBox", At: at},
			{Event: desktop.Event{What: desktop.WentThere, Path: "old.txt"}, Local: "/home/ada/KeptBox", At: at},
		}})
		shot("3c-recently")
		u.tab, u.built = 1, false
		u.statusPage(desktop.Status{State: desktop.Idle})
		shot("3d-folders")
		u.tab, u.built = 2, false
		u.statusPage(desktop.Status{State: desktop.Idle})
		shot("3e-settings")
		u.tab, u.built = 0, false
		u.statusPage(desktop.Status{State: desktop.NeedsYou, Err: "many gone",
			Folders: []desktop.FolderStatus{{Pair: c2.Settings().Folders[0], ManyGone: true, Review: &desktop.DeletionReview{Here: 75, There: 0}}}})
		shot("4-needs-you")
		u.statusPage(desktop.Status{State: desktop.Trouble, Err: "the server cannot be reached.", Folders: []desktop.FolderStatus{
			{Pair: c2.Settings().Folders[1], Err: "the server cannot be reached"}}})
		shot("5-trouble")
		quota := int64(30_000_000_000)
		failed := desktop.Status{State: desktop.Trouble, Storage: &desktop.Storage{Used: 25_000_000_000, Limit: &quota}, Last: at}
		for i := range 7 {
			failed.Failures = append(failed.Failures, desktop.Failure{Pair: c2.Settings().Folders[0], Path: fmt.Sprintf("Reports/Project %d/household expenses.xlsx", i+1), Reason: "Not enough disk space. This download must leave at least 1 GB and 5% of the disk free."})
		}
		u.statusPage(failed)
		shot("5b-files")
		u.adding, u.built = true, false
		u.w.SetContent(u.frame(u.choosePage(true)))
		shot("6-add-a-folder")
	}
}

// fixed is a theme held to one variant, for drawing both.
type fixed struct {
	keptTheme
	v fyne.ThemeVariant
}

func (f fixed) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	return f.keptTheme.Color(n, f.v)
}

// Every text the window says has its Turkish (K1808).
func TestEveryTextHasItsTurkish(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`T\("((?:[^"\\]|\\.)*)"\)`).FindAllStringSubmatch(string(src), -1) {
		key, err := strconv.Unquote(`"` + m[1] + `"`)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := catalogs["tr"][key]; !ok {
			t.Errorf("no Turkish for %q", key)
		}
	}
}

// It tells of a conflict once, and of many gone once, outside the window.
func TestItTellsWhatNeedsThePerson(t *testing.T) {
	a := test.NewApp()
	defer test.NewApp()
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	u := newUI(a, c)
	at := time.Now()
	one := desktop.Status{State: desktop.Idle, Last: at, Report: desktop.Report{Conflicts: 1}, Recent: []desktop.Happened{
		{Event: desktop.Event{What: desktop.Sent, Path: "a.txt"}, At: at},
		{Event: desktop.Event{What: desktop.Conflicted, Path: "Box/report.docx", To: "Box/report (conflict, laptop, 2026-12-01 14.05).docx"}, At: at}}}
	test.AssertNotificationSent(t, fyne.NewNotification(T("Both versions kept"),
		fmt.Sprintf(T("%s was changed here and on the server. Both are kept: yours as “%s”."), "report.docx", "report (conflict, laptop, 2026-12-01 14.05).docx")),
		func() { u.notify(one) })
	test.AssertNotificationSent(t, nil, func() { u.notify(one) }) // told once
	many := one
	many.Last, many.Report.Conflicts = at.Add(time.Second), 3
	test.AssertNotificationSent(t, fyne.NewNotification(T("Both versions kept"),
		fmt.Sprintf(T("%d files were changed here and on the server. Both versions of each are kept."), 3)), func() { u.notify(many) })
	quiet := many
	quiet.Last, quiet.Report.Conflicts = at.Add(2*time.Second), 0
	test.AssertNotificationSent(t, nil, func() { u.notify(quiet) })
	ask := desktop.Status{State: desktop.NeedsYou, Last: quiet.Last}
	want := fyne.NewNotification(T("KeptBox needs you"), T("Many files are gone from one side at once. Open KeptBox to say whether you deleted them."))
	test.AssertNotificationSent(t, want, func() { u.notify(ask) })
	test.AssertNotificationSent(t, nil, func() { u.notify(ask) }) // still asking: told once
	test.AssertNotificationSent(t, nil, func() { u.notify(desktop.Status{State: desktop.Idle, Last: quiet.Last}) })
	test.AssertNotificationSent(t, want, func() { u.notify(ask) }) // asking again
}

// The tray's icons, one a state (K1819), into KEPT_DESK_LOOK when it is set; each one valid SVG.
func TestTheTrayIconsDraw(t *testing.T) {
	for _, st := range []desktop.State{desktop.Idle, desktop.Syncing, desktop.Trouble, desktop.Paused, desktop.Choosing} {
		r := trayIcon(st)
		if err := xml.Unmarshal(r.Content(), new(struct{})); err != nil {
			t.Fatalf("%s: %v", st, err)
		}
		if st != desktop.Choosing && r == icon {
			t.Fatalf("%s has no badge", st)
		}
		if out := os.Getenv("KEPT_DESK_LOOK"); out != "" {
			os.WriteFile(filepath.Join(out, "tray-"+string(st)+".svg"), r.Content(), 0o644)
		}
	}
}

func TestSizesForPeople(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 999: "999 B", 1500: "1.5 kB", 2_400_000: "2.4 MB", 13_200_000_000: "13.2 GB"} {
		if got := howBig(n); got != want && language != "tr" {
			t.Errorf("%d: %s", n, got)
		}
	}
}

func TestWarningAndRetryForEveryFile(t *testing.T) {
	a := test.NewApp()
	defer test.NewApp()
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	u := newUI(a, c)
	quota := int64(1000)
	st := desktop.Status{State: desktop.Idle, Storage: &desktop.Storage{Used: 123, Limit: &quota}}
	for i := range 7 {
		st.Failures = append(st.Failures, desktop.Failure{Pair: desktop.Pair{Local: "/home/ada"}, Path: fmt.Sprint(i), Reason: "Disk full"})
	}
	u.statusPage(st)
	if len(problems.Objects) != 7 || trayBadge(st) != desktop.Trouble || stateTitle.Text == T("All kept") || storageLine.Text != storageText(st.Storage) {
		t.Fatal(len(problems.Objects), stateTitle.Text, storageLine.Text)
	}
	st.State = desktop.Syncing
	if trayBadge(st) != desktop.Trouble {
		t.Fatal("warning disappeared during retry")
	}
	st.State = desktop.Idle
	st.Failures = nil
	u.statusPage(st)
	if len(problems.Objects) != 0 || trayBadge(st) != desktop.Idle {
		t.Fatal("warning still there")
	}
}
