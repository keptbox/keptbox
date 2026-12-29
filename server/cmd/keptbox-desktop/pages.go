package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/version"
)

func logo(side float32) fyne.CanvasObject {
	img := canvas.NewImageFromResource(icon)
	img.SetMinSize(fyne.NewSquareSize(side))
	img.FillMode = canvas.ImageFillContain
	return img
}

// lone is a page of one card in the middle of the window: signing in, choosing the folders.
func lone(w float32, title, sub string, in ...fyne.CanvasObject) fyne.CanvasObject {
	head := column(6, container.NewCenter(logo(52)), pad(8, 0, 0, 0, container.NewCenter(whole(title, cText, 22, true))))
	if sub != "" {
		p := words(sub, cMuted, 14)
		p.Center = true
		head.Add(p)
	}
	all := column(16, append([]fyne.CanvasObject{head}, in...)...)
	return container.NewStack(ground(cShell, "", 0),
		container.NewVScroll(container.NewCenter(pad(24, 24, 24, 24, wideAs(w, card(cCard, cLine, 28, all))))))
}

// field is an entry under its name.
func field(name string, e fyne.CanvasObject) fyne.CanvasObject {
	return column(5, whole(name, cMuted, 12.5, true), e)
}

// trouble is a line that says what went wrong, hidden while nothing did. It is its box that goes on a page: fyne lays out a
// type of ours that wraps a container, and never draws it.
type trouble struct {
	box  *fyne.Container
	said *para
}

func newTrouble(why string) *trouble {
	t := &trouble{said: words("", cBad, 13.5)}
	t.box = card(cBadSoft, "", 12, t.said)
	t.Say(why)
	return t
}

func (t *trouble) Say(why string) {
	t.said.SetText(why)
	if why == "" {
		t.box.Hide()
	} else {
		t.box.Show()
	}
}

func (u *ui) signInPage(why string) fyne.CanvasObject {
	s := u.c.Settings()
	server := widget.NewEntry()
	server.SetPlaceHolder("keptbox.example.com")
	server.SetText(s.Server)
	login := widget.NewEntry()
	login.SetPlaceHolder(T("Username or email"))
	login.SetText(s.Username)
	password := widget.NewPasswordEntry()
	wrong := newTrouble(why)
	var go_ *btn
	go_ = button(T("Sign in"), "", "main", func() {
		go_.Disable()
		wrong.Say("")
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err := u.c.SignIn(ctx, server.Text, login.Text, password.Text, "")
			fyne.Do(func() {
				go_.Enable()
				if desktop.NeedsCode(err) {
					// The password was right and the account has two-step sign-in: now, and only now, the code.
					u.w.SetContent(u.codePage(server.Text, login.Text, password.Text))
					return
				}
				if err != nil {
					wrong.Say(said(err))
				}
			})
		}()
	})
	press := func(string) { go_.Tapped(nil) }
	server.OnSubmitted, login.OnSubmitted, password.OnSubmitted = press, press, press
	return lone(420, T("Sign in to KeptBox"), T("Your files on this computer and on your own server, always the same."),
		field(T("Server address"), server), field(T("Username or email"), login), field(T("Password"), password), wrong.box, go_)
}

// codePage is the second step of signing in, shown only to an account with two-step sign-in on. The password
// is kept in memory for this page alone, to send again with the code.
func (u *ui) codePage(server, login, password string) fyne.CanvasObject {
	code := widget.NewEntry()
	code.SetPlaceHolder("123456")
	wrong := newTrouble("")
	var go_ *btn
	go_ = button(T("Sign in"), "", "main", func() {
		go_.Disable()
		wrong.Say("")
		typed := strings.TrimSpace(code.Text)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err := u.c.SignIn(ctx, server, login, password, typed)
			fyne.Do(func() {
				go_.Enable()
				if err != nil {
					wrong.Say(said(err))
					code.SetText("")
				}
			})
		}()
	})
	code.OnSubmitted = func(string) { go_.Tapped(nil) }
	back := button(T("Back"), "arrow-left", "quiet", func() { u.w.SetContent(u.signInPage("")) })
	return lone(420, T("Two-step sign-in"), T("Enter the code from your authenticator app, or one of your recovery codes."),
		field(T("Code"), code), wrong.box, go_, back)
}

// choosePage asks for a pair: the first (with a folder ready on both sides), or another (both chosen).
func (u *ui) choosePage(another bool) fyne.CanvasObject {
	s := u.c.Settings()
	home, _ := os.UserHomeDir()
	local := filepath.Join(home, "KeptBox")
	remoteID, remotePath := "", ""
	localLine := text(local, cMuted, 13, false)
	at := place{name: T("My files")} // where on the server; its id once the server said it
	var all []place
	remoteLine := text(newFolderIn(at, s.Device), cMuted, 13, false)
	password := widget.NewPasswordEntry() // the vault's, for a folder that goes into it
	way := desktop.Both
	if another {
		local = ""
		localLine.SetText(T("Not chosen yet"))
		remoteLine.SetText(T("Not chosen yet"))
	}
	wrong := newTrouble("")
	var start *btn
	ready := func() {
		kept := "" // said now, not after "Start syncing"
		for _, p := range s.Folders {
			if p.RemoteID == remoteID && way != desktop.InVault {
				kept = fmt.Sprintf(T("“%s” is already synced with %s. Choose another folder."), remotePath, p.Local)
			} else if local != "" && filepath.Clean(p.Local) == filepath.Clean(local) {
				kept = fmt.Sprintf(T("“%s” is already synced with %s. Choose another folder."), local, p.RemotePath)
			}
		}
		wrong.Say(kept)
		if way == desktop.InVault {
			if start.Enable(); local == "" || password.Text == "" || kept != "" {
				start.Disable()
			}
			return
		}
		if all == nil || another && (local == "" || remoteID == "") || kept != "" {
			start.Disable()
		} else {
			start.Enable()
		}
	}
	pickLocal := button(T("Choose…"), "", "plain", func() {
		chooseLocal(u.w, func(folder string) {
			local = folder
			localLine.SetText(local)
			ready()
		})
	})
	var what desktop.Choice // which files go
	files, filesAgain := u.filesRow(&what, &way)
	filesRow := card(cPage, cLine, 14, files)
	var out []desktop.Out
	outLine := text(comeHere(nil), cMuted, 13, false)
	hasFolders := false // in the server's folder that was chosen
	var outRow fyne.CanvasObject
	var demand *toggle
	var demandRow, ways, there fyne.CanvasObject
	where := card(cPage, cLine, 14, blank()) // the server's disks, when it has more than its own
	where.Hide()
	asked := vaultAsk(password)
	asked.Hide()
	showOut := func() { // on demand all of it is shown, and nothing downloaded; a backup brings nothing
		if filesRow.Hidden = demand.On; !demand.On {
			filesRow.Refresh()
		}
		if ways.Show(); demand.On {
			ways.Hide()
		}
		if demandRow.Show(); way != desktop.Both || runtime.GOOS != "linux" {
			demandRow.Hide()
		}
		if hasFolders && !demand.On && way == desktop.Both {
			outRow.Show()
		} else {
			outRow.Hide()
		}
		if way == desktop.InVault { // it has a place of its own there
			there.Hide()
			where.Hide()
			asked.Show()
			return
		}
		there.Show()
		asked.Hide()
		if len(all) > 1 {
			where.Show()
		}
	}
	pickRemote := button(T("Choose…"), "", "plain", func() {
		u.serverFolders(u.w, at, all, func(id, path string, without []desktop.Out, folders int) {
			hasFolders = folders > 0 || len(without) > 0
			remoteID, remotePath, out = id, path, without
			remoteLine.SetText(path)
			outLine.SetText(comeHere(out))
			showOut()
			ready()
		})
	})
	side := func(pic, name string, where *line, pick *btn) fyne.CanvasObject {
		return card(cPage, cLine, 14, sides(14, disc(pic, cAccent, cAccentSoft, 40), column(3, text(name, cText, 14, true), where), pick))
	}
	outRow = side("folder", T("Folders in it"), outLine, button(T("Choose…"), "", "plain", func() {
		u.chooseFolders(remoteID, out, func(now []desktop.Out) {
			out = now
			outLine.SetText(comeHere(now))
		})
	}))
	outRow.Hide() // a folder made now has none in it
	demand = newToggle(false, func(bool) { showOut() })
	demandRow = sides(12, blank(), column(3, text(T("Files on demand"), cText, 14, true),
		words(T("Files are shown here and download when you open them.")+" "+T("While files are on demand, only your account can access this folder."), cMuted, 13)), demand)
	if runtime.GOOS != "linux" {
		demandRow.Hide()
	}
	start = button(T("Start syncing"), "", "main", nil)
	ways = wayCard(&way, true, func() {
		start.SetText(T("Start syncing"))
		if way != desktop.Both {
			start.SetText(T("Back up"))
		}
		filesAgain()
		showOut()
		ready()
	})
	password.OnChanged = func(string) { ready() }
	password.OnSubmitted = func(string) {
		if !start.Disabled() {
			start.Tapped(nil)
		}
	}
	start.OnTapped = func() {
		on, to, way, typed := demand.On, at, way, password.Text
		start.Disable()
		wrong.Say("")
		go func() {
			err := func() error {
				if err := os.MkdirAll(local, 0o755); err != nil {
					return err
				}
				if way == desktop.InVault {
					return u.keepInVault(local, typed, what)
				}
				id, path := remoteID, remotePath
				if id == "" { // the computer's own folder in the place chosen, made now
					n, err := u.c.Remote().Mkdir(context.Background(), to.id, s.Device)
					if err != nil {
						return err
					}
					id, path = n.ID, to.name+" / "+n.Name
				}
				return u.c.Keep(desktop.Pair{Local: local, RemoteID: id, RemotePath: path, OnDemand: on, Way: way}, out, what)
			}()
			inWindow(func() {
				start.Enable()
				if err != nil {
					wrong.Say(said(err))
					return
				}
				password.SetText("")
				if another {
					u.adding, u.built = false, false
					u.refresh()
				}
			})
		}()
	}
	pickRemote.Disable()
	ready()
	there = side("server", fmt.Sprintf(T("On %s"), host(s.Server)), remoteLine, pickRemote)
	var page fyne.CanvasObject
	var ask func()
	ask = func() {
		u.places(func(got []place, err error) {
			if page != nil && u.w.Content() != page {
				return
			}
			if err != nil { // without the disks it is not known what there is to choose from: it asks until it is
				wrong.Say(said(err))
				time.AfterFunc(3*time.Second, func() { fyne.Do(ask) })
				return
			}
			wrong.Say("")
			all, at = got, got[0]
			if len(all) > 1 {
				rows, _ := placeRows(all, func(p place) {
					at, remoteID, remotePath, out, hasFolders = p, "", "", nil, false
					remoteLine.SetText(newFolderIn(p, s.Device))
					if another {
						remoteLine.SetText(T("Not chosen yet"))
					}
					outLine.SetText(comeHere(nil))
					showOut()
					ready()
				})
				where.Objects[len(where.Objects)-1] = pad(12, 6, 6, 6, column(4, pad(0, 0, 10, 10, text(T("Disk on the server"), cText, 14, true)), rows))
				if way != desktop.InVault {
					where.Show()
				}
			}
			pickRemote.Enable()
			ready()
		})
	}
	ask()
	title := T("Choose your folders")
	left := button(T("Sign out"), "", "quiet", func() { u.run(u.c.SignOut) })
	if another {
		title = T("Add a folder")
		left = button(T("Cancel"), "", "quiet", func() {
			u.adding, u.built = false, false
			u.refresh()
		})
	}
	own := button(T("Back up this computer"), "laptop", "plain", func() {
		u.w.SetContent(u.ownPage(func() { u.w.SetContent(u.choosePage(false)) }))
	})
	if another || !u.ownLeft() {
		own.Hide()
	}
	page = lone(560, title, T("Choose a folder on this computer, and where it goes on your server."),
		column(8, side("laptop", T("On this computer"), localLine, pickLocal), where, there, ways, asked, outRow, filesRow),
		demandRow, wrong.box, container.NewHBox(left, layout.NewSpacer(), own, start))
	return page
}

func blank() fyne.CanvasObject {
	r := canvas.NewRectangle(nil)
	r.Hide()
	return r
}

// disc is a stroke on a round ground.
func disc(name string, fore, soft fyne.ThemeColorName, side float32) fyne.CanvasObject {
	r := newRing(side)
	r.Set(name, fore, soft, 2)
	return r
}

// status is the parts of the status pages that change while they are shown.
type status struct {
	nav     []*navItem
	storage *line
	room    *bar
	// The overview.
	sign       *ring
	title      *line
	said       *para
	facts      *line
	sync       *btn
	open       *btn // the folder, while there is nothing in it
	pause      *btn
	pausing    bool
	going      *fyne.Container
	goingFor   string
	goingRows  []goingRow
	reviews    *fyne.Container
	reviewsFor string
	problems   *fyne.Container
	problemTop *fyne.Container
	problemFor string
	recent     *fyne.Container
	recentAll  *fyne.Container
	recentFor  string
	// The activity.
	list    *widget.List
	shown   []any // a string heads a day, a Happened is a row
	listFor string
	filter  string
	find    string
	empty   *fyne.Container
	// The folders: how each stands.
	pairs map[string]pairParts
}

type goingRow struct {
	bar *bar
	far *line
}

type pairParts struct {
	facts *line
	state *ring
}

// The pages of the side menu.
const (
	tabOverview = iota
	tabActivity
	tabFolders
	tabSettings
)

// buildStatus makes the side menu and the page chosen in it.
func (u *ui) buildStatus() {
	s := u.c.Settings()
	u.status = status{pairs: map[string]pairParts{}}
	p := &u.status
	u.copies = map[string]*copyBox{}
	names := []struct{ name, icon string }{{T("Overview"), "house"}, {T("Activity"), "history"}, {T("Folders"), "folder"}, {T("Settings"), "settings"}}
	menu := column(2)
	for i, n := range names {
		item := newNav(n.name, n.icon, func() { u.goTo(i) })
		item.Chosen = i == u.tab
		p.nav = append(p.nav, item)
		menu.Add(item)
	}
	p.storage = text("", cMuted, 12, false)
	p.room = newBar(0, cAccent, 5)
	web := button("", "globe", "quiet", func() { u.openWeb(s.Server) })
	account := sides(10, face(s.Username, 32), column(0, text(s.Username, cText, 13.5, true), text(host(s.Server), cFaint, 12, false)), web)
	side := container.NewStack(ground(cShell, "", 0), pad(16, 14, 12, 12, container.NewBorder(
		pad(2, 14, 8, 0, across(10, logo(28), middle(whole("KeptBox", cText, 18, true)))),
		column(12, u.newsCard(), pad(0, 0, 8, 8, column(7, p.room, p.storage)), pad(0, 0, 8, 0, account)), nil, nil, menu)))
	var page fyne.CanvasObject
	switch u.tab {
	case tabActivity:
		page = u.activityPage()
	case tabFolders:
		page = u.foldersPage(s)
	case tabSettings:
		page = u.settingsPage(s)
	default:
		page = u.overviewPage()
	}
	u.w.SetContent(container.NewStack(ground(cPage, "", 0), container.NewBorder(nil, nil, wideAs(218, side), nil, page)))
	u.built, u.builtFor = true, pairsKey(s)
}

func (u *ui) goTo(tab int) {
	u.tab, u.built = tab, false
	u.statusPage(u.calm(u.c.Status()))
}

// face is a round ground with the first letter of a name.
func face(name string, side float32) fyne.CanvasObject {
	first := "?"
	for _, r := range name {
		first = strings.ToUpper(string(r))
		break
	}
	t := whole(first, cOnAccent, side*0.44, true)
	t.Align = fyne.TextAlignCenter
	return container.NewStack(container.NewGridWrap(fyne.NewSquareSize(side), ground(cAccent, "", side/2)), middle(t))
}

// pageOf is a page under its title, as wide as reads well, with something at the right of the title.
func pageOf(title string, right fyne.CanvasObject, in ...fyne.CanvasObject) fyne.CanvasObject {
	if right == nil {
		right = blank()
	}
	head := pad(22, 14, 28, 28, upTo(800, sides(12, blank(), text(title, cText, 22, true), container.New(minHeight{36}, right))))
	return container.NewBorder(head, nil, nil, nil, container.NewVScroll(pad(0, 24, 28, 28, upTo(800, column(14, in...)))))
}

type minHeight struct{ h float32 }

func (l minHeight) MinSize(in []fyne.CanvasObject) fyne.Size {
	s := in[0].MinSize()
	return fyne.NewSize(s.Width, max(s.Height, l.h))
}
func (l minHeight) Layout(in []fyne.CanvasObject, s fyne.Size) { in[0].Resize(s) }

func (u *ui) overviewPage() fyne.CanvasObject {
	p := &u.status
	p.sign = newRing(68)
	p.title = text("", cText, 20, true)
	p.said = words("", cMuted, 14)
	p.facts = text("", cMuted, 13, false)
	p.sync = button(T("Sync now"), "refresh-cw", "plain", func() { u.c.SyncNow() })
	p.open = button(T("Open the folder"), "folder", "main", func() {
		if f := u.c.Settings().Folders; len(f) > 0 {
			u.openFolder(f[0].Local)
		}
	})
	p.open.Hide()
	p.pause = button(T("Pause"), "pause", "plain", nil)
	p.pause.OnTapped = func() {
		if u.c.Settings().Paused || u.c.Status().Resting {
			u.run(func() error { return u.c.Pause(false) })
			return
		}
		at := fyne.CurrentApp().Driver().AbsolutePositionForObject(p.pause)
		popMenu(p.pause, u.pauseMenu(), at.AddXY(0, p.pause.Size().Height+4))
	}
	p.going = column(4)
	p.reviews = column(12)
	p.reviews.Hide()
	p.problems = column(2)
	again := button(T("Try all again"), "refresh-cw", "quiet", func() { u.c.SyncNow() })
	p.problemTop = card(cCard, cBad, 16, column(8, sides(12, icon_("triangle-alert", cBad, 20), text(T("These need your attention"), cText, 15, true), again), p.problems))
	p.recent = column(0)
	all := button(T("See all"), "", "quiet", func() { u.goTo(tabActivity) })
	p.recentAll = card(cCard, cLine, 8, column(2, pad(4, 0, 10, 2, sides(8, blank(), text(T("Recent activity"), cText, 15, true), all)), p.recent))
	p.problemTop.Hide()
	p.recentAll.Hide()
	hero := card(cCard, cLine, 20, column(14,
		sides(18, p.sign, column(4, p.title, p.said, p.facts), blank()),
		p.going, across(8, p.open, p.sync, p.pause)))
	return pageOf(T("Overview"), nil, hero, p.reviews, p.problemTop, p.recentAll)
}

// statusPage brings the parts shown up to date.
func (u *ui) statusPage(st desktop.Status) {
	s := u.c.Settings()
	if !u.built {
		u.buildStatus()
	}
	p := &u.status
	p.nav[tabOverview].Count = attention(st)
	p.nav[tabOverview].Refresh()
	p.storage.SetText(storageText(st.Storage))
	p.storage.Hidden = st.Storage == nil
	p.room.Hidden = st.Storage == nil || st.Storage.Limit == nil || *st.Storage.Limit <= 0
	if !p.room.Hidden {
		full := float64(st.Storage.Used) / float64(*st.Storage.Limit)
		p.room.Colour = cAccent
		if full >= 0.9 {
			p.room.Colour = cBad
		}
		p.room.Value = full
		p.room.Refresh()
	}
	switch u.tab {
	case tabOverview:
		u.showOverview(st, s)
	case tabActivity:
		u.showActivity(st.Recent)
	case tabFolders:
		u.showFolders(st, s)
	}
	// Parts shown or hidden, lines more or fewer: laid out again. Twice, for text learns its height from its width.
	u.w.Content().Refresh()
	u.w.Content().Refresh()
}

// attention is how many things wait for the person.
func attention(st desktop.Status) int {
	n := len(st.Failures)
	for _, f := range st.Folders {
		if f.Review != nil || f.Err != "" && !f.ManyGone {
			n++
		}
	}
	return n
}

func (u *ui) showOverview(st desktop.Status, s desktop.Settings) {
	p := &u.status
	files, size := u.c.Kept()
	l := describe(st, s, files, size)
	p.title.SetText(l.title)
	p.said.SetText(l.said)
	p.said.Hidden = l.said == ""
	p.sign.Set(l.icon, l.fore, l.soft, l.far)
	facts := ""
	switch {
	case st.State == desktop.Syncing && st.Work.Files > 0:
		facts = howItGoes(st)
	case st.State != desktop.Syncing && !st.Last.IsZero():
		facts = fmt.Sprintf(T("Last checked: %s"), when(st.Last, time.Now()))
	}
	p.facts.SetText(facts)
	p.facts.Hidden = facts == ""
	held := s.Paused || st.Resting
	if held != p.pausing {
		p.pausing = held
		p.pause.Icon, p.pause.Kind = "pause", "plain"
		label := T("Pause")
		if held {
			p.pause.Icon, p.pause.Kind, label = "play", "main", T("Resume")
		}
		p.pause.Text = ""
		p.pause.SetText(label)
	}
	p.sync.Hidden = held || st.State == desktop.Syncing
	p.open.Hidden = l.title != T("Sync is on. There are no files yet")
	u.showGoing(st.Going)
	u.showReviews(st)
	u.showProblems(st)
	key := recentKey(st.Recent)
	if key != p.recentFor {
		p.recentFor = key
		p.recent.RemoveAll()
		for _, h := range st.Recent[:min(recentShown, len(st.Recent))] {
			r := u.newHappened()
			r.set(h)
			p.recent.Add(r.row)
		}
		p.recentAll.Hidden = len(st.Recent) == 0
	}
}

// recentShown is how many of the last events the overview lists.
const recentShown = 5

// recentKey changes when the list would say something else: something new, or "5 minutes ago" being 6 now.
func recentKey(recent []desktop.Happened) string {
	if len(recent) == 0 {
		return "none"
	}
	return fmt.Sprint(len(recent), recent[0].At.UnixNano(), recent[0].Path, time.Now().Format("0215:04"))
}

// howItGoes is the pass's work in numbers: 12 of 340 files · 1.2 of 4 GB · 8.4 MB/s · about 3 minutes left.
func howItGoes(st desktop.Status) string {
	parts := []string{fmt.Sprintf(T("%d of %d files"), st.Work.FilesDone, st.Work.Files),
		fmt.Sprintf(T("%s of %s"), howBig(st.Work.BytesDone), howBig(st.Work.Bytes))}
	if st.Speed >= 1 {
		parts = append(parts, fmt.Sprintf(T("%s/s"), howBig(int64(st.Speed))))
	}
	if left := howLong(st.TimeLeft()); left != "" {
		parts = append(parts, left)
	}
	return strings.Join(parts, "  ·  ")
}

// howLong is a time still to wait, rounded: no more is known.
func howLong(d time.Duration) string {
	switch {
	case d <= 0:
		return ""
	case d < time.Minute:
		return T("less than a minute left")
	case d < 90*time.Minute:
		return fmt.Sprintf(T("about %d min left"), int(d.Round(time.Minute)/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf(T("about %d h left"), int(d.Round(time.Hour)/time.Hour))
	}
	return fmt.Sprintf(T("about %d days left"), int(d.Round(24*time.Hour)/(24*time.Hour)))
}

// when is a time for people: just now, 5 min ago, 14:05, yesterday 14:05, 21.12.2026.
func when(at, now time.Time) string {
	ago := now.Sub(at)
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	switch {
	case ago < time.Minute:
		return T("just now")
	case ago < time.Hour:
		return fmt.Sprintf(T("%d min ago"), int(ago/time.Minute))
	case day(at) == day(now):
		return at.Format("15:04")
	case day(at) == day(now.AddDate(0, 0, -1)):
		return fmt.Sprintf(T("yesterday %s"), at.Format("15:04"))
	}
	return at.Format("02.01.2006")
}

func dayOf(at, now time.Time) string {
	switch at.Format("2006-01-02") {
	case now.Format("2006-01-02"):
		return T("Today")
	case now.AddDate(0, 0, -1).Format("2006-01-02"):
		return T("Yesterday")
	}
	return at.Format("02.01.2006")
}

// showGoing lists the files on their way, each with how much of it went.
func (u *ui) showGoing(going []desktop.Transfer) {
	p := &u.status
	key := ""
	for _, g := range going {
		key += fmt.Sprint(g.Up, g.Local, "/", g.Path, "\x00")
	}
	if key != p.goingFor {
		p.goingFor, p.goingRows = key, nil
		p.going.RemoveAll()
		for _, g := range going {
			r := goingRow{newBar(0, cAccent, 4), whole("", cMuted, 12, false)}
			way := "arrow-up"
			if !g.Up {
				way = "arrow-down"
			}
			p.goingRows = append(p.goingRows, r)
			p.going.Add(card(cShell, "", 12, sides(12, filePic(g.Path, false, 34),
				column(6, sides(8, blank(), text(path.Base(g.Path), cText, 14, true), across(5, middle(icon_(way, cAccent, 14)), r.far)), r.bar), blank())))
		}
	}
	p.going.Hidden = len(going) == 0
	for i, g := range going {
		p.goingRows[i].far.SetText(fmt.Sprintf(T("%s of %s"), howBig(g.Done), howBig(g.Size)))
		if g.Size > 0 {
			p.goingRows[i].bar.Set(float64(g.Done) / float64(g.Size))
		}
	}
}

// showReviews asks, for each folder where many files are gone at once, what to do.
func (u *ui) showReviews(st desktop.Status) {
	p := &u.status
	key := ""
	for _, f := range st.Folders {
		if f.Review != nil {
			key += fmt.Sprint(f.Pair.RemoteID, f.Review.Here, f.Review.There, "\x00")
		}
	}
	if key == p.reviewsFor {
		return
	}
	p.reviewsFor = key
	p.reviews.Hidden = key == ""
	p.reviews.RemoveAll()
	for _, f := range st.Folders {
		if f.Review == nil {
			continue
		}
		decide := func(restore bool) {
			u.run(func() error { return u.c.ResolveDeletions(f.Pair.RemoteID, f.Review, restore) })
		}
		del := button(T("Delete them"), "trash-2", "danger", func() {
			dialog.ShowConfirm(T("Delete them on the other side too?"), f.Pair.Local, func(ok bool) {
				if ok {
					decide(false)
				}
			}, u.w)
		})
		back := button(T("Put back"), "history", "main", func() { decide(true) })
		p.reviews.Add(card(cWarnSoft, "", 16, column(10,
			sides(12, icon_("triangle-alert", cWarn, 20), text(fmt.Sprintf(T("Many files are gone from “%s”"), filepath.Base(f.Pair.Local)), cText, 15, true), blank()),
			words(fmt.Sprintf(T("Missing here: %d. Missing on the server: %d. Nothing is deleted until you say so."), f.Review.Here, f.Review.There), cMuted, 14),
			across(8, back, del))))
	}
}

// problemsShown bounds the rows of the files that could not be kept; how many there are is in the title.
const problemsShown = 50

func (u *ui) showProblems(st desktop.Status) {
	p := &u.status
	type item struct {
		file, reason string
		dir          bool
		retry        func()
		does         string
	}
	var items []item
	for _, f := range st.Folders {
		if f.Err != "" && !f.ManyGone {
			it := item{f.Pair.Local, reason(f.Err), true, u.c.SyncNow, T("Try again")}
			if desktop.AsksVaultPassword(f.Err) {
				it.retry, it.does = func() { u.vaultAgain(it.reason) }, T("Enter password…")
			}
			items = append(items, it)
		}
	}
	for _, f := range st.Failures {
		it := item{f.Pair.Local, reason(f.Reason), f.Path == "", func() { u.run(func() error { return u.c.Retry(context.Background(), f) }) }, T("Try again")}
		if f.Path != "" {
			it.file = filepath.Join(f.Pair.Local, filepath.FromSlash(f.Path))
		}
		items = append(items, it)
	}
	key := ""
	for _, it := range items {
		key += it.file + "\x00" + it.reason + "\x01"
	}
	if key == p.problemFor {
		return
	}
	p.problemFor = key
	p.problems.RemoveAll()
	for _, it := range items[:min(problemsShown, len(items))] {
		where := it.file
		if !it.dir {
			where = filepath.Dir(it.file)
		}
		p.problems.Add(newRow(sides(12, filePic(it.file, it.dir, 30),
			column(1, text(filepath.Base(it.file), cText, 14, true), words(it.reason, cBad, 13), text(where, cFaint, 12, false)),
			button(it.does, "", "plain", it.retry)), func() { u.openFolder(where) }, nil))
	}
	p.problemTop.Hidden = len(items) == 0
}

// happened is a row of the activity, filled again as the list scrolls.
type happened struct {
	row  *tapRow
	pic  *sheet
	name *line
	what *line
	at   *line
	sign *pic
	h    desktop.Happened
}

func (u *ui) newHappened() *happened {
	r := &happened{pic: filePic("", false, 32), name: text("", cText, 14, true), what: text("", cMuted, 12.5, false),
		at: whole("", cFaint, 12, false), sign: icon_("arrow-up", cMuted, 14)}
	menu := func() *fyne.Menu { return u.fileMenu(r.h) }
	more := menuButton("", "ellipsis", "quiet", menu)
	r.row = newRow(sides(12, r.pic, column(1, r.name, sides(6, r.sign, r.what, blank())), across(6, middle(r.at), more)),
		func() { u.openFolder(filepath.Dir(r.file())) }, menu)
	return r
}

// file is where it is on this computer now.
func (r *happened) file() string {
	name := r.h.Path
	if r.h.What == desktop.Renamed {
		name = r.h.To
	}
	return filepath.Join(r.h.Local, filepath.FromSlash(name))
}

func (r *happened) set(h desktop.Happened) {
	r.h = h
	icon, colour, what, name := "arrow-up", cAccent, T("Sent to the server"), h.Path
	switch h.What {
	case desktop.Brought:
		icon, colour, what = "arrow-down", cGood, T("Brought here")
	case desktop.Conflicted:
		icon, colour, what = "copy", cWarn, fmt.Sprintf(T("Changed on both sides: yours kept as “%s”"), path.Base(h.To))
	case desktop.Renamed:
		icon, colour, what, name = "pencil", cMuted, fmt.Sprintf(T("Renamed from “%s”"), path.Base(h.Path)), h.To
	case desktop.WentThere:
		icon, colour, what = "trash-2", cBad, T("Deleted here: to the server's trash")
	case desktop.WentHere:
		icon, colour, what = "trash-2", cBad, T("Deleted on the server: to the trash here")
	case desktop.LeftHere:
		icon, colour, what = "cloud", cMuted, T("Gone from this computer, kept on the server")
	}
	r.pic.Set(name, h.Dir || h.What == desktop.LeftHere)
	r.name.SetText(path.Base(name))
	where := filepath.Base(h.Local)
	if d := path.Dir(name); d != "." {
		where += " / " + strings.ReplaceAll(d, "/", " / ")
	}
	r.what.SetText(what + "  ·  " + where)
	r.at.SetText(when(h.At, time.Now()))
	r.sign.Name, r.sign.Colour = icon, colour
	r.sign.Refresh()
}

// fileMenu is what can be done with a file of the activity: here, and on the web.
func (u *ui) fileMenu(h desktop.Happened) *fyne.Menu {
	r := happened{h: h}
	file := r.file()
	m := fyne.NewMenu("")
	add := func(label, icon string, do func()) {
		i := fyne.NewMenuItem(label, do)
		i.Icon = ic(icon, cMuted)
		m.Items = append(m.Items, i)
	}
	if h.What != desktop.WentThere && h.What != desktop.WentHere {
		add(T("Open the file"), "file", func() { u.openFolder(file) })
	}
	add(T("Open its folder"), "folder-open", func() { u.openFolder(filepath.Dir(file)) })
	web := func(label, icon, see string) {
		if addr, err := u.c.WebAddress(file, see); err == nil {
			add(label, icon, func() { u.openWeb(addr) })
		}
	}
	if h.What != desktop.WentThere && h.What != desktop.WentHere {
		web(T("Open on the web"), "globe", desktop.SeeFolder)
		web(T("Share…"), "share-2", desktop.SeeShare)
		web(T("Older versions"), "history", desktop.SeeVersions)
	}
	return m
}

func (u *ui) activityPage() fyne.CanvasObject {
	p := &u.status
	find := widget.NewEntry()
	find.SetPlaceHolder(T("Search by name"))
	find.OnChanged = func(s string) {
		p.find = s
		u.showActivity(u.c.Status().Recent)
	}
	kinds := []struct{ key, label string }{{"", T("All")}, {desktop.Sent, T("Sent")}, {desktop.Brought, T("Brought")}, {"gone", T("Deleted")}, {desktop.Conflicted, T("Both versions kept")}}
	var chips []fyne.CanvasObject
	for _, k := range kinds {
		b := button(k.label, "", "quiet", nil)
		if k.key == "" {
			b.Kind = "chosen"
		}
		b.OnTapped = func() {
			p.filter = k.key
			for _, o := range chips {
				o.(*btn).Kind = "quiet"
				o.Refresh()
			}
			b.Kind = "chosen"
			b.Refresh()
			u.showActivity(u.c.Status().Recent)
		}
		chips = append(chips, b)
	}
	type both struct {
		*fyne.Container
		day *line
		row *happened
	}
	rows := map[fyne.CanvasObject]both{}
	p.list = widget.NewList(func() int { return len(p.shown) }, func() fyne.CanvasObject {
		b := both{day: text("", cMuted, 12.5, true), row: u.newHappened()}
		b.Container = container.NewStack(pad(16, 4, 10, 0, b.day), b.row.row)
		rows[b.Container] = b
		return b.Container
	}, func(i widget.ListItemID, o fyne.CanvasObject) {
		b := rows[o]
		day, isDay := p.shown[i].(string)
		b.Objects[0].(*fyne.Container).Hidden, b.row.row.Hidden = !isDay, isDay
		if isDay {
			b.day.SetText(day)
		} else {
			b.row.set(p.shown[i].(desktop.Happened))
		}
		o.Refresh()
	})
	p.list.HideSeparators = true
	p.empty = container.NewCenter(column(10, container.NewCenter(disc("history", cMuted, cHover, 56)), whole(T("Nothing here yet"), cMuted, 14, false)))
	head := pad(22, 10, 28, 28, upTo(800, column(12, sides(12, blank(), text(T("Activity"), cText, 22, true), wideAs(240, find)), across(4, chips...))))
	return container.NewBorder(head, nil, nil, nil, container.NewStack(pad(0, 10, 18, 18, upTo(820, p.list)), p.empty))
}

func (u *ui) showActivity(recent []desktop.Happened) {
	p := &u.status
	if key := recentKey(recent) + "\x00" + p.filter + "\x00" + p.find; key == p.listFor {
		return
	} else {
		p.listFor = key
	}
	p.shown = activityRows(recent, p.filter, p.find, time.Now())
	p.empty.Hidden = len(p.shown) > 0
	for i, r := range p.shown {
		h := float32(54)
		if _, day := r.(string); day {
			h = 38
		}
		p.list.SetItemHeight(i, h)
	}
	p.list.Refresh()
}

// activityRows is what the activity lists: the events that fit, under the day they were on.
func activityRows(recent []desktop.Happened, filter, find string, now time.Time) []any {
	var out []any
	last := ""
	find = strings.ToLower(strings.TrimSpace(find))
	for _, h := range recent {
		gone := h.What == desktop.WentHere || h.What == desktop.WentThere
		if filter != "" && filter != h.What && !(filter == "gone" && gone) {
			continue
		}
		if find != "" && !strings.Contains(strings.ToLower(h.Path+"\x00"+h.To), find) {
			continue
		}
		if d := dayOf(h.At, now); d != last {
			last = d
			out = append(out, d)
		}
		out = append(out, h)
	}
	return out
}

func (u *ui) foldersPage(s desktop.Settings) fyne.CanvasObject {
	add := button(T("Add a folder"), "plus", "main", func() {
		u.adding, u.built = true, false
		u.w.SetContent(u.choosePage(true))
	})
	var top fyne.CanvasObject = add
	if u.ownLeft() {
		top = across(8, button(T("Back up this computer"), "laptop", "plain", func() {
			u.adding, u.built = true, false
			u.w.SetContent(u.ownPage(func() {
				u.adding, u.built = false, false
				u.refresh()
			}))
		}), add)
	}
	var cards []fyne.CanvasObject
	for _, f := range s.Folders {
		cards = append(cards, u.pairCard(s, f))
	}
	return pageOf(T("Folders"), top, cards...)
}

// pairCard is one pair: the folder's name, where it is on both sides, what is in it, and its buttons.
func (u *ui) pairCard(s desktop.Settings, p desktop.Pair) fyne.CanvasObject {
	parts := pairParts{facts: text("", cMuted, 13, false), state: newRing(20)}
	u.status.pairs[p.RemoteID] = parts
	sealed := p.Sealed()
	onServer, page := host(s.Server)+"  ·  "+p.RemotePath, s.Server+"/folder/"+p.RemoteID
	if sealed {
		p.Way = desktop.InVault // an older version may have written it otherwise
		onServer, page = host(s.Server)+"  ·  "+vaultPlaceSays(p), s.Server+"/vault"
	}
	web := func() { u.openWeb(page) }
	more := menuButton("", "ellipsis", "quiet", func() *fyne.Menu {
		item := func(label, icon string, do func()) *fyne.MenuItem {
			i := fyne.NewMenuItem(label, do)
			i.Icon = ic(icon, cMuted)
			return i
		}
		stop := T("Stop syncing this folder…")
		if p.Way == desktop.Up || sealed {
			stop = T("Stop backing up this folder…")
		}
		m := fyne.NewMenu("", item(T("Open here"), "folder-open", func() { u.openFolder(p.Local) }), item(T("Open on the web"), "globe", web))
		if p.OnDemand {
			m.Items = append(m.Items, item(T("Manage files…"), "cloud-download", func() { u.manageFiles(p.Local) }))
		}
		m.Items = append(m.Items, fyne.NewMenuItemSeparator(), item(stop, "x", func() { u.forget(p) }))
		return m
	})
	open := button(T("Open"), "folder-open", "plain", func() { u.openFolder(p.Local) })
	where := func(icon, s string) fyne.CanvasObject {
		return sides(8, icon_(icon, cFaint, 15), text(s, cMuted, 13, false), blank())
	}
	in := column(14, sides(16, filePic("", true, 44), column(3, text(filepath.Base(p.Local), cText, 16, true),
		sides(7, parts.state, parts.facts, blank())), across(6, open, more)),
		column(5, where("laptop", p.Local), where("server", onServer)))
	if !p.OnDemand || sealed {
		icon, says := waySay(p.Way)
		change := fyne.CanvasObject(blank()) // what is in the vault stays there
		if !sealed {
			change = button(T("Change…"), "", "plain", func() { u.changeWay(p) })
		}
		in.Add(widget.NewSeparator())
		in.Add(sides(12, icon_(icon, cMuted, 20), column(2, text(T("How it works"), cText, 14, true), text(says, cMuted, 13, false)), change))
		if p.Way != desktop.Up && !sealed { // from a backup nothing comes here, whichever folders are there
			var pick *btn
			pick = button(T("Choose folders…"), "", "plain", func() { u.changeFolders(p, pick) })
			in.Add(widget.NewSeparator())
			in.Add(sides(12, icon_("folder", cMuted, 20), column(2, text(T("Folders to sync"), cText, 14, true), text(leftOutSays(s.LeftOut[p.RemoteID]), cMuted, 13, false)), pick))
		}
		in.Add(widget.NewSeparator())
		in.Add(sides(12, icon_("list-filter", cMuted, 20), column(2, text(filesTitle(p.Way), cText, 14, true), text(filesSay(s.Files[p.RemoteID]), cMuted, 13, false)),
			button(T("Choose files…"), "", "plain", func() { u.changeFiles(p) })))
	}
	if runtime.GOOS != "linux" || p.Way == desktop.Up || sealed {
		return card(cCard, cLine, 18, in)
	}
	demand := newToggle(p.OnDemand, nil)
	demand.OnChanged = func(on bool) {
		demand.Disable()
		go func() {
			err := u.c.SetOnDemand(p.RemoteID, on)
			fyne.Do(func() {
				if err != nil {
					u.built = false
					u.refresh()
					dialog.ShowError(err, u.w)
				}
			})
		}()
	}
	said := T("Files are shown here and download when you open them.") + " " + T("While files are on demand, only your account can access this folder.")
	if p.OnDemand {
		said = T("While files are on demand, only your account can access this folder.")
	}
	in.Add(widget.NewSeparator())
	in.Add(sides(12, icon_("cloud-download", cMuted, 20), column(2, text(T("Files on demand"), cText, 14, true), words(said, cMuted, 13)), demand))
	if p.OnDemand {
		in.Add(words(T("Deleted and replaced files can still take up space. Quit KeptBox and show hidden files to find them in .keptbox/trash."), cFaint, 12.5))
	}
	box := &copyBox{row: container.NewVBox()}
	u.copies[p.Local] = box
	in.Add(box.row)
	return card(cCard, cLine, 18, in)
}

// changeFolders asks which folders of a kept one are here, from where they are on the server now.
func (u *ui) changeFolders(p desktop.Pair, pick *btn) {
	pick.Disable()
	go func() {
		out, err := u.c.LeftOutNow(context.Background(), p.RemoteID)
		fyne.Do(func() {
			pick.Enable()
			if err != nil {
				dialog.ShowError(errors.New(said(err)), u.w)
				return
			}
			u.chooseFolders(p.RemoteID, out, func(now []desktop.Out) {
				go func() {
					err := u.c.SetLeftOut(p.RemoteID, now)
					fyne.Do(func() {
						u.built = false
						u.refresh()
						if err != nil {
							dialog.ShowError(errors.New(said(err)), u.w)
						}
					})
				}()
			})
		})
	}()
}

func (u *ui) forget(p desktop.Pair) {
	ask, says := T("Stop syncing this folder?"), T("%s and %s stay as they are; nothing is deleted. They are no longer kept the same.")
	there := p.RemotePath
	if p.Way == desktop.Up || p.Sealed() {
		ask, says = T("Stop backing up this folder?"), T("%s and %s stay as they are; nothing is deleted. New files are no longer sent.")
	}
	if p.Sealed() {
		there = vaultPlaceSays(p)
	}
	dialog.ShowConfirm(ask, fmt.Sprintf(says,
		filepath.Base(p.Local), there), func(ok bool) {
		if ok {
			u.run(func() error {
				if err := u.c.Forget(p.RemoteID); err != nil {
					return err
				}
				if fm, err := desktop.DefaultFileManager(); err == nil {
					return fm.Unmark(p.Local)
				}
				return nil
			})
		}
	}, u.w)
}

func (u *ui) showFolders(st desktop.Status, s desktop.Settings) {
	for root, box := range u.copies {
		shown, away := u.c.SafetyCopies(root), u.c.LockedAway(root)
		if shown == box.shown && away == box.away {
			continue
		}
		box.shown, box.away = shown, away
		box.row.RemoveAll()
		if away != nil {
			box.row.Add(u.copyRow(lockedWords, away.Paths(), away.Bytes(), func() {
				u.run(func() error { return u.c.RemoveLockedAway(context.Background(), away) })
			}))
		}
		if shown != nil {
			box.row.Add(u.copyRow(safetyWords, shown.Paths(), shown.Bytes(), func() {
				u.run(func() error { return u.c.RemoveCopies(shown) })
			}))
		}
	}
	for _, p := range s.Folders {
		parts, ok := u.status.pairs[p.RemoteID]
		if !ok {
			continue
		}
		files, size, online := u.c.KeptIn(p.RemoteID)
		facts := fmt.Sprintf(T("%d files, %s"), files, howBig(size))
		if online > 0 {
			facts += "  ·  " + fmt.Sprintf(T("%d only on the server"), online)
		}
		icon, fore, soft := "check", cGood, cGoodSoft
		wrong := false
		for _, f := range st.Failures {
			wrong = wrong || f.Pair.RemoteID == p.RemoteID
		}
		for _, f := range st.Folders {
			wrong = wrong || f.Pair.RemoteID == p.RemoteID && (f.Err != "" || f.Review != nil)
		}
		switch {
		case s.Paused || st.Resting:
			icon, fore, soft = "pause", cMuted, cHover
		case st.State == desktop.Syncing && st.Doing == p.Local:
			icon, fore, soft = "refresh-cw", cAccent, cAccentSoft
		case wrong:
			icon, fore, soft = "x", cBad, cBadSoft
		}
		parts.state.Set(icon, fore, soft, 2)
		parts.facts.SetText(facts)
	}
}

// setting is a line of the settings: what it is, what it does, and its control.
func setting(icon, name, what string, control fyne.CanvasObject) fyne.CanvasObject {
	mid := column(2, text(name, cText, 14, true))
	if what != "" {
		mid.Add(words(what, cMuted, 13))
	}
	return pad(12, 12, 16, 16, sides(14, icon_(icon, cMuted, 20), mid, control))
}

// group is a card of settings, one under the other, under its name.
func group(name string, in ...fyne.CanvasObject) fyne.CanvasObject {
	lines := column(0)
	for i, o := range in {
		if i > 0 {
			lines.Add(pad(0, 0, 50, 0, widget.NewSeparator()))
		}
		lines.Add(o)
	}
	return column(8, pad(4, 0, 4, 0, text(name, cMuted, 13, true)), card(cCard, cLine, 0, lines))
}

// speeds are the limits to choose from, in kB a second.
var speeds = []int{0, 250, 500, 1000, 2000, 5000, 10000, 25000, 50000}

func (u *ui) settingsPage(s desktop.Settings) fyne.CanvasObject {
	signOut := button(T("Sign out"), "log-out", "danger", func() {
		dialog.ShowConfirm(T("Sign out?"), T("Nothing is deleted, here or on the server. The sync stops until you sign in again."), func(ok bool) {
			if ok {
				u.run(u.c.SignOut)
			}
		}, u.w)
	})
	account := pad(14, 14, 16, 16, sides(14, face(s.Username, 40), column(2, text(s.Username, cText, 15, true), text(s.Server, cMuted, 13, false)), signOut))
	// With the computer (K1807): in the tray at sign-in, without the window.
	startUp := newToggle(desktop.StartsWithTheComputer(), nil)
	startUp.OnChanged = func(on bool) {
		program, err := desktop.Program()
		if err == nil {
			err = desktop.SetStartWithTheComputer(on, program)
		}
		if err == nil {
			err = u.c.StartChosen()
		}
		if err != nil {
			startUp.On = !on
			startUp.Refresh()
			dialog.ShowError(err, u.w)
		}
	}
	general := []fyne.CanvasObject{setting("power", T("Start with the computer"), T("In the background, without this window."), startUp)}
	// In Dolphin (K1818, ADR 0046): what is kept marked, the menu, KeptBox in the sidebar. Linux's for now.
	if runtime.GOOS == "linux" {
		note := words("", cFaint, 12.5)
		note.Hide()
		inDolphin := newToggle(s.InFileManager, func(on bool) {
			if err := u.c.SetInFileManager(on); err != nil {
				dialog.ShowError(err, u.w)
			}
			u.inFileManager(on, note)
		})
		if s.InFileManager {
			u.inFileManager(true, note) // again: the folders may have changed
		}
		row := setting("folder", T("Show in Dolphin"), T("Marks what is kept, and adds KeptBox to the right-click and Share menus."), inDolphin)
		general = append(general, column(0, row, pad(0, 0, 50, 16, note)))
	}
	general = append(general, u.fileManagerRows(s)...)
	if s.RestOnBattery || desktop.HasBattery() {
		rest := newToggle(s.RestOnBattery, nil)
		rest.OnChanged = func(on bool) {
			if err := u.c.SetRestOnBattery(on); err != nil {
				rest.On = !on
				rest.Refresh()
				dialog.ShowError(err, u.w)
			}
		}
		general = append(general, setting("battery-charging", T("Pause on battery"), T("Sync goes on when the computer is plugged in."), rest))
	}
	looks := []string{"", "light", "dark"}
	labels := []string{T("As the system"), T("Light"), T("Dark")}
	look := widget.NewSelect(labels, nil)
	for i, l := range looks {
		if l == u.a.Preferences().String("look") {
			look.SetSelectedIndex(i)
		}
	}
	look.OnChanged = func(string) {
		l := looks[look.SelectedIndex()]
		u.a.Preferences().SetString("look", l)
		u.a.Settings().SetTheme(keptTheme{look: l})
	}
	general = append(general, setting("sun-moon", T("Appearance"), "", wideAs(190, look)))
	limit := func(now int, set func(int)) fyne.CanvasObject {
		all := speeds
		var names []string
		at := -1
		for i, k := range all {
			if k == now {
				at = i
			}
			name := T("No limit")
			if k > 0 {
				name = fmt.Sprintf(T("%s/s"), howBig(int64(k)*1000))
			}
			names = append(names, name)
		}
		pick := widget.NewSelect(names, nil)
		if at >= 0 {
			pick.SetSelectedIndex(at)
		} else { // written in the settings file by hand
			pick.PlaceHolder = fmt.Sprintf(T("%s/s"), howBig(int64(now)*1000))
		}
		pick.OnChanged = func(string) { set(all[pick.SelectedIndex()]) }
		return wideAs(190, pick)
	}
	speed := func(up, down int) {
		if err := u.c.SetLimits(up, down); err != nil {
			dialog.ShowError(err, u.w)
		}
	}
	network := []fyne.CanvasObject{
		setting("arrow-up", T("Upload speed"), T("The most it may take, so that others on the line are not slowed down."), limit(s.UpLimit, func(k int) { speed(k, u.c.Settings().DownLimit) })),
		setting("arrow-down", T("Download speed"), "", limit(s.DownLimit, func(k int) { speed(u.c.Settings().UpLimit, k) })),
	}
	about := setting("info", "KeptBox", built(version.Version, version.Commit), button(T("Open on the web"), "globe", "plain", func() { u.openWeb(s.Server) }))
	abouts := []fyne.CanvasObject{about}
	if u.ups != nil {
		u.lookSaid = words(u.lookedSo(), cMuted, 13)
		now := button(T("Look now"), "refresh-cw", "plain", func() {
			u.lookSaid.SetText(T("Looking…"))
			u.c.LookNow()
		})
		newest := pad(0, 14, 50, 16, sides(14, blank(), u.lookSaid, now))
		if s.NoUpdates {
			newest.Hide()
		}
		look := newToggle(!s.NoUpdates, nil)
		look.OnChanged = func(on bool) {
			if err := u.c.SetUpdates(on); err != nil {
				look.On = !on
				look.Refresh()
				dialog.ShowError(err, u.w)
				return
			}
			if on {
				newest.Show()
			} else {
				newest.Hide()
			}
		}
		abouts = append(abouts, column(0, setting("refresh-cw", T("Look for new versions"), T("Once a day, on GitHub. Nothing is installed by itself."), look), newest))
	}
	return pageOf(T("Settings"), nil, group(T("Account"), account), group(T("General"), general...), group(T("Network"), network...), group(T("About"), abouts...))
}

// fileManagerRows are the settings for the Finder and for File Explorer (ADR 0091).
func (u *ui) fileManagerRows(s desktop.Settings) []fyne.CanvasObject {
	var rows []fyne.CanvasObject
	if canMark {
		note := words("", cFaint, 12.5)
		note.Hide()
		say := func(text string) {
			note.SetText(text)
			if text == "" {
				note.Hide()
			} else {
				note.Show()
			}
		}
		marks := newToggle(s.InFileManager, nil)
		marks.OnChanged = func(on bool) {
			err := u.c.SetInFileManager(on)
			if err == nil {
				err = u.allowMarks(on, true, say)
			}
			if err != nil {
				u.c.SetInFileManager(!on)
				marks.On = !on
				marks.Refresh()
				dialog.ShowError(err, u.w)
			}
		}
		if s.InFileManager {
			u.allowMarks(true, false, say)
		}
		row := setting("circle-check", T("Status icons on files"), T("Each file shows whether it is on the server or on its way."), marks)
		rows = append(rows, column(0, row, pad(0, 0, 50, 16, note)))
	}
	if _, can := sidebar(); can {
		beside := newToggle(s.InSidebar, nil)
		beside.OnChanged = func(on bool) {
			err := u.c.SetInSidebar(on)
			if err == nil {
				err = u.keepSidebar(false)
			}
			if err != nil {
				u.c.SetInSidebar(!on)
				beside.On = !on
				beside.Refresh()
				dialog.ShowError(err, u.w)
			}
		}
		what := T("Your KeptBox folders in the Finder’s sidebar.")
		if runtime.GOOS == "windows" {
			what = T("KeptBox in File Explorer, beside your disks.")
		}
		rows = append(rows, setting("hard-drive", T("Show like a disk"), what, beside))
	}
	if canShare {
		share := newToggle(inShareMenu(), nil)
		share.OnChanged = func(on bool) {
			if err := setShareMenu(on); err != nil {
				share.On = !on
				share.Refresh()
				dialog.ShowError(err, u.w)
			}
		}
		rows = append(rows, setting("share-2", T("KeptBox in the Share menu"), T("Upload any file from the Finder, wherever it is."), share))
	}
	return rows
}

// keepSidebar has the file manager's places be as the settings say; afresh: put there again too.
func (u *ui) keepSidebar(afresh bool) error {
	bar, can := sidebar()
	if !can {
		return nil
	}
	bar.Again = bar.Again && afresh
	return u.c.KeepSidebar(bar)
}

// settle does for this computer what the kept folders ask for: it starts with the computer, and they are among the file manager's places.
func (u *ui) settle(afresh bool) {
	if u.program != "" {
		if err := u.c.StartByItself(func() error { return desktop.SetStartWithTheComputer(true, u.program) }); err != nil {
			log.Printf("starting with the computer: %v", err)
		}
		if err := u.keepSidebar(afresh); err != nil {
			log.Printf("the file manager's places: %v", err)
		}
	}
}

// built is which KeptBox this is: the version, and the commit where that says more.
func built(v, commit string) string {
	if commit == "" || commit == "unknown" || strings.HasPrefix(v, commit) {
		return v
	}
	return v + " (" + commit + ")"
}

// inWords is a state for the person: a title, a line under it, its sign, and how far (see ring).
type inWords struct {
	title, said, icon string
	fore, soft        fyne.ThemeColorName
	far               float64
}

func describe(st desktop.Status, s desktop.Settings, files int, size int64) inWords {
	bad := func(title, said string) inWords { return inWords{title, said, "x", cBad, cBadSoft, 2} }
	good := func(title, said string) inWords { return inWords{title, said, "check", cGood, cGoodSoft, 2} }
	if len(st.Failures) > 0 && (st.State == desktop.Idle || st.State == desktop.Trouble && st.Err == "") {
		w := bad(T("Some files are not synced"), fmt.Sprintf(T("Files needing attention: %d"), len(st.Failures)))
		w.icon = "triangle-alert"
		return w
	}
	switch st.State {
	case desktop.Syncing:
		w := inWords{T("Syncing"), "", "refresh-cw", cAccent, cAccentSoft, -1}
		switch {
		case st.Work.Bytes > 0:
			w.far = float64(st.Work.BytesDone) / float64(st.Work.Bytes)
		case st.Work.Files > 0:
			w.far = float64(st.Work.FilesDone) / float64(st.Work.Files)
		case st.Total > 0:
			w.title = T("Checking your files")
			w.said = fmt.Sprintf(T("%d of %d · %s"), st.Done, st.Total, filepath.Base(st.Doing))
			w.far = float64(st.Done) / float64(st.Total)
		default:
			w.title = T("Checking your files")
		}
		return w
	case desktop.Paused:
		if st.Resting && !s.Paused {
			return inWords{T("Paused on battery"), T("It goes on when the computer is plugged in."), "battery-charging", cMuted, cHover, 2}
		}
		said := T("Nothing goes until you resume.")
		if s.PausedUntil != 0 {
			at := time.UnixMilli(s.PausedUntil)
			said = fmt.Sprintf(T("It goes on by itself at %s."), at.Format("15:04"))
			if at.Format("02") != time.Now().Format("02") {
				said = fmt.Sprintf(T("It goes on by itself at %s."), at.Format("15:04, 02.01.2006"))
			}
		}
		return inWords{T("Paused"), said, "pause", cMuted, cHover, 2}
	case desktop.NeedsYou:
		return inWords{T("Needs you"), T("Sync has stopped for the folders below. Choose what to do with the missing files."), "triangle-alert", cWarn, cWarnSoft, 2}
	case desktop.Trouble:
		if desktop.AsksVaultPassword(st.Err) { // it does not go by itself
			return bad(T("The vault needs its password"), reason(st.Err))
		}
		return bad(T("Cannot sync now"), fmt.Sprintf(T("%s It tries again by itself."), sentence(reason(st.Err))))
	}
	for _, p := range s.Folders {
		if p.OnDemand {
			return good(T("Up to date"), fmt.Sprintf(T("%d files on this device (%s). Online files download when opened."), files, howBig(size)))
		}
	}
	if files > 0 { // the person's question: is it backed up? (K1819)
		return good(T("All kept"), fmt.Sprintf(T("%d files, %s: the same here and on your server."), files, howBig(size)))
	}
	if len(s.Folders) > 0 && !st.Last.IsZero() { // "Up to date" looked as if nothing had begun
		says := T("Put files into %s and they go to your server. What is added there comes here.")
		if s.Folders[0].Way == desktop.Up || s.Folders[0].Sealed() {
			says = T("Put files into %s and they go to your server.")
		}
		return inWords{T("Sync is on. There are no files yet"), fmt.Sprintf(says, s.Folders[0].Local), "folder", cAccent, cAccentSoft, 2}
	}
	return good(T("Up to date"), T("Both folders are the same."))
}

// sentence ends s with a full stop, once.
func sentence(s string) string {
	s = strings.TrimRight(s, ". ")
	if s == "" {
		return ""
	}
	return s + "."
}
