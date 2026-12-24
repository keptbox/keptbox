package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

type fakeTray struct {
	made  int
	lines []trayItem
}

func (f *fakeTray) Make(lines []trayItem, _ func(i, sub int)) {
	f.made++
	f.lines = slices.Clone(lines)
}
func (f *fakeTray) Name(i int, text string) { f.lines[i].text = text }

func (f *fakeTray) says() string {
	var out []string
	for _, l := range f.lines {
		out = append(out, l.text)
	}
	return strings.Join(out, "\n")
}

// The owner, 2026-12-23: the icon's menu says how the sync goes, as OneDrive's does, and KeptBox can be quit from it.
func TestTheTrayMenuSaysHowItGoes(t *testing.T) {
	inEnglish(t)
	now := time.Now()
	limit := int64(500e9)
	st := desktop.Status{State: desktop.Idle, Last: now.Add(-5 * time.Minute), Storage: &desktop.Storage{Used: 120e9, Limit: &limit}}
	for i, name := range []string{"a/one.jpg", "two.pdf", "three.txt", "four.txt"} {
		st.Recent = append(st.Recent, desktop.Happened{Event: desktop.Event{What: map[bool]string{true: desktop.Sent, false: desktop.Brought}[i%2 == 0], Path: name}, Local: "/home/ada/KeptBox", At: now})
	}
	s := desktop.Settings{Server: "https://kept.example", Folders: []desktop.Pair{{RemoteID: "r", Local: "/home/ada/KeptBox"}}}
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	a := test.NewApp()
	defer test.NewApp()
	u := newUI(a, c)
	texts := func(st desktop.Status, s desktop.Settings) (all []string) {
		for _, l := range u.trayItems(st, s, now) {
			all = append(all, l.text)
		}
		return
	}
	want := []string{"✓  Up to date", "Last checked: 5 min ago", "120 GB of 500 GB used", "", "↑  one.jpg", "↓  two.pdf", "↑  three.txt", "",
		"Open KeptBox", "Open KeptBox", "Open on the web", "", "Sync now", "Pause", "Settings", "", "Quit KeptBox"}
	want[9] = "Open the folder “KeptBox”"
	if got := texts(st, s); !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	st.State, st.Work, st.Speed = desktop.Syncing, desktop.Work{Files: 340, FilesDone: 12, Bytes: 4e9, BytesDone: 1e9}, 8e6
	if got := texts(st, s); got[0] != "↻  Syncing…" || !strings.HasPrefix(got[1], "12 of 340 files") || !strings.Contains(got[1], "MB/s") {
		t.Fatalf("%q", got[:2])
	}
	s.Paused = true
	st.State = desktop.Paused
	if got := texts(st, s); !slices.Contains(got, "Resume") || slices.Contains(got, "Pause") {
		t.Fatalf("%q", got)
	}
	// Signed out: nothing to sync, and it can still be opened and quit.
	if got := texts(desktop.Status{State: desktop.SignedOut}, desktop.Settings{}); !slices.Equal(got, []string{"!  Not signed in", "", "Open KeptBox", "", "Quit KeptBox"}) {
		t.Fatalf("%q", got)
	}
}

// An open menu stays open while the numbers in it change: only its words are put in, it is not made again.
func TestTheTrayMenuIsNotMadeAgainForNumbers(t *testing.T) {
	inEnglish(t)
	a := test.NewApp()
	defer test.NewApp()
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	u := newUI(a, c)
	f := &fakeTray{}
	u.trayHost = f
	st := desktop.Status{State: desktop.Syncing, Last: time.Now(), Work: desktop.Work{Files: 9, FilesDone: 1, Bytes: 9, BytesDone: 1}}
	u.trayMenu(st)
	st.Work.FilesDone = 2
	u.trayMenu(st)
	if f.made != 1 || !strings.Contains(f.says(), "2 of 9 files") {
		t.Fatal(f.made, f.says())
	}
	st.State, st.Storage = desktop.Idle, &desktop.Storage{Used: 5}
	u.trayMenu(st)
	if f.made != 2 || !strings.Contains(f.says(), "Up to date") {
		t.Fatal(f.made, f.says())
	}
	n := len(f.lines) - 1
	if f.lines[n].text != "Quit KeptBox" || f.lines[n].do == nil {
		t.Fatal(f.says())
	}
}
