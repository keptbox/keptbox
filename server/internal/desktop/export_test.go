package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"sync"
	"testing"
	"time"
)

// SetBeforePlace runs f as a file brought here is about to take its place, for tests.
func (e *Engine) SetBeforePlace(f func(rel string)) { e.beforePlace = f }

// SetMeanwhile runs f just before the folder is prepared ("prepare"), listed ("list") or added to ("bring"), for tests.
func (e *Engine) SetMeanwhile(f func(at string)) { e.meanwhile = f }

// HideHere makes the system hide what is called so, for one test.
func HideHere(t *testing.T, names ...string) {
	was := hiddenHere
	hiddenHere = func(d fs.DirEntry) bool { return slices.Contains(names, d.Name()) }
	t.Cleanup(func() { hiddenHere = was })
}

// ImagineDisk has f asked to write a file down in place of the disk, for one test.
func ImagineDisk(t *testing.T, f func(*os.File) error) {
	was, wrote := writeOut, toDisk
	writeOut, toDisk = f, f
	t.Cleanup(func() { writeOut, toDisk = was, wrote })
}

// StartedAgo has this computer be one that started so long ago, or at a time that is not known for 0, for one test.
func StartedAgo(t *testing.T, d time.Duration) {
	was := startedFor
	startedFor = func() time.Duration { return d }
	t.Cleanup(func() { startedFor = was })
}

// NotChangedSince has the file at rel, as it is now, be one that nothing touched since it was noted: a test cannot set when a file last changed.
func (e *Engine) NotChangedSince(rel string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if fi, err := os.Lstat(e.abs(rel)); err == nil {
		b := e.base[rel]
		b.Ctime = ctimeAt(e.abs(rel), fi)
		e.base[rel] = b
	}
}

// NotChangedSince is that of its engines.
func (c *Client) NotChangedSince(rel string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.engines {
		e.NotChangedSince(rel)
	}
}

// MemoryKeyring is a keyring in memory, or none at all when Broken: the tests never touch the system's.
type MemoryKeyring struct {
	mu     sync.Mutex
	Kept   map[string]string
	Broken bool
}

var errNoKeyring = errors.New("no keyring here")

func (k *MemoryKeyring) Set(a, s string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.Broken {
		return errNoKeyring
	}
	k.Kept[a] = s
	return nil
}

func (k *MemoryKeyring) Get(a string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if s, ok := k.Kept[a]; ok && !k.Broken {
		return s, nil
	}
	return "", errNoKeyring
}

func (k *MemoryKeyring) Delete(a string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.Kept, a)
	return nil
}

// UseKeyring puts k in the system's keyring's place.
func UseKeyring(k Keyring) { keyring = k }

func init() { keyring = &MemoryKeyring{Kept: map[string]string{}} }

// SetSaveEvery sets how often a pass keeps what it has done; Known is how many paths the base knows.
func (e *Engine) SetSaveEvery(d time.Duration) { e.saveEvery = d }
func (e *Engine) Known() int                   { return len(e.base) }

// UseHTTP makes the client's session speak through hc, for tests of a network that fails.
func (c *Client) UseHTTP(hc *http.Client) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.remote = NewRemote(c.s.Server, c.s.Token, hc)
	c.applyLimits()
}

// SetRemote has the client speak to another server than it signed in to, as when somebody sits between.
func (c *Client) SetRemote(r *Remote) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.remote = r
	c.applyLimits()
}

// Touched is what the watcher heard changed since the last pass.
func (c *Client) Touched() map[string]time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]time.Time{}
	for k, v := range c.touched {
		out[k] = v
	}
	return out
}

// SetPatience makes the waits for the server short.
func SetPatience(answer, still time.Duration) (back func()) {
	a, s := answerWithin, stillFor
	answerWithin, stillFor = answer, still
	return func() { answerWithin, stillFor = a, s }
}

// RenameHere is renameHere, for a disk that does not tell large letters from small.
func RenameHere(from, to string) error { return renameHere(from, to) }

// WriteSettings writes a settings file, as a program before this start left it.
func WriteSettings(file string, s Settings) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return os.WriteFile(file, b, 0o600)
}

// AtOnce is how many files a pass moves together.
const AtOnce = atOnce

// The disk these run on may be a small one that others fill: only a test that says so runs out of room.
func init() { spaceOf = func(string) (int64, int64, error) { return 1 << 40, 1 << 41, nil } }

func (e *Engine) SetSpace(free, total int64) {
	e.space = func(string) (int64, int64, error) { return free, total, nil }
}

func (c *Client) Pass(ctx context.Context) { c.pass(ctx) }

func (c *Client) SettingsFile() string { return c.path }

// SetForeignFor sets how long a listing of a folder in somebody else's files holds.
func SetForeignFor(d time.Duration) (back func()) {
	was := foreignFor
	foreignFor = d
	return func() { foreignFor = was }
}

// MarksWhenAsked has the file manager's part hear of the folders only while the person wants marks, as on macOS and Windows.
func MarksWhenAsked(t *testing.T, on bool) {
	was := marksWhenAsked.Swap(on)
	t.Cleanup(func() { marksWhenAsked.Store(was) })
}

// SetPower has the client ask f whether the computer runs on its battery, often, for tests; before Run.
func (c *Client) SetPower(f func() bool) { c.power.onBattery, c.power.every = f, 20*time.Millisecond }

// OwnAmong is what OwnFolders makes of the system's folders, for tests.
func OwnAmong(all []OwnFolder, home string, env map[string]string, kept []Pair) []OwnFolder {
	return ownAmong(all, home, func(k string) string { return env[k] }, kept)
}

// AsOnAMac leaves the libraries of macOS's programs alone, or not, for tests; it answers how to put it back.
func AsOnAMac(on bool) func() {
	was := libraries
	libraries = on
	return func() { libraries = was }
}

// FileID is a file's identity on its disk.
var FileID = fileID

// UpListsEvery is how often a backup with nothing to send looks at the server.
func UpListsEvery(d time.Duration) (back func()) {
	was := upListsEvery
	upListsEvery = d
	return func() { upListsEvery = was }
}

// LeadsAway says whether what has a mode is a link to another place.
var LeadsAway = leadsAway

// LockedNow is what the window would show of e, and RemoveLockedNow what it does when the person says yes to that.
func (e *Engine) LockedNow() *LockedAway {
	e.lockedShown.mu.Lock()
	defer e.lockedShown.mu.Unlock()
	return e.lockedShown.shown
}
func (e *Engine) RemoveLockedNow(ctx context.Context, shown *LockedAway) error {
	return e.removeLockedAway(ctx, shown)
}

// ProofWithin makes the wait for the proof short, for one test.
func ProofWithin(t *testing.T, d time.Duration) {
	was := proofWithin
	proofWithin = d
	t.Cleanup(func() { proofWithin = was })
}
