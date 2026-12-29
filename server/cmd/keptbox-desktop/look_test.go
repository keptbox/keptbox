package main

import (
	"encoding/xml"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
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
		a.Settings().SetTheme(keptTheme{look: map[fyne.ThemeVariant]string{theme.VariantLight: "light", theme.VariantDark: "dark"}[variant]})
		u.w.Resize(fyne.NewSize(940, 660))
		disks := func(got func([]place, error)) {
			free := int64(1_800_000_000_000)
			got(placesOf("root", 212_000_000_000, []desktop.Disk{{NodeID: "big", Name: "Films", Online: true, Write: true, Free: free},
				{NodeID: "eve", Name: "Family", Online: true, Write: true, Free: free, Owner: "eve"}, {NodeID: "old", Name: "Old archive", Write: true}}), nil)
		}
		shot := func(name string) {
			if out == "" {
				return
			}
			u.w.Content().Refresh() // as the window's next frames do: text learns its height from its width
			u.w.Content().Refresh()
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
		u.w.SetContent(u.codePage("https://box.example", "ada", "secret")) // two-step sign-in (K1813)
		shot("1b-code")
		u.page, u.built = desktop.Choosing, false
		u.places = func(got func([]place, error)) { got(placesOf("root", 0, nil), nil) }
		u.w.SetContent(u.choosePage(false))
		shot("2-choose")
		u.places = disks
		u.w.SetContent(u.choosePage(false))
		shot("2b-choose-a-disk")
		u.w.SetContent(u.choosePage(false))
		rowNamed(t, u.w.Content(), T("Back up into the vault")).Tapped(nil)
		shot("2c-choose-the-vault")
		// Signed in with two pairs (K1806).
		two := filepath.Join(dir, "two.json")
		os.WriteFile(two, []byte(`{"server":"https://box.example","token":"t","username":"ada","files":{"n2":{"mode":"only","kinds":["music"],"exts":["flac"],"no_hidden":true}},"folders":[`+
			`{"local":"/home/ada/KeptBox","remote_id":"n1","remote_path":"My files / ada-laptop","on_demand":true},`+
			`{"local":"/home/ada/Documents/Thesis","remote_id":"n2","remote_path":"My files / Thesis"},`+
			`{"local":"/home/ada/Pictures","remote_id":"n3","remote_path":"My files / ada-laptop backup / Pictures","way":"up"},`+
			`{"local":"/home/ada/Papers","remote_id":"vault-0011223344556677","remote_path":"Backups/ada-laptop/Papers","way":"vault"}],"left_out":{"n2":[{"id":"a","path":"Old/Drafts"},{"id":"b","path":"Films"}]}}`), 0o600)
		c2, err := desktop.Open(two)
		if err != nil {
			t.Fatal(err)
		}
		u = newUI(a, c2)
		a.Settings().SetTheme(keptTheme{look: map[fyne.ThemeVariant]string{theme.VariantLight: "light", theme.VariantDark: "dark"}[variant]})
		u.w.Resize(fyne.NewSize(940, 660))
		u.refresh()
		shot("3-up-to-date")
		u.showOverview(desktop.Status{State: desktop.Idle, Last: time.Now()}, desktop.Settings{Folders: []desktop.Pair{{Local: "/home/ada/KeptBox", RemoteID: "r"}}})
		shot("3-nothing-yet")
		u.refresh()
		u.statusPage(desktop.Status{State: desktop.Syncing, Doing: "/home/ada/KeptBox", Done: 1200, Total: 13000})
		shot("3b-checking")
		u.statusPage(desktop.Status{State: desktop.Syncing, Doing: "/home/ada/KeptBox", Done: 300, Total: 13000, Speed: 8_400_000,
			Work:  desktop.Work{Files: 340, FilesDone: 11, Bytes: 4_000_000_000, BytesDone: 1_240_000_000},
			Going: []desktop.Transfer{{Local: "/home/ada/KeptBox", Path: "Holiday/2026/The whole way up the mountain.mp4", Up: true, Done: 812_000_000, Size: 2_900_000_000}, {Local: "/home/ada/KeptBox", Path: "Invoices.pdf", Done: 1_000_000, Size: 4_100_000}}})
		shot("3b-syncing")
		at := time.Now().Add(-8 * time.Minute)
		u.statusPage(desktop.Status{State: desktop.Idle, Last: at, Report: desktop.Report{Uploaded: 2, Downloaded: 1, Conflicts: 1}, Recent: []desktop.Happened{
			{Event: desktop.Event{What: desktop.Conflicted, Path: "Thesis/chapter 2.docx", To: "Thesis/chapter 2 (conflict, ada-laptop, 2026-12-01 14.05).docx"}, Local: "/home/ada/Documents", At: at},
			{Event: desktop.Event{What: desktop.Sent, Path: "notes.md"}, Local: "/home/ada/KeptBox", At: at},
			{Event: desktop.Event{What: desktop.Brought, Path: "Photos/beach.jpg"}, Local: "/home/ada/KeptBox", At: at},
			{Event: desktop.Event{What: desktop.Renamed, Path: "draft.txt", To: "final.txt"}, Local: "/home/ada/KeptBox", At: at},
			{Event: desktop.Event{What: desktop.WentThere, Path: "old.txt"}, Local: "/home/ada/KeptBox", At: at},
		}})
		shot("3c-recently")
		u.tab, u.built = tabActivity, false
		u.statusPage(desktop.Status{State: desktop.Idle, Last: at})
		shot("3c-activity-none")
		var many []desktop.Happened
		for i, what := range []string{desktop.Sent, desktop.Brought, desktop.Conflicted, desktop.Renamed, desktop.WentThere, desktop.WentHere, desktop.Sent, desktop.Sent, desktop.Brought, desktop.Sent, desktop.Sent, desktop.Sent} {
			names := []string{"Budget.xlsx", "Photos/beach.jpg", "Thesis/chapter 2.docx", "draft.txt", "old.zip", "Music/song.mp3", "talk.pptx", "film.mkv", "Contract.pdf", "main.go", "book.epub", "keys.kdbx"}
			many = append(many, desktop.Happened{Event: desktop.Event{What: what, Path: names[i], To: "Thesis/chapter 2 (conflict, ada-laptop).docx"}, Local: "/home/ada/KeptBox", At: at.Add(-time.Duration(i*i) * time.Hour)})
		}
		u.statusPage(desktop.Status{State: desktop.Idle, Last: at, Recent: many})
		shot("3c-activity")
		u.tab, u.built = tabFolders, false
		u.statusPage(desktop.Status{State: desktop.Idle})
		shot("3d-folders")
		u.tab, u.built = tabSettings, false
		u.statusPage(desktop.Status{State: desktop.Idle})
		shot("3e-settings")
		u.ups, u.built = &desktop.Updates{}, false // a release, which looks for newer ones
		u.statusPage(desktop.Status{State: desktop.Idle})
		if u.lookSaid == nil || u.lookSaid.Text != T("Looking…") {
			t.Fatal("the settings do not say what the last look found")
		}
		shot("3e-settings-release")
		u.ups = nil
		u.tab, u.built = tabOverview, false
		c2.PauseFor(2 * time.Hour)
		u.statusPage(desktop.Status{State: desktop.Paused, Last: at})
		shot("3f-paused")
		c2.Pause(false)
		u.statusPage(desktop.Status{State: desktop.Paused, Resting: true, Last: at})
		if u.status.pause.Text != T("Resume") {
			t.Fatal("resting on battery, it cannot be told to go on")
		}
		shot("3g-on-battery")
		c2.Pause(false)
		u.statusPage(desktop.Status{State: desktop.NeedsYou, Err: "many gone",
			Folders: []desktop.FolderStatus{{Pair: c2.Settings().Folders[0], ManyGone: true, Review: &desktop.DeletionReview{Here: 75, There: 0}}}})
		shot("4-needs-you")
		u.statusPage(desktop.Status{State: desktop.Trouble, Err: "the server cannot be reached.", Folders: []desktop.FolderStatus{
			{Pair: c2.Settings().Folders[1], Err: "the server cannot be reached"}}})
		shot("5-trouble")
		u.statusPage(desktop.Status{State: desktop.Trouble, Err: desktop.ErrVaultRemoved.Error(), Folders: []desktop.FolderStatus{
			{Pair: c2.Settings().Folders[3], Err: desktop.ErrVaultRemoved.Error()}}})
		shot("5c-vault-password")
		buttonIn(t, u.w.Content(), T("Enter password…"), 0).Tapped(nil)
		shot("5d-vault-password-asked")
		u.w.Canvas().Overlays().Top().Hide()
		quota := int64(30_000_000_000)
		failed := desktop.Status{State: desktop.Trouble, Storage: &desktop.Storage{Used: 25_000_000_000, Limit: &quota}, Last: at}
		for i := range 7 {
			failed.Failures = append(failed.Failures, desktop.Failure{Pair: c2.Settings().Folders[0], Path: fmt.Sprintf("Reports/Project %d/household expenses.xlsx", i+1), Reason: "Not enough disk space. This download must leave at least 1 GB and 5% of the disk free."})
		}
		u.statusPage(failed)
		shot("5b-files")
		u.adding, u.built = true, false
		u.places = disks
		u.w.SetContent(u.choosePage(true))
		u.own = func() []desktop.OwnFolder {
			return []desktop.OwnFolder{{Kind: "Desktop", Local: "/home/ada/Desktop"}, {Kind: "Documents", Local: "/home/ada/OneDrive/Documents", By: "OneDrive"}, {Kind: "Pictures", Local: "/home/ada/Pictures"}}
		}
		u.w.SetContent(u.ownPage(func() {}))
		shot("7-own-folders")
		u.w.SetContent(u.foldersPage(c2.Settings()))
		shot("7b-folders")
		u.w.SetContent(u.choosePage(true))
		shot("6-add-a-folder")
		u.w.SetContent(ground(cPage, "", 0))
		u.chooseFiles(filesTitle(desktop.Both), desktop.Choice{}, nil)
		shot("8a-all-files")
		u.w.Canvas().Overlays().Top().Hide()
		u.w.SetContent(ground(cPage, "", 0))
		u.chooseFiles(filesTitle(desktop.Both), desktop.Choice{Mode: desktop.Only, Kinds: []string{desktop.Music}, Exts: []string{"flac", "zip"}, NoHidden: true}, nil)
		shot("8b-some-files")
		u.w.Canvas().Overlays().Top().Hide()
		u.w.SetContent(ground(cPage, "", 0))
		u.changeWay(desktop.Pair{RemoteID: "n3", Way: desktop.Up})
		shot("8c-which-way")
		u.w.Canvas().Overlays().Top().Hide()
		in := map[string][]named{"": {{"d", "Documents"}, {"f", "Films"}, {"m", "Music"}, {"p", "Photos"}}, "p": {{"p5", "2025"}, {"p6", "2026"}}, "p6": {{"h", "The long holiday in the mountains, all of its days one by one"}}, "h": {}}
		tr := newTree(map[string]string{"f": "Films", "p5": "Photos/2025"})
		content, begin, again := foldersToChoose(tr, func(b *branch, got func([]named)) { got(in[b.id]) }, newTrouble("").box)
		u.w.SetContent(ground(cPage, "", 0))
		d := dialog.NewCustomConfirm(T("Folders on this computer"), T("Save"), T("Cancel"), content, nil, u.w)
		d.Resize(fyne.NewSize(520, 540))
		begin()
		d.Show()
		shot("7a-choose-folders")
		for _, name := range []string{"p", "p6", "h"} {
			for _, b := range tr.rows() {
				if b.id == name {
					b.open = true
					tr.fill(b, in[name])
				}
			}
		}
		again()
		shot("7b-choose-folders-open")
		d.Hide()
	}
}

// Every text the window says has its Turkish (K1808).
func TestEveryTextHasItsTurkish(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var src []byte
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src = append(src, b...)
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
	folder := desktop.Pair{RemoteID: "a"}
	ask := desktop.Status{State: desktop.NeedsYou, Last: quiet.Last, Folders: []desktop.FolderStatus{{Pair: folder, ManyGone: true, Err: "asks"}}}
	want := fyne.NewNotification(T("KeptBox needs you"), T("Many files are gone from one side at once. Open KeptBox to say whether you deleted them."))
	test.AssertNotificationSent(t, want, func() { u.notify(ask) })
	test.AssertNotificationSent(t, nil, func() { u.notify(ask) }) // still asking: told once
	test.AssertNotificationSent(t, nil, func() {
		u.notify(desktop.Status{State: desktop.Idle, Last: quiet.Last, Folders: []desktop.FolderStatus{{Pair: folder}}})
	})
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
	if len(u.status.problems.Objects) != 7 || trayBadge(st) != desktop.Trouble || u.status.title.Text == T("All kept") || u.status.storage.Text != storageText(st.Storage) {
		t.Fatal(len(u.status.problems.Objects), u.status.title.Text, u.status.storage.Text)
	}
	st.State = desktop.Syncing
	if trayBadge(st) != desktop.Trouble {
		t.Fatal("warning disappeared during retry")
	}
	st.State = desktop.Idle
	st.Failures = nil
	u.statusPage(st)
	if len(u.status.problems.Objects) != 0 || trayBadge(st) != desktop.Idle {
		t.Fatal("warning still there")
	}
}

// A question stays one question while passes come and go: each one says "Syncing" first and then asks again, and the
// person was told every time (the owner, 2026-12-24: "two notifications").
func TestAQuestionIsToldOnceHoweverManyPassesGoBy(t *testing.T) {
	a := test.NewApp()
	defer test.NewApp()
	u := &ui{a: a}
	want := fyne.NewNotification(T("KeptBox needs you"), T("Many files are gone from one side at once. Open KeptBox to say whether you deleted them."))
	asks := func(id string) desktop.FolderStatus {
		return desktop.FolderStatus{Pair: desktop.Pair{RemoteID: id}, Err: "asks", ManyGone: true}
	}
	at := func(state desktop.State, f ...desktop.FolderStatus) func() {
		return func() { u.notify(desktop.Status{State: state, Folders: f}) }
	}
	test.AssertNotificationSent(t, want, at(desktop.NeedsYou, asks("a")))
	for range 3 {
		test.AssertNotificationSent(t, nil, at(desktop.Syncing, asks("a")))
		test.AssertNotificationSent(t, nil, at(desktop.NeedsYou, asks("a")))
	}
	test.AssertNotificationSent(t, nil, at(desktop.Paused, asks("a")))
	test.AssertNotificationSent(t, nil, at(desktop.Idle, asks("a")))
	test.AssertNotificationSent(t, nil, at(desktop.NeedsYou, asks("a")))
	// The server was away for a pass: it is still the same question after it.
	test.AssertNotificationSent(t, nil, at(desktop.Trouble, desktop.FolderStatus{Pair: desktop.Pair{RemoteID: "a"}, Err: "away"}))
	test.AssertNotificationSent(t, nil, at(desktop.NeedsYou, asks("a")))
	// Another folder's is another one, and so is a later one of the same folder.
	test.AssertNotificationSent(t, want, at(desktop.NeedsYou, asks("a"), asks("b")))
	test.AssertNotificationSent(t, nil, at(desktop.Idle, desktop.FolderStatus{Pair: desktop.Pair{RemoteID: "a"}}, desktop.FolderStatus{Pair: desktop.Pair{RemoteID: "b"}}))
	test.AssertNotificationSent(t, want, at(desktop.NeedsYou, asks("a")))
}

// A folder renamed or deleted shows as a folder, not as a file of no known kind.
func TestAFolderInTheActivityLooksLikeOne(t *testing.T) {
	test.NewApp()
	r := (&ui{}).newHappened()
	for _, what := range []string{desktop.Renamed, desktop.WentHere, desktop.WentThere} {
		r.set(desktop.Happened{Event: desktop.Event{What: what, Path: "Trip", To: "Albums/Trip", Dir: true}})
		if r.pic.kind != "folder" {
			t.Errorf("%s: %s", what, r.pic.kind)
		}
		r.set(desktop.Happened{Event: desktop.Event{What: what, Path: "Trip", To: "Albums/Trip"}})
		if r.pic.kind == "folder" {
			t.Errorf("%s: a file as a folder", what)
		}
	}
}
