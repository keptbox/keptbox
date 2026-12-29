// Command keptbox-desktop keeps a folder on this computer the same as a folder on a KeptBox server, both
// ways, with a window and a tray icon (ADR 0033, ADR 0045). The sync itself is internal/desktop.
package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	fdesktop "fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"
	"fyne.io/systray"

	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/version"
)

//go:embed icon.svg
var iconSVG []byte

var icon = fyne.NewStaticResource("keptbox.svg", iconSVG)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" { // also how a new build is tried before it is put in place (ADR 0083)
		fmt.Println("keptbox-desktop", version.Version)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "quit" && endRunning != nil { // the installer, before it puts a new version in place
		if err := endRunning(); err != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 {
		if err, known := explorerWords(os.Args[1]); known {
			if err != nil {
				os.Exit(1)
			}
			return
		}
	}
	desktop.ForOthers()
	path, err := desktop.SettingsPath()
	if err != nil {
		fatal(err)
	}
	shared := false
	if len(os.Args) > 1 && os.Args[1] == "send" { // the system's Share menu, with the files chosen (ADR 0098); none: as if opened
		if shared, err = handIn(path, os.Args[2:]); err != nil {
			fatal(err)
		}
	}
	c, err := desktop.Open(path)
	if err != nil {
		fatal(err)
	}
	hidden := len(os.Args) > 1 && os.Args[1] == "--hidden" || shared // started for it, only the window for the files opens
	// The file manager's socket (K1815) is also how a second KeptBox knows the first: two would sync the
	// same folders at once. The second asks the first to show its window, and ends.
	var marks net.Listener
	if sock, err := desktop.SocketPath(); err == nil {
		marks, err = desktop.Listen(sock)
		if errors.Is(err, desktop.ErrRunning) {
			if hidden && !shared || desktop.Ask(sock, "show") == nil {
				return
			}
			fatal(errors.New(T("KeptBox is already running")))
		}
		if err != nil {
			log.Printf("no marks in the file manager: %v", err)
		}
	}
	release, err := desktop.Alone(path)
	if errors.Is(err, desktop.ErrRunning) { // it runs, but could not be asked to show itself
		if marks != nil {
			marks.Close()
		}
		if hidden && !shared {
			return
		}
		fatal(errors.New(T("KeptBox is already running")))
	}
	if err != nil {
		log.Printf("no lock on the settings: %v", err)
	}
	program, err := desktop.Program()
	if err == nil {
		if notInItsPlace(program) {
			sayTo(T("Move KeptBox to the Applications folder first, then open it from there."))
			return
		}
		if err := desktop.PutMenuEntry(program, iconSVG); err != nil {
			log.Printf("not among the applications: %v", err)
		}
		if err := desktop.PutShareEntries(program); err != nil {
			log.Printf("not in the file manager's menu: %v", err)
		}
		if !hidden {
			if err := desktop.KeepStartOn(program); err != nil {
				log.Printf("starting with the computer: %v", err)
			}
		}
	}
	if s := c.Settings(); s.InFileManager { // a new version of the program brings its own plugins
		if fm, err := desktop.DefaultFileManager(); err == nil {
			if _, err := fm.Apply(locals(s)); err != nil {
				log.Printf("Dolphin: %v", err)
			}
		}
	}
	a := app.NewWithID(desktop.AppID)
	u := newUI(a, c)
	u.program = program
	u.settle(true)
	c.Show = func() { fyne.Do(u.handedOver) }
	c.Quit = func() { fyne.Do(a.Quit) }
	c.OpenURL = func(addr string) { // the file manager's menu (K1817): the web app, where the file is
		if to, err := url.Parse(addr); err == nil {
			a.OpenURL(to)
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	c.ActionError = func(err error) {
		fyne.Do(func() { a.SendNotification(fyne.NewNotification(T("KeptBox needs you"), said(err))) })
	}
	done, served := make(chan struct{}), make(chan struct{})
	go func() { defer close(done); c.Run(ctx) }()
	defer func() { // the pass going on ends and folders on demand are let go, with nothing drawn any more
		u.over.Store(true)
		stop()
		select {
		case <-done:
		case <-lastWait():
		}
		select { // the socket taken away
		case <-served:
		case <-time.After(time.Second):
		}
		if u.again != "" { // the new version: once the folders are let go, and it would not be taken for a second KeptBox
			if marks != nil {
				marks.Close()
			}
			release()
			if err := desktop.StartAgain(u.again); err != nil {
				log.Printf("KeptBox could not be started again: %v", err)
			}
		}
	}()
	if ups := desktop.NewUpdates(); ups != nil {
		u.ups = ups
		ups.Looked = func() { fyne.Do(u.sayLook) }
		go c.Watch(ctx, ups, func(n *desktop.Update) { fyne.Do(func() { u.newVersion(n) }) })
	}
	go func() {
		defer close(served)
		if marks != nil {
			c.Serve(ctx, marks)
		}
	}()
	if hidden {
		u.hidden = true
		if shared {
			u.started = u.handedOver
		}
		a.Run() // started with the computer: in the tray only
		return
	}
	u.w.ShowAndRun()
}

// handIn leaves the files named for the KeptBox that runs, or for this one when none does.
func handIn(settings string, names []string) (bool, error) {
	var paths []string
	for _, n := range names {
		if to, err := url.Parse(n); err == nil && to.Scheme == "file" { // some file managers give addresses
			n = filepath.FromSlash(to.Path)
		}
		p, err := filepath.Abs(n)
		if err != nil {
			return false, err
		}
		paths = append(paths, p)
	}
	if len(paths) == 0 {
		return false, nil
	}
	return true, desktop.HandIn(settings, paths)
}

// newUI makes the window and the tray for a client.
func newUI(a fyne.App, c *desktop.Client) *ui {
	a.SetIcon(icon)
	a.Settings().SetTheme(keptTheme{look: a.Preferences().String("look")})
	w := a.NewWindow("KeptBox")
	w.SetIcon(icon)
	w.SetPadded(false)
	w.Resize(fyne.NewSize(940, 660))
	if runtime.GOOS == "darwin" { // it would open at the lower left
		w.CenterOnScreen()
	}
	u := &ui{a: a, w: w, c: c}
	u.places, u.own = u.askPlaces, c.OwnFolders
	w.SetCloseIntercept(func() { u.hidden = true; w.Hide(); inDock(false) }) // it goes on in the tray
	if desk, ok := a.(fdesktop.App); ok {
		desk.SetSystemTrayIcon(icon)
		u.tray(desk)
	}
	a.Lifecycle().SetOnStopped(func() { u.over.Store(true) })
	c.OnChange(func(st desktop.Status) {
		if u.over.Load() {
			return
		}
		fyne.Do(func() {
			if u.over.Load() {
				return
			}
			u.notify(st)
			u.settle(false)
			u.refresh()
		})
	})
	u.refresh()
	return u
}

type ui struct {
	a        fyne.App
	w        fyne.Window
	c        *desktop.Client
	page     desktop.State
	pageErr  string // what the page to sign in says
	desk     fdesktop.App
	news     news   // a newer version, and how far it is with it
	program  string // this program's own file; "": what is set up for this computer stays as it is, as in the tests
	again    string // what to start when this program has ended
	ups      *desktop.Updates
	lookSaid *para       // in the settings: what the last look for a new version found
	over     atomic.Bool // the program is ending: the window and the tray are gone, and what is told goes nowhere
	hidden   bool        // the window is closed: nothing is drawn until it is opened

	own       func() []desktop.OwnFolder     // the person's Desktop, Documents and Pictures
	places    func(got func([]place, error)) // asks the server where a folder can be: My files, and its disks
	built     bool                           // the status pages are on the window, their parts made
	builtFor  string                         // for these pairs
	adding    bool                           // the page to add a folder is on the window
	tab       int                            // the page chosen in the side menu, kept when it is made again
	status    status                         // the parts of what is shown
	copies    map[string]*copyBox
	trayState desktop.State // the state the tray's icon shows
	trayFor   string        // which lines the tray's menu was made of
	trayLines []trayItem    // and what they say now
	trayHost  trayHost      // nil until the system's tray is ready
	// A pass that finds nothing to do is not worth showing: see calm.
	busySince time.Time
	before    desktop.State
	// What the person was last told of, by a notification.
	toldPass   time.Time
	lastShared time.Time       // when the Share menu's files were taken last
	started    func()          // what to do once the program runs
	toldGone   map[string]bool // the folders whose question "many files are gone" was told, until it is answered
}

// show brings the window up, as things are now.
func (u *ui) show() {
	u.hidden = false
	u.refresh()
	inDock(true)
	u.w.Show()
	u.w.RequestFocus()
}

// calm is the status without the passes that only look: every half a minute one does, and "Syncing" flashing up
// each time says something happens when nothing does. One that finds work, or takes long, is shown.
func (u *ui) calm(st desktop.Status) desktop.Status {
	if st.State != desktop.Syncing {
		u.busySince, u.before = time.Time{}, st.State
		return st
	}
	if u.busySince.IsZero() {
		u.busySince = time.Now()
	}
	quiet := st.Work.Files == 0 && !st.Last.IsZero() && time.Since(u.busySince) < 3*time.Second
	if quiet && (u.before == desktop.Idle || u.before == desktop.Trouble || u.before == desktop.NeedsYou) {
		st.State = u.before
	}
	return st
}

// notify tells the person, outside the window, what needs them: both versions of a file kept (a
// conflict), and many files gone at once. Once each.
func (u *ui) notify(st desktop.Status) {
	// By the question itself, not by the state: every pass says "Syncing" and then asks again, and each time was told.
	news := false
	for _, f := range st.Folders {
		switch id := f.Pair.RemoteID; {
		case f.ManyGone && !u.toldGone[id]:
			if u.toldGone == nil {
				u.toldGone = map[string]bool{}
			}
			u.toldGone[id], news = true, true
		case !f.ManyGone && f.Err == "": // answered; a pass that failed says nothing of it
			delete(u.toldGone, id)
		}
	}
	if news {
		u.a.SendNotification(fyne.NewNotification(T("KeptBox needs you"), T("Many files are gone from one side at once. Open KeptBox to say whether you deleted them.")))
	}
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
		k = append(k, p.RemoteID+"\x00"+p.Local, fmt.Sprint(p.OnDemand, p.Way, s.LeftOut[p.RemoteID], s.Files[p.RemoteID]))
	}
	return strings.Join(k, "\x01")
}

// tray starts the icon beside the clock. Fyne makes the system's part ready while the program starts, with a menu that
// can already open and quit it; ours takes its place after that.
func (u *ui) tray(desk fdesktop.App) {
	u.desk = desk
	quit := fyne.NewMenuItem(T("Quit KeptBox"), u.a.Quit)
	quit.IsQuit = true
	// The left button opens the window, the right one the menu (the owner, 2026-12-23). Said before the icon is there: a
	// desktop asks once whether it is only a menu.
	systray.SetOnTapped(func() {
		if !u.over.Load() {
			fyne.Do(u.show)
		}
	})
	desk.SetSystemTrayMenu(fyne.NewMenu("KeptBox", fyne.NewMenuItem(T("Open KeptBox"), u.show), fyne.NewMenuItemSeparator(), quit))
	u.a.Lifecycle().SetOnStarted(func() {
		if u.hidden {
			inDock(false)
		}
		if u.started != nil {
			fyne.Do(u.started)
		}
		systemAsked(func() { fyne.Do(u.show) }, func() { fyne.Do(u.a.Quit) })
		time.AfterFunc(time.Second, func() {
			fyne.Do(func() {
				if !u.over.Load() {
					u.trayHost = &systemTray{}
					u.trayMenu(u.calm(u.c.Status()))
				}
			})
		})
	})
}

// pauseMenu is for how long to pause.
func (u *ui) pauseMenu() *fyne.Menu {
	m := fyne.NewMenu("")
	for _, h := range []int{2, 8, 24} {
		m.Items = append(m.Items, fyne.NewMenuItem(fmt.Sprintf(T("For %d hours"), h), func() { u.run(func() error { return u.c.PauseFor(time.Duration(h) * time.Hour) }) }))
	}
	m.Items = append(m.Items, fyne.NewMenuItem(T("Until I resume it"), func() { u.c.Pause(true) }))
	return m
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
		if st.Resting {
			return T("Paused on battery")
		}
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
	st := u.calm(u.c.Status())
	u.trayMenu(st)
	if u.hidden {
		return
	}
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
	if page == u.page && (page == desktop.Choosing || page == desktop.SignedOut && st.Err == u.pageErr) {
		return // what was typed or chosen there stays
	}
	u.page, u.pageErr = page, st.Err
	u.built, u.adding = false, false
	switch page {
	case desktop.SignedOut:
		u.w.SetContent(u.signInPage(T(st.Err)))
	case desktop.Choosing:
		u.w.SetContent(u.choosePage(false))
	default:
		u.statusPage(st)
	}
}

// said is an error in words for the person.
func said(err error) string {
	var a *desktop.APIError
	var on *desktop.SentOnError
	var also *desktop.AlsoHereError
	var apart *desktop.KeptApartError
	switch {
	case errors.As(err, &on):
		return T("The server sends on to another address. If it is yours, sign in with that one:") + " " + on.Address // desktop.SentOnWords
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
	case errors.As(err, &also):
		return fmt.Sprintf(T("“%s” has files in %s on this computer too. Leave it out there first, with “Choose folders…”."), also.Name, also.Local)
	case errors.As(err, &apart):
		return fmt.Sprintf(T("“%s” is already kept on this computer, in %s. It stays left out here."), apart.Name, apart.Local)
	case errors.Is(err, desktop.ErrNoFolder):
		return T("That folder is not there.")
	case errors.Is(err, desktop.ErrDiskAway):
		return T("The disk of this folder is not connected to the server.")
	case desktop.Stranger(err):
		return T("Another device answers at the server's address. It was sent nothing. If your server is new, sign in again.") // desktop.StrangerWords
	case desktop.NotThere(err):
		return T("The server cannot be reached. Check its address.") // desktop.NotThereWords
	}
	return T(err.Error())
}

// reason is why a file is not kept, in words: without the status and code the server's answers begin with.
func reason(s string) string {
	if at := serverSaid.FindStringIndex(s); at != nil {
		s = s[at[1]:]
	}
	if at, on := strings.CutPrefix(s, desktop.SentOnWords); on {
		return T(desktop.SentOnWords) + at
	}
	if t := T(s); t != s {
		return t
	}
	return TS(s)
}

var serverSaid = regexp.MustCompile(`^[45][0-9][0-9] [a-z0-9_]*: `)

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

func host(server string) string {
	if u, err := url.Parse(server); err == nil && u.Host != "" {
		return u.Host
	}
	return T("the server")
}

func storageText(s *desktop.Storage) string {
	if s == nil {
		return T("Account storage is unavailable.")
	}
	if s.Limit == nil {
		return fmt.Sprintf(T("%s used"), howBig(s.Used))
	}
	return fmt.Sprintf(T("%s of %s used"), howBig(s.Used), howBig(*s.Limit))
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
	said := strings.Replace(fmt.Sprintf("%.1f %s", f, unit), ".0 ", " ", 1)
	if language == "tr" {
		said = strings.Replace(said, ".", ",", 1) // 1,2 GB
	}
	return said
}

func locals(s desktop.Settings) (folders []string) {
	for _, p := range s.Folders {
		folders = append(folders, p.Local)
	}
	return folders
}

// inFileManager sets Dolphin up for the kept folders, or takes it back, and says what is left to do.
func (u *ui) inFileManager(on bool, note *para) {
	fm, err := desktop.DefaultFileManager()
	folders := locals(u.c.Settings())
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

func (u *ui) openWeb(addr string) {
	if to, err := url.Parse(addr); err == nil {
		u.a.OpenURL(to)
	}
}

func (u *ui) openFolder(local string) {
	if err := openHere(u.a, local); err != nil {
		dialog.ShowError(err, u.w)
	}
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
	content := container.NewBorder(freeExplanation(), container.NewGridWithColumns(2, keep, free), nil, nil, list)
	d = dialog.NewCustom(filepath.Base(root), T("Cancel"), content, u.w)
	d.Resize(fyne.NewSize(420, 460))
	d.Show()
}

type copyBox struct {
	row   *fyne.Container
	shown *desktop.SafetyCopies
	away  *desktop.LockedAway
}

// copyWords is what is said of copies that lie in the trash of this computer.
type copyWords struct{ one, count, title, ask, warning string } // one: when it is a single file

var (
	safetyWords = copyWords{copyCount, copyCount, copiesTitle, removeTitle, removeWarning}
	lockedWords = copyWords{lockedOne, lockedCount, lockedTitle, lockedAsk, lockedWarning}
)

func (u *ui) copyRow(says copyWords, paths []string, size int64, remove func()) *fyne.Container {
	count := fmt.Sprintf(T(says.count), len(paths), float64(size)/1e6)
	if len(paths) == 1 && says.one != says.count {
		count = fmt.Sprintf(T(says.one), float64(size)/1e6)
	}
	summary := widget.NewLabel(count)
	summary.Wrapping = fyne.TextWrapWord
	list := func() fyne.CanvasObject {
		names := widget.NewLabel(strings.Join(paths, "\n"))
		names.Wrapping = fyne.TextWrapBreak
		return container.NewVScroll(names)
	}
	show := widget.NewButton(T(showCopies), func() {
		d := dialog.NewCustom(T(says.title), T("Cancel"), list(), u.w)
		d.Resize(fyne.NewSize(400, 360))
		d.Show()
	})
	del := widget.NewButton(T(removeCopies), func() {
		warning := widget.NewLabel(T(says.warning))
		warning.Wrapping = fyne.TextWrapWord
		content := container.NewBorder(warning, nil, nil, nil, list())
		d := dialog.NewCustomConfirm(T(says.ask), T(removeCopies), T("Cancel"), content, func(ok bool) {
			if ok {
				remove()
			}
		}, u.w)
		d.Resize(fyne.NewSize(400, 360))
		d.Show()
	})
	del.Importance = widget.DangerImportance
	return container.NewVBox(summary, container.NewHBox(show, del))
}

func freeExplanation() *widget.Label {
	label := widget.NewLabel(T(freeHelp))
	label.Wrapping = fyne.TextWrapWord
	return label
}
