package main

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// A new version of the program (ADR 0083): a small card in the side menu, and one notification.

// news is the newer version, nil when none is known, and what is being done with it.
type news struct {
	of    *desktop.Update
	going bool // on its way
	ready bool // in place: it runs from the next start
}

func (u *ui) newVersion(n *desktop.Update) {
	if u.news.going {
		return
	}
	u.news = news{of: n}
	u.a.SendNotification(fyne.NewNotification(fmt.Sprintf(T("KeptBox %s is out"), n.Version), T("Open KeptBox to get it.")))
	u.showNews()
}

// showNews makes the side menu again with the card as it is now.
func (u *ui) showNews() {
	u.built = false
	if !u.adding { // the page to add a folder stays: the card is there after it
		u.refresh()
	}
}

func (u *ui) newsCard() fyne.CanvasObject {
	n := u.news
	if n.of == nil {
		c := blank()
		c.Hide()
		return c
	}
	title, label, icon := fmt.Sprintf(T("KeptBox %s is out"), n.of.Version), T("Download"), "globe"
	do := func() { u.openPage(n.of.Page) }
	switch {
	case n.ready:
		title, label, icon, do = fmt.Sprintf(T("KeptBox %s is ready"), n.of.Version), T("Start again"), "refresh-cw", u.startAgain
	case n.of.Install:
		label, icon, do = T("Install"), "arrow-down", u.install
	}
	b := button(label, icon, "main", do)
	if n.going {
		b = button(T("Installing…"), "", "plain", func() {})
		b.Disable()
	}
	return card(cCard, cLine, 12, column(8, text(title, cText, 13.5, true), b))
}

// lookedSo says what the last look for a new version found, and when it was.
func (u *ui) lookedSo() string {
	at, err := u.ups.LastLook()
	switch {
	case u.news.of != nil:
		return fmt.Sprintf(T("KeptBox %s is out"), u.news.of.Version)
	case err != nil:
		return T("GitHub could not be asked. KeptBox tries again tomorrow.")
	case at.IsZero():
		return T("Looking…")
	}
	return fmt.Sprintf(T("This is the newest version. Last looked: %s"), when(at, time.Now()))
}

func (u *ui) sayLook() {
	if u.lookSaid != nil && !u.over.Load() {
		u.lookSaid.SetText(u.lookedSo())
	}
}

func (u *ui) install() {
	u.news.going = true
	u.showNews()
	n := u.news.of
	go func() {
		err := u.ups.Install(context.Background(), n)
		fyne.Do(func() {
			if u.over.Load() {
				return
			}
			u.news.going, u.news.ready = false, err == nil
			u.showNews()
			if err != nil {
				dialog.ShowError(fmt.Errorf(T("The new version could not be installed. The one you have goes on.\n%s"), said(err)), u.w)
			}
		})
	}()
}

// startAgain ends the program as its menu does; main starts the new one when all is let go.
func (u *ui) startAgain() {
	u.again = u.ups.Image
	u.a.Quit()
}

func (u *ui) openPage(address string) {
	if to, err := url.Parse(address); err == nil && to.Scheme == "https" {
		u.a.OpenURL(to)
	}
}
