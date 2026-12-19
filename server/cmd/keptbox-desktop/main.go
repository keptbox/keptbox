// Command keptbox-desktop keeps a folder on this computer the same as a folder on a KeptBox server, both
// ways, with a window and a tray icon (ADR 0033, ADR 0045). The sync itself is internal/desktop.
package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"image/color"
	"log"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	fdesktop "fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

//go:embed icon.svg
var iconSVG []byte

var icon = fyne.NewStaticResource("keptbox.svg", iconSVG)

func main() {
	path, err := desktop.SettingsPath()
	if err != nil {
		log.Fatal(err)
	}
	c, err := desktop.Open(path)
	if err != nil {
		log.Fatal(err)
	}
	hidden := len(os.Args) > 1 && os.Args[1] == "--hidden"
	// The file manager's socket (K1815) is also how a second KeptBox knows the first: two would sync the
	// same folders at once. The second asks the first to show its window, and ends.
	var marks net.Listener
	if sock, err := desktop.SocketPath(); err == nil {
		marks, err = desktop.Listen(sock)
		if errors.Is(err, desktop.ErrRunning) {
			if hidden || desktop.Ask(sock, "show") == nil {
				return
			}
			log.Fatal("KeptBox is already running")
		}
		if err != nil {
			log.Printf("no marks in the file manager: %v", err)
		}
	}
	a := app.NewWithID("app.keptbox.desktop")
	u := newUI(a, c)
	c.Show = func() {
		fyne.Do(func() {
			u.w.Show()
			u.w.RequestFocus()
		})
	}
	c.OpenURL = func(addr string) { // the file manager's menu (K1817): the web app, where the file is
		if to, err := url.Parse(addr); err == nil {
			a.OpenURL(to)
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	c.ActionError = func(err error) {
		fyne.Do(func() { a.SendNotification(fyne.NewNotification(T("KeptBox needs you"), said(err))) })
	}
	done := make(chan struct{})
	go func() { defer close(done); c.Run(ctx) }()
	defer func() { stop(); <-done }()
	if marks != nil {
		go c.Serve(ctx, marks)
	}
	if hidden {
		a.Run() // started with the computer: in the tray only
		return
	}
	u.w.ShowAndRun()
}

// newUI makes the window and the tray for a client.
func newUI(a fyne.App, c *desktop.Client) *ui {
	a.SetIcon(icon)
	a.Settings().SetTheme(keptTheme{})
	w := a.NewWindow("KeptBox")
	w.SetIcon(icon)
	w.Resize(fyne.NewSize(460, 640))
	u := &ui{a: a, w: w, c: c}
	w.SetCloseIntercept(func() { w.Hide() }) // it goes on in the tray
	if desk, ok := a.(fdesktop.App); ok {
		desk.SetSystemTrayIcon(icon)
		u.tray(desk)
	}
	c.OnChange(func(st desktop.Status) {
		fyne.Do(func() {
			u.notify(st)
			u.refresh()
		})
	})
	u.refresh()
	return u
}

type ui struct {
	a         fyne.App
	w         fyne.Window
	c         *desktop.Client
	page      desktop.State
	desk      fdesktop.App
	built     bool          // the status page is on the window, its parts made
	builtFor  string        // for these pairs
	adding    bool          // the page to add a folder is on the window
	recentFor string        // the recent list shown: made again only when it changes
	tab       int           // the status page's tab shown, kept when it is made again
	trayState desktop.State // the state the tray's icon shows
	// What the person was last told of, by a notification.
	toldPass  time.Time
	toldState desktop.State
}

// notify tells the person, outside the window, what needs them: both versions of a file kept (a
// conflict), and many files gone at once. Once each.
func (u *ui) notify(st desktop.Status) {
	if st.State == desktop.NeedsYou && u.toldState != desktop.NeedsYou {
		u.a.SendNotification(fyne.NewNotification(T("KeptBox needs you"), T("Many files are gone from one side at once. Open KeptBox to say whether you deleted them.")))
	}
	u.toldState = st.State
	if st.Last.IsZero() || !st.Last.After(u.toldPass) {
		return
	}
	u.toldPass = st.Last
	if n := st.Report.Conflicts; n > 1 {
		u.a.SendNotification(fyne.NewNotification(T("Both versions kept"),
			fmt.Sprintf(T("%d files were changed here and on the server. Both versions of each are kept."), n)))
	} else if n == 1 {
		for _, h := range st.Recent { // the newest first: this pass's
			if h.What == desktop.Conflicted {
				u.a.SendNotification(fyne.NewNotification(T("Both versions kept"),
					fmt.Sprintf(T("%s was changed here and on the server. Both are kept: yours as “%s”."), path.Base(h.Path), path.Base(h.To))))
				return
			}
		}
	}
}

// pairsKey says which pairs the status page was made for.
func pairsKey(s desktop.Settings) string {
	var k []string
	for _, p := range s.Folders {
		k = append(k, p.RemoteID+"\x00"+p.Local, fmt.Sprint(p.OnDemand))
	}
	return strings.Join(k, "\x01")
}

func (u *ui) tray(desk fdesktop.App) {
	u.desk = desk
	u.trayMenu()
}

func (u *ui) trayMenu() {
	if u.desk == nil {
		return
	}
	st, s := u.c.Status(), u.c.Settings()
	pause := fyne.NewMenuItem(T("Pause"), func() { u.c.Pause(true) })
	if s.Paused {
		pause = fyne.NewMenuItem(T("Resume"), func() { u.c.Pause(false) })
	}
	items := []*fyne.MenuItem{
		fyne.NewMenuItem(trayLine(st), nil),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem(T("Open KeptBox"), func() { u.w.Show(); u.w.RequestFocus() }),
	}
	for _, p := range s.Folders {
		local := p.Local
		items = append(items, fyne.NewMenuItem(fmt.Sprintf(T("Open %s"), filepath.Base(local)), func() { u.openFolder(local) }))
	}
	if len(s.Folders) > 0 {
		items = append(items, fyne.NewMenuItem(T("Sync now"), func() { u.c.SyncNow() }), pause)
	}
	items[0].Disabled = true
	u.desk.SetSystemTrayMenu(fyne.NewMenu("KeptBox", items...)) // Quit is added by Fyne
	if badge := trayBadge(st); badge != u.trayState {
		u.trayState = badge
		u.desk.SetSystemTrayIcon(trayIcon(badge))
	}
}

// trayIcon is the icon with a badge that says the state at a glance (K1819): kept, going, needs you or
// cannot, paused. Drawn into the icon's own SVG.
func trayIcon(state desktop.State) fyne.Resource {
	badge := ""
	switch state {
	case desktop.Idle:
		badge = `<circle cx="24" cy="24" r="7.5" fill="#1f9d55" stroke="#fff" stroke-width="1.5"/>` +
			`<path d="M20.6 24.2l2.3 2.3 4.5-4.6" fill="none" stroke="#fff" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>`
	case desktop.Syncing:
		badge = `<circle cx="24" cy="24" r="7.5" fill="#1a73e8" stroke="#fff" stroke-width="1.5"/>` +
			`<path d="M27.3 24.6a3.4 3.4 0 1 1-1-3" fill="none" stroke="#fff" stroke-width="1.8" stroke-linecap="round"/>` +
			`<path d="M27 19.6v2.6h-2.6" fill="none" stroke="#fff" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>`
	case desktop.NeedsYou, desktop.Trouble, desktop.SignedOut:
		badge = `<circle cx="24" cy="24" r="7.5" fill="#d64545" stroke="#fff" stroke-width="1.5"/>` +
			`<path d="M24 20.4v4.4" stroke="#fff" stroke-width="2.2" stroke-linecap="round"/><circle cx="24" cy="27.6" r="1.2" fill="#fff"/>`
	case desktop.Paused:
		badge = `<circle cx="24" cy="24" r="7.5" fill="#6b7280" stroke="#fff" stroke-width="1.5"/>` +
			`<path d="M22.3 21.3v5.4M25.7 21.3v5.4" stroke="#fff" stroke-width="2" stroke-linecap="round"/>`
	default:
		return icon
	}
	svg := strings.Replace(string(iconSVG), "</svg>", badge+"</svg>", 1)
	return fyne.NewStaticResource("keptbox-"+string(state)+".svg", []byte(svg))
}

func trayBadge(st desktop.Status) desktop.State {
	if len(st.Failures) > 0 {
		return desktop.Trouble
	}
	for _, f := range st.Folders {
		if f.ManyGone {
			return desktop.NeedsYou
		}
	}
	return st.State
}

func trayLine(st desktop.Status) string {
	if len(st.Failures) > 0 {
		return fmt.Sprintf(T("Files needing attention: %d"), len(st.Failures))
	}
	switch st.State {
	case desktop.Idle:
		return T("Up to date")
	case desktop.Syncing:
		return T("Syncing…")
	case desktop.Paused:
		return T("Paused")
	case desktop.NeedsYou:
		return T("Needs you: many files are gone")
	case desktop.Trouble:
		return T("Cannot sync now")
	case desktop.SignedOut:
		return T("Not signed in")
	}
	return T("Choose the folders")
}

// refresh draws the page the client's state wants: sign in, choose the folders, or how it goes.
func (u *ui) refresh() {
	st := u.c.Status()
	u.trayMenu()
	page := st.State
	switch page {
	case desktop.Idle, desktop.Syncing, desktop.Paused, desktop.NeedsYou, desktop.Trouble:
		page = desktop.Idle // one page for all of them, kept, its parts brought up to date
	}
	if page == u.page && page == desktop.Idle && u.adding {
		return // adding a folder: the page stays until done or cancelled
	}
	if page == u.page && page == desktop.Idle && u.builtFor == pairsKey(u.c.Settings()) {
		u.statusPage(st) // only its parts change
		return
	}
	u.page = page
	u.built, u.adding = false, false
	switch page {
	case desktop.SignedOut:
		u.w.SetContent(u.frame(u.signInPage(T(st.Err))))
	case desktop.Choosing:
		u.w.SetContent(u.frame(u.choosePage(false)))
	default:
		u.statusPage(st)
	}
}

// frame puts the KeptBox header above a page.
func (u *ui) frame(page fyne.CanvasObject) fyne.CanvasObject {
	logo := canvas.NewImageFromResource(icon)
	logo.SetMinSize(fyne.NewSize(28, 28))
	logo.FillMode = canvas.ImageFillContain
	title := canvas.NewText("KeptBox", theme.Color(theme.ColorNameForeground))
	title.TextSize = 20
	title.TextStyle = fyne.TextStyle{Bold: true}
	header := container.NewHBox(logo, title)
	return container.NewPadded(container.NewBorder(container.NewVBox(header, widget.NewSeparator()), nil, nil, nil, page))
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
	errLine := widget.NewLabel(why)
	errLine.Importance = widget.DangerImportance
	errLine.Wrapping = fyne.TextWrapWord
	var go_ *widget.Button
	go_ = widget.NewButtonWithIcon(T("Sign in"), theme.LoginIcon(), func() {
		go_.Disable()
		errLine.SetText("")
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err := u.c.SignIn(ctx, server.Text, login.Text, password.Text, "")
			fyne.Do(func() {
				go_.Enable()
				if desktop.NeedsCode(err) {
					// The password was right and the account has two-step sign-in: now, and only now, the code.
					u.w.SetContent(u.frame(u.codePage(server.Text, login.Text, password.Text)))
					return
				}
				if err != nil {
					errLine.SetText(said(err))
				}
			})
		}()
	})
	go_.Importance = widget.HighImportance
	password.OnSubmitted = func(string) { go_.OnTapped() }
	// Lines broken by hand: a wrapped label in a column is measured before it wraps, and overlaps.
	intro := widget.NewLabel(T("Keep a folder of this computer the same\nas a folder on your KeptBox server."))
	form := widget.NewForm(
		widget.NewFormItem(T("Server"), server),
		widget.NewFormItem(T("Name"), login),
		widget.NewFormItem(T("Password"), password),
	)
	return container.NewVBox(intro, form, errLine, container.NewHBox(layout.NewSpacer(), go_))
}

// codePage is the second step of signing in, shown only to an account with two-step sign-in on. The password
// is kept in memory for this page alone, to send again with the code.
func (u *ui) codePage(server, login, password string) fyne.CanvasObject {
	code := widget.NewEntry()
	code.SetPlaceHolder("123456")
	errLine := widget.NewLabel("")
	errLine.Importance = widget.DangerImportance
	errLine.Wrapping = fyne.TextWrapWord
	var go_ *widget.Button
	go_ = widget.NewButtonWithIcon(T("Sign in"), theme.LoginIcon(), func() {
		go_.Disable()
		errLine.SetText("")
		typed := strings.TrimSpace(code.Text)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err := u.c.SignIn(ctx, server, login, password, typed)
			fyne.Do(func() {
				go_.Enable()
				if err != nil {
					errLine.SetText(said(err))
					code.SetText("")
				}
			})
		}()
	})
	go_.Importance = widget.HighImportance
	code.OnSubmitted = func(string) { go_.OnTapped() }
	back := widget.NewButtonWithIcon(T("Back"), theme.NavigateBackIcon(), func() {
		u.w.SetContent(u.frame(u.signInPage("")))
	})
	intro := widget.NewLabel(T("Two-step sign-in is on for this account.\nEnter the code from your authenticator app,\nor one of your recovery codes."))
	form := widget.NewForm(widget.NewFormItem(T("Code"), code))
	return container.NewVBox(intro, form, errLine, container.NewHBox(back, layout.NewSpacer(), go_))
}

// said is an error in words for the person.
func said(err error) string {
	var a *desktop.APIError
	switch {
	case desktop.BadCode(err):
		return T("That code is not right. Codes change every 30 seconds: try the one shown now.")
	case desktop.NeedsCode(err):
		return T("Enter the code from your authenticator app.")
	case asAPI(err, &a) && a.Status == 401:
		return T("Wrong name or password.")
	case asAPI(err, &a) && a.Status == 429:
		return T("Too many tries. Wait a minute and try again.")
	case asAPI(err, &a) && a.Message != "":
		return TS(a.Message)
	case errors.Is(err, desktop.ErrOverlapHere):
		return T("That folder is in a folder already kept the same, or holds one. Choose another.")
	case errors.Is(err, desktop.ErrOverlapThere):
		return T("That server folder is in a folder already kept the same, or holds one. Choose another.")
	case errors.Is(err, desktop.ErrNoFolder):
		return T("That folder is not there.")
	case strings.Contains(err.Error(), "no such host"), strings.Contains(err.Error(), "connection refused"):
		return T("The server cannot be reached. Check its address.")
	}
	return err.Error()
}

func asAPI(err error, a **desktop.APIError) bool {
	for e := err; e != nil; {
		if v, ok := e.(*desktop.APIError); ok {
			*a = v
			return true
		}
		u, ok := e.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		e = u.Unwrap()
	}
	return false
}

// choosePage asks for a pair: the first (with a folder ready on both sides), or another (both chosen).
func (u *ui) choosePage(another bool) fyne.CanvasObject {
	s := u.c.Settings()
	home, _ := os.UserHomeDir()
	local := filepath.Join(home, "KeptBox")
	remoteID, remotePath := "", ""
	localLine := widget.NewLabel(local)
	localLine.Wrapping = fyne.TextWrapBreak
	remoteLine := widget.NewLabel(fmt.Sprintf(T("A new folder “%s” in My files"), s.Device))
	if another {
		local = ""
		localLine.SetText(T("Not chosen yet"))
		remoteLine.SetText(T("Not chosen yet"))
	}
	var start *widget.Button
	ready := func() {
		if another && (local == "" || remoteID == "") {
			start.Disable()
		} else {
			start.Enable()
		}
	}
	pickLocal := widget.NewButtonWithIcon(T("Choose…"), theme.FolderOpenIcon(), func() {
		dialog.ShowFolderOpen(func(l fyne.ListableURI, err error) {
			if err == nil && l != nil {
				local = l.Path()
				localLine.SetText(local)
				ready()
			}
		}, u.w)
	})
	pickRemote := widget.NewButtonWithIcon(T("Choose…"), theme.FolderOpenIcon(), func() {
		u.serverFolders(func(id, path string) {
			remoteID, remotePath = id, path
			remoteLine.SetText(path)
			ready()
		})
	})
	errLine := widget.NewLabel("")
	errLine.Importance = widget.DangerImportance
	errLine.Wrapping = fyne.TextWrapWord
	demand := widget.NewCheck(T("Files on demand"), nil)
	if runtime.GOOS != "linux" {
		demand.Hide()
	}
	start = widget.NewButtonWithIcon(T("Start syncing"), theme.MediaPlayIcon(), nil)
	start.Importance = widget.HighImportance
	start.OnTapped = func() {
		on := demand.Checked
		start.Disable()
		go func() {
			err := func() error {
				if err := os.MkdirAll(local, 0o755); err != nil {
					return err
				}
				id, path := remoteID, remotePath
				if id == "" { // the computer's own folder in My files, made now
					r := u.c.Remote()
					root, err := r.Root(context.Background())
					if err != nil {
						return err
					}
					n, err := r.Mkdir(context.Background(), root, s.Device)
					if err != nil {
						return err
					}
					id, path = n.ID, T("My files")+" / "+n.Name
				}
				return u.c.ChooseMode(local, id, path, on)
			}()
			fyne.Do(func() {
				start.Enable()
				if err != nil {
					errLine.SetText(said(err))
					return
				}
				if another {
					u.adding, u.built = false, false
					u.refresh()
				}
			})
		}()
	}
	ready()
	signOut := widget.NewButton(T("Sign out"), func() { u.run(u.c.SignOut) })
	signOut.Importance = widget.LowImportance
	left := fyne.CanvasObject(signOut)
	if another {
		left = widget.NewButton(T("Cancel"), func() {
			u.adding, u.built = false, false
			u.refresh()
		})
	}
	intro := widget.NewLabel(T("Choose the folder here and the folder on your\nserver that are kept the same. What is in\neither goes to the other."))
	return container.NewVBox(intro,
		widget.NewCard("", T("On this computer"), container.NewBorder(nil, nil, nil, pickLocal, localLine)),
		widget.NewCard("", fmt.Sprintf(T("On %s"), host(s.Server)), container.NewBorder(nil, nil, nil, pickRemote, remoteLine)), demand,
		errLine,
		container.NewHBox(left, layout.NewSpacer(), start))
}

func host(server string) string {
	if u, err := url.Parse(server); err == nil && u.Host != "" {
		return u.Host
	}
	return T("the server")
}

// serverFolders lets the person walk their folders on the server and pick one.
func (u *ui) serverFolders(picked func(id, path string)) {
	r := u.c.Remote()
	type at struct{ id, name string }
	var trail []at
	var folders []desktop.Node
	list := widget.NewList(func() int { return len(folders) },
		func() fyne.CanvasObject {
			return container.NewHBox(widget.NewIcon(theme.FolderIcon()), widget.NewLabel(""))
		},
		func(i widget.ListItemID, o fyne.CanvasObject) {
			o.(*fyne.Container).Objects[1].(*widget.Label).SetText(folders[i].Name)
		})
	where := widget.NewLabel("")
	var load func()
	load = func() {
		go func() {
			kids, err := r.Children(context.Background(), trail[len(trail)-1].id)
			fyne.Do(func() {
				if err != nil {
					dialog.ShowError(err, u.w)
					return
				}
				folders = folders[:0]
				for _, n := range kids {
					if n.IsDir() {
						folders = append(folders, n)
					}
				}
				names := []string{}
				for _, t := range trail {
					names = append(names, t.name)
				}
				where.SetText(strings.Join(names, " / "))
				list.UnselectAll()
				list.Refresh()
			})
		}()
	}
	list.OnSelected = func(i widget.ListItemID) {
		trail = append(trail, at{folders[i].ID, folders[i].Name})
		load()
	}
	up := widget.NewButtonWithIcon("", theme.NavigateBackIcon(), func() {
		if len(trail) > 1 {
			trail = trail[:len(trail)-1]
			load()
		}
	})
	content := container.NewBorder(container.NewBorder(nil, nil, up, nil, where), nil, nil, nil, list)
	d := dialog.NewCustomConfirm(T("A folder on your server"), T("Choose this folder"), T("Cancel"), content, func(ok bool) {
		if ok {
			names := []string{}
			for _, t := range trail {
				names = append(names, t.name)
			}
			picked(trail[len(trail)-1].id, strings.Join(names, " / "))
		}
	}, u.w)
	d.Resize(fyne.NewSize(420, 460))
	go func() {
		root, err := r.Root(context.Background())
		fyne.Do(func() {
			if err != nil {
				dialog.ShowError(err, u.w)
				return
			}
			trail = []at{{root, T("My files")}}
			load()
			d.Show()
		})
	}()
}

// The status page's parts, kept between refreshes.
var (
	stateDot    *canvas.Circle
	stateTitle  *widget.Label
	stateLine   *widget.Label
	lastLine    *widget.Label
	storageLine *widget.Label
	problems    *fyne.Container
	pauseBtn    *widget.Button
	reviews     *fyne.Container
	busy        *widget.ProgressBarInfinite
	howFar      *widget.ProgressBar
	howFarSaid  string
	recentBox   *fyne.Container
	recentCard  *widget.Card
)

// recentShown is how many of the last events the window lists.
const recentShown = 3

func (u *ui) statusPage(st desktop.Status) {
	s := u.c.Settings()
	if !u.built {
		u.buildStatus()
	}
	files, size := u.c.Kept()
	title, line, tone := describe(st, s, files, size)
	stateTitle.SetText(title)
	storageLine.SetText(storageText(st.Storage))
	stateLine.SetText(line)
	stateDot.FillColor = tone
	stateDot.Refresh()
	if st.Last.IsZero() {
		lastLine.SetText("")
	} else {
		r := st.Report
		lastLine.SetText(fmt.Sprintf(T("Last looked %s · %d sent, %d brought, %d to the trash, %d conflicts"),
			st.Last.Format("15:04"), r.Uploaded, r.Downloaded, r.TrashedHere+r.TrashedThere, r.Conflicts))
	}
	var rows []fyne.CanvasObject
	add := func(name, reason string, retry func()) {
		title := widget.NewLabelWithStyle(name, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		title.Wrapping = fyne.TextWrapWord
		why := widget.NewLabel(reason)
		why.Importance = widget.DangerImportance
		why.Wrapping = fyne.TextWrapWord
		btn := widget.NewButton(T("Try again"), retry)
		rows = append(rows, container.NewBorder(nil, nil, nil, container.NewCenter(btn), container.NewVBox(title, why)))
	}
	for _, f := range st.Folders {
		if f.Err != "" && !f.ManyGone {
			add(f.Pair.Local, f.Err, u.c.SyncNow)
		}
	}
	for _, item := range st.Failures {
		name := item.Pair.Local
		if item.Path != "" {
			name += string(filepath.Separator) + filepath.FromSlash(item.Path)
		}
		add(name, item.Reason, func() { u.run(func() error { return u.c.Retry(context.Background(), item) }) })
	}
	problems.Objects = rows
	problems.Refresh()
	if s.Paused {
		pauseBtn.SetText(T("Resume"))
		pauseBtn.SetIcon(theme.MediaPlayIcon())
	} else {
		pauseBtn.SetText(T("Pause"))
		pauseBtn.SetIcon(theme.MediaPauseIcon())
	}
	reviews.RemoveAll()
	for _, f := range st.Folders {
		if f.Review == nil {
			continue
		}
		label := widget.NewLabel(fmt.Sprintf(T("%s\nMissing here: %d. Missing on the server: %d."), f.Pair.Local, f.Review.Here, f.Review.There))
		label.Wrapping = fyne.TextWrapWord
		decide := func(restore bool) {
			u.run(func() error { return u.c.ResolveDeletions(f.Pair.RemoteID, f.Review, restore) })
		}
		del := widget.NewButton(T("Delete them"), func() {
			dialog.ShowConfirm(T("Delete them on the other side too?"), f.Pair.Local, func(ok bool) {
				if ok {
					decide(false)
				}
			}, u.w)
		})
		del.Importance = widget.DangerImportance
		back := widget.NewButton(T("Put back"), func() { decide(true) })
		reviews.Add(container.NewVBox(label, container.NewHBox(back, del)))
	}
	switch {
	case st.State == desktop.Syncing && st.Total > 0: // how far, in the folder being looked at
		busy.Stop()
		busy.Hide()
		howFarSaid = fmt.Sprintf(T("%d of %d · %s"), st.Done, st.Total, filepath.Base(st.Doing))
		howFar.Max = float64(st.Total)
		howFar.SetValue(float64(st.Done))
		howFar.Show()
	case st.State == desktop.Syncing:
		howFar.Hide()
		busy.Show()
		busy.Start()
	default:
		howFar.Hide()
		busy.Stop()
		busy.Hide()
	}
	u.showRecent(st.Recent)
	u.w.Content().Refresh() // parts shown or hidden: laid out again
}

// showRecent lists the last files the passes did something to: what, which, in which folder, when.
func (u *ui) showRecent(recent []desktop.Happened) {
	key := "none"
	if len(recent) > 0 {
		key = fmt.Sprint(len(recent), recent[0].At.UnixNano(), recent[0].Path)
	}
	if key == u.recentFor {
		return
	}
	u.recentFor = key
	recentBox.RemoveAll()
	if len(recent) == 0 {
		recentCard.Hide()
		return
	}
	for _, h := range recent[:min(recentShown, len(recent))] {
		icon, what, name := theme.UploadIcon(), T("Sent to the server"), h.Path
		switch h.What {
		case desktop.Brought:
			icon, what = theme.DownloadIcon(), T("Brought here")
		case desktop.Conflicted:
			icon, what = theme.WarningIcon(), fmt.Sprintf(T("Changed on both sides: yours kept as “%s”"), path.Base(h.To))
		case desktop.Renamed:
			icon, what, name = theme.ContentRedoIcon(), fmt.Sprintf(T("Renamed from “%s”"), path.Base(h.Path)), h.To
		case desktop.WentThere:
			icon, what = theme.DeleteIcon(), T("Deleted here: to the server's trash")
		case desktop.WentHere:
			icon, what = theme.DeleteIcon(), T("Deleted on the server: to the trash here")
		}
		title := widget.NewLabelWithStyle(path.Base(name), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		title.Truncation = fyne.TextTruncateEllipsis
		line := widget.NewLabel(what + " · " + filepath.Base(h.Local) + " · " + h.At.Format("15:04"))
		line.Importance = widget.LowImportance
		line.Truncation = fyne.TextTruncateEllipsis
		where := filepath.Dir(filepath.Join(h.Local, filepath.FromSlash(name)))
		open := widget.NewButtonWithIcon("", theme.FolderOpenIcon(), func() { u.openFolder(where) })
		open.Importance = widget.LowImportance
		recentBox.Add(container.NewBorder(nil, nil, widget.NewIcon(icon), open, container.NewVBox(title, line)))
	}
	recentCard.Show()
}

func storageText(s *desktop.Storage) string {
	if s == nil {
		return T("Account storage is unavailable.")
	}
	if s.Limit == nil {
		return fmt.Sprintf(T("%s used. This account has no quota."), howBig(s.Used))
	}
	return fmt.Sprintf(T("%s of %s used on this account."), howBig(s.Used), howBig(*s.Limit))
}

func describe(st desktop.Status, s desktop.Settings, files int, size int64) (string, string, color.Color) {
	ok, warn, bad := color.NRGBA{0x2e, 0x9e, 0x5b, 0xff}, color.NRGBA{0xd9, 0x8e, 0x04, 0xff}, color.NRGBA{0xb9, 0x3a, 0x32, 0xff}
	if len(st.Failures) > 0 && (st.State == desktop.Idle || st.State == desktop.Trouble && st.Err == "") {
		return T("Cannot sync now"), fmt.Sprintf(T("Files needing attention: %d"), len(st.Failures)), bad
	}
	switch st.State {
	case desktop.Syncing:
		return T("Syncing"), T("Your files are on their way."), theme.Color(theme.ColorNamePrimary)
	case desktop.Paused:
		return T("Paused"), T("Nothing goes until you resume."), warn
	case desktop.NeedsYou:
		return T("Needs you"), T("Sync has stopped for the folders below. Choose what to do with the missing files."), bad
	case desktop.Trouble:
		return T("Cannot sync now"), fmt.Sprintf(T("%s It tries again by itself."), st.Err), bad
	}
	for _, p := range s.Folders {
		if p.OnDemand {
			return T("Up to date"), fmt.Sprintf(T("%d files on this device (%s). Online files download when opened."), files, howBig(size)), ok
		}
	}
	if files > 0 { // the person's question: is it backed up? (K1819)
		return T("All kept"), fmt.Sprintf(T("%d files, %s: the same here and on your server."), files, howBig(size)), ok
	}
	return T("Up to date"), T("Both folders are the same."), ok
}

// howBig is a size for people: 1.2 GB.
func howBig(n int64) string {
	const k = 1000
	if n < k {
		return fmt.Sprintf("%d B", n)
	}
	f, unit := float64(n)/k, "kB"
	for _, u := range []string{"MB", "GB", "TB"} {
		if f < k {
			break
		}
		f, unit = f/k, u
	}
	said := fmt.Sprintf("%.1f %s", f, unit)
	if language == "tr" {
		said = strings.Replace(said, ".", ",", 1) // 1,2 GB
	}
	return said
}

func (u *ui) buildStatus() {
	s := u.c.Settings()
	stateDot = canvas.NewCircle(theme.Color(theme.ColorNamePrimary))
	dot := container.NewGridWrap(fyne.NewSize(14, 14), stateDot)
	stateTitle = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	stateLine = widget.NewLabel("")
	stateLine.Wrapping = fyne.TextWrapWord
	storageLine = widget.NewLabel("")
	storageLine.Wrapping = fyne.TextWrapWord
	lastLine = widget.NewLabel("")
	lastLine.Importance = widget.LowImportance
	lastLine.Wrapping = fyne.TextWrapWord
	problems = container.NewVBox()
	busy = widget.NewProgressBarInfinite()
	howFar = widget.NewProgressBar()
	howFar.TextFormatter = func() string { return howFarSaid }
	pauseBtn = widget.NewButton(T("Pause"), func() { u.c.Pause(!u.c.Settings().Paused) })
	syncBtn := widget.NewButtonWithIcon(T("Sync now"), theme.ViewRefreshIcon(), func() { u.c.SyncNow() })
	syncBtn.Importance = widget.HighImportance
	reviews = container.NewVBox()
	// Each pair on a line: its folder here and its folder there, each opened with a tap, and let go
	// (K1806). Long paths are cut short, not wrapped: the list scrolls when there are many.
	pairs := container.NewVBox()
	for i, p := range s.Folders {
		if i > 0 {
			pairs.Add(widget.NewSeparator())
		}
		pairs.Add(u.pairRow(s, p))
	}
	folders := widget.NewCard("", "", pairs)
	recentBox = container.NewVBox()
	recentCard = widget.NewCard("", T("Recently"), recentBox)
	recentCard.Hide()
	u.recentFor = ""
	head := widget.NewCard("", "", container.NewVBox(container.NewHBox(container.NewCenter(dot), stateTitle), stateLine, busy, howFar, reviews))
	signOut := widget.NewButton(T("Sign out"), func() {
		dialog.ShowConfirm(T("Sign out?"), T("Nothing is deleted, here or on the server. The sync stops until you sign in again."), func(ok bool) {
			if ok {
				u.run(u.c.SignOut)
			}
		}, u.w)
	})
	signOut.Importance = widget.DangerImportance
	add := widget.NewButtonWithIcon(T("Add a folder"), theme.ContentAddIcon(), func() {
		u.adding, u.built = true, false
		u.w.SetContent(u.frame(u.choosePage(true)))
	})
	add.Importance = widget.HighImportance
	// With the computer (K1807): in the tray at sign-in, without the window.
	startUp := widget.NewCheck(T("Start with the computer"), func(on bool) {
		program, err := os.Executable()
		if err == nil {
			err = desktop.SetStartWithTheComputer(on, program)
		}
		if err != nil {
			dialog.ShowError(err, u.w)
		}
	})
	startUp.SetChecked(desktop.StartsWithTheComputer())
	account := widget.NewLabel(fmt.Sprintf(T("Signed in as %s on %s"), s.Username, host(s.Server)))
	account.Truncation = fyne.TextTruncateEllipsis
	settings := container.NewVBox(account, startUp)
	// In Dolphin (K1818, ADR 0046): what is kept marked, the menu, KeptBox in the sidebar. Linux's for now.
	if runtime.GOOS == "linux" {
		note := widget.NewLabel("")
		note.Importance = widget.LowImportance
		note.Hide()
		inDolphin := widget.NewCheck(T("Show in Dolphin"), func(on bool) {
			if err := u.c.SetInFileManager(on); err != nil {
				dialog.ShowError(err, u.w)
			}
			u.inFileManager(on, note)
		})
		inDolphin.SetChecked(s.InFileManager) // applies it too: the folders may have changed
		settings.Add(inDolphin)
		settings.Add(note)
	}
	// Three tabs: how it goes and what it did; the folders; the account and the program.
	tabs := container.NewAppTabs(
		container.NewTabItemWithIcon(T("Overview"), theme.HomeIcon(), container.NewVScroll(container.NewVBox(head,
			container.NewHBox(pauseBtn, layout.NewSpacer(), syncBtn), storageLine, lastLine, problems, recentCard))),
		container.NewTabItemWithIcon(T("Folders"), theme.FolderIcon(), container.NewBorder(nil,
			container.NewHBox(layout.NewSpacer(), add), nil, nil, container.NewVScroll(folders))),
		container.NewTabItemWithIcon(T("Settings"), theme.SettingsIcon(), container.NewVBox(
			widget.NewCard("", "", settings),
			container.NewHBox(signOut, layout.NewSpacer()))),
	)
	tabs.SelectIndex(u.tab)
	tabs.OnSelected = func(*container.TabItem) { u.tab = tabs.SelectedIndex() }
	u.w.SetContent(u.frame(tabs))
	u.built, u.builtFor = true, pairsKey(s)
}

// inFileManager sets Dolphin up for the kept folders, or takes it back, and says what is left to do.
func (u *ui) inFileManager(on bool, note *widget.Label) {
	fm, err := desktop.DefaultFileManager()
	var folders []string
	for _, p := range u.c.Settings().Folders {
		folders = append(folders, p.Local)
	}
	say := ""
	switch {
	case err != nil:
		say = said(err)
	case on:
		again, err := fm.Apply(folders)
		switch {
		case errors.Is(err, desktop.ErrNoPlugins):
			say = T("Dolphin's plugins did not come with this program:\nput keptboxoverlay.so and keptboxactions.so beside it.")
		case err != nil:
			say = said(err)
		case again:
			say = T("Log out and in once: then Dolphin marks what is kept.")
		default:
			say = T("Dolphin marks what is kept. Open it again if it was open.")
		}
	default:
		if err := fm.Remove(folders); err != nil {
			say = said(err)
		}
	}
	note.SetText(say)
	if say == "" {
		note.Hide()
	} else {
		note.Show()
	}
}

// pairRow is one pair: the folder's name, where it is on both sides, and its buttons.
func (u *ui) pairRow(s desktop.Settings, p desktop.Pair) fyne.CanvasObject {
	name := widget.NewLabelWithStyle(filepath.Base(p.Local), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	name.Truncation = fyne.TextTruncateEllipsis
	where := widget.NewLabel(p.Local + "  ⇄  " + p.RemotePath)
	where.Importance = widget.LowImportance
	where.Truncation = fyne.TextTruncateEllipsis
	here := widget.NewButtonWithIcon("", theme.FolderOpenIcon(), func() { u.openFolder(p.Local) })
	there := widget.NewButtonWithIcon("", theme.ComputerIcon(), func() {
		if l, err := url.Parse(s.Server + "/folder/" + p.RemoteID); err == nil {
			u.a.OpenURL(l)
		}
	})
	forget := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
		dialog.ShowConfirm(T("Stop syncing this folder?"), fmt.Sprintf(T("%s and %s stay as they are; nothing is deleted. They are no longer kept the same."),
			filepath.Base(p.Local), p.RemotePath), func(ok bool) {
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
	})
	for _, b := range []*widget.Button{here, there, forget} {
		b.Importance = widget.LowImportance
	}
	row := container.NewBorder(nil, nil, widget.NewIcon(theme.FolderIcon()), container.NewHBox(here, there, forget), container.NewVBox(name, where))
	if runtime.GOOS != "linux" {
		return row
	}
	demand := widget.NewCheck(T("Files on demand"), nil)
	demand.SetChecked(p.OnDemand)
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
	options := container.NewHBox(demand)
	if p.OnDemand {
		options.Add(widget.NewButton(T("Manage files…"), func() { u.manageFiles(p.Local) }))
	}
	return container.NewVBox(row, options)
}

func (u *ui) openFolder(local string) {
	u.a.OpenURL(storageURL(local))
}

func storageURL(p string) *url.URL {
	l, _ := url.Parse(storage.NewFileURI(p).String())
	return l
}

// Mounts and transfers can take time. Keep the window responsive.
func (u *ui) run(action func() error) {
	go func() {
		if err := action(); err != nil {
			fyne.Do(func() { dialog.ShowError(err, u.w) })
		}
	}()
}

func (u *ui) manageFiles(root string) {
	items := u.c.Items(root)
	if len(items) == 0 {
		dialog.ShowInformation(T("Files on demand"), T("This folder is not ready. Check the overview."), u.w)
		return
	}
	var d dialog.Dialog
	selected := ""
	choose := func(keep bool) {
		p := filepath.Join(root, selected)
		d.Hide()
		u.run(func() error { return u.c.SetKept(context.Background(), p, keep) })
	}
	keep := widget.NewButton(T("Keep on this device"), func() { choose(true) })
	free := widget.NewButton(T("Free up space"), func() { choose(false) })
	keep.Disable()
	free.Disable()
	list := widget.NewList(func() int { return len(items) }, func() fyne.CanvasObject {
		label := widget.NewLabel("")
		label.Truncation = fyne.TextTruncateEllipsis
		return label
	}, func(i widget.ListItemID, o fyne.CanvasObject) {
		text := items[i]
		if text == "" {
			text = T("Whole folder")
		}
		if u.c.Mark(filepath.Join(root, items[i])) == desktop.MarkOnline {
			text = T("Online only") + " · " + text
		}
		o.(*widget.Label).SetText(text)
	})
	list.OnSelected = func(i widget.ListItemID) { selected = items[i]; keep.Enable(); free.Enable() }
	content := container.NewBorder(nil, container.NewGridWithColumns(2, keep, free), nil, nil, list)
	d = dialog.NewCustom(filepath.Base(root), T("Cancel"), content, u.w)
	d.Resize(fyne.NewSize(420, 460))
	d.Show()
}
