package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	gokeyring "github.com/zalando/go-keyring"
)

// Keyring is where the session is kept: the system's (the Secret Service on Linux, the keychain on macOS,
// the credential manager on Windows). Without one, the session stays in the settings file, which is the
// person's alone (K1807).
type Keyring interface {
	Set(account, secret string) error
	Get(account string) (string, error)
	Delete(account string) error
}

type systemKeyring struct{}

func (systemKeyring) Set(a, s string) error        { return gokeyring.Set("KeptBox", a, s) }
func (systemKeyring) Get(a string) (string, error) { return gokeyring.Get("KeptBox", a) }
func (systemKeyring) Delete(a string) error        { return gokeyring.Delete("KeptBox", a) }

var keyring Keyring = systemKeyring{}

// Pair is a folder on this computer and the folder on the server kept the same as it.
type Pair struct {
	OnDemand   bool   `json:"on_demand,omitempty"`
	Local      string `json:"local"`       // the folder on this computer
	RemoteID   string `json:"remote_id"`   // the folder on the server
	RemotePath string `json:"remote_path"` // its name, to show
}

// Settings are what the program keeps between starts, in the person's own settings folder.
type Settings struct {
	Server string `json:"server"`
	Token  string `json:"token,omitempty"` // the session, when the system has no keyring: the file is the person's alone (0600)
	// InKeyring says the session is in the system's keyring, not in the file.
	InKeyring bool   `json:"token_in_keyring,omitempty"`
	Username  string `json:"username,omitempty"`
	Folders   []Pair `json:"folders,omitempty"` // each kept the same as its folder on the server (K1806)
	Device    string `json:"device,omitempty"`
	Paused    bool   `json:"paused,omitempty"`
	// InFileManager: the file manager shows what is kept (K1818): Dolphin's plugins, places and icons.
	InFileManager bool `json:"in_file_manager,omitempty"`

	// The one folder of the first alphas, read once into Folders.
	OldLocal      string `json:"local,omitempty"`
	OldRemoteID   string `json:"remote_id,omitempty"`
	OldRemotePath string `json:"remote_path,omitempty"`
}

// FolderStatus is how the last pass of one pair went.
type FolderStatus struct {
	Pair     Pair
	Report   Report
	Err      string
	Review   *DeletionReview
	ManyGone bool // stopped to ask: many gone at once
}

// State is where the client is, for the window and the tray to show.
type State string

const (
	SignedOut State = "signed-out" // no server yet
	Choosing  State = "choosing"   // signed in, no folders chosen
	Idle      State = "idle"       // up to date
	Syncing   State = "syncing"
	Paused    State = "paused"
	NeedsYou  State = "needs-you" // many gone at once: the person says whether it is right
	Trouble   State = "trouble"   // the last pass failed; it tries again
)

// Status is the client's state and the last pass: of all the pairs together, and of each.
type Status struct {
	Failures []Failure
	Storage  *Storage
	State    State
	Last     time.Time // the last pass that ended
	Report   Report
	Err      string
	Folders  []FolderStatus
	// While syncing: the folder being looked at, and how far (paths looked at, of all there are).
	Doing       string
	Done, Total int
	// Recent are the last files the passes did something to, the newest first, for the window to list.
	Recent []Happened
}

// Happened is an event of a pass, with its folder here and when.
type Happened struct {
	Event
	Local string
	At    time.Time
}

// RecentKept bounds Status.Recent.
const RecentKept = 30

// Client runs the sync of the one folder chosen, in the background, and says how it goes.
type Client struct {
	work        sync.Mutex // Do not change a mount during a pass or a menu action.
	mountView   func(*Engine) error
	recoverView func(string) error

	path    string // the settings file
	mu      sync.Mutex
	s       Settings
	status  Status
	remote  *Remote
	engines map[string]*Engine // by the server folder's id
	kick    chan struct{}
	heard   chan struct{} // the server said something changed there
	listen  []func(Status)
	// The marks (K1815): what changed here since the last pass, by path, and who hears that marks changed.
	touched     map[string]time.Time
	marksHeard  []func(root string)
	hearers     map[int]hearer // the socket's connections, each for as long as it lasts
	hearerN     int
	stored      string        // the session as the keyring has it
	Interval    time.Duration // between passes when nothing is heard; 30 s at first
	Show        func()        // brings the window up: a second KeptBox started asks for it, on the socket
	OpenURL     func(string)  // opens the web app in the browser: the file manager's menu asks for it
	ActionError func(error)   // A menu action failed after Dolphin closed the menu.
}

// SettingsPath is where the program keeps its settings: the system's place for them.
func SettingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "KeptBox", "desktop.json"), nil
}

// Open reads the settings at path (none yet is a first start).
func Open(path string) (*Client, error) {
	c := &Client{path: path, kick: make(chan struct{}, 1), heard: make(chan struct{}, 1), Interval: 30 * time.Second, engines: map[string]*Engine{}, touched: map[string]time.Time{}, hearers: map[int]hearer{}}
	c.mountView = c.mountFolder
	c.recoverView = recoverMount
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &c.s); err != nil {
			return nil, err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	if c.s.OldLocal != "" && len(c.s.Folders) == 0 {
		c.s.Folders = []Pair{{Local: c.s.OldLocal, RemoteID: c.s.OldRemoteID, RemotePath: c.s.OldRemotePath}}
	}
	c.s.OldLocal, c.s.OldRemoteID, c.s.OldRemotePath = "", "", ""
	if c.s.InKeyring && c.s.Token == "" {
		if tok, err := keyring.Get(c.account()); err == nil {
			c.s.Token, c.stored = tok, tok
		} else {
			c.status.Err = "the session could not be read from the system's keyring"
		}
	}
	if c.s.Device == "" {
		c.s.Device, _ = os.Hostname()
	}
	if c.s.Token != "" {
		c.remote = NewRemote(c.s.Server, c.s.Token, nil)
	}
	c.status.State = c.stateNow()
	return c, nil
}

func (c *Client) stateNow() State {
	switch {
	case c.remote == nil:
		return SignedOut
	case len(c.s.Folders) == 0:
		return Choosing
	case c.s.Paused:
		return Paused
	case len(c.status.Failures) > 0:
		return Trouble
	}
	return Idle
}

func (c *Client) save() error {
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	s := c.s
	s.Folders = append([]Pair{}, c.s.Folders...)
	// The session to the keyring when there is one; gone from it when signed out.
	switch {
	case s.Token != "" && s.Token == c.stored:
		s.Token, s.InKeyring = "", true
	case s.Token != "" && keyring.Set(c.account(), s.Token) == nil:
		c.stored = s.Token
		s.Token, s.InKeyring = "", true
	case s.Token == "" && c.stored != "":
		keyring.Delete(c.account())
		c.stored, s.InKeyring = "", false
	default:
		s.InKeyring = false
	}
	c.s.InKeyring = s.InKeyring
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// account is the session's name in the keyring: the server and who signed in.
func (c *Client) account() string { return c.s.Server + " " + c.s.Username }

// OnChange hears every change of status.
func (c *Client) OnChange(f func(Status)) {
	c.mu.Lock()
	c.listen = append(c.listen, f)
	c.mu.Unlock()
}

func (c *Client) set(f func(*Status)) {
	c.mu.Lock()
	f(&c.status)
	st, ls := c.status, append([]func(Status){}, c.listen...)
	for _, h := range c.hearers {
		ls = append(ls, h.status)
	}
	c.mu.Unlock()
	for _, l := range ls {
		l(st)
	}
}

// Status is the client's status now.
func (c *Client) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

// Settings are the settings now.
func (c *Client) Settings() Settings {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.s
	s.Folders = append([]Pair{}, c.s.Folders...)
	return s
}

// Remote is the signed-in session, nil when signed out.
func (c *Client) Remote() *Remote {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.remote
}

// SignIn signs in to a server and keeps the session.
func (c *Client) SignIn(ctx context.Context, server, login, password, code string) error {
	server = strings.TrimRight(strings.TrimSpace(server), "/")
	if !strings.Contains(server, "://") {
		server = "https://" + server
	}
	r, err := SignIn(ctx, server, login, password, code, nil)
	if err != nil {
		return err
	}
	c.work.Lock()
	defer c.work.Unlock()
	if err := c.stopFolders(); err != nil {
		return err
	}
	c.mu.Lock()
	if c.stored != "" { // a session kept before, under its name
		keyring.Delete(c.account())
		c.stored = ""
	}
	c.status.Storage = nil
	c.remote, c.s.Server, c.s.Token, c.s.Username = r, server, r.Token(), login
	err = c.save()
	c.mu.Unlock()
	c.set(func(s *Status) { s.State = c.stateNow(); s.Err = "" })
	return err
}

// SignOut forgets the session and the folders; nothing is deleted on either side.
func (c *Client) SignOut() error {
	c.work.Lock()
	defer c.work.Unlock()
	if err := c.stopFolders(); err != nil {
		return err
	}
	c.mu.Lock()
	c.remote, c.engines = nil, map[string]*Engine{}
	c.s.Token = ""
	err := c.save() // out of the keyring, under the name it was kept by
	server := c.s.Server
	c.s = Settings{Server: server, Device: c.s.Device}
	if e := c.save(); err == nil {
		err = e
	}
	c.mu.Unlock()
	c.set(func(s *Status) { *s = Status{State: SignedOut} })
	return err
}

// Errors of a pair that cannot be added.
var (
	ErrNoFolder     = errors.New("that folder is not there")
	ErrOverlapHere  = errors.New("that folder is in, or holds, a folder already kept")
	ErrOverlapThere = errors.New("that server folder is in, or holds, a server folder already kept")
)

// Choose adds a pair: the folder here and the folder on the server kept the same, and starts. Neither may
// be in or hold one already kept: two pairs would then sync the same files twice.
func (c *Client) Choose(local, remoteID, remotePath string) error {
	return c.ChooseMode(local, remoteID, remotePath, false)
}

// ChooseMode sets the choice before the first pass can download anything.
func (c *Client) ChooseMode(local, remoteID, remotePath string, on bool) error {
	if fi, err := os.Stat(local); err != nil || !fi.IsDir() {
		return ErrNoFolder
	}
	local, err := canonical(local)
	if err != nil {
		return err
	}
	if on && within(c.path, local) {
		return errSettings
	}
	c.work.Lock()
	defer c.work.Unlock()
	c.mu.Lock()
	r, have := c.remote, append([]Pair{}, c.s.Folders...)
	c.mu.Unlock()
	if r == nil {
		return errors.New("not signed in")
	}
	for _, p := range have {
		if l, err := canonical(p.Local); err == nil && (within(local, l) || within(l, local)) {
			return ErrOverlapHere
		}
	}
	// On the server: none of the new folder's above it is kept, and it is above none kept.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	above := func(id string) (map[string]bool, error) {
		seen := map[string]bool{id: true}
		for n := 0; n < 256; n++ {
			node, err := r.Get(ctx, id)
			if err != nil {
				return nil, err
			}
			if node.ParentID == nil {
				break
			}
			id = *node.ParentID
			seen[id] = true
		}
		return seen, nil
	}
	mine, err := above(remoteID)
	if err != nil {
		return err
	}
	for _, p := range have {
		if mine[p.RemoteID] {
			return ErrOverlapThere
		}
		theirs, err := above(p.RemoteID)
		if err != nil && !IsStatus(err, 404) {
			return err
		}
		if theirs[remoteID] {
			return ErrOverlapThere
		}
	}
	c.mu.Lock()
	c.s.Folders = append(c.s.Folders, Pair{Local: local, RemoteID: remoteID, RemotePath: remotePath, OnDemand: on})
	c.s.Paused = false
	delete(c.engines, remoteID) // a state of this folder kept from before is read again
	err = c.save()
	c.mu.Unlock()
	if err != nil {
		return err
	}
	c.set(func(s *Status) { s.State = c.stateNow(); s.Err = "" })
	c.SyncNow()
	return nil
}

// Forget stops keeping a pair the same: nothing is deleted, here or on the server, and its state goes
// (added again later, it starts as the first time: both sides put together, nothing deleted).
func (c *Client) Forget(remoteID string) error {
	c.work.Lock()
	defer c.work.Unlock()
	if err := c.stopFolder(remoteID); err != nil {
		return err
	}
	c.mu.Lock()
	kept := c.s.Folders[:0:0]
	for _, p := range c.s.Folders {
		if p.RemoteID != remoteID {
			kept = append(kept, p)
		}
	}
	c.s.Folders = kept
	delete(c.engines, remoteID)
	os.Remove(c.statePath(remoteID))
	err := c.save()
	c.mu.Unlock()
	c.set(func(s *Status) {
		s.forgetFailures(remoteID)
		s.State = c.stateNow()
		var fs []FolderStatus
		for _, f := range s.Folders {
			if f.Pair.RemoteID != remoteID {
				fs = append(fs, f)
			}
		}
		s.Folders = fs
	})
	return err
}

// canonical is a folder's path with its links followed, to compare.
func canonical(p string) (string, error) {
	p, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if q, err := filepath.EvalSymlinks(p); err == nil {
		p = q
	}
	return filepath.Clean(p), nil
}

// within reports whether p is root or in it.
func within(p, root string) bool {
	if p == root {
		return true
	}
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// Pause stops the passes, or lets them go on.
func (c *Client) Pause(on bool) error {
	c.mu.Lock()
	c.s.Paused = on
	err := c.save()
	c.mu.Unlock()
	c.set(func(s *Status) { s.State = c.stateNow() })
	c.marksChanged(c.roots()...)
	if !on {
		c.SyncNow()
	}
	return err
}

// roots are the kept folders here.
func (c *Client) roots() []string {
	var out []string
	for _, f := range c.Settings().Folders {
		out = append(out, filepath.Clean(f.Local))
	}
	return out
}

// SetInFileManager keeps whether the file manager shows what is kept.
func (c *Client) SetInFileManager(on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.s.InFileManager = on
	return c.save()
}

// SyncNow asks for a pass as soon as the one going on, if any, ends.
func (c *Client) SyncNow() {
	select {
	case c.kick <- struct{}{}:
	default:
	}
}

func (c *Client) statePath(remoteID string) string {
	return filepath.Join(filepath.Dir(c.path), "state-"+sanitize(remoteID)+".json")
}

func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, s)
}

// pass runs one sync of each pair, if they may run now.
func (c *Client) pass(ctx context.Context) {
	c.work.Lock()
	defer c.work.Unlock()
	c.mu.Lock()
	if c.remote == nil || len(c.s.Folders) == 0 {
		c.mu.Unlock()
		return
	}
	pairs, remote, paused := append([]Pair{}, c.s.Folders...), c.remote, c.s.Paused
	c.mu.Unlock()
	if !paused {
		c.set(func(s *Status) { s.State = Syncing })
	}
	var all Report
	var fs []FolderStatus
	var firstErr error
	signedOut := false
	for _, p := range pairs {
		e, err := c.startFolder(p, remote)
		if err != nil {
			fs = append(fs, FolderStatus{Pair: p, Err: err.Error()})
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if paused {
			continue
		}
		began := time.Now()
		var said time.Time
		e.Progress = func(done, total int) {
			if done < total && time.Since(said) < 250*time.Millisecond {
				return // a few times a second is enough to see it move
			}
			said = time.Now()
			c.set(func(s *Status) { s.Doing, s.Done, s.Total = p.Local, done, total })
		}
		rep, err := e.Sync(ctx)
		f := FolderStatus{Pair: p, Report: rep, Review: e.review, ManyGone: e.review != nil}
		if err != nil {
			f.Err = err.Error()
			if firstErr == nil || errors.Is(firstErr, ErrManyGone) && !errors.Is(err, ErrManyGone) {
				firstErr = err // trouble said before a question
			}
		}
		fs = append(fs, f)
		if err == nil {
			c.looked(filepath.Clean(p.Local), began)
		}
		c.marksChanged(filepath.Clean(p.Local))
		if len(rep.Recent) > 0 {
			now := time.Now()
			c.set(func(s *Status) {
				var news []Happened
				for i := len(rep.Recent) - 1; i >= 0 && len(news) < RecentKept; i-- {
					news = append(news, Happened{Event: rep.Recent[i], Local: p.Local, At: now})
				}
				s.Recent = append(news, s.Recent...)
				if len(s.Recent) > RecentKept {
					s.Recent = s.Recent[:RecentKept]
				}
			})
		}
		all.Uploaded += rep.Uploaded
		all.Downloaded += rep.Downloaded
		all.TrashedThere += rep.TrashedThere
		all.TrashedHere += rep.TrashedHere
		all.Conflicts += rep.Conflicts
		all.Skipped += rep.Skipped
		all.Moved += rep.Moved
		all.Problems = append(all.Problems, rep.Problems...)
		if IsStatus(err, 401) {
			signedOut = true
			break // the session is over for every pair
		}
	}
	var storage *Storage
	if !signedOut && (!paused || c.Status().Storage == nil) {
		storage, _ = remote.storage(ctx)
	}
	if paused && firstErr == nil {
		if storage != nil {
			c.set(func(s *Status) { s.Storage = storage })
		}
		return
	}
	c.set(func(s *Status) {
		s.Storage = storage
		for _, f := range fs {
			s.updateFailures(f, c.engines[f.Pair.RemoteID])
		}
		s.Last, s.Report, s.Err, s.Folders = time.Now(), all, "", fs
		s.Doing, s.Done, s.Total = "", 0, 0
		switch {
		case signedOut:
			s.State, s.Err = SignedOut, "the server asks you to sign in again"
		case firstErr != nil && !errors.Is(firstErr, ErrManyGone):
			s.State, s.Err = Trouble, firstErr.Error()
		case firstErr != nil:
			s.State, s.Err = NeedsYou, firstErr.Error()
		default:
			s.State = c.stateNow()
		}
	})
	if signedOut {
		c.stopFolders()
		c.mu.Lock()
		c.remote, c.s.Token = nil, ""
		c.save()
		c.mu.Unlock()
	}
}

// hearServer keeps a stream open to the server while there is something to sync, so that what changes there
// comes here at once rather than at the next round (K1814). Cut off, it connects again, waiting longer
// each time up to a minute.
func (c *Client) hearServer(ctx context.Context) {
	wait := time.Second
	for ctx.Err() == nil {
		c.mu.Lock()
		r, have := c.remote, len(c.s.Folders) > 0
		c.mu.Unlock()
		if r == nil || !have {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			continue
		}
		sctx, cancel := context.WithCancel(ctx)
		go func() { // signed out, or another session: this stream is not the one wanted
			t := time.NewTicker(2 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-sctx.Done():
					return
				case <-t.C:
					c.mu.Lock()
					stale := c.remote != r || len(c.s.Folders) == 0
					c.mu.Unlock()
					if stale {
						cancel()
						return
					}
				}
			}
		}()
		began := time.Now()
		r.Events(sctx, func() {
			select {
			case c.heard <- struct{}{}:
			default:
			}
		})
		cancel()
		if time.Since(began) > time.Minute {
			wait = time.Second // it had been up: try again soon
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(2*wait, time.Minute)
	}
}

// Run makes passes until ctx ends: when asked, when something changes in the folder (a moment after),
// when the server says something changed there (a moment after), and every Interval otherwise.
func (c *Client) Run(ctx context.Context) {
	defer func() {
		c.work.Lock()
		defer c.work.Unlock()
		c.stopFolders()
	}()
	go c.hearServer(ctx)
	c.SyncNow()
	w, _ := fsnotify.NewWatcher()
	watched := map[string]bool{}
	var events <-chan fsnotify.Event
	if w != nil {
		defer w.Close()
		events = w.Events
	}
	tick := time.NewTicker(c.Interval)
	defer tick.Stop()
	var settle, marks <-chan time.Time
	marking := map[string]bool{}
	for {
		if w != nil {
			now := map[string]bool{}
			for _, p := range c.Settings().Folders {
				if p.OnDemand {
					continue
				} // The mount itself tells us about edits.
				now[p.Local] = true
				if !watched[p.Local] {
					addTree(w, p.Local)
					c.SyncNow() // what changed before it was watched (during the first pass, say) is not heard
				}
			}
			for l := range watched {
				if !now[l] {
					removeTree(w, l)
				}
			}
			watched = now
		}
		select {
		case <-ctx.Done():
			return
		case <-c.kick:
			c.pass(ctx)
		case <-tick.C:
			c.pass(ctx)
		case ev := <-events:
			if strings.Contains(ev.Name, string(filepath.Separator)+Kept) {
				continue // the engine's own files
			}
			if root := c.touch(ev.Name, time.Now()); root != "" {
				marking[root] = true
				if marks == nil {
					marks = time.After(300 * time.Millisecond) // a folder copied in is many events: marks said once
				}
			}
			if ev.Op&fsnotify.Create != 0 {
				if fi, err := os.Stat(ev.Name); err == nil && fi.IsDir() {
					addTree(w, ev.Name)
				}
			}
			settle = time.After(2 * time.Second) // saving takes a few writes: one pass after the last
		case <-c.heard:
			if settle == nil {
				settle = time.After(time.Second) // several changes there come together: one pass for them
			}
		case <-settle:
			settle = nil
			c.pass(ctx)
		case <-marks:
			marks = nil
			for r := range marking {
				c.marksChanged(r)
			}
			marking = map[string]bool{}
		}
	}
}

func addTree(w *fsnotify.Watcher, root string) {
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if d.Name() == Kept {
			return filepath.SkipDir
		}
		w.Add(p)
		return nil
	})
}

func removeTree(w *fsnotify.Watcher, root string) {
	for _, p := range w.WatchList() {
		if p == root || strings.HasPrefix(p, root+string(filepath.Separator)) {
			w.Remove(p)
		}
	}
}
