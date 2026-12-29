package main

import (
	"errors"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// waySay is what a kept folder's card says of the way it goes (ADR 0106).
func waySay(way string) (icon, says string) {
	switch way {
	case desktop.Up:
		return "arrow-up", T("Back up only")
	case desktop.InVault:
		return "lock", T("Back up into the vault")
	}
	return "arrow-right-left", T("Keep both the same")
}

// filesTitle names the choice of files, for a folder that goes this way.
func filesTitle(way string) string {
	if way != desktop.Both && way != "" {
		return T("Files to back up")
	}
	return T("Files to sync")
}

// wayQuestion asks which way a folder goes: two answers, or three with the vault, each with what becomes of a deleted file. It writes the
// answer to way, and says when it changed.
func wayQuestion(way *string, vault bool, changed func()) (rows *fyne.Container, by map[string]*tapRow) {
	rows, by = column(0), map[string]*tapRow{}
	var signs []func()
	for _, w := range []struct{ way, says string }{
		{desktop.Both, T("What is added, changed or deleted on one side is on the other too.")},
		{desktop.Up, T("Files go to the server. What you delete here stays there, and nothing comes from there.")},
		{desktop.InVault, T("Files are locked on this computer before they go, and the server cannot read them. What you delete here stays in the vault.")},
	} {
		if w.way == desktop.InVault && !vault {
			continue
		}
		tap := func() {
			if *way == w.way {
				return
			}
			*way = w.way
			for _, set := range signs {
				set()
			}
			changed()
		}
		sign := newTick(tap)
		sign.Round = true
		set := func() {
			sign.State = off
			if *way == w.way {
				sign.State = on
			}
			sign.Refresh()
		}
		set()
		signs = append(signs, set)
		icon, name := waySay(w.way)
		by[w.way] = newRow(sides(14, middle(icon_(icon, cMuted, 20)), column(2, text(name, cText, 14, true), words(w.says, cMuted, 13)), middle(sign)), tap, nil)
		rows.Add(by[w.way])
	}
	return rows, by
}

// wayCard is the question on a page where a folder is added.
func wayCard(way *string, vault bool, changed func()) fyne.CanvasObject {
	rows, _ := wayQuestion(way, vault, changed)
	return card(cPage, cLine, 6, column(4, pad(8, 0, 10, 10, text(T("How should this folder work?"), cText, 14, true)), rows))
}

// changeWay asks it of a kept folder.
func (u *ui) changeWay(p desktop.Pair) {
	was := p.Way
	if was != desktop.Up {
		was = desktop.Both
	}
	now := was
	rows, _ := wayQuestion(&now, false, func() {})
	var d *dialog.CustomDialog
	save := widget.NewButtonWithIcon(T("Save"), theme.ConfirmIcon(), func() {
		d.Hide()
		if now == was {
			return
		}
		go func() {
			err := u.c.SetWay(p.RemoteID, now)
			inWindow(func() {
				u.built = false
				u.refresh()
				if err != nil {
					dialog.ShowError(errors.New(said(err)), u.w)
				}
			})
		}()
	})
	save.Importance = widget.HighImportance
	in := column(12, rows, widget.NewSeparator(),
		pad(0, 0, 10, 10, words(T("Changing this deletes nothing. When both are kept the same again, what is only on the server comes here too."), cMuted, 13)))
	d = dialog.NewCustomWithoutButtons(T("How should this folder work?"), container.NewVScroll(pad(0, 0, 2, 10, in)), u.w)
	d.SetButtons([]fyne.CanvasObject{widget.NewButtonWithIcon(T("Cancel"), theme.CancelIcon(), func() { d.Hide() }), save})
	d.Resize(fyne.NewSize(500, 330))
	d.Show()
}
