package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// kindName is what the person calls a kind of file, and a file's name to draw it by.
func kindName(kind string) (name, like string) {
	switch kind {
	case desktop.Photos:
		return T("Photos"), "a.jpg"
	case desktop.Videos:
		return T("Videos"), "a.mp4"
	case desktop.Music:
		return T("Music"), "a.mp3"
	}
	return T("Documents"), "a.docx"
}

// filesSay is what a kept folder's card says of the files chosen in it.
func filesSay(c desktop.Choice) string {
	c = c.Clean()
	var which []string
	for _, k := range c.Kinds {
		name, _ := kindName(k)
		which = append(which, name)
	}
	some := strings.Join(append(which, c.Exts...), ", ")
	what := T("All files")
	switch c.Mode {
	case desktop.Only:
		what = fmt.Sprintf(T("Only %s"), some)
	case desktop.AllBut:
		what = fmt.Sprintf(T("All but %s"), some)
	}
	if c.NoHidden {
		return fmt.Sprintf(T("%s, not the hidden ones"), what)
	}
	return what
}

// filesQuestion asks which files of a folder are synced.
type filesQuestion struct {
	content fyne.CanvasObject
	modes   map[string]*tapRow // by desktop.Only, desktop.AllBut and "" for everything
	which   *fyne.Container    // the kinds and the endings, when it is not everything
	kinds   map[string]*tapRow
	ends    *widget.Entry
	hidden  *toggle
	now     func() desktop.Choice
}

// newFilesQuestion starts from the choice c. can hears, as it is answered, whether the answer says anything: only some files, and none
// named, does not.
func newFilesQuestion(c desktop.Choice, can func(bool)) *filesQuestion {
	c = c.Clean()
	q := &filesQuestion{modes: map[string]*tapRow{}, kinds: map[string]*tapRow{}, ends: widget.NewEntry(), hidden: newToggle(!c.NoHidden, nil)}
	mode, kinds := c.Mode, map[string]bool{}
	for _, k := range c.Kinds {
		kinds[k] = true
	}
	q.now = func() desktop.Choice {
		now := desktop.Choice{Mode: mode, Exts: desktop.Endings(q.ends.Text), NoHidden: !q.hidden.On}
		for k, is := range kinds {
			if is {
				now.Kinds = append(now.Kinds, k)
			}
		}
		return now.Clean()
	}
	var signs []func() // each sets a sign to what is chosen
	again := func() {
		for _, set := range signs {
			set()
		}
		q.which.Hidden = mode == ""
		if q.content != nil {
			q.content.Refresh()
		}
		can(mode == "" || q.now().Mode != "")
	}
	row := func(round bool, pic fyne.CanvasObject, name string, is func() bool, tap func()) *tapRow {
		sign := newTick(func() { tap(); again() })
		sign.Round = round
		signs = append(signs, func() {
			sign.State = off
			if is() {
				sign.State = on
			}
			sign.Refresh()
		})
		left := across(10, middle(sign))
		if pic != nil {
			left.Add(middle(pic))
		}
		return newRow(sides(10, left, text(name, cText, 14, false), blank()), func() { tap(); again() }, nil)
	}
	rows := column(0)
	for _, m := range []struct{ mode, name string }{{"", T("All files")}, {desktop.Only, T("Only what I choose")}, {desktop.AllBut, T("All but what I choose")}} {
		q.modes[m.mode] = row(true, nil, m.name, func() bool { return mode == m.mode }, func() { mode = m.mode })
		rows.Add(q.modes[m.mode])
	}
	pics := container.NewGridWithColumns(2)
	for _, k := range desktop.Kinds {
		name, like := kindName(k)
		q.kinds[k] = row(false, filePic(like, false, 24), name, func() bool { return kinds[k] }, func() { kinds[k] = !kinds[k] })
		pics.Add(q.kinds[k])
	}
	q.ends.SetText(strings.Join(c.Exts, ", "))
	q.ends.SetPlaceHolder("mp3, flac, zip")
	q.ends.OnChanged = func(string) { again() }
	q.which = card(cPage, cLine, 10, column(8, pics, pad(0, 4, 10, 10, field(T("Other files, by the end of their name"), q.ends))))
	q.content = column(12, rows, q.which, widget.NewSeparator(),
		pad(0, 0, 10, 10, sides(12, blank(), column(2, text(T("Hidden files"), cText, 14, true),
			words(T("Files and folders that the system hides, such as those whose names begin with a dot."), cMuted, 13)), middle(q.hidden))),
		widget.NewSeparator(),
		pad(0, 0, 10, 10, words(T("This deletes nothing. A file that is no longer synced stays here and on the server."), cMuted, 13)))
	again()
	return q
}

// chooseFiles asks which files of a folder are synced, from the choice c on.
func (u *ui) chooseFiles(title string, c desktop.Choice, chosen func(desktop.Choice)) {
	var d *dialog.CustomDialog
	save := widget.NewButtonWithIcon(T("Save"), theme.ConfirmIcon(), nil)
	save.Importance = widget.HighImportance
	q := newFilesQuestion(c, func(can bool) {
		if can {
			save.Enable()
		} else {
			save.Disable()
		}
	})
	d = dialog.NewCustomWithoutButtons(title, container.NewVScroll(pad(0, 0, 2, 10, q.content)), u.w) // the edge of what is in it, and the bar, have their place
	save.OnTapped = func() {
		d.Hide()
		chosen(q.now())
	}
	d.SetButtons([]fyne.CanvasObject{widget.NewButtonWithIcon(T("Cancel"), theme.CancelIcon(), func() { d.Hide() }), save})
	d.Resize(fyne.NewSize(500, 550))
	d.Show()
}

// changeFiles asks it of a kept folder.
func (u *ui) changeFiles(p desktop.Pair) {
	was := u.c.Settings().Files[p.RemoteID]
	u.chooseFiles(filesTitle(p.Way), was, func(now desktop.Choice) {
		if slices.Equal(now.Kinds, was.Kinds) && slices.Equal(now.Exts, was.Exts) && now.Mode == was.Mode && now.NoHidden == was.NoHidden {
			return
		}
		go func() {
			err := u.c.SetChoice(p.RemoteID, now)
			fyne.Do(func() {
				u.built = false
				u.refresh()
				if err != nil {
					dialog.ShowError(errors.New(said(err)), u.w)
				}
			})
		}()
	})
}

// filesRow is the line of a page where a folder is added: which of its files go. again names it by the way the folder goes now.
func (u *ui) filesRow(c *desktop.Choice, way *string) (row fyne.CanvasObject, again func()) {
	title, line := text(filesTitle(*way), cText, 14, true), text(filesSay(*c), cMuted, 13, false)
	return sides(14, disc("list-filter", cAccent, cAccentSoft, 40), column(3, title, line), button(T("Choose…"), "", "plain", func() {
		u.chooseFiles(filesTitle(*way), *c, func(now desktop.Choice) {
			*c = now
			line.SetText(filesSay(now))
		})
	})), func() { title.SetText(filesTitle(*way)) }
}
