package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/keptbox/keptbox/server/internal/vaultdrop"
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
	// Way is Up or Both. Empty is from before there was a choice, or from an older version that wrote the settings again.
	Way string `json:"way,omitempty"`
}

// The ways a kept folder goes.
const (
	Both = "both" // in sync: what changes or is deleted on one side does so on the other
	Up   = "up"   // only backed up (backup.go)
	// and InVault: backed up into the vault (vault.go)
)

// Settings are what the program keeps between starts, in the person's own settings folder.
type Settings struct {
	Server string `json:"server"`
	Token  string `json:"token,omitempty"` // the session, when the system has no keyring: the file is the person's alone (0600)
	// InKeyring says the session is in the system's keyring, not in the file.
	InKeyring bool   `json:"token_in_keyring,omitempty"`
	Username  string `json:"username,omitempty"`
	// Root is the top folder of the person signed in, which no other person and no other server has: the kept folders are theirs.
	Root string `json:"root,omitempty"`
	// HomeKey is what the server proves itself with (proof.go).
	HomeKey string `json:"home_key,omitempty"`
	Folders []Pair `json:"folders,omitempty"` // each kept the same as its folder on the server (K1806)
	// LeftOut are folders of the server's not kept on this computer, by the kept folder they are in.
	LeftOut map[string][]Out `json:"left_out,omitempty"`
	// Vault is what this computer puts files into the vault with. It opens nothing (vaultdrop.Dropper). In the file only when the system has
	// no keyring; VaultKey is its public half, by which it is known there.
	Vault    *vaultdrop.Dropper `json:"vault,omitempty"`
	VaultKey string             `json:"vault_key,omitempty"`
	// Files say which files of a kept folder are synced, for those where it is not all of them (ADR 0105).
	Files  map[string]Choice `json:"files,omitempty"`
	Device string            `json:"device,omitempty"`
	Paused bool              `json:"paused,omitempty"`
	// PausedUntil is when a pause for a while ends (ms); 0: when the person says so.
	PausedUntil int64 `json:"paused_until,omitempty"`
	// UpLimit and DownLimit hold what is sent and brought, in kB a second; 0: no limit.
	UpLimit   int `json:"up_limit,omitempty"`
	DownLimit int `json:"down_limit,omitempty"`
	// SendTo is the folder on the server the Share menu sent to last (ADR 0098).
	SendTo SendTo `json:"send_to,omitzero"`
	// InFileManager: the file manager shows what is kept (K1818): Dolphin's plugins, places and icons.
	InFileManager bool `json:"in_file_manager,omitempty"`
	// InSidebar: the kept folders are among the file manager's places (ADR 0091), and Sidebar are those this program put there.
	InSidebar bool     `json:"in_sidebar,omitempty"`
	Sidebar   []string `json:"sidebar,omitempty"`
	// StartSet: whether to start with the computer was decided, by the person or once by the program.
	StartSet bool `json:"start_set,omitempty"`
	// NoUpdates: new versions are not looked for (ADR 0083). Of this computer, whoever is signed in.
	NoUpdates bool `json:"no_updates,omitempty"`
	// RestOnBattery: nothing goes while the computer runs on its battery. Of this computer, too.
	RestOnBattery bool `json:"rest_on_battery,omitempty"`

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
	Resting  bool      // Paused because the computer runs on its battery, not by the person
	Last     time.Time // the last pass that ended
	Report   Report
	Err      string
	Folders  []FolderStatus
	// While syncing: the folder being looked at, and how far (paths looked at, of all there are).
	Doing       string
	Done, Total int
	// The files on their way now (a pass sends one at a time; files on demand come beside it), what the pass
	// has to move and has moved, and how fast it goes, in bytes a second.
	Going []Transfer
	Work  Work
	Speed float64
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
const RecentKept = 200

// Client runs the sync of the one folder chosen, in the background, and says how it goes.
type Client struct {
	work        sync.Mutex // Do not change a mount during a pass or a menu action.
	workCtx     context.Context
	cancelWork  context.CancelFunc
	cancelPass  context.CancelFunc
	waiting     int // Window actions waiting for the pass to stop.
	mountView   func(*Engine) error
	recoverView func(string) error

	path    string // the settings file
	mu      sync.Mutex
	s       Settings
	status  Status
	remote  *Remote
	engines map[string]*Engine // by the server folder's id
	going   going
	kick    chan struct{}
	look    chan struct{} // new versions are wanted now
	heard   chan struct{} // the server said something changed there
	listen  []func(Status)
	// The marks (K1815): what changed here since the last pass, by path, and who hears that marks changed.
	touched       map[string]time.Time
	sidebar       sync.Mutex // one change to the file manager's places at a time
	explorerAsked atomic.Bool
	marksHeard    []func(root string)
	hearers       map[int]hearer // the socket's connections, each for as long as it lasts
	hearerN       int
	stored        string        // the session as the keyring has it
	vaultStored   string        // the same of what this computer puts files into the vault with
	Interval      time.Duration // between passes when nothing is heard; 30 s at first
	Show          func()        // brings the window up: a second KeptBox started asks for it, on the socket
	power         power         // rests on battery (power.go)
	Quit          func()        // ends the program: the installer of a new version asks for it (Windows)
	OpenURL       func(string)  // opens the web app in the browser: the file manager's menu asks for it
	ActionError   func(error)   // A menu action failed after Dolphin closed the menu.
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
	c := &Client{path: path, kick: make(chan struct{}, 1), look: make(chan struct{}, 1), heard: make(chan struct{}, 1), Interval: 30 * time.Second, power: power{onBattery: func() bool { _, on := battery(); return on }, every: 30 * time.Second}, engines: map[string]*Engine{}, touched: map[string]time.Time{}, hearers: map[int]hearer{}}
	c.workCtx, c.cancelWork = context.WithCancel(context.Background())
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
	c.readVaultKey()
	if c.s.Device == "" {
		c.s.Device = hostname()
	}
	if c.s.Token != "" {
		c.remote = NewRemote(c.s.Server, c.s.Token, nil)
		c.remote.ProvenBy(c.s.HomeKey)
		c.applyLimits()
	}
	if c.pauseOver() {
		c.s.Paused, c.s.PausedUntil = false, 0
	}
	c.readActivity()
	c.status.State = c.stateNow()
	return c, nil
}

func (c *Client) stateNow() State {
	switch {
	case c.remote == nil:
		return SignedOut
	case len(c.s.Folders) == 0:
		return Choosing
	case c.held():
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
	c.keepVaultKey(&s)
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return replaceFile(tmp, c.path)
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
	c.status.Resting = c.power.resting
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
	s.LeftOut = maps.Clone(c.s.LeftOut) // the lists are replaced whole, never changed
	s.Files = maps.Clone(c.s.Files)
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
	me, err := r.me(ctx)
	if err != nil {
		return err
	}
	root := me.RootID
	if err := r.learnProof(ctx); err != nil {
		return err
	}
	c.work.Lock()
	defer c.work.Unlock()
	if err := c.stopFolders(); err != nil {
		return err
	}
	another, err := c.anothers(ctx, r, me, server)
	if err != nil {
		return err
	}
	c.mu.Lock()
	if another { // the folders here are of who was signed in before: they stay as they are, on both sides
		c.engines, c.s = map[string]*Engine{}, c.forAnother()
		os.Remove(c.activityPath())
		c.status = Status{}
	}
	if c.stored != "" { // a session kept before, under its name
		keyring.Delete(c.account())
		c.stored = ""
	}
	c.status.Storage = nil
	c.remote, c.s.Server, c.s.Token, c.s.Username, c.s.Root, c.s.HomeKey = r, r.address(), r.Token(), login, root, r.provenBy()
	c.applyLimits()
	err = c.save()
	c.mu.Unlock()
	c.set(func(s *Status) { s.State = c.stateNow(); s.Err = "" })
	return err
}

// anothers says whether the folders kept here belong to somebody else than who signed in now, on this server or another one. The session
// may have ended by itself, and the next one at this computer is not always the same person.
func (c *Client) anothers(ctx context.Context, r *Remote, me account, server string) (bool, error) {
	s := c.Settings()
	if s.Root != "" {
		return s.Root != me.RootID, nil
	}
	// Kept before it was written down whose they are. The name says it on the same server, also when the folder is no more there or is
	// another's who shares it.
	if len(s.Folders) == 0 || s.Server == server && me.is(s.Username) {
		return false, nil
	}
	for _, f := range s.Folders {
		if f.Sealed() {
			return true, nil // the vault is of one person, and there is no folder to see by whose it is
		}
	}
	for _, f := range s.Folders { // the same person by another name or address: one of the folders is in their own files
		chain, err := r.above(ctx, f.RemoteID)
		if err != nil && !IsStatus(err, http.StatusNotFound) && !IsStatus(err, http.StatusForbidden) {
			return false, err
		}
		if slices.Contains(chain, me.RootID) || len(chain) > 0 && me.is(s.Username) { // or it is there for one of that name
			return false, nil
		}
	}
	return true, nil
}

// ofComputer are the settings that stay whoever is signed in. c.mu is held.
func (c *Client) ofComputer() Settings {
	return Settings{Server: c.s.Server, Device: c.s.Device, UpLimit: c.s.UpLimit, DownLimit: c.s.DownLimit, NoUpdates: c.s.NoUpdates, RestOnBattery: c.s.RestOnBattery,
		InFileManager: c.s.InFileManager && marksWhenAsked.Load(), InSidebar: c.s.InSidebar, Sidebar: c.s.Sidebar, StartSet: c.s.StartSet}
}

// forAnother are the settings for whoever signs in next: those of the computer. What it puts files into the vault with goes too. c.mu is
// held.
func (c *Client) forAnother() Settings {
	if c.vaultStored != "" {
		keyring.Delete(vaultAccount(c.s.VaultKey))
		c.vaultStored = ""
	}
	return c.ofComputer()
}

// SignOut forgets the session and the folders; nothing is deleted on either side.
func (c *Client) SignOut() error {
	c.lockWindow(true)
	defer c.work.Unlock()
	if err := c.stopFolders(); err != nil {
		return err
	}
	c.mu.Lock()
	c.remote, c.engines = nil, map[string]*Engine{}
	c.s.Token = ""
	err := c.save() // out of the keyring, under the name it was kept by
	c.s = c.forAnother()
	os.Remove(c.activityPath())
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

// Choose adds a pair: the folder here and the folder on the server kept the same, and starts. The one here may not be in or hold one
// already kept, and the one on the server is then left out of the other: two pairs would sync the same files twice.
func (c *Client) Choose(local, remoteID, remotePath string) error {
	return c.ChooseMode(local, remoteID, remotePath, false)
}

// ChooseMode sets the choice before the first pass can download anything.
func (c *Client) ChooseMode(local, remoteID, remotePath string, on bool) error {
	return c.ChooseWithout(local, remoteID, remotePath, on, nil)
}

// ChooseWithout is ChooseMode with folders left out from the start: nothing of them ever comes here.
func (c *Client) ChooseWithout(local, remoteID, remotePath string, on bool, out []Out) error {
	return c.Keep(Pair{Local: local, RemoteID: remoteID, RemotePath: remotePath, OnDemand: on}, out, Choice{})
}

// Keep keeps a pair the same, without the folders left out, and only what is chosen of its files: nothing else ever goes or comes.
func (c *Client) Keep(pair Pair, out []Out, what Choice) error {
	return c.keepIn(pair, out, what, pair.RemoteID)
}

// keepIn is Keep for a folder that is made for it with others in the folder top on the server: that one is what a kept folder around them
// leaves out.
func (c *Client) keepIn(pair Pair, out []Out, what Choice, top string) error {
	local, remoteID, on := pair.Local, pair.RemoteID, pair.OnDemand
	if fi, err := os.Stat(local); err != nil || !fi.IsDir() {
		return ErrNoFolder
	}
	if pair.Sealed() {
		return errVaultOther // KeepInVault alone knows how
	}
	local, err := canonical(local)
	if err != nil {
		return err
	}
	if on && within(c.path, local) {
		return errSettings
	}
	c.lockWindow(false)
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pair.Local = local
	if pair.Way != Up || on {
		pair.Way = Both
	}
	// On the server it may be in a kept folder, or hold one: the outer then leaves the inner out (nested.go).
	mine, err := r.chain(ctx, remoteID)
	if err != nil {
		return err
	}
	lists := map[string][]Out{}
	for _, p := range have {
		more, err := room(p, c.Settings().LeftOut[p.RemoteID], mine, top, false)
		if err != nil {
			return err
		}
		if more != nil {
			lists[p.RemoteID] = append(slices.Clone(c.Settings().LeftOut[p.RemoteID]), *more)
		}
	}
	in, err := c.hold(ctx, r, remoteID)
	if err != nil {
		return err
	}
	if pair.Way == Up || on {
		out = nil // nothing comes from there anyway, or all of it is shown
	}
	if out, err = apart(pair, out, in, false); err != nil {
		return err
	}
	c.mu.Lock()
	was := c.s
	c.s.Folders = append(slices.Clone(c.s.Folders), pair)
	if on {
		what = Choice{}
	}
	c.setOut(remoteID, out)
	for id, list := range lists {
		c.setOut(id, list)
		delete(c.engines, id) // it has no mount; it starts anew with the list
	}
	c.setFiles(remoteID, what)
	c.s.Paused, c.s.PausedUntil = false, 0
	delete(c.engines, remoteID) // a state of this folder kept from before is read again
	if err = c.save(); err != nil {
		c.goBack(was)
	}
	c.mu.Unlock()
	if err != nil {
		return err
	}
	c.set(func(s *Status) { s.State = c.stateNow(); s.Err = "" })
	c.SyncNow()
	return nil
}

// goBack puts the settings back after they could not be saved: what was said to have failed is not done until the program closes.
// Where the session is kept stays as it is now. c.mu is held.
func (c *Client) goBack(was Settings) {
	was.InKeyring = c.s.InKeyring
	c.s = was
}

// Forget stops keeping a pair the same: nothing is deleted, here or on the server, and its state goes
// (added again later, it starts as the first time: both sides put together, nothing deleted).
func (c *Client) Forget(remoteID string) error {
	c.lockWindow(true)
	defer c.work.Unlock()
	if err := c.stopFolder(remoteID); err != nil {
		return err
	}
	c.mu.Lock()
	was := c.s
	kept := c.s.Folders[:0:0]
	for _, p := range c.s.Folders {
		if p.RemoteID != remoteID {
			kept = append(kept, p)
		}
	}
	c.s.Folders = kept
	c.setOut(remoteID, nil)
	c.setFiles(remoteID, Choice{})
	delete(c.engines, remoteID)
	// Its state goes aside before the settings are saved, and for good after: a computer that stops in between finds a folder with no
	// state, or none, never an old state for a folder added again, which would take what is not here for deleted.
	state := c.statePath(remoteID)
	files := []string{state, state + ".uploads"}
	for _, f := range files {
		os.Remove(f + ".gone")
		if err := os.Rename(f, f+".gone"); err != nil {
			os.Remove(f)
		}
	}
	err := c.save()
	if err != nil {
		c.goBack(was)
		for _, f := range files {
			os.Rename(f+".gone", f)
		}
		c.mu.Unlock()
		c.SyncNow() // it goes on
		return err
	}
	for _, f := range files {
		os.Remove(f + ".gone")
	}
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
	c.SyncNow()
	return nil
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

// Pause stops the passes, the one going on too (a big file goes on later from where it was), or lets them
// go on.
func (c *Client) Pause(on bool) error {
	if !on {
		c.mu.Lock()
		c.power.goOn()
		c.mu.Unlock()
	}
	return c.pause(on, 0)
}

// PauseFor pauses for a while, and goes on by itself after it.
func (c *Client) PauseFor(d time.Duration) error {
	return c.pause(true, time.Now().Add(d).UnixMilli())
}

// pauseOver reports whether a pause for a while has ended. By the clock on the wall: a laptop asleep does not
// stop it.
func (c *Client) pauseOver() bool {
	return c.s.Paused && c.s.PausedUntil != 0 && time.Now().UnixMilli() >= c.s.PausedUntil
}

func (c *Client) pause(on bool, until int64) error {
	c.mu.Lock()
	c.s.Paused, c.s.PausedUntil = on, until
	err := c.save()
	if on && c.cancelPass != nil {
		c.cancelPass()
	}
	c.mu.Unlock()
	c.set(func(s *Status) { s.State = c.stateNow() })
	c.marksChanged(c.roots()...)
	if !on || until != 0 { // going on, or Run is to wait for the end of it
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
	c.s.InFileManager = on
	err := c.save()
	c.mu.Unlock()
	c.set(func(*Status) {}) // the file manager is told of the folders, or of none
	return err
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
	ctx, done := c.workContext(ctx)
	defer done()
	c.work.Lock()
	defer c.work.Unlock()
	c.mu.Lock()
	if c.remote == nil || len(c.s.Folders) == 0 || c.waiting > 0 || ctx.Err() != nil {
		c.mu.Unlock()
		return
	}
	ctx, c.cancelPass = context.WithCancel(ctx)
	defer func() {
		c.mu.Lock()
		c.cancelPass()
		c.cancelPass = nil
		c.mu.Unlock()
	}()
	pairs, remote, paused, unknown := append([]Pair{}, c.s.Folders...), c.remote, c.held(), c.s.Root == ""
	c.mu.Unlock()
	if unknown { // signed in before it was written down
		if root, err := remote.Root(ctx); err == nil && root != "" {
			c.mu.Lock()
			c.s.Root = root
			c.save()
			c.mu.Unlock()
		}
	}
	c.learnProof(ctx, remote)
	if !paused {
		c.set(func(s *Status) { s.State = Syncing })
	}
	var all Report
	var fs []FolderStatus
	var firstErr error
	signedOut := false
	for _, p := range pairs {
		if ctx.Err() != nil {
			break
		}
		e, err := c.startFolder(p, remote)
		if err != nil {
			fs = append(fs, FolderStatus{Pair: p, Err: words(err)})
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
			if !p.Sealed() {
				err = remote.ofFolder(ctx, p.RemoteID, err)
			}
			f.Err = words(err)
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
			c.saveActivity()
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
	if ctx.Err() == nil && !signedOut && (!paused || c.Status().Storage == nil) {
		storage, _ = remote.storage(ctx)
	}
	// A window action interrupted this pass. Leave the last report and
	// any outstanding questions intact.
	if ctx.Err() != nil {
		c.set(func(s *Status) {
			s.Doing, s.Done, s.Total = "", 0, 0
			s.Going, s.Work, s.Speed = nil, Work{}, 0
			s.State = c.stateNow()
			for _, f := range s.Folders {
				if f.ManyGone && s.State == Idle {
					s.State = NeedsYou
				}
			}
		})
		return
	}
	if paused && firstErr == nil {
		// The mount can still add safety copies while sync is paused.
		c.set(func(s *Status) {
			if storage != nil {
				s.Storage = storage
			}
		})
		return
	}
	c.set(func(s *Status) {
		s.Storage = storage
		for _, f := range fs {
			s.updateFailures(f, c.engines[f.Pair.RemoteID])
		}
		s.Last, s.Report, s.Err, s.Folders = time.Now(), all, "", fs
		s.Doing, s.Done, s.Total = "", 0, 0
		s.Going, s.Work, s.Speed = nil, Work{}, 0
		switch {
		case signedOut:
			s.State, s.Err = SignedOut, "the server asks you to sign in again"
		case firstErr != nil && !errors.Is(firstErr, ErrManyGone):
			s.State, s.Err = Trouble, words(firstErr)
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

// learnProof gets what the server proves itself with, for a program signed in before that was asked. A server that has none is
// asked again with the next pass, as it may have been updated.
func (c *Client) learnProof(ctx context.Context, r *Remote) {
	if r.provenBy() != "" || r.learnProof(ctx) != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	key, at := r.provenBy(), r.address()
	if c.remote != r || key == c.s.HomeKey && at == c.s.Server {
		return
	}
	if at != c.s.Server && c.stored != "" { // the session is kept under the server's address
		keyring.Delete(c.account())
		c.stored = ""
	}
	c.s.HomeKey, c.s.Server = key, at
	c.save()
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

// anyDown says whether what changes on the server matters here: some folder is not only backed up.
func (c *Client) anyDown() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.ContainsFunc(c.s.Folders, Pair.comes)
}

// Run makes passes until ctx ends: when asked, when something changes in the folder (a moment after),
// when the server says something changed there (a moment after), and every Interval otherwise.
func (c *Client) Run(ctx context.Context) {
	// A pass may itself be waiting behind a window action.
	stop := context.AfterFunc(ctx, c.interruptWork)
	defer stop()
	defer func() {
		c.interruptWork()
		c.work.Lock()
		defer c.work.Unlock()
		c.stopFolders()
	}()
	go c.hearServer(ctx)
	go c.tellGoing(ctx)
	c.lookAtPower() // before the first pass
	go c.watchPower(ctx)
	c.SyncNow()
	w := newWatch()
	defer w.Close()
	watched := map[string]bool{}
	tick := time.NewTicker(c.Interval)
	defer tick.Stop()
	var settle, marks <-chan time.Time
	marking := map[string]bool{}
	for {
		now := map[string]bool{}
		for _, p := range c.Settings().Folders {
			if p.OnDemand {
				continue
			} // The mount itself tells us about edits.
			now[p.Local] = true
			if w.Add(p.Local) {
				c.SyncNow() // what changed before it was watched (during the first pass, say) is not heard
			}
		}
		for l := range watched {
			if !now[l] {
				w.Remove(l)
			}
		}
		watched = now
		var goOn <-chan time.Time
		c.mu.Lock()
		over, until := c.pauseOver(), c.s.PausedUntil
		c.mu.Unlock()
		if over {
			c.pause(false, 0)
		} else if until != 0 {
			goOn = time.After(time.Until(time.UnixMilli(until)))
		}
		select {
		case <-ctx.Done():
			return
		case <-c.kick:
			c.pass(ctx)
		case <-goOn:
		case <-tick.C:
			c.pass(ctx)
		case p := <-w.changed:
			if strings.Contains(p, string(filepath.Separator)+Kept) {
				continue // the engine's own files
			}
			if root := c.touch(p, time.Now()); root != "" {
				marking[root] = true
				if marks == nil {
					marks = time.After(300 * time.Millisecond) // a folder copied in is many events: marks said once
				}
			}
			settle = time.After(2 * time.Second) // saving takes a few writes: one pass after the last
		case <-c.heard:
			if settle == nil && c.anyDown() {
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
