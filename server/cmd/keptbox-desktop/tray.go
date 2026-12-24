package main

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/systray"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// The menu of the icon beside the clock (the owner, 2026-12-23, as OneDrive's and Google Drive's): how the sync goes,
// the last files, what one does most, and Quit. It is the system's own menu, so that it opens at the icon: a Wayland
// program cannot say where its windows go. The right button opens it, the left one the window.

// trayItem is a line of it. Without [do] and [sub] it only says something; with no text it is a rule between two parts.
type trayItem struct {
	text string
	do   func()
	sub  []trayItem
}

const trayRecent = 3 // the last files it names

func (u *ui) trayItems(st desktop.Status, s desktop.Settings, now time.Time) []trayItem {
	items := []trayItem{{text: trayMark(trayBadge(st)) + "  " + trayLine(st)}}
	if st.State == desktop.Syncing && st.Work.Files > 0 {
		items = append(items, trayItem{text: howItGoes(st)})
	} else if !st.Last.IsZero() {
		items = append(items, trayItem{text: fmt.Sprintf(T("Last checked: %s"), when(st.Last, now))})
	}
	if st.Storage != nil {
		items = append(items, trayItem{text: storageText(st.Storage)})
	}
	items = append(items, trayItem{})
	for i, h := range st.Recent {
		if i == trayRecent {
			items = append(items, trayItem{})
			break
		}
		r := happened{h: h}
		file := r.file()
		items = append(items, trayItem{text: happenedMark(h.What) + "  " + short(path.Base(filepath.ToSlash(file))), do: func() { u.openFolder(filepath.Dir(file)) }})
		if i == len(st.Recent)-1 {
			items = append(items, trayItem{})
		}
	}
	items = append(items, trayItem{text: T("Open KeptBox"), do: u.show})
	for _, p := range s.Folders {
		local := p.Local
		items = append(items, trayItem{text: fmt.Sprintf(T("Open the folder “%s”"), short(filepath.Base(local))), do: func() { u.openFolder(local) }})
	}
	if s.Server != "" {
		items = append(items, trayItem{text: T("Open on the web"), do: func() { u.openWeb(s.Server) }})
	}
	if len(s.Folders) > 0 {
		items = append(items, trayItem{}, trayItem{text: T("Sync now"), do: func() { u.c.SyncNow() }})
		if s.Paused || st.Resting {
			items = append(items, trayItem{text: T("Resume"), do: func() { u.c.Pause(false) }})
		} else {
			pause := trayItem{text: T("Pause")}
			for _, m := range u.pauseMenu().Items {
				pause.sub = append(pause.sub, trayItem{text: m.Label, do: m.Action})
			}
			items = append(items, pause)
		}
		items = append(items, trayItem{text: T("Settings"), do: func() { u.tab, u.built = tabSettings, false; u.show() }})
	}
	return append(items, trayItem{}, trayItem{text: T("Quit KeptBox"), do: u.a.Quit})
}

// trayMark says the state at a glance, before its words.
func trayMark(state desktop.State) string {
	switch state {
	case desktop.Idle:
		return "✓"
	case desktop.Syncing:
		return "↻"
	case desktop.Paused:
		return "‖"
	}
	return "!"
}

func happenedMark(what string) string {
	switch what {
	case desktop.Brought:
		return "↓"
	case desktop.WentHere, desktop.WentThere:
		return "×"
	case desktop.Renamed, desktop.Conflicted, desktop.LeftHere:
		return "•"
	}
	return "↑"
}

// short keeps a long name's beginning and its end, where the kind of file is said.
func short(name string) string {
	r := []rune(name)
	if len(r) <= 40 {
		return name
	}
	return string(r[:26]) + "…" + string(r[len(r)-13:])
}

// trayHost shows the lines beside the clock.
type trayHost interface {
	// Make puts them in place of what was there; clicked is told the line, and the line under it or -1.
	Make(lines []trayItem, clicked func(i, sub int))
	// Name changes the words of one: an open menu stays open.
	Name(i int, text string)
}

func (u *ui) trayMenu(st desktop.Status) {
	if u.trayHost == nil {
		return
	}
	if badge := trayBadge(st); badge != u.trayState && u.desk != nil {
		u.trayState = badge
		u.desk.SetSystemTrayIcon(trayIcon(badge))
	}
	was := u.trayLines
	u.trayLines = u.trayItems(st, u.c.Settings(), time.Now())
	if shape := trayShape(u.trayLines); shape != u.trayFor {
		// Another set of lines: made again, which closes the menu if it is open.
		u.trayFor = shape
		u.trayHost.Make(u.trayLines, func(i, sub int) {
			if i >= len(u.trayLines) {
				return
			}
			l := u.trayLines[i]
			if sub >= 0 && sub < len(l.sub) {
				l = l.sub[sub]
			}
			if l.do != nil {
				l.do()
			}
		})
		return
	}
	for i, l := range u.trayLines {
		if l.text != was[i].text {
			u.trayHost.Name(i, l.text)
		}
	}
}

// trayShape says which kinds of lines there are, whatever their words.
func trayShape(lines []trayItem) string {
	var b strings.Builder
	for _, l := range lines {
		switch {
		case l.text == "":
			b.WriteByte('-')
		case l.sub != nil:
			b.WriteByte('>')
			b.WriteString(trayShape(l.sub))
			b.WriteByte('<')
		case l.do != nil:
			b.WriteByte('+')
		default:
			b.WriteByte('.')
		}
	}
	return b.String()
}

// systemTray is the tray of the system. Fyne starts it, and would make the whole menu again for each new word.
type systemTray struct {
	items []*systray.MenuItem
	gone  chan struct{}
}

func (t *systemTray) Make(lines []trayItem, clicked func(i, sub int)) {
	if t.gone != nil {
		close(t.gone)
	}
	t.gone, t.items = make(chan struct{}), nil
	systray.ResetMenu()
	listen := func(m *systray.MenuItem, i, sub int) {
		gone := t.gone
		go func() {
			for {
				select {
				case <-m.ClickedCh:
					fyne.Do(func() { clicked(i, sub) })
				case <-gone:
					return
				}
			}
		}()
	}
	for i, l := range lines {
		if l.text == "" {
			systray.AddSeparator()
			t.items = append(t.items, nil)
			continue
		}
		m := systray.AddMenuItem(l.text, "")
		t.items = append(t.items, m)
		for j, under := range l.sub {
			listen(m.AddSubMenuItem(under.text, ""), i, j)
		}
		switch {
		case l.do != nil:
			listen(m, i, -1)
		case l.sub == nil:
			m.Disable()
		}
	}
}

func (t *systemTray) Name(i int, text string) { t.items[i].SetTitle(text) }
