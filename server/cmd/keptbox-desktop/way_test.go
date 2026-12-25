package main

import (
	"runtime"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// linesSeen are the lines in o that can be seen: none of what is in something hidden, which linesIn has too.
func linesSeen(o fyne.CanvasObject) string {
	if !o.Visible() {
		return ""
	}
	var in []fyne.CanvasObject
	switch v := o.(type) {
	case *line:
		return v.Text + "|"
	case *fyne.Container:
		in = v.Objects
	case fyne.Widget:
		in = test.WidgetRenderer(v).Objects()
	}
	said := ""
	for _, o := range in {
		said += linesSeen(o)
	}
	return said
}

func TestAFolderIsAddedAsABackup(t *testing.T) {
	u, _ := chooseWorld(t, false, disksOf())
	page := u.w.Content()
	demand, inIt := T("Files on demand"), T("Folders in it")
	chosen(t, u, 1) // Films, with folders in it
	if s := linesSeen(page); !strings.Contains(s, T("How should this folder work?")) || !strings.Contains(s, T("Files to sync")) || !strings.Contains(s, inIt) || strings.Contains(s, demand) != (runtime.GOOS == "linux") {
		t.Fatal(s)
	}
	rowNamed(t, page, T("Back up only")).Tapped(nil)
	if s := linesSeen(page); strings.Contains(s, demand) || strings.Contains(s, inIt) || strings.Contains(s, T("Files to sync")) || !strings.Contains(s, T("Files to back up")) {
		t.Fatalf("a backup asks what only counts for the other way: %s", s)
	}
	// There and back again, and nothing of the first answer is left.
	rowNamed(t, page, T("Keep both the same")).Tapped(nil)
	if s := linesSeen(page); strings.Contains(s, demand) != (runtime.GOOS == "linux") || !strings.Contains(s, inIt) || !strings.Contains(s, T("Files to sync")) {
		t.Fatal(s)
	}
	buttonIn(t, page, T("Start syncing"), 0)
	rowNamed(t, page, T("Back up only")).Tapped(nil)
	buttonIn(t, page, T("Back up"), 0).Tapped(nil)
	if got := kept(u, 1); len(got) != 1 || got[0].Way != desktop.Up || got[0].OnDemand {
		t.Fatalf("%+v", got)
	}
}

func TestAFolderGoesBothWaysUnlessAsked(t *testing.T) {
	u, _ := chooseWorld(t, false, disksOf())
	buttonIn(t, u.w.Content(), T("Start syncing"), 0).Tapped(nil)
	if got := kept(u, 1); len(got) != 1 || got[0].Way != desktop.Both {
		t.Fatalf("%+v", got)
	}
}

func TestTheComputersOwnFoldersAreOnlyBackedUpUnlessAsked(t *testing.T) {
	for way, tap := range map[string]string{desktop.Up: "", desktop.Both: T("Keep both the same")} {
		u, _, _ := ownWorld(t)
		page := u.w.Content()
		if tap != "" {
			rowNamed(t, page, tap).Tapped(nil)
		}
		buttonIn(t, page, T("Back up"), 0).Tapped(nil)
		got := kept(u, 2)
		if len(got) != 2 || got[0].Way != way || got[1].Way != way {
			t.Fatalf("%s: %+v", way, got)
		}
	}
}

func TestTheWayOfAKeptFolderIsChanged(t *testing.T) {
	u, _ := chooseWorld(t, false, disksOf())
	u.over.Store(true) // the client's states are not drawn: the pages are made by hand here, and the test's window has no thread of its own for both
	start := buttonIn(t, u.w.Content(), T("Start syncing"), 0)
	start.Tapped(nil)
	until(t, "kept", func() bool { return len(u.c.Settings().Folders) == 1 && !start.Disabled() })
	u.refresh()
	card := func() string { return linesSeen(u.foldersPage(u.c.Settings())) }
	if s := card(); !strings.Contains(s, T("How it works")+"|"+T("Keep both the same")) || !strings.Contains(s, T("Folders to sync")) {
		t.Fatal(s)
	}
	change := func(to string) {
		t.Helper()
		page := u.foldersPage(u.c.Settings())
		u.w.SetContent(page)
		buttonIn(t, page, T("Change…"), 0).Tapped(nil)
		asked := u.w.Canvas().Overlays().Top()
		if asked == nil {
			t.Fatal("not asked")
		}
		rowNamed(t, asked, to).Tapped(nil)
		for _, b := range shownIn[*widget.Button](asked) {
			if b.Text == T("Save") {
				b.OnTapped()
			}
		}
	}
	change(T("Back up only"))
	until(t, "only backed up", func() bool { return u.c.Settings().Folders[0].Way == desktop.Up })
	if s := card(); !strings.Contains(s, T("How it works")+"|"+T("Back up only")) || strings.Contains(s, T("Folders to sync")) || strings.Contains(s, T("Files on demand")) || !strings.Contains(s, T("Files to back up")) {
		t.Fatal(s)
	}
	change(T("Keep both the same"))
	until(t, "both ways again", func() bool { return u.c.Settings().Folders[0].Way == desktop.Both })
}
