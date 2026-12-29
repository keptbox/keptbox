package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// ownLeft says whether one of the person's own folders is not kept yet, and can be.
func (u *ui) ownLeft() bool {
	for _, f := range u.own() {
		if !f.Kept && f.By == "" {
			return true
		}
	}
	return false
}

// ownName is what the person calls the folder.
func ownName(kind string) (name, icon string) {
	switch kind {
	case "Desktop":
		return T("Desktop"), "monitor"
	case "Documents":
		return T("Documents"), "file-text"
	}
	return T("Pictures"), "image"
}

// ownPage keeps the Desktop, Documents and Pictures of this computer on the server, all at once. back leaves it.
func (u *ui) ownPage(back func()) fyne.CanvasObject {
	s := u.c.Settings()
	name := fmt.Sprintf(T("%s backup"), s.Device)
	at := place{name: T("My files")}
	var all []place
	wanted := map[string]desktop.OwnFolder{}
	var what desktop.Choice // which of their files go
	way := desktop.Up       // what is deleted on the computer is kept, but for who wants it otherwise (the owner, 2026-12-25)
	files, filesAgain := u.filesRow(&what, &way)
	var start *btn
	ready := func() {
		if all == nil || len(wanted) == 0 {
			start.Disable()
		} else {
			start.Enable()
		}
	}
	list := column(2)
	var order []string
	for _, f := range u.own() {
		label, icon := ownName(f.Kind)
		note, can := f.Local, true
		switch {
		case f.Kept:
			note, can = T("Kept already"), false
		case f.By != "":
			note, can = fmt.Sprintf(T("%s keeps this one"), f.By), false
		}
		order = append(order, f.Kind)
		var sign *tick
		pick := func() {
			if !can {
				return
			}
			if _, is := wanted[f.Kind]; is {
				delete(wanted, f.Kind)
				sign.State = off
			} else {
				wanted[f.Kind] = f
				sign.State = on
			}
			sign.Refresh()
			ready()
		}
		sign = newTick(pick)
		sign.State = off
		colour := cText
		var end fyne.CanvasObject = middle(sign)
		if can {
			wanted[f.Kind] = f
			sign.State = on
		} else {
			colour, end = cFaint, blank()
		}
		list.Add(newRow(sides(14, middle(icon_(icon, cMuted, 22)), column(3, text(label, colour, 14, true), text(note, cMuted, 13, false)), end), pick, nil))
	}
	to := text(newFolderIn(at, name), cMuted, 13, false)
	apart := words("", cFaint, 12.5) // My files may be kept the same here too
	sayApart := func() {
		apart.Hide()
		for _, p := range s.Folders {
			if p.RemoteID == at.id && p.Way != desktop.Up && !p.OnDemand {
				apart.SetText(fmt.Sprintf(T("It is left out of %s, so that nothing is on this computer twice."), p.Local))
				apart.Show()
			}
		}
	}
	sayApart()
	where := card(cPage, cLine, 14, blank()) // the server's disks, when it has more than its own
	where.Hide()
	wrong := newTrouble("")
	var page fyne.CanvasObject
	here := func() bool { return page == nil || u.w.Content() == page }
	keep := func() {
		var own []desktop.OwnFolder
		for _, k := range order {
			if f, is := wanted[k]; is {
				own = append(own, f)
			}
		}
		to, way := at, way
		start.Disable()
		wrong.Say("")
		go func() {
			ctx, stop := context.WithTimeout(context.Background(), time.Minute)
			defer stop()
			failed := func(err error) {
				inWindow(func() {
					ready()
					if here() {
						wrong.Say(said(err))
					} else { // the first one is kept, and its page is shown
						dialog.ShowError(errors.New(said(err)), u.w)
					}
				})
			}
			doIt := func() {
				ctx, stop := context.WithTimeout(context.Background(), 2*time.Minute)
				defer stop()
				if err := u.c.KeepOwn(ctx, own, to.id, to.name, name, way, what); err != nil {
					failed(err)
					return
				}
				inWindow(func() {
					if here() {
						u.adding, u.built = false, false
						u.refresh()
					}
				})
			}
			there, err := u.c.OwnThere(ctx, own, to.id, name)
			if err != nil {
				failed(err)
				return
			}
			if len(there) == 0 {
				doIt()
				return
			}
			inWindow(func() {
				ready()
				says := T("“%s” on the server has files already: %s. They will come to this computer too, and nothing is replaced.")
				if way == desktop.Up {
					says = T("“%s” on the server has files already: %s. The backup goes on there. Nothing is deleted, and a file that is different here becomes its new version.")
				}
				dialog.ShowConfirm(T("Bring them together?"), fmt.Sprintf(says, name, strings.Join(there, ", ")), func(ok bool) {
					if ok {
						start.Disable()
						go doIt()
					}
				}, u.w)
			})
		}()
	}
	start = button(T("Back up"), "", "main", keep)
	ready()
	var ask func()
	ask = func() {
		u.places(func(got []place, err error) {
			if !here() {
				return
			}
			if err != nil {
				wrong.Say(said(err))
				time.AfterFunc(3*time.Second, func() { inWindow(ask) })
				return
			}
			wrong.Say("")
			all, at = got, got[0]
			sayApart()
			if len(all) > 1 {
				rows, _ := placeRows(all, func(p place) {
					at = p
					to.SetText(newFolderIn(p, name))
					sayApart()
				})
				where.Objects[len(where.Objects)-1] = pad(12, 6, 6, 6, column(4, pad(0, 0, 10, 10, text(T("Disk on the server"), cText, 14, true)), rows))
				where.Show()
			}
			ready()
		})
	}
	ask()
	page = lone(560, T("Back up this computer"), T("The folders stay where they are. What is in them goes to your server."),
		card(cPage, cLine, 6, list), where,
		card(cPage, cLine, 14, sides(14, disc("server", cAccent, cAccentSoft, 40), column(3, text(fmt.Sprintf(T("On %s"), host(s.Server)), cText, 14, true), to, apart), blank())),
		wayCard(&way, false, filesAgain), card(cPage, cLine, 14, files),
		wrong.box, container.NewHBox(button(T("Cancel"), "", "quiet", back), layout.NewSpacer(), start))
	return page
}
