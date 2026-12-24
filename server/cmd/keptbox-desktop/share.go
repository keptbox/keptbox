package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// What the system's Share menu hands over (ADR 0098): a small window that says what goes, asks where to, and sends it.

// sharePage is that window. Each time something is shared has its own.
type sharePage struct {
	u     *ui
	w     fyne.Window
	what  *desktop.Sending // nil while it is looked through
	to    string           // the folder on the server; "" while it is not known
	path  string
	files int // all that was chosen, however often it was tried
	bytes int64
	all   []place
	stop  context.CancelFunc
	goes  bool // files are on their way
	shut  bool // the window is closed
	done  bool
	wrong *trouble

	count, where, now *line
	left              *para
	bar               *bar
	pick, main, side  *btn
	going             *fyne.Container
}

// shownOfThem are the lines for what was chosen; more is a number.
const shownOfThem = 4

// handedOver opens the window for what a second KeptBox left, or for the program itself when it left nothing.
func (u *ui) handedOver() {
	if paths := u.c.HandedIn(); len(paths) > 0 {
		u.lastShared = time.Now()
		u.share(paths)
	} else if time.Since(u.lastShared) > 3*time.Second { // two at once: the first took the files of both
		u.show()
	}
}

func (u *ui) share(paths []string) *sharePage {
	if u.c.Remote() == nil {
		u.show()
		u.a.SendNotification(fyne.NewNotification(T("Upload to KeptBox"), T("Sign in first, then share the files again.")))
		return nil
	}
	p := &sharePage{u: u, w: u.a.NewWindow(T("Upload to KeptBox")), wrong: newTrouble("")}
	p.w.SetIcon(icon)
	p.w.SetPadded(false)
	files := column(8)
	for i, f := range paths {
		if i == shownOfThem && len(paths) > shownOfThem+1 {
			files.Add(text(fmt.Sprintf(T("and %d more"), len(paths)-i), cMuted, 13, false))
			break
		}
		files.Add(sides(10, middle(filePic(filepath.Base(f), isFolder(f), 28)), text(filepath.Base(f), cText, 14, false), blank()))
	}
	p.count, p.where, p.now = text(T("Looking through the files…"), cMuted, 13, false), text("…", cText, 14, true), text("", cMuted, 13, false)
	p.left = words("", cMuted, 13)
	p.left.Hide()
	p.pick = button(T("Change"), "", "plain", p.choose)
	p.pick.Disable()
	p.bar = newBar(0, cAccent, 6)
	p.going = column(8, p.bar, p.now)
	p.going.Hide()
	p.side = button(T("Cancel"), "", "plain", p.cancel)
	p.main = button(T("Upload"), "arrow-up", "main", p.send)
	p.main.Disable()
	p.w.SetContent(card(cPage, "", 18, column(14,
		card(cCard, cLine, 14, column(12, files, p.count, p.left)),
		card(cCard, cLine, 14, sides(14, middle(icon_("folder", cAccent, 22)), column(2, text(T("Folder on the server"), cMuted, 12.5, false), p.where), middle(p.pick))),
		p.going, p.wrong.box,
		sides(8, blank(), blank(), across(8, p.side, p.main)))))
	p.w.Resize(fyne.NewSize(480, 300))
	p.w.CenterOnScreen()
	p.w.SetCloseIntercept(p.close)
	ctx, stop := context.WithCancel(context.Background())
	p.stop = stop
	go func() {
		s, err := desktop.Gather(ctx, paths)
		inWindow(func() { p.looked(s, err) })
	}()
	p.ask(ctx)
	inDock(true)
	p.w.Show()
	p.w.RequestFocus()
	return p
}

// ask finds where to: the folder of last time while it is there, else My files.
func (p *sharePage) ask(ctx context.Context) {
	r, last := p.u.c.Remote(), p.u.c.Settings().SendTo
	p.u.places(func(all []place, err error) {
		if p.shut {
			return
		}
		if err != nil {
			p.wrong.Say(said(err))
			return
		}
		p.all = all
		p.pick.Enable()
		if last.ID == "" {
			p.goesTo(all[0].id, all[0].name)
			return
		}
		go func() {
			n, err := r.Get(ctx, last.ID)
			inWindow(func() {
				if p.to != "" { // chosen meanwhile
					return
				}
				if err != nil || !n.IsDir() {
					p.goesTo(all[0].id, all[0].name)
				} else {
					p.goesTo(last.ID, last.Path)
				}
			})
		}()
	})
}

func (p *sharePage) looked(s *desktop.Sending, err error) {
	if err != nil {
		p.count.SetText("")
		p.wrong.Say(whyNot(err))
		return
	}
	p.what, p.files, p.bytes = s, s.Files, s.Bytes
	p.count.SetText(howMany(s.Files) + "  ·  " + howBig(s.Bytes))
	if n := s.Left + len(s.Why); n > 0 {
		p.left.SetText(fmt.Sprintf(T("Left out, as links or files that cannot be read: %d"), n))
		p.left.Show()
	}
	p.ready()
}

func howMany(n int) string {
	if n == 1 {
		return T("1 file")
	}
	return fmt.Sprintf(T("%d files"), n)
}

func (p *sharePage) goesTo(id, path string) {
	p.to, p.path = id, path
	p.where.SetText(path)
	p.ready()
}

func (p *sharePage) ready() {
	if p.what != nil && p.to != "" && !p.goes && (p.what.Files > 0 || p.what.Folders > 0) {
		p.main.Enable()
	} else {
		p.main.Disable()
	}
}

func (p *sharePage) choose() {
	from := func(at place) {
		p.w.Resize(fyne.NewSize(520, 560)) // room for the list
		p.u.serverFolders(p.w, at, p.all, func(id, path string, _ []desktop.Out, _ int) {
			p.goesTo(id, path)
			p.w.Resize(fyne.NewSize(480, 300))
		})
	}
	var open []*fyne.MenuItem
	for _, at := range p.all {
		if !at.off {
			open = append(open, fyne.NewMenuItem(at.name, func() { from(at) }))
		}
	}
	if len(open) == 1 {
		from(p.all[0])
		return
	}
	popMenu(p.pick, fyne.NewMenu("", open...), fyne.CurrentApp().Driver().AbsolutePositionForObject(p.pick).AddXY(0, p.pick.Size().Height+4))
}

func (p *sharePage) send() {
	if p.done {
		p.close()
		return
	}
	r, to, what := p.u.c.Remote(), p.to, p.what
	if err := p.u.c.SetSendTo(desktop.SendTo{ID: to, Path: p.path}); err != nil {
		p.wrong.Say(said(err))
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	p.stop = stop
	p.wrong.Say("")
	p.sending(true)
	p.says(desktop.SendProgress{})
	go func() {
		// The window is told ten times a second at most, whatever the files do.
		var now atomic.Pointer[desktop.SendProgress]
		over := make(chan struct{})
		go func() {
			tick := time.NewTicker(100 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-over:
					return
				case <-tick.C:
					if s := now.Swap(nil); s != nil {
						inWindow(func() {
							if p.goes {
								p.says(*s)
							}
						})
					}
				}
			}
		}()
		rest := r.Send(ctx, to, what, func(s desktop.SendProgress) { now.Store(&s) })
		close(over)
		stopped := ctx.Err() != nil
		stop()
		inWindow(func() { p.ended(rest, stopped) })
	}()
}

// sending shows the page as it is while files go, or as it is when none do.
func (p *sharePage) sending(on bool) {
	p.goes = on
	if on {
		p.going.Show()
		p.pick.Disable()
		p.main.Hide()
	} else {
		p.going.Hide()
		p.pick.Enable()
		p.main.Show()
	}
	p.ready()
	p.w.Content().Refresh()
}

func (p *sharePage) says(s desktop.SendProgress) {
	if p.what.Bytes > 0 {
		p.bar.Set(float64(s.Sent) / float64(p.what.Bytes))
	}
	p.now.SetText(fmt.Sprintf(T("%d of %d"), s.Done, p.what.Files) + "  ·  " + fmt.Sprintf(T("%s of %s"), howBig(s.Sent), howBig(p.what.Bytes)))
}

// ended says how it went: all there, or what did not go, to be sent again.
func (p *sharePage) ended(rest *desktop.Sending, stopped bool) {
	p.sending(false)
	if stopped {
		if p.shut {
			return
		}
		p.what = rest
		if rest != nil {
			p.count.SetText(howMany(rest.Files) + "  ·  " + howBig(rest.Bytes))
			p.ready()
			return
		}
	}
	if rest == nil {
		p.done = true
		p.count.SetText(T("Uploaded") + "  ·  " + howMany(p.files) + "  ·  " + howBig(p.bytes))
		p.count.Colour = cGood
		p.count.Refresh()
		p.pick.Hide()
		p.main.Icon = ""
		p.main.SetText(T("Close"))
		p.main.Enable()
		p.side.Kind = "plain"
		p.side.OnTapped = func() { p.u.openThere(p.to) }
		p.side.SetText(T("Open on the web"))
		if p.shut {
			p.u.a.SendNotification(fyne.NewNotification(T("Uploaded"), howMany(p.files)+"  ·  "+p.path))
		}
		return
	}
	p.what = rest
	var why []string
	for i, n := range rest.Why {
		if i == 3 && len(rest.Why) > 4 {
			why = append(why, fmt.Sprintf(T("and %d more"), len(rest.Why)-i))
			break
		}
		why = append(why, filepath.Base(n.Path)+": "+whyNot(n.Err))
	}
	p.wrong.Say(strings.Join(why, "\n"))
	p.count.SetText(fmt.Sprintf(T("Not uploaded: %s"), howMany(rest.Files)))
	p.main.SetText(T("Try again"))
	if p.shut { // closed while it went: it is brought back, with what is left
		p.shut = false
		p.w.Show()
	}
}

// cancel stops what is on its way, and the page asks again; with nothing on its way it closes the window.
func (p *sharePage) cancel() {
	if p.goes {
		p.stop()
	} else {
		p.close()
	}
}

// close ends it: files on their way go on, and the window comes back only if one of them did not get there.
func (p *sharePage) close() {
	if p.shut {
		return
	}
	if p.goes {
		p.shut = true
		p.w.Hide()
		p.u.sharesOver()
		return
	}
	p.shut = true
	p.stop()
	p.w.Close()
	p.u.sharesOver()
}

// sharesOver has the program leave the dock again when its own window is not open.
func (u *ui) sharesOver() {
	if u.hidden {
		inDock(false)
	}
}

// openThere opens a folder on the server in the web app.
func (u *ui) openThere(id string) {
	if to, err := url.Parse(strings.TrimRight(u.c.Settings().Server, "/") + "/folder/" + url.PathEscape(id)); err == nil {
		u.a.OpenURL(to)
	}
}

// whyNot is why a file did not go, in words.
func whyNot(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return T("It is no longer there.")
	case errors.Is(err, fs.ErrPermission):
		return T("KeptBox may not read it.")
	case errors.Is(err, desktop.ErrChangedMeanwhile):
		return T("It was changed while it was sent.")
	case desktop.IsStatus(err, 401):
		return T("Not signed in")
	}
	return said(err)
}

func isFolder(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}
