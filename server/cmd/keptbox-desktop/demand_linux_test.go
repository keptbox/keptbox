package main

import (
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/keptbox/keptbox/server/internal/desktop"
)

// says reports whether a text in o, however deep, holds s.
func says(o fyne.CanvasObject, s string) bool {
	switch v := o.(type) {
	case *para:
		return v.Visible() && strings.Contains(v.Text, s)
	case *fyne.Container:
		for _, in := range v.Objects {
			if v.Visible() && says(in, s) {
				return true
			}
		}
	}
	return false
}

func TestDemandFolderExplainsRecovery(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	a.Settings().SetTheme(keptTheme{})
	u := &ui{copies: map[string]*copyBox{}, status: status{pairs: map[string]pairParts{}}}
	if !says(u.pairCard(desktop.Settings{}, desktop.Pair{Local: "/home/ada", OnDemand: true}), ".keptbox/trash") {
		t.Fatal("missing local trash instructions")
	}
}

func TestDemandWarnsBeforeEnabling(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	a.Settings().SetTheme(keptTheme{})
	u := &ui{copies: map[string]*copyBox{}, status: status{pairs: map[string]pairParts{}}}
	warning := T("While files are on demand, only your account can access this folder.")
	if !says(u.pairCard(desktop.Settings{}, desktop.Pair{Local: "/home/ada"}), warning) {
		t.Fatal("no warning for shared folders")
	}
	// And where a folder is chosen, before the first pass.
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	page := newUI(a, c).choosePage(true).(*fyne.Container)
	if !says(page.Objects[1].(*container.Scroll).Content, warning) {
		t.Fatal("no warning where a folder is added")
	}
}

func TestSafetyCopyControls(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := a.NewWindow("test")
	defer w.Close()
	removed := false
	row := (&ui{w: w}).copyRow(safetyWords, []string{".keptbox/trash/day/a", ".keptbox/trash/day/b"}, 2500000, func() { removed = true })
	w.SetContent(row)
	w.Show()
	var show, remove *widget.Button
	var summary bool
	for _, o := range append([]fyne.CanvasObject{row.Objects[0]}, row.Objects[1].(*fyne.Container).Objects...) {
		switch obj := o.(type) {
		case *widget.Label:
			summary = strings.Contains(obj.Text, "2 files, 2.5 MB only on this computer")
		case *widget.Button:
			switch obj.Text {
			case T("Show"):
				show = obj
			case T("Remove"):
				remove = obj
			}
		}
	}
	if !summary || show == nil || remove == nil {
		t.Fatal("missing local copies controls")
	}
	test.Tap(remove)
	if removed || w.Canvas().Overlays().Top() == nil {
		t.Fatal("no confirmation")
	}
}

func TestFreeExplainsVerification(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	text := freeExplanation().Text
	for _, s := range []string{"2 minutes", "16", "duplicate", "download"} {
		if !strings.Contains(strings.ToLower(text), s) {
			t.Error(s, text)
		}
	}
}

// Any kept folder can have copies of what went into the locked folder in the meantime: there is room for the question.
func TestLockedCopiesAreAskedAboutInAnyFolder(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	a.Settings().SetTheme(keptTheme{})
	w := a.NewWindow("test")
	defer w.Close()
	u := &ui{w: w, copies: map[string]*copyBox{}, status: status{pairs: map[string]pairParts{}}}
	u.pairCard(desktop.Settings{}, desktop.Pair{Local: "/home/ada"})
	if u.copies["/home/ada"] == nil {
		t.Fatal("no room for it")
	}
	row := u.copyRow(lockedWords, []string{".keptbox/trash/day/a"}, 2500000, func() {})
	if said, ok := row.Objects[0].(*widget.Label); !ok || !strings.Contains(said.Text, "1 file went into the locked folder. Its copy") || !strings.Contains(said.Text, "2.5 MB") {
		t.Fatal("not said how many")
	}
}
