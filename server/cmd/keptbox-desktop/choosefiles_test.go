package main

import (
	"fmt"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// filesAsked is the question as it is on the screen: its rows by name, its field and its switch.
type filesAsked struct {
	q    *filesQuestion
	last bool // what it said last of whether there is something to save
}

func askFiles(t *testing.T, c desktop.Choice) *filesAsked {
	t.Helper()
	test.NewApp()
	t.Cleanup(func() { test.NewApp() })
	a := &filesAsked{}
	a.q = newFilesQuestion(c, func(can bool) { a.last = can })
	w := test.NewWindow(a.q.content)
	t.Cleanup(w.Close)
	w.Resize(fyne.NewSize(460, 520))
	return a
}

func asText(c desktop.Choice) string { return fmt.Sprintf("%+v", c) }

func TestChoosingWhichFilesAreSynced(t *testing.T) {
	a := askFiles(t, desktop.Choice{})
	if a.q.which.Visible() || !a.last || !a.q.now().All() {
		t.Fatal("everything is synced, and it asks for more")
	}
	a.q.modes[desktop.Only].Tapped(nil)
	if !a.q.which.Visible() || a.last {
		t.Fatal("only some, and none said: that cannot be saved")
	}
	a.q.kinds[desktop.Music].Tapped(nil)
	a.q.kinds[desktop.Photos].Tapped(nil)
	a.q.kinds[desktop.Photos].Tapped(nil)
	if want := (desktop.Choice{Mode: desktop.Only, Kinds: []string{desktop.Music}}); !a.last || asText(a.q.now()) != asText(want) {
		t.Fatalf("%+v", a.q.now())
	}
	a.q.kinds[desktop.Music].Tapped(nil)
	test.Type(a.q.ends, "*.FLAC, m4a")
	a.q.hidden.Tapped(nil)
	if want := (desktop.Choice{Mode: desktop.Only, Exts: []string{"flac", "m4a"}, NoHidden: true}); !a.last || asText(a.q.now()) != asText(want) {
		t.Fatalf("%+v", a.q.now())
	}
	a.q.modes[desktop.AllBut].Tapped(nil)
	if a.q.now().Mode != desktop.AllBut {
		t.Fatalf("%+v", a.q.now())
	}
	a.q.modes[""].Tapped(nil)
	if want := (desktop.Choice{NoHidden: true}); a.q.which.Visible() || !a.last || asText(a.q.now()) != asText(want) {
		t.Fatalf("%+v", a.q.now())
	}
}

func TestTheQuestionStartsFromWhatIsChosen(t *testing.T) {
	was := desktop.Choice{Mode: desktop.AllBut, Kinds: []string{desktop.Videos}, Exts: []string{"iso", "tar.gz"}, NoHidden: true}
	a := askFiles(t, was)
	if !a.q.which.Visible() || !a.last || asText(a.q.now()) != asText(was) || a.q.ends.Text != "iso, tar.gz" || a.q.hidden.On {
		t.Fatalf("%+v, %q", a.q.now(), a.q.ends.Text)
	}
}

func TestWhatACardSaysOfItsFiles(t *testing.T) {
	was := language
	language = "en"
	defer func() { language = was }()
	for want, c := range map[string]desktop.Choice{
		"All files":                             {},
		"All files, not the hidden ones":        {NoHidden: true},
		"Only Music, flac":                      {Mode: desktop.Only, Kinds: []string{desktop.Music}, Exts: []string{"flac"}},
		"All but Videos":                        {Mode: desktop.AllBut, Kinds: []string{desktop.Videos}},
		"All but Videos, not the hidden ones":   {Mode: desktop.AllBut, Kinds: []string{desktop.Videos}, NoHidden: true},
		"Only Photos, Videos, Music, Documents": {Mode: desktop.Only, Kinds: desktop.Kinds},
	} {
		if got := filesSay(c); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
}
