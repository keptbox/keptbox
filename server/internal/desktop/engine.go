package desktop

import (
	"cmp"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/keptbox/keptbox/server/internal/names"
	"github.com/keptbox/keptbox/server/internal/vaultdrop"
	"github.com/zeebo/blake3"
	"golang.org/x/text/unicode/norm"
)

// The rules of a sync, each one a way sync clients lose files:
//
//   - What was seen last on both sides is kept (the base). A change is a difference from it, on one side
//     or the other; time on the clocks decides nothing.
//   - Both sides changed the same file differently: both are kept, the computer's under a conflict name,
//     sent to the server too. Never one silently over the other.
//   - Deleted here: to the server's trash, at the revision seen, never what changed there since.
//     Deleted there: moved here into .keptbox/trash, not deleted.
//   - Many gone at once (a folder emptied or a disk not mounted) stops the sync and asks, on either side.
//   - A file written here goes in under a temporary name and is renamed in its place, only if what is
//     there is what was seen.
//   - Lock files, temporary files and the system's clutter are left out; links are not followed.
//   - What cannot be looked at here (a link, a folder that does not let itself be read) is not "deleted
//     here": it and what is in it are left alone, on both sides.
//   - A name from the server is held to the server's own rules: none of them leads out of the folder.
//   - A server that went back in time (a backup restored) knows less than this computer: what it lost goes
//     to it again, and what is newer here is never written over.

// Kept is the folder of the engine's own things inside the synced folder: its trash and files on their way.
const Kept = ".keptbox"

// ErrManyGone stops a sync that would delete a large part of one side: the person decides.
var ErrManyGone = errors.New("Many files are missing. Choose whether to delete them or put them back.")

// Entry is what a path was when both sides were last the same.
type Entry struct {
	Virtual   bool         `json:"virtual,omitempty"`    // This inode started as an online name.
	LocalMode *os.FileMode `json:"local_mode,omitempty"` // Only for the exact bytes freed here.
	Online    bool         `json:"online,omitempty"`     // Only the name is here. Missing bytes are not a deletion.
	NodeID    string       `json:"node"`
	Rev       int64        `json:"rev"`
	Dir       bool         `json:"dir,omitempty"`
	Hash      string       `json:"hash,omitempty"`  // BLAKE3, hex, as the server's
	Read      int64        `json:"read,omitempty"`  // nanoseconds, when the file here was last read whole for its hash
	Ctime     int64        `json:"ctime,omitempty"` // nanoseconds, the last change of any kind, where the system tells it
	Size      int64        `json:"size,omitempty"`
	Mtime     int64        `json:"mtime,omitempty"` // nanoseconds, the local file's
	Ino       uint64       `json:"ino,omitempty"`   // the local file's identity, to follow a rename (K1805)
	Born      int64        `json:"born,omitempty"`  // when what has that identity was made: a disk gives it again (bornAt)
	Gone      bool         `json:"gone,omitempty"`  // Only in a folder that is backed up: sent once, and deleted there since.
	// Only in a folder that goes into the vault (vault.go).
	Said    int64  `json:"said,omitempty"`    // the date its name there has, ms
	Name    string `json:"name,omitempty"`    // the SHA-256 of its sealed name
	Unnamed string `json:"unnamed,omitempty"` // the sealed name, while the server could not be told it
}

// kept says whether the server has it, as far as is known: not once it was deleted there, nor while the vault was not told what it is.
func (b Entry) kept() bool { return !b.Gone && b.Unnamed == "" }

// Folder is one folder kept in sync: where it is here, which folder on the server.
type Folder struct {
	OnDemand bool
	UpOnly   bool   // only backed up: nothing comes from the server, and nothing is deleted there (backup.go)
	Local    string // an absolute path on this computer
	RemoteID string // the server folder's ID
	State    string // the file the base is kept in, outside the folder
	Device   string // this computer's name, in conflict copies' names
	// Sealed: it goes into the vault, to Place in it, under Vault (vault.go). Without that nothing goes at all.
	Sealed bool
	Place  string
	Vault  *vaultdrop.Dropper
}

// Report says what a pass did.
type Report struct {
	failures                                                                   []Failure
	busy                                                                       map[string]bool
	Uploaded, Downloaded, TrashedThere, TrashedHere, Conflicts, Skipped, Moved int
	Problems                                                                   []string
	Recent                                                                     []Event // the files it moved, the last ones
	Listed                                                                     bool    // the server's side was listed in full
}

// What a pass did to a file, as Event.What says it.
const (
	Sent       = "sent"
	Brought    = "brought"
	Conflicted = "conflict"      // To is the copy that keeps what was here
	Renamed    = "moved"         // To is the new path
	WentThere  = "trashed-there" // to the server's trash, gone here
	WentHere   = "trashed-here"  // to the trash here (.keptbox/trash), gone there
	LeftHere   = "left"          // a folder left out went from here; it is on the server
)

// Event is one file a pass did something to, its path in the folder ("/" between names).
type Event struct {
	What, Path, To string
	Dir            bool `json:",omitempty"` // a folder's
}

// recentKept bounds the events one report keeps: the last ones.
const recentKept = 50

func (e *Engine) note(what, p, to string) { e.noteOf(what, p, to, false) }

func (e *Engine) noteOf(what, p, to string, dir bool) {
	e.report.Recent = append(e.report.Recent, Event{What: what, Path: p, To: to, Dir: dir})
	if len(e.report.Recent) > recentKept {
		e.report.Recent = e.report.Recent[len(e.report.Recent)-recentKept:]
	}
}

// Engine runs the passes of one folder and serves its files on demand.
type Engine struct {
	copies        copyIndex
	origins       map[string]copyOrigin
	lockedAway    map[string]lockedAway // by path in the trash here (lockedaway.go)
	lockedShown   lockedList
	workContext   func(context.Context) (context.Context, func())
	result        func(path, action string, err error)
	mu            sync.Mutex // Protects the base and local changes through the mount.
	batch         sync.Mutex // One pass or availability change at a time.
	moving        map[string]chan struct{}
	together      bool             // Files go beside the pass (hands): mu is let go while anything waits.
	incoming      map[string]int64 // Downloads that sweep must leave alone.
	pending       map[string]Entry // Crash recovery entries during Free, included in every save.
	saving, saved uint64
	commit        sync.Mutex       // Publish state snapshots in order even when writes overlap.
	changing      chan struct{}    // Closed when the change being saved is kept or undone: other saves wait for it.
	unsaved       map[*change]bool // Changes whose save is still running: other snapshots keep what was before.
	edits         map[string]bool
	pins          map[string]bool
	open          map[uint64]int // Open files in the mount, by inode.
	unmount       func() error

	out, wasOut   map[string]bool // Folders left out, by node; as the state kept them.
	leaving, left map[string]bool // Where they are in this pass, by path: still here in part, or gone.

	what                  Choice          // Which files are synced; chosen: the base holds none of the others.
	chosen                bool            //
	aside                 map[string]bool // Left aside here for what it is, not for its name: nothing at its place is touched.
	mixedHere, mixedThere map[string]bool // Folders with something left aside in them, on either side as last listed.
	lone                  map[string]bool // Folders here with nothing else in them, not on the server.
	pruned                map[string]Node // The server's that are not here, taken out of this pass.

	places   places                   // big uploads cut off, to go on with
	box      string                   // the vault that the base is of
	boxBegan int64                    // which one that is on the server, as it said in this pass
	told     map[string]string        // what the journal says of each node, while somebody wants to know
	renewed  func(*vaultdrop.Dropper) // hears that F.Vault is another by now

	F     Folder
	R     *Remote
	Now   func() time.Time
	Guard int // how many may go at once without asking; 0 uses the normal limits
	// AllowManyGone lets the next pass go on past the guard, once the person said it is right.
	AllowManyGone bool
	review        *DeletionReview
	restoreMany   bool
	retryFirst    string
	// Progress hears how far a pass is: the paths looked at, of all there are.
	Progress func(done, total int)
	// Work hears what the pass found to send and bring, and again as each file of it is done.
	Work func(Work)
	// Began hears of each file on its way: at is told how far it is and how much moved, end that it ended.
	Began       func(p string, up bool, size int64) (at func(done int64, moved int), end func())
	saveEvery   time.Duration // what is done kept this often during a pass: a long first one stopped goes on
	base        map[string]Entry
	oneWay      bool   // the base is of a folder that was only backed up: nothing in it says that a file is to be deleted
	cursor      int64  // where in the server's change journal the last pass began (K1806)
	atHead      string // the node of the journal's entry there: another one, and the server went back
	tail        int64  // the same of the last entry known, with those of what this program sent since
	tailAt      string
	mark        string            // what the server had then, of everybody: it says itself whether it still does
	wrote       bool              // something was sent since then
	sent        []string          // the nodes of it: until the journal is read, only they tell whether the server still has them
	lost        map[string]bool   // those that the journal does not have, for the pass that follows
	listed      map[string]string // the nodes there in this pass, and where (anothers)
	twin        bool              // a folder here is the same as another one's there (twinOf)
	back        bool              // the server went back, and no pass has come to follow that yet
	remoteCache map[string]Node   // the server's side as the last pass listed it
	sinceListed int               // passes since the server's side was last listed in full
	behind      bool              // something changed there since (only backed up: then it is not listed at once)
	spot        spot              // where on the server the folder is
	listedAt    time.Time         // when the server's side was last listed in full, and how long it took
	listTook    time.Duration
	report      *Report
	space       func(string) (int64, int64, error)
	tempWriter  func(*os.File) io.Writer
	beforePlace func(rel string) // tests: runs as a file brought here is about to take its place
	here        fs.FileInfo      // the folder as the pass that runs found it; nil between passes
	meanwhile   func(at string)  // tests: runs just before the folder is prepared, listed or added to
	skipped     map[string]bool  // what the last look here could not keep: links, names the server refuses
	seen        atomic.Pointer[look]
	fresh       sync.Map // path -> Entry: what a batch changed since seen was published, for the view
}

// NewEngine reads the folder's base.
func NewEngine(f Folder, r *Remote) (*Engine, error) {
	e := &Engine{
		places: places{file: f.State + ".uploads"},
		F:      f, R: r, Now: time.Now, saveEvery: 30 * time.Second,
		space: spaceOf, tempWriter: func(f *os.File) io.Writer { return f },
		result: func(string, string, error) {}, report: &Report{},
		out: map[string]bool{}, wasOut: map[string]bool{},
		moving: map[string]chan struct{}{}, incoming: map[string]int64{},
		base: map[string]Entry{}, pins: map[string]bool{}, open: map[uint64]int{},
	}
	b, err := os.ReadFile(f.State)
	if err == nil {
		var st state
		if err := json.Unmarshal(b, &st); err == nil && st.Vault != nil {
			if !f.Sealed { // its files are in the vault: nothing of this may be taken for what is in a folder there
				return nil, fmt.Errorf("the sync's state %s is of a folder that goes into the vault", f.State)
			}
			e.box, e.cursor, e.atHead = st.Vault.Box, st.Cursor, st.Head
			e.tail, e.tailAt, e.back, e.mark, e.sent = st.Tail, st.TailAt, st.Back, st.Mark, st.Unread
			maps.Copy(e.base, st.Vault.Sent)
		} else if f.Sealed {
			return nil, fmt.Errorf("the sync's state %s is not of a folder that goes into the vault", f.State)
		} else if err == nil && (st.Base != nil || st.OneWay) {
			e.review = st.Review
			e.origins, e.lockedAway = st.Origins, st.Locked
			e.base, e.cursor, e.atHead = st.Base, st.Cursor, st.Head
			e.tail, e.tailAt, e.back = st.Tail, st.TailAt, st.Back
			e.mark, e.sent = st.Mark, st.Unread
			if e.oneWay = st.OneWay; e.oneWay {
				e.base = map[string]Entry{}
				maps.Copy(e.base, st.Sent)
			}
			for p, entry := range st.Online {
				entry.Online = true
				e.base[p] = entry
			}
			for _, id := range st.Out {
				e.wasOut[id] = true
			}
			if st.Pins != nil {
				e.pins = st.Pins
			}
		} else if e.base, err = firstState(b); err != nil {
			return nil, fmt.Errorf("the sync's state %s is damaged: %w", f.State, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for p := range e.base {
		if !validPath(p) && !(f.Sealed && utf8.ValidString(p) && vaultdrop.PlainPath(p)) {
			delete(e.base, p) // never one of this folder's, whatever wrote it
		}
	}
	e.indexCopies()
	e.showLocked()
	e.publish(false)
	return e, nil
}

// firstState reads a state as the first alpha kept it: the base alone. What a version after this one keeps may look like it, with nothing
// known of any file in it.
func firstState(b []byte) (map[string]Entry, error) {
	var base map[string]Entry
	if err := json.Unmarshal(b, &base); err != nil {
		return nil, err
	}
	if base == nil {
		return nil, errors.New("there is nothing in it")
	}
	for p, b := range base {
		if b.NodeID == "" {
			return nil, fmt.Errorf("%q is no file", p)
		}
	}
	return base, nil
}

// state is what the state file holds.
type state struct {
	Origins map[string]copyOrigin `json:"safety_copies,omitempty"`
	Locked  map[string]lockedAway `json:"locked_away,omitempty"`
	Review  *DeletionReview       `json:"review,omitempty"`
	// Older clients only read Base. If they saw an online file there,
	// they would send its absence to the server as a deletion.
	Online map[string]Entry `json:"online,omitempty"`
	Pins   map[string]bool  `json:"pins,omitempty"`
	Out    []string         `json:"left_out,omitempty"` // folders left out, by node, as the last pass knew them
	Cursor int64            `json:"cursor"`
	Head   string           `json:"head,omitempty"` // the node the entry at Cursor was about
	Tail   int64            `json:"tail,omitempty"` // the last entry known, which a pass may have written itself
	TailAt string           `json:"tail_at,omitempty"`
	Mark   string           `json:"mark,omitempty"`   // what the server said it had then
	Unread []string         `json:"unread,omitempty"` // nodes sent since, when the journal could not be read after it
	Back   bool             `json:"back,omitempty"`
	Base   map[string]Entry `json:"base"`
	// Of a folder that is only backed up, in place of Base: an older version knows no such folder and would
	// delete what is missing on one side. Without a Base it does not start on it.
	OneWay bool             `json:"one_way,omitempty"`
	Sent   map[string]Entry `json:"sent,omitempty"`
	Vault  *vaultState      `json:"vault,omitempty"` // likewise, of one that goes into the vault
}

// FullListingEvery bounds how many passes go on the journal alone: changes others make in a folder shared
// with the person are written in its owner's journal, not theirs, and are seen at the next full listing.
const FullListingEvery = 10

// journal reads the server's change journal from where the last pass began to its end: where it ends, and
// whether anything was written in it since.
//
// The entry the last pass ended at is read again, and the last one that was there when that pass was through: what it sent is after the
// first and up to the second. When one is not there, or is about something else, the server is not as it was then but as it was before
// (a backup restored). back says so, until a pass has followed it. The server says so too, of its mark: that one knows of what is in the
// journals of others, and of entries that were written anew under the same number.
//
// What was sent and never read back is looked for by itself: a node the journal does not have was lost (lost).
func (e *Engine) journal(ctx context.Context) (head int64, at string, changed, back bool, err error) {
	cursor, at, first := e.cursor, e.atHead, e.atHead != ""
	if first {
		cursor--
	} else if cursor > 0 { // a state that does not say what it saw: it could be of any server
		e.back, changed, cursor = true, true, 0
	}
	tail, mark, sent := e.tailAt == "" || e.tail <= e.cursor, e.mark, len(e.sent)
	unread := map[string]bool{}
	for _, id := range e.sent {
		unread[id] = true
	}
	for {
		page, err := e.changes(ctx, cursor, mark)
		if err != nil {
			return 0, "", false, false, err
		}
		if page.WentBack {
			e.back, changed = true, true
		}
		entries, next, more := page.Entries, page.Cursor, page.More
		mark = ""
		if first {
			if len(entries) == 0 || entries[0].Seq != e.cursor || entries[0].NodeID != e.atHead {
				e.back, changed = true, true
				// Where it ends now: from the start, as nothing else is known of it.
				e.cursor, e.atHead, cursor, at, first = 0, "", 0, "", false
				continue
			}
			entries, first = entries[1:], false
		}
		tail = tail || slices.ContainsFunc(entries, func(c Change) bool { return c.Seq == e.tail && c.NodeID == e.tailAt })
		for _, c := range entries {
			if e.told != nil {
				e.told[c.NodeID] = c.Op
			}
			if c.Seq > e.tail && !e.spot.foreign {
				delete(unread, c.NodeID)
			}
		}
		if len(entries) > 0 {
			changed, at = true, entries[len(entries)-1].NodeID
		}
		cursor = next
		if !more {
			if !tail {
				e.back = true
			}
			e.tail, e.tailAt, e.mark, e.wrote = cursor, at, page.Mark, false
			e.lost, e.sent = unread, append(slices.Collect(maps.Keys(unread)), e.sent[sent:]...)
			return cursor, at, changed || e.back || len(e.lost) > 0, e.back, nil
		}
	}
}

// changes is one part of the journal.
func (e *Engine) changes(ctx context.Context, cursor int64, mark string) (page Changes, err error) {
	err = e.unlocked(func() error {
		page, err = e.R.Changes(ctx, cursor, mark)
		return err
	})
	if err == nil && page.More && (len(page.Entries) == 0 || page.Cursor <= cursor) {
		err = errors.New("the server's list of changes does not go on. The next pass tries again")
	}
	return page, err
}

// noteTail reads on to where the journal ends once something was sent. A server that does not have that entry later has lost what was sent;
// from the entry before it alone, the files would look deleted there.
func (e *Engine) noteTail(ctx context.Context) {
	if !e.wrote && len(e.sent) == 0 {
		return
	}
	if ctx.Err() != nil { // the pass was stopped, and nobody waits for this long
		var cancel func()
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
	}
	e.wrote = false
	sent := len(e.sent) // what is sent beside this meanwhile may come after what is read here
	tail, at := e.tail, e.tailAt
	for cursor := e.tail; ; {
		page, err := e.changes(ctx, cursor, "")
		if err != nil {
			e.wrote = true // and the tail stays: what was sent is looked for after it
			return
		}
		if n := len(page.Entries); n > 0 {
			tail, at = page.Entries[n-1].Seq, page.Entries[n-1].NodeID
		}
		if !page.More {
			e.tail, e.tailAt, e.mark, e.sent = tail, at, page.Mark, slices.Clone(e.sent[sent:])
			return
		}
		cursor = page.Cursor
	}
}

func (e *Engine) save(paths ...string) error { return e.saveWith(nil, paths...) }

// change is one change to the base or the pins that is kept only once the state file has it.
type change struct {
	base   map[string]*Entry // the entries before it; nil: there was none
	pinned bool              // it changes the pins
	pins   map[string]bool   // the pins before it
	set    map[string]bool   // the pins it sets, as they were set
}

// setEntries puts the entries in the base (nil removes one) and keeps them only when they are saved. Until
// then other saves write the old entries, so a change that is undone never reaches the file through them.
func (e *Engine) setEntries(set map[string]*Entry, paths ...string) error {
	c := &change{base: map[string]*Entry{}}
	for p, b := range set {
		if old, ok := e.base[p]; ok {
			c.base[p] = &old
		} else {
			c.base[p] = nil
		}
		if b == nil {
			delete(e.base, p)
		} else {
			e.base[p] = *b
		}
		e.follow(p)
	}
	return e.keep(c, paths...)
}

// setPins replaces the pins, and keeps the new ones only when they are saved, as setEntries.
func (e *Engine) setPins(pins map[string]bool) error {
	c := &change{pinned: true, pins: e.pins, set: maps.Clone(pins)}
	e.pins = pins
	return e.keep(c)
}

func (e *Engine) keep(c *change, paths ...string) error {
	if e.unsaved == nil {
		e.unsaved = map[*change]bool{}
	}
	e.unsaved[c] = true
	err := e.saveWith(c, paths...)
	delete(e.unsaved, c)
	if err != nil && e.F.OnDemand {
		e.commit.Lock()
		published := e.saved >= e.saving // no other snapshot was taken since this one
		e.commit.Unlock()
		if published {
			// Its write was published before a later step failed (the folder's sync): undone, it must not stay.
			defer e.save()
		}
	}
	if err != nil {
		for p, b := range c.base {
			if b == nil {
				delete(e.base, p)
			} else {
				e.base[p] = *b
			}
		}
		if c.pinned {
			e.unpin(c)
		}
		if e.F.OnDemand {
			e.publish(false) // the view may have taken the change from the base meanwhile
		}
	}
	return err
}

// unpin undoes the pins c set, those that are still as it set them: a move while it was written (rekey)
// keeps its own.
func (e *Engine) unpin(c *change) {
	if e.pins == nil {
		e.pins = map[string]bool{}
	}
	keys := maps.Clone(c.set)
	if keys == nil {
		keys = map[string]bool{}
	}
	maps.Copy(keys, c.pins)
	for k := range keys {
		was, had := c.pins[k]
		set, has := c.set[k]
		if had == has && was == set {
			continue
		}
		if now, ok := e.pins[k]; ok != has || now != set {
			continue
		}
		if had {
			e.pins[k] = was
		} else {
			delete(e.pins, k)
		}
	}
}

// snapshot is the state to write: own's change in it, the other changes still being saved left out.
func (e *Engine) snapshot(own *change) state {
	view := make(map[string]Entry, len(e.base))
	for p, b := range e.base {
		if reserved, ok := e.pending[p]; ok {
			b = reserved
		}
		view[p] = b
	}
	pins := e.pins
	for c := range e.unsaved {
		if c == own {
			continue
		}
		for p, b := range c.base {
			if b == nil {
				delete(view, p)
			} else {
				view[p] = *b
			}
		}
		if c.pinned {
			pins = c.pins
		}
	}
	st := state{
		Origins: maps.Clone(e.origins), Locked: maps.Clone(e.lockedAway), Review: e.review, Pins: maps.Clone(pins),
		Out: slices.Sorted(maps.Keys(e.wasOut)), Cursor: e.cursor, Head: e.atHead, Tail: e.tail, TailAt: e.tailAt, Mark: e.mark, Unread: slices.Clone(e.sent), Back: e.back, Base: make(map[string]Entry, len(view)), Online: map[string]Entry{},
	}
	for p, b := range view {
		if b.Online {
			st.Online[p] = b
		} else {
			st.Base[p] = b
		}
	}
	if e.oneWay {
		st.OneWay, st.Sent, st.Base = true, st.Base, nil
	}
	if e.F.Sealed {
		st.OneWay, st.Vault, st.Base = false, &vaultState{Box: e.box, Sent: st.Base}, nil
	}
	return st
}

// saveWith writes the state. On demand the lock is let go while it writes, and plain saves may overlap: the
// later snapshot wins. A change waits for the one before it, and while it is written no other save takes a
// snapshot, so none can write it if it is undone, nor write over it once kept.
func (e *Engine) saveWith(own *change, paths ...string) error {
	if !e.F.OnDemand {
		e.saving++
		return e.writeSnapshot(e.snapshot(own), e.saving)
	}
	if e.busy(paths...) != nil {
		return errors.New("This file is busy. Try again.")
	}
	done := make(chan struct{})
	for _, p := range paths {
		if p != "" {
			e.moving[p] = done
		}
	}
	defer func() {
		for _, p := range paths {
			delete(e.moving, p)
		}
		close(done)
	}()
	for e.changing != nil {
		wait := e.changing
		e.mu.Unlock()
		<-wait
		e.mu.Lock()
	}
	if own != nil {
		mine := make(chan struct{})
		e.changing = mine
		defer func() { // with the lock held again: the caller undoes the change before anyone snapshots
			e.changing = nil
			close(mine)
		}()
	}
	st := e.snapshot(own)
	e.saving++
	seq := e.saving
	e.mu.Unlock()
	defer e.mu.Lock()
	return e.writeSnapshot(st, seq)
}

func (e *Engine) writeSnapshot(st state, seq uint64) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return e.writeState(b, seq)
}

func (e *Engine) writeState(b []byte, seq uint64) error {
	tmp, err := os.CreateTemp(filepath.Dir(e.F.State), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = e.tempWriter(tmp).Write(b)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	e.commit.Lock()
	if seq > e.saved {
		if err := replaceFile(tmp.Name(), e.F.State); err != nil {
			e.commit.Unlock()
			return err
		}
		e.saved = seq
	}
	e.commit.Unlock()
	if e.F.OnDemand {
		// The new name must survive a power cut before we can free bytes.
		return syncDir(filepath.Dir(e.F.State))
	}
	return nil
}

// syncDir makes a new name in dir survive a power cut. FAT cannot sync a folder (EINVAL): its names are
// written with the data there, so that is not a failure.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOTSUP) {
		return err
	}
	return nil
}

// systems is what a system leaves by itself in the folders it shows. Nobody misses it, and it goes with its folder.
func systems(name string) bool {
	switch strings.ToLower(name) {
	case ".ds_store", "thumbs.db", "desktop.ini", ".localized", ".directory":
		return true
	}
	return strings.HasPrefix(name, "._")
}

// ignored is what is never sent nor brought: the engine's own folder, office lock files and temporary
// files, and the system's clutter.
func ignored(name string) bool {
	low := strings.ToLower(name)
	switch {
	case name == Kept, systems(name):
		return true
	case strings.HasPrefix(name, "~$"), strings.HasPrefix(name, ".~lock."):
		return true
	case strings.HasSuffix(low, ".tmp"), strings.HasSuffix(low, ".part"), strings.HasSuffix(low, ".crdownload"), strings.HasSuffix(low, ".kept-partial"):
		return true
	case libraries && (strings.HasSuffix(low, ".photoslibrary") || strings.HasSuffix(low, ".musiclibrary") || strings.HasSuffix(low, ".tvlibrary")):
		return true
	}
	return false
}

type local struct {
	dir   bool
	size  int64
	mtime int64
	ctime int64
	ino   uint64
	hash  string // filled only when needed
	read  int64  // when it was read for it; 0: the base's hash was believed
}

// scanLocal lists the folder here: path (with /) to what it is. Names the server would refuse are said,
// not sent.
func (e *Engine) scanLocal() (map[string]*local, error) {
	out := map[string]*local{}
	e.skipped, e.aside, e.mixedHere = map[string]bool{}, map[string]bool{}, map[string]bool{}
	root := e.F.Local
	e.disturb("list")
	var changed changeTimes
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p != root {
			return nil // deleted while it was listed
		}
		if err != nil {
			if p == root {
				return err
			}
			e.problem(relOf(root, p), words(err))
			e.skipped[relOf(root, p)] = true
			return nil
		}
		if p == root {
			return nil
		}
		if ignored(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if e.asideHere(d, func() string { return asTheServerWrites(root, relOf(root, p), d) }) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 || (!d.IsDir() && !d.Type().IsRegular()) {
			e.report.Skipped++ // links are not followed, devices and pipes mean nothing here
			e.skipped[relOf(root, p)] = true
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = asTheServerWrites(root, filepath.ToSlash(rel), d)
		if !e.takes(path.Base(rel)) {
			e.report.Skipped++
			e.skipped[relOf(root, p)] = true
			e.problem(relOf(root, p), "The server cannot use this name.")
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			e.problem(relOf(root, p), words(err))
			e.skipped[rel] = true
			return nil
		}
		l := &local{dir: d.IsDir(), ino: inode(fi)}
		if !l.dir {
			l.size, l.mtime, l.ctime = fi.Size(), fi.ModTime().UnixNano(), changed.of(p, fi)
		}
		out[rel] = l
		return nil
	})
	e.forgetAside()
	if err == nil {
		err = e.folderHere() // or what is missing went with its disk
	}
	return out, err
}

// takes says whether a file or folder here can go there under its name. In the vault the server never sees it, and it may be any.
func (e *Engine) takes(name string) bool {
	if e.F.Sealed {
		return utf8.ValidString(name) && PlainFolder(name)
	}
	clean, err := names.Clean(name)
	return err == nil && clean == name
}

// asTheServerWrites is rel, of the file or folder d, with each letter as one character, as the server holds names. macOS and its programs
// write a letter such as ğ as g and a mark after it. Only where the disk takes both for the same name; elsewhere they are two files.
func asTheServerWrites(root, rel string, d fs.DirEntry) string {
	if norm.NFC.IsNormalString(rel) {
		return rel
	}
	whole := norm.NFC.String(rel)
	fi, err := d.Info()
	if err != nil {
		return rel
	}
	if same, err := os.Lstat(filepath.Join(root, filepath.FromSlash(whole))); err != nil || !os.SameFile(fi, same) {
		return rel
	}
	return whole
}

// blind reports whether p is, or is in, something that could not be looked at here in this pass: what is
// or is not there says nothing then.
func (e *Engine) blind(p string) bool {
	for ; p != "." && p != ""; p = path.Dir(p) {
		if e.skipped[p] || e.aside[p] {
			return true
		}
	}
	return false
}

// settled is how old a file's time must be when it is read for the pair of size and time to tell a later
// save from this one: disks keep times in steps, up to two seconds on a USB stick.
const settled = int64(2 * time.Second)

// longAfter is how much later than its reading a file must have changed to be read again when it was not written down then when it
// had last changed: a file that came from the server has its reading from the beginning of the way here.
const longAfter = int64(time.Hour)

// asRead reports whether a file looks exactly as it did when its hash was taken, in a way that a save since
// then could not.
func asRead(b Entry, l *local) bool {
	if b.Dir || b.Online || b.Hash == "" || b.Size != l.size || b.Mtime != l.mtime {
		return false
	}
	if b.Ctime != 0 && l.ctime != 0 && b.Ctime != l.ctime {
		return false // a program may put a file's time back; this one it cannot
	}
	if b.Ctime == 0 && l.ctime != 0 && b.Read != 0 && l.ctime-b.Read >= longAfter {
		return false // from before this was kept (noteCtimes)
	}
	return b.Read == 0 || b.Read-b.Mtime >= settled || b.Mtime-b.Read >= settled
}

// hashOf is a local file's hash: the base's when the file looks as it did then, else read.
func (e *Engine) hashOf(rel string, l *local) (string, error) {
	if l.hash != "" {
		return l.hash, nil
	}
	if b, ok := e.base[rel]; ok && asRead(b, l) {
		l.hash = b.Hash
		return l.hash, nil
	}
	f, err := os.Open(e.abs(rel))
	if err != nil {
		return "", err
	}
	defer f.Close()
	l.read = time.Now().UnixNano()
	h := blake3.New()
	if err := e.transfer(rel, func() error {
		_, err := io.Copy(h, f)
		return err
	}); err != nil {
		return "", err
	}
	if fi, err := f.Stat(); err != nil || fi.Size() != l.size || fi.ModTime().UnixNano() != l.mtime {
		return "", errors.New("it changed while it was looked at; the next pass looks again")
	}
	if err := e.transfer(rel, func() error { return writeOut(f) }); err != nil {
		return "", err
	}
	l.hash = hex.EncodeToString(h.Sum(nil))
	return l.hash, nil
}

// errTwice is of a folder that is in the listing at two places: moved while it was listed, or the server is wrong about it.
var errTwice = errors.New("a folder was moved on the server while it was listed. The next pass looks again")

// maxDeep is how deep folders may lie in each other on the server: no person's do, and a list that goes on for ever ends there.
const maxDeep = 1000

var errDeep = errors.New("the folders on the server lie too deep in each other")

// usable says whether a name of the server's can be a file's here.
func usable(name string) bool {
	clean, err := names.Clean(name)
	return err == nil && clean == name && !ignored(name)
}

// scanRemote lists the server's folder: path to node.
func (e *Engine) scanRemote(ctx context.Context) (map[string]Node, error) {
	out := map[string]Node{}
	e.mixedThere = map[string]bool{}
	seen := map[string]bool{}
	deep := 0
	var walk func(id, prefix string) error
	walk = func(id, prefix string) error {
		if seen[id] {
			return errTwice
		}
		if deep++; deep > maxDeep {
			return errDeep
		}
		defer func() { deep-- }()
		seen[id] = true
		kids, err := e.children(ctx, id)
		if err != nil {
			return err
		}
		for _, n := range kids {
			if ignored(n.Name) {
				continue
			}
			if e.what.aside(n.Name, n.IsDir()) {
				above(e.mixedThere, prefix)
				continue
			}
			if clean, err := names.Clean(n.Name); err != nil || clean != n.Name {
				e.report.Skipped++
				for old, b := range e.base {
					if b.NodeID == n.ID {
						e.skipped[old] = true
					}
				}
				e.problem(path.Join(prefix, strconv.Quote(n.Name)), "This server name cannot be used here.")
				continue
			}
			rel := path.Join(prefix, n.Name)
			if _, dup := out[rel]; dup { // one took the other's place while the folder was listed: only one of them is this file
				return errTwice
			}
			if n.Size < 0 {
				return errors.New("the server's list of a folder is not right. The next pass looks again")
			}
			out[rel] = n
			if n.IsDir() && (!e.out[n.ID] || e.knows(n.ID, rel)) { // what has left is not looked into
				if err := walk(n.ID, rel); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return out, walk(e.F.RemoteID, "")
}

func (e *Engine) abs(rel string) string {
	if rel == "" {
		return e.F.Local
	}
	return filepath.Join(e.F.Local, filepath.FromSlash(rel))
}

// folderHere looks whether the folder is there, and a folder. A link in its place leads to another one: nothing is listed through it, so
// all would look deleted here. During a pass it has to be the very one the pass began with, too: a disk that is unplugged in the middle
// leaves its empty mount point.
func (e *Engine) folderHere() error {
	fi, err := os.Lstat(e.F.Local)
	if err == nil && leadsAway(fi.Mode()) {
		return fmt.Errorf("%s is a link to another place now. Put the folder back, or add the one that the link leads to.", e.F.Local)
	}
	if err != nil || !fi.IsDir() {
		return fmt.Errorf("the folder %s is not there: %w", e.F.Local, cmp.Or(err, fs.ErrNotExist))
	}
	if e.here != nil && !os.SameFile(e.here, fi) {
		return e.noDisk()
	}
	return nil
}

// makeHere makes a folder, and those above it, in the folder of this pass, whatever is in its place by now: one made where its disk was
// would be the first of a folder that looks emptied, and the engine's own would say that it is the one.
func (e *Engine) makeHere(rel string, mode fs.FileMode) error {
	root, err := os.OpenRoot(e.F.Local)
	if err != nil {
		return err
	}
	defer root.Close()
	if fi, err := root.Stat("."); err != nil || e.here != nil && !os.SameFile(e.here, fi) {
		return cmp.Or(err, e.noDisk())
	}
	return root.MkdirAll(filepath.FromSlash(rel), mode)
}

func (e *Engine) noDisk() error {
	return fmt.Errorf("%s is empty. Check that its disk is connected.", e.F.Local)
}

// stayHere takes the folder that is there now for the one of this pass.
func (e *Engine) stayHere() error {
	e.here = nil
	if err := e.folderHere(); err != nil {
		return err
	}
	fi, err := os.Lstat(e.F.Local)
	if err != nil {
		return err
	}
	os.SameFile(fi, fi) // Windows looks up which file it is only when it is first asked, by its path: now, and not once another is there
	e.here = fi
	return nil
}

// leadsAway says whether what has this mode is a link to another place: a symbolic link, or a junction or a mounted disk on Windows. A
// folder of OneDrive has a mark of its own there and is irregular too, but it is a folder.
func leadsAway(m fs.FileMode) bool {
	return !m.IsDir() && m&(fs.ModeSymlink|fs.ModeIrregular) != 0
}

func (e *Engine) disturb(at string) {
	if e.meanwhile != nil {
		e.meanwhile(at)
	}
}

// sameFolder looks whether the folder is the one the last passes kept: there, and with the engine's own
// folder in it, or with one of its files. A disk that is not mounted leaves an empty folder in its place, and a pass over that would
// empty the server's. A folder of the base alone does not say that it is the one: an earlier version could make one there.
func (e *Engine) sameFolder() error {
	if err := e.stayHere(); err != nil {
		return err
	}
	if len(e.base) == 0 {
		return nil
	}
	if _, err := os.Lstat(filepath.Join(e.F.Local, Kept)); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	files, folder := false, false
	for p, b := range e.base {
		files = files || !b.Dir && !b.Online
		if fi, err := os.Lstat(e.abs(p)); err == nil {
			if !fi.IsDir() {
				return nil // only the engine's folder was deleted
			}
			folder = true
		}
	}
	if folder && !files {
		return nil
	}
	return e.noDisk()
}

// sweep takes away what an earlier run, ended in the middle, left of a file on its way here.
func (e *Engine) sweep() {
	left, _ := filepath.Glob(filepath.Join(e.F.Local, Kept, "tmp", "in-*"))
	for _, p := range left {
		if _, active := e.incoming[p]; !active {
			os.Remove(p)
		}
	}
}

// Sync runs one pass: both sides listed, compared with the base, made the same.
func (e *Engine) Sync(ctx context.Context) (rep Report, err error) {
	e.batch.Lock()
	defer e.batch.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.trackEdits()
	defer func() { e.edits, e.here = nil, nil }()
	defer func() { e.publish(err == nil) }() // what is kept, for the file manager's marks (K1815)
	e.report, e.listed, e.twin = &Report{}, nil, false
	if e.F.Sealed {
		err = e.intoVault(ctx)
		return *e.report, err
	}
	if e.F.UpOnly {
		err = e.backUp(ctx)
		return *e.report, err
	}
	approved, restore := e.AllowManyGone, e.restoreMany
	e.AllowManyGone, e.restoreMany = false, false
	if err := e.sameFolder(); err != nil {
		return *e.report, err
	}
	if err := e.putAside(); err != nil {
		return *e.report, err
	}
	if e.review != nil {
		if restore {
			if err := e.putBack(ctx); err != nil {
				return *e.report, err
			}
		} else if !approved {
			return *e.report, ErrManyGone
		}
		e.remoteCache = nil
	}
	if err := e.prepare(); err != nil {
		return *e.report, err
	}
	e.sweep()
	if err := e.takeBack(); err != nil {
		return *e.report, err
	}
	// A crash or a failed restore can leave the only copy of a local edit.
	// Its name alone is never proof that we can remove it.
	entries, _ := os.ReadDir(e.abs(Kept))
	for _, d := range entries {
		if d.IsDir() && strings.HasPrefix(d.Name(), "free-") {
			held := path.Join(Kept, d.Name())
			if files, err := os.ReadDir(e.abs(held)); err != nil || len(files) > 0 {
				e.problem(held, "Freeing space was interrupted. Quit KeptBox and show hidden files to check this folder.")
			}
		}
	}
	loc, err := e.scanLocal()
	if err != nil {
		return *e.report, err
	}
	// The server's side: listed again only when its journal says something happened since the last pass
	// (or every FullListingEvery passes, K1806); else as the last pass left it. A change made after the
	// journal is read is in the next pass's.
	if err := e.there(ctx); err != nil {
		return *e.report, err
	}
	head, at, changed, back, err := e.journal(ctx)
	if err != nil {
		return *e.report, err
	}
	if back {
		e.problem("", "The server is as it was some time ago. Missing files will be sent again.")
	}
	var rem map[string]Node
	if !changed && e.remoteCache != nil && e.sinceListed < FullListingEvery && !e.listAgain() {
		rem = make(map[string]Node, len(e.remoteCache))
		for k, v := range e.remoteCache {
			rem[k] = v
		}
		e.sinceListed++
	} else {
		began := time.Now()
		if rem, err = e.scanRemote(ctx); err != nil {
			return *e.report, err
		}
		e.sinceListed, e.listedAt, e.listTook = 0, began, time.Since(began)
		e.report.Listed = true
	}
	if e.oneWay {
		e.meetAgain(loc, rem)
	}
	// Renames first, on either side (K1805): a file keeps who it is, its versions and its shares, rather
	// than be deleted and added. Both sides are listed again after them.
	if back || len(e.lost) > 0 {
		e.wentBack(loc, rem, back)
		e.back = false
	}
	for e.asWrittenThere(loc, rem) {
		if loc, err = e.scanLocal(); err != nil {
			return *e.report, err
		}
	}
	e.findOut(loc, rem)
	// Once more after a move: what went into a folder that the server has under other letters is somewhere else there than here.
	for range 3 {
		if !e.moves(ctx, loc, rem) {
			break
		}
		if loc, err = e.scanLocal(); err != nil {
			return *e.report, err
		}
		if rem, err = e.scanRemote(ctx); err != nil {
			return *e.report, err
		}
		e.listed, e.twin = nil, false
		e.findOut(loc, rem)
	}
	e.prune(loc, rem)
	if err := e.guard(loc, rem, approved); err != nil {
		return *e.report, err
	}

	all := map[string]bool{}
	for p := range loc {
		all[p] = true
	}
	for p := range rem {
		all[p] = true
	}
	for p := range e.base {
		all[p] = true
	}
	paths, first := e.inOrder(all)

	todo, work := e.toMove(paths, loc, rem)
	moved, noWork := e.tellWork(todo, work)
	defer noWork()
	var deletions []string
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	step := e.steps(ctx, len(paths))
	// one makes p the same on both sides.
	one := func(p string) {
		if e.changedSinceScan(p) {
			return
		}
		if in(p, e.left) {
			if _, here := loc[p]; here && e.left[p] && !e.aside[p] {
				e.problem(p, errOutTaken)
			}
			return
		}
		if e.blind(p) {
			if _, there := rem[p]; there && e.skipped[p] {
				e.problem(p, "A link or unreadable file is in the way.")
			}
			return
		}
		l, inL := loc[p]
		if inL && !l.dir && e.open[l.ino] > 0 {
			if e.report.busy == nil {
				e.report.busy = map[string]bool{}
			}
			e.report.busy[p] = true
			return // An editor can still write through an open handle.
		}
		r, inR := rem[p]
		b, inB := e.base[p]
		var err error
		switch {
		case inB && !inL && !inR:
			delete(e.base, p)
		case !inL && in(p, e.leaving):
			delete(e.base, p) // leaving: what is not here is not missed, on either side
		case b.Online && !inL:
			err = e.bring(ctx, p, r, nil)
		case inB && (!inL || !inR):
			deletions = append(deletions, p) // after everything else, deepest first
		case !inB && inL && !inR:
			err = e.send(ctx, p, l, rem, nil)
		case !inB && !inL && inR:
			err = e.bring(ctx, p, r, nil)
		case !inB && inL && inR:
			err = e.meet(ctx, p, l, r, rem)
		default: // in all three
			err = e.both(ctx, p, l, r, b, rem)
		}
		if err != nil {
			e.problem(p, words(err))
		}
		moved(p)
	}
	err = e.each(ctx, stop, paths, step, one, func(p string) bool {
		return p != first && e.apart(p, loc, rem) // a retry has it all to itself
	})
	if err != nil {
		e.noteTail(ctx)
		e.save() // what is done so far, kept: the next pass goes on from there
		return *e.report, err
	}
	// Deepest first, each looked at again as it is now: what was brought back into a folder deleted here,
	// or sent again into one deleted there, keeps that folder.
	for i := len(deletions) - 1; i >= 0; i-- {
		if err := step(-1); err != nil { // the deletions were counted as they were met
			e.noteTail(ctx)
			e.save()
			return *e.report, err
		}
		p := deletions[i]
		// Anything under it changed or moving (a file being opened in a folder renamed there) leaves it for
		// the next pass: an empty folder on disk is not yet an empty folder.
		if e.changedTree(p) || e.busy(p) != nil {
			continue
		}
		b := e.base[p]
		r, inR := rem[p]
		e.disturb("delete")
		fi, lerr := os.Lstat(e.abs(p))
		inL := lerr == nil
		var err error
		if !inL {
			if err := e.folderHere(); err != nil { // it went with its disk: nothing is known of it, and it is not forgotten
				e.noteTail(ctx)
				e.save()
				return *e.report, err
			}
		}
		switch {
		case inL && inR:
			if fi.IsDir() && r.IsDir() {
				e.base[p] = Entry{NodeID: r.ID, Rev: r.Rev, Dir: true}
			}
		case !inL && !errors.Is(lerr, fs.ErrNotExist):
			err = lerr
		case !inL && inR && r.IsDir() && e.holdsOut(p):
			err = e.bring(ctx, p, r, nil) // what is left out in it was never here to be deleted
		case !inL && inR && r.IsDir() && e.mixedThere[p]:
			delete(e.base, p) // gone from here with all that was synced; what is left aside in it keeps it there
		case !inL && inR:
			err = e.goneHere(ctx, p, r, b)
		case inL && !inR:
			l := loc[p]
			if l == nil || l.dir != fi.IsDir() {
				l = &local{dir: fi.IsDir(), size: fi.Size(), mtime: fi.ModTime().UnixNano(), ctime: ctimeAt(e.abs(p), fi)}
			}
			err = e.goneThere(ctx, p, l, b, rem)
		default:
			delete(e.base, p)
		}
		if err != nil {
			e.problem(p, words(err))
		}
	}
	if err := e.leave(ctx, rem); err != nil {
		e.noteTail(ctx)
		e.save()
		return *e.report, err
	}
	if e.Progress != nil {
		e.Progress(len(paths), len(paths))
	}
	e.cleanCopies(ctx)
	e.askLocked(ctx)
	e.noteInodes()
	e.noteCtimes(loc)
	e.cursor, e.atHead = head, at
	e.noteTail(ctx)
	maps.Copy(rem, e.pruned)
	e.remoteCache = rem // what this pass changed there is in the journal: the next pass lists again
	if e.twin {
		e.remoteCache = nil
	}
	r := e.report
	if len(r.Problems) > 0 || len(e.edits) > 0 || e.spot.foreign && r.Uploaded+r.TrashedThere+r.Moved+r.Conflicts > 0 {
		e.remoteCache = nil
	}
	return *e.report, e.save()
}

// inOrder are the paths of a pass: parents before what is in them; deletions deepest first come from the same
// order run backwards. A retry gets the first chance to use newly freed space: first.
func (e *Engine) inOrder(all map[string]bool) (paths []string, first string) {
	paths = slices.Collect(maps.Keys(all))
	first, e.retryFirst = e.retryFirst, ""
	sort.Slice(paths, func(i, j int) bool {
		if first != "" && under(first, paths[i]) != under(first, paths[j]) {
			return under(first, paths[i])
		}
		return depthThenName(paths[i], paths[j])
	})
	return paths, first
}

// tellWork says what a pass is about to move, again as each file of it is done or could not be (moved), and
// that there is none at its end.
func (e *Engine) tellWork(todo map[string]int64, work Work) (moved func(p string), end func()) {
	if e.Work == nil {
		return func(string) {}, func() {}
	}
	e.Work(work)
	return func(p string) {
		if size, ok := todo[p]; ok {
			delete(todo, p)
			work.FilesDone++
			work.BytesDone += size
			e.Work(work)
		}
	}, func() { e.Work(Work{}) }
}

// steps is called before each path of a pass: it says how far the pass is, and keeps what is done now and then.
func (e *Engine) steps(ctx context.Context, all int) func(done int) error {
	saved := time.Now()
	return func(done int) error {
		if e.Progress != nil && done >= 0 {
			e.Progress(done, all)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Since(saved) >= e.saveEvery {
			saved = time.Now()
			e.noteTail(ctx)
			return e.save()
		}
		return nil
	}
}

// each runs one for every path, beside the pass where apart says it can go so, and waits for all of them.
func (e *Engine) each(ctx context.Context, stop func(), paths []string, step func(int) error, one func(string), apart func(string) bool) (err error) {
	met := len(e.report.failures)
	beside := e.hire()
	for i, p := range paths {
		if err = step(i); err != nil {
			break
		}
		if !apart(p) {
			one(p)
		} else if !beside.give(ctx, func() { one(p) }) {
			err = ctx.Err()
			break
		}
	}
	if err != nil {
		stop() // what is on its way ends now
	}
	beside.done()
	e.report.inOrder(met)
	if err == nil {
		err = ctx.Err()
	}
	return err
}

// toMove is what a pass is about to send or bring, by path, as far as the listings tell: files changed on
// both sides, or found equal once read, are not in it.
func (e *Engine) toMove(paths []string, loc map[string]*local, rem map[string]Node) (map[string]int64, Work) {
	todo, work := map[string]int64{}, Work{}
	for _, p := range paths {
		l, inL := loc[p]
		r, inR := rem[p]
		b, inB := e.base[p]
		if inL && l.dir || inR && r.IsDir() || e.blind(p) || !inL && in(p, e.leaving) {
			continue
		}
		var size int64
		switch {
		case !inB && inL && !inR:
			size = l.size
		case inR && !inL && (!inB || b.Online):
			if e.F.OnDemand && !e.pinned(p) {
				continue
			}
			size = r.Size
		case inB && inL && inR && !asRead(b, l) && (l.size != b.Size || l.mtime != b.Mtime):
			size = l.size
		case inB && inL && inR && (r.ID != b.NodeID || r.Rev != b.Rev && r.Hash() != b.Hash):
			size = r.Size
		default:
			continue
		}
		todo[p] = size
		work.Files++
		work.Bytes += size
	}
	return todo, work
}

// wentBack makes the base forget what the server lost: files it has no more, or has older than they were
// seen, are no change made there. They are then new here, or differ with nothing known of them, and both
// are kept. Without all, it is only about what was sent and is not in the server's journal.
func (e *Engine) wentBack(loc map[string]*local, rem map[string]Node, all bool) {
	defer e.forgetLost()
	for p, b := range e.base {
		if !all && !e.lost[b.NodeID] {
			continue
		}
		r, there := rem[p]
		// The number of a version can be as high again, or higher, from what was done there since. Its bytes tell.
		other := there && !b.Dir && !b.Online && b.Hash != "" && r.Hash() != b.Hash
		if _, here := loc[p]; here && !e.changedSinceScan(p) && (!there || r.ID != b.NodeID || r.Rev < b.Rev || other) {
			delete(e.base, p)
		}
	}
}

// forgetLost forgets what the journal did not have, once a pass has looked for it. What was sent meanwhile stays.
func (e *Engine) forgetLost() {
	e.sent = slices.DeleteFunc(e.sent, func(id string) bool { return e.lost[id] })
	e.lost = nil
}

// asWrittenThere gives what is new here the name it has on the server, when that differs only in the size of its letters and is not here
// too: a folder, or a file with the same bytes. The server takes both names for one, and everything in the folder would be sent again
// under another name. It goes from the top down, one step at a time, and reports whether it renamed anything.
func (e *Engine) asWrittenThere(loc map[string]*local, rem map[string]Node) bool {
	if e.F.OnDemand {
		return false
	}
	var fresh []string
	for p := range loc {
		_, known := e.base[p]
		if _, there := rem[p]; !known && !there && !e.blind(p) {
			fresh = append(fresh, p)
		}
	}
	if len(fresh) == 0 {
		return false
	}
	theirs, others := map[string]string{}, map[string]string{} // others are those that stay as they are
	for q, n := range rem {
		_, known := e.base[q]
		if _, here := loc[q]; e.out[n.ID] || known && !here {
			continue
		} else if here {
			others[fold(q)] = q
		} else {
			theirs[fold(q)] = q
		}
	}
	renamed := false
	for _, p := range fresh {
		q, ok := theirs[fold(p)]
		if o, stays := others[fold(p)]; !ok && stays && loc[p].dir != rem[o].IsDir() {
			q, ok = o, true
		}
		if !ok || path.Dir(q) != path.Dir(p) || e.changedTree(p) {
			continue
		}
		if loc[p].dir != rem[q].IsDir() {
			// A folder and a file: the server has room for one of the two, as with the very same name (conflict).
			to, err := e.freeConflictName(p, rem)
			if err != nil || renameNew(e.abs(p), e.abs(to)) != nil {
				continue // the pass says that the name is taken
			}
			e.report.Conflicts++
			e.note(Conflicted, p, to)
			renamed = true
			continue
		}
		if l := loc[p]; !l.dir {
			if l.size != rem[q].Size {
				continue
			}
			if hash, err := e.hashOf(p, l); err != nil || hash != rem[q].Hash() {
				continue
			}
		}
		if err := renameHere(e.abs(p), e.abs(q)); err != nil {
			continue // the pass keeps both
		}
		delete(theirs, fold(p))
		e.report.Moved++
		e.noteOf(Renamed, p, q, loc[p].dir)
		renamed = true
	}
	return renamed
}

// noteInodes keeps each known path's identity here, to know it again under another name: read for what
// this pass wrote down anew (its identity not known yet), kept for the rest.
func (e *Engine) noteInodes() {
	for p, b := range e.base {
		if (b.Ino == 0 || b.Born == 0) && !b.Online && !e.changedSinceScan(p) {
			b.Ino, b.Born = fileID(e.abs(p)), bornAt(e.abs(p))
			e.base[p] = b
		}
	}
}

// notTold stands for the time a file was made on a disk that does not say it.
const notTold = -1

// isMoved says whether what is new at p, with the identity here of what was at q, is that. A disk gives the identity of what was deleted to what
// is made next. Only the two made at the same time are the same;
// where that is not known, their bytes tell.
func (e *Engine) isMoved(q, p string, b Entry, loc map[string]*local) bool {
	if born := bornAt(e.abs(p)); b.Born > 0 && born > 0 {
		return born == b.Born
	}
	return e.sameThing(q, p, b, loc)
}

// noteCtimes keeps when each file last changed for those it is not known of: from a version that did not read it on this system.
func (e *Engine) noteCtimes(loc map[string]*local) {
	for p, l := range loc {
		if b, ok := e.base[p]; ok && b.Ctime == 0 && l.ctime != 0 && asRead(b, l) && !e.changedSinceScan(p) {
			b.Ctime = l.ctime
			e.base[p] = b
		}
	}
}

// rekey moves what the base knows under from (itself and what is in it) to under to.
func (e *Engine) rekey(from, to string) {
	for p, keep := range e.pins {
		if under(p, from) {
			delete(e.pins, p)
			e.pins[to+strings.TrimPrefix(p, from)] = keep
		}
	}
	for p, b := range e.base {
		switch {
		case p == from:
			delete(e.base, p)
			e.base[to] = b
		case strings.HasPrefix(p, from+"/"):
			delete(e.base, p)
			e.base[to+strings.TrimPrefix(p, from)] = b
		}
	}
}

// moves follows renames: a path gone here with its identity under a new path here is moved on the server;
// a node at a new path on the server is moved here. Only where the other side is as it was; anything else
// is left to the pass, as a deletion and an addition. It reports whether it moved anything.
func (e *Engine) moves(ctx context.Context, loc map[string]*local, rem map[string]Node) bool {
	moved := false
	byIno, byID := map[uint64]string{}, map[string]string{}
	for p, b := range e.base {
		if e.blind(p) {
			continue
		}
		if _, here := loc[p]; !here && b.Ino != 0 {
			byIno[b.Ino] = p
		}
		if _, there := rem[p]; !there {
			byID[b.NodeID] = p
		}
	}
	var newHere, newThere []string
	for p := range loc {
		if _, known := e.base[p]; !known && !in(p, e.left) {
			if _, there := rem[p]; !there {
				newHere = append(newHere, p)
			}
		}
	}
	for p := range rem {
		if _, known := e.base[p]; !known && !e.blind(p) {
			if _, here := loc[p]; !here {
				newThere = append(newThere, p)
			}
		}
	}
	sort.Slice(newHere, func(i, j int) bool { return depthThenName(newHere[i], newHere[j]) })
	sort.Slice(newThere, func(i, j int) bool { return depthThenName(newThere[i], newThere[j]) })

	// Here → there.
	for _, p := range newHere {
		l := loc[p]
		if l.ino == 0 {
			l.ino = fileID(e.abs(p)) // not in the listing on Windows: read for what is new only
		}
		q, ok := byIno[l.ino]
		if !ok || l.ino == 0 || e.changedTree(p) || e.changedTree(q) {
			continue
		}
		if _, known := e.base[p]; known {
			continue // came along with its folder
		}
		b, known := e.base[q]
		r, there := rem[q]
		if !known || b.Dir != l.dir || !there || r.ID != b.NodeID || r.Rev != b.Rev {
			continue // gone, moved or changed there since: the pass decides, keeping both
		}
		if !e.isMoved(q, p, b, loc) {
			continue // something new
		}
		parent, err := e.parentID(ctx, p, rem)
		if err != nil {
			e.problem(p, words(err))
			continue
		}
		if e.changedTree(p) || e.changedTree(q) {
			continue
		}
		var n Node
		err = e.unlocked(func() error {
			e.wrote = true
			n, err = e.R.Move(ctx, r.ID, parent, path.Base(p), r.Rev)
			return err
		}, p, q)
		if err != nil {
			e.problem(p, words(err))
			continue
		}
		e.sent = append(e.sent, n.ID)
		e.rekey(q, p)
		nb := e.base[p]
		nb.Rev = n.Rev
		e.base[p] = nb
		delete(byIno, l.ino)
		e.report.Moved++
		e.noteOf(Renamed, q, p, e.base[p].Dir)
		moved = true
	}
	// There → here.
	for _, p := range newThere {
		r := rem[p]
		q, ok := byID[r.ID]
		if !ok || e.changedTree(p) || e.changedTree(q) {
			continue
		}
		if _, known := e.base[p]; known {
			continue
		}
		b, known := e.base[q]
		l, here := loc[q]
		if known && b.Online && !here && !r.IsDir() {
			e.rekey(q, p)
			delete(byID, r.ID)
			e.report.Moved++
			e.noteOf(Renamed, q, p, e.base[p].Dir)
			moved = true
			continue
		}
		if !known || !here || b.Dir != r.IsDir() || l.dir != b.Dir {
			continue
		}
		// Changed here meanwhile, it still follows the rename: the pass then sends the change (or keeps both,
		// when it changed there too).
		dst := e.abs(p)
		if err := e.plain(path.Dir(p)); err != nil {
			e.problem(p, words(err))
			continue
		}
		e.disturb("rename")
		if err := e.makeHere(path.Dir(p), 0o755); err != nil {
			e.problem(p, words(err))
			continue
		}
		if err := renameHere(e.abs(q), dst); errors.Is(err, fs.ErrExist) {
			continue // something took that name here since the listing: never written over
		} else if err != nil {
			e.problem(p, words(err))
			continue
		}
		e.rekey(q, p) // its revision stays the one seen: a change made there with the move still comes here
		delete(byID, r.ID)
		e.report.Moved++
		e.noteOf(Renamed, q, p, e.base[p].Dir)
		moved = true
	}
	return moved
}

// renameHere renames from to to, unless something else has that name. On a disk that does not tell large
// letters from small ones, "Photos" is there when "photos" is, and is the same: it goes by a name between.
func renameHere(from, to string) error {
	there, err := os.Lstat(to)
	if err != nil {
		return renameNew(from, to)
	}
	own, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if !os.SameFile(own, there) || !strings.EqualFold(from, to) {
		return fs.ErrExist
	}
	between := to + ".keptbox-renaming"
	if err := renameNew(from, between); err != nil {
		return err
	}
	if err := renameNew(between, to); err != nil {
		// Two hard links can still name the same file after the first
		// rename. Drop only the extra link. Never replace a new arrival.
		if errors.Is(err, fs.ErrExist) {
			held, holdErr := os.Lstat(between)
			dest, destErr := os.Lstat(to)
			if holdErr == nil && destErr == nil && os.SameFile(own, held) && os.SameFile(held, dest) {
				return os.Remove(between)
			}
		}
		renameNew(between, from)
		return err
	}
	return nil
}

func depthThenName(a, b string) bool {
	da, db := strings.Count(a, "/"), strings.Count(b, "/")
	if da != db {
		return da < db
	}
	return a < b
}

// parentID is the server folder a path goes in: the synced folder, or its folder there, made when it is
// not there (new here, or deleted there while something in it changed here).
func (e *Engine) parentID(ctx context.Context, p string, rem map[string]Node) (string, error) {
	dir := path.Dir(p)
	if dir == "." {
		return e.F.RemoteID, nil
	}
	if n, ok := rem[dir]; ok && n.IsDir() {
		return n.ID, nil
	}
	up, err := e.parentID(ctx, dir, rem)
	if err != nil {
		return "", err
	}
	n, err := e.mkdir(ctx, up, dir, rem)
	if err != nil {
		return "", err
	}
	if !e.twinOf(n.ID, dir, rem) {
		e.base[dir] = Entry{NodeID: n.ID, Rev: n.Rev, Dir: true}
	}
	rem[dir] = n
	return n.ID, nil
}

// entry is what the base keeps of a file that is the same on both sides.
func (e *Engine) entry(p string, n Node, hash string, l *local) Entry {
	read := l.read
	b := e.base[p]
	if read == 0 {
		read = b.Read
	}
	return Entry{Virtual: b.Virtual && b.Ino == l.ino && n.ID == b.NodeID, NodeID: n.ID, Rev: n.Rev, Hash: hash, Read: read, Size: l.size, Mtime: l.mtime, Ctime: l.ctime}
}

// put sends p's bytes, as they were listed, to the folder parent under name: a new file, or a new version of was.
// It gives what is there then; the server may have given a new file another name.
func (e *Engine) put(ctx context.Context, p string, l *local, parent, name string, was *Entry) (n Node, hash string, err error) {
	if hash, err = e.hashOf(p, l); err != nil {
		return n, "", err
	}
	f, err := os.Open(e.abs(p))
	if err != nil {
		return n, hash, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return n, hash, err
	}
	if fi.Size() != l.size || fi.ModTime().UnixNano() != l.mtime {
		return n, hash, errors.New("it changed while it was looked at; the next pass sends it")
	}
	var id string
	tctx, ended := e.began(ctx, p, true, l.size)
	defer ended()
	want := place{Parent: parent, Hash: hash, Size: l.size, Mtime: fi.ModTime().UnixMilli()}
	if was != nil {
		want.Node, want.Rev = was.NodeID, was.Rev
	}
	e.wrote = true
	err = e.transfer(p, func() error {
		loc := ""
		if had, ok := e.places.get(p); ok {
			if loc = had.Location; !had.same(want) {
				e.R.letGo(ctx, loc) // of what the file was before
				e.places.put(p, nil)
				loc = ""
			}
		}
		id, err = e.R.upload(tctx, parent, name, f, l.size, fi.ModTime(), was, loc, func(loc string) {
			if loc == "" {
				e.places.put(p, nil)
			} else if l.size >= placeFrom {
				want.Location, want.At = loc, time.Now().UnixMilli()
				e.places.put(p, &want)
			}
		})
		if err == nil {
			e.places.put(p, nil)
		}
		return err
	})
	if err != nil {
		return n, hash, err
	}
	e.sent = append(e.sent, id)
	n, err = e.getNode(ctx, p, id)
	return n, hash, err
}

// send puts what is here on the server: a folder made, a file uploaded (replacing when it was known there).
func (e *Engine) send(ctx context.Context, p string, l *local, rem map[string]Node, was *Entry) error {
	parent, err := e.parentID(ctx, p, rem)
	if err != nil {
		return err
	}
	if e.changedSinceScan(p) {
		return nil
	}
	if l.dir {
		n, err := e.mkdir(ctx, parent, p, rem)
		if err != nil {
			return err
		}
		if e.twinOf(n.ID, p, rem) {
			os.Remove(e.abs(p)) // only an empty one goes
		} else {
			e.base[p] = Entry{NodeID: n.ID, Rev: n.Rev, Dir: true}
		}
		rem[p] = n
		return nil
	}
	n, hash, err := e.put(ctx, p, l, parent, path.Base(p), was)
	if was != nil && IsStatus(err, 412) && !isCode(err, "tus_version") {
		e.remoteCache = nil
		kids, listErr := e.children(ctx, parent, p)
		if listErr != nil {
			return listErr
		}
		for _, current := range kids {
			if current.Name == path.Base(p) {
				rem[p] = current
				return e.conflict(ctx, p, l, current, rem)
			}
		}
		return errors.New("The file moved or was deleted on the server. Sync again.")
	}
	if err != nil {
		return err
	}
	if was == nil && e.anothers(n.ID, p, rem) {
		name, err := e.freeThere(p, rem)
		if err != nil {
			return err
		}
		if n, hash, err = e.put(ctx, p, l, parent, name, nil); err != nil {
			return err
		}
		if e.anothers(n.ID, p, rem) {
			return errOtherThere
		}
	}
	if was == nil && n.Name != path.Base(p) && n.ParentID != nil && *n.ParentID == parent && n.Hash() == hash {
		return e.renamedThere(ctx, p, l, n, hash, rem)
	}
	if n.Name != path.Base(p) || n.ParentID == nil || *n.ParentID != parent || n.Hash() != hash {
		return errors.New("the server has different bytes. The next pass will check again")
	}
	e.base[p] = e.entry(p, n, hash, l)
	rem[p] = n
	e.report.Uploaded++
	e.note(Sent, p, "")
	return nil
}

// twinOf says whether the folder p, just made there, is one that another folder here is already the same as: "Photos" beside "photos".
// The server has one of the two. What is in p goes into that one, and the next pass, which lists the server anew, brings it together here
// too. Written down as a folder of its own, p would look deleted there then, with all that is in it.
func (e *Engine) twinOf(id, p string, rem map[string]Node) bool {
	if !e.anothers(id, p, rem) {
		return false
	}
	e.twin = true
	return true
}

// anothers says whether the node that came of sending p is of another file here. The server takes a file for one sent before when it has
// the same bytes, and a name that differs only in the size of its letters. Where only one of the two is here they are the same one.
func (e *Engine) anothers(id, p string, rem map[string]Node) bool {
	if e.listed == nil {
		e.listed = make(map[string]string, len(rem))
		for q, n := range rem {
			e.listed[n.ID] = q
		}
	}
	q, was := e.listed[id]
	if !was || q == p {
		e.listed[id] = p
		return false
	}
	one, err := os.Lstat(e.abs(q))
	two, err2 := os.Lstat(e.abs(p))
	return err == nil && err2 == nil && !os.SameFile(one, two)
}

// fold is how the server compares paths: without the size of the letters.
func fold(p string) string {
	for i := range len(p) {
		if p[i] >= utf8.RuneSelf {
			return names.Key(p)
		}
	}
	return strings.ToLower(p)
}

// freeThere is p's name with a number that nothing has on either side, however its letters are written.
func (e *Engine) freeThere(p string, rem map[string]Node) (string, error) {
	taken := make(map[string]bool, len(rem)+len(e.base))
	for q := range rem {
		taken[fold(q)] = true
	}
	for q := range e.base {
		taken[fold(q)] = true
	}
	for i := 2; i <= 50; i++ {
		name := names.Numbered(path.Base(p), i, false)
		at := path.Join(path.Dir(p), name)
		if _, err := os.Lstat(e.abs(at)); !taken[fold(at)] && errors.Is(err, fs.ErrNotExist) {
			return name, nil
		}
	}
	return "", errOtherThere
}

var errOtherThere = errors.New("The server has something else of this name. Rename the file to sync it.")

// renamedThere follows the server, which gave a file sent there another name: something holds its own, that the
// listing did not show (made there meanwhile, or not known to the server yet, or the same but for its case).
// Left as it was, it would be sent again in every pass, and each time one more would be there.
func (e *Engine) renamedThere(ctx context.Context, p string, l *local, n Node, hash string, rem map[string]Node) error {
	at := func(name string) string {
		if dir := path.Dir(p); dir != "." {
			return path.Join(dir, name)
		}
		return name
	}
	free := func(q string) bool {
		_, there := rem[q]
		_, known := e.base[q]
		_, err := os.Lstat(e.abs(q))
		return !there && !known && errors.Is(err, fs.ErrNotExist)
	}
	parent := *n.ParentID
	if !usable(n.Name) || e.plain(path.Dir(p)) != nil {
		return errOtherThere
	}
	for i := 2; !free(at(n.Name)); i++ { // that name is another file's here
		if i > 50 {
			return errOtherThere
		}
		name := names.Numbered(path.Base(p), i, false)
		if !free(at(name)) {
			continue
		}
		var moved Node
		err := e.transfer(p, func() (err error) {
			moved, err = e.R.Move(ctx, n.ID, parent, name, n.Rev)
			return err
		})
		if IsStatus(err, 409) {
			continue
		}
		if err != nil {
			return err
		}
		if moved.ID != n.ID || moved.ParentID == nil || *moved.ParentID != parent || !usable(moved.Name) {
			return errOtherThere
		}
		n = moved
	}
	to := at(n.Name)
	if fi, err := os.Lstat(e.abs(p)); err != nil || !l.matches(fi) || e.changedTree(p) {
		return errors.New("it changed while it was sent; the next pass looks again")
	}
	if err := renameNew(e.abs(p), e.abs(to)); err != nil {
		return err
	}
	e.listed[n.ID] = to
	fi, err := os.Lstat(e.abs(to))
	if err != nil {
		return err
	}
	l = &local{size: fi.Size(), mtime: fi.ModTime().UnixNano(), ctime: ctimeAt(e.abs(to), fi), ino: inode(fi), read: l.read}
	e.base[to] = e.entry(to, n, hash, l)
	rem[to] = n
	e.report.Uploaded++
	e.note(Sent, to, "")
	e.note(Renamed, p, to)
	return nil
}

// plain reports an error when something on the way to p, or p, is not a folder of this folder's own: a
// link would lead what is brought somewhere else.
func (e *Engine) plain(p string) error {
	for ; p != "." && p != ""; p = path.Dir(p) {
		fi, err := os.Lstat(e.abs(p))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return err
		}
		if !fi.IsDir() {
			return fmt.Errorf("%s is not a folder here", p)
		}
	}
	return nil
}

// bring puts what is on the server here: a folder made, a file written under a temporary name and moved
// into place, only if what is in its place is what was seen (want: nil for nothing there).
func (e *Engine) bring(ctx context.Context, p string, n Node, want *local) error {
	e.disturb("bring")
	if err := e.folderHere(); err != nil {
		return err
	}
	if err := e.plain(path.Dir(p)); err != nil {
		return err
	}
	if n.IsDir() {
		if err := e.plain(p); err != nil {
			return err
		}
		if err := e.makeHere(p, 0o755); err != nil {
			return err
		}
		e.base[p] = Entry{NodeID: n.ID, Rev: n.Rev, Dir: true}
		return nil
	}
	if e.F.OnDemand && !e.pinned(p) {
		if err := e.makeHere(path.Dir(p), 0o755); err != nil {
			return err
		}
		if want != nil {
			if err := e.archive(p, want); err != nil {
				return err
			}
		}
		e.base[p] = e.base[p].online(n)
		e.follow(p)
		return nil
	}
	if err := e.download(ctx, p, n, want); err != nil {
		return err
	}
	e.report.Downloaded++
	e.note(Brought, p, "")
	return nil
}

// A file can grow after the listing. Do not spend the disk reserve.
type downloadWriter struct {
	out  io.Writer
	left int64
}

func (w *downloadWriter) Write(b []byte) (int, error) {
	if int64(len(b)) > w.left {
		return 0, errors.New("The file grew on the server. Sync again.")
	}
	n, err := w.out.Write(b)
	w.left -= int64(n)
	return n, err
}

// Tests put a disk with room in its place.
var spaceOf = diskSpace

var errReserve = errors.New("Not enough disk space. This download must leave at least 1 GB and 5% of the disk free.")

func (e *Engine) download(ctx context.Context, p string, n Node, want *local) error {
	dst := e.abs(p)
	dir := e.abs(Kept + "/tmp")
	free, total, err := e.space(dir)
	if err != nil {
		return fmt.Errorf("cannot check free disk space: %w", err)
	}
	// Keep the larger reserve. Round a fraction of a byte up.
	reserve := max(int64(1_000_000_000), (total-1)/20+1)
	// Another open may already have promised the same free bytes.
	for _, size := range e.incoming {
		if free < size {
			return errReserve
		}
		free -= size
	}
	if n.Size < 0 || free < reserve || n.Size > free-reserve {
		return errReserve
	}
	tmp, err := os.CreateTemp(dir, "in-*")
	if err != nil {
		return err
	}
	e.incoming[tmp.Name()] = n.Size
	defer delete(e.incoming, tmp.Name())
	defer os.Remove(tmp.Name())
	h, read := blake3.New(), time.Now().UnixNano()
	tctx, ended := e.began(ctx, p, false, n.Size)
	defer ended()
	if err := e.transfer(p, func() error {
		return e.R.Download(tctx, n.ID, &downloadWriter{io.MultiWriter(e.tempWriter(tmp), h), n.Size})
	}); err != nil {
		tmp.Close()
		return err
	}
	hash := hex.EncodeToString(h.Sum(nil))
	if fi, err := tmp.Stat(); err != nil || fi.Size() != n.Size || (n.Hash() != "" && n.Hash() != hash) {
		tmp.Close()
		return errors.New("the file does not match the server listing. Try again after syncing")
	}
	if (e.F.OnDemand || want != nil) && n.Hash() == "" {
		current, err := e.getNode(ctx, p, n.ID)
		if err != nil || current.ID != n.ID || current.Rev != n.Rev || current.Hash() != "" && current.Hash() != hash {
			tmp.Close()
			return errors.New("the server could not confirm this version. Sync and try again")
		}
	}
	b := e.base[p]
	if b.Online && b.LocalMode != nil && b.NodeID == n.ID && b.Hash == hash {
		if err := restoreMode(tmp, b.LocalMode.Perm()); err != nil {
			tmp.Close()
			return err
		}
	}
	if err := e.transfer(p, tmp.Sync); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if n.Mtime > 0 {
		t := time.UnixMilli(n.Mtime)
		os.Chtimes(tmp.Name(), t, t)
	}
	if e.beforePlace != nil {
		e.beforePlace(p)
	}
	if err := e.plain(path.Dir(p)); err != nil {
		return err
	}
	// What is in its place now must be what this pass saw there.
	fi, err := os.Lstat(dst)
	switch {
	case want == nil && err == nil:
		return errors.New("something appeared here meanwhile; the next pass looks again")
	case want != nil && (err != nil || !want.matches(fi)):
		return errors.New("it changed here meanwhile; the next pass looks again")
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return err
	}
	e.disturb("place")
	if err := e.makeHere(path.Dir(p), 0o755); err != nil {
		return err
	}
	if want != nil {
		if err := e.archive(p, want); err != nil {
			return err
		}
	}
	if err := renameNew(tmp.Name(), dst); err != nil {
		return err
	}
	fi, err = os.Stat(dst)
	if err != nil {
		return err
	}
	e.base[p] = Entry{Virtual: b.Online && b.NodeID == n.ID, Ino: inode(fi), NodeID: n.ID, Rev: n.Rev, Hash: hash, Read: read, Ctime: ctimeAt(dst, fi), Size: fi.Size(), Mtime: fi.ModTime().UnixNano()}
	e.follow(p)
	return nil
}

// meet is a path on both sides with nothing known of it: the same content is taken as one; different
// content keeps both.
func (e *Engine) meet(ctx context.Context, p string, l *local, r Node, rem map[string]Node) error {
	switch {
	case l.dir && r.IsDir():
		e.base[p] = Entry{NodeID: r.ID, Rev: r.Rev, Dir: true}
		return nil
	case !l.dir && !r.IsDir():
		hash, err := e.hashOf(p, l)
		if err != nil {
			return err
		}
		if hash == r.Hash() {
			e.base[p] = e.entry(p, r, hash, l)
			return nil
		}
	}
	return e.conflict(ctx, p, l, r, rem)
}

// both is a path known, on both sides: a change on one side goes to the other; on both, both are kept.
func (e *Engine) both(ctx context.Context, p string, l *local, r Node, b Entry, rem map[string]Node) error {
	if l.dir || r.IsDir() || b.Dir {
		if l.dir && r.IsDir() {
			e.base[p] = Entry{NodeID: r.ID, Rev: r.Rev, Dir: true}
			return nil
		}
		return e.conflict(ctx, p, l, r, rem)
	}
	hash, err := e.hashOf(p, l)
	if err != nil {
		return err
	}
	if emptied(b, l) { // known as empty from here on, and older than what the server has: that comes, now or in the next pass
		b.Hash, b.Size, b.Rev = hash, 0, 0
		e.base[p] = b
	}
	if r.ID == b.NodeID && r.Rev < b.Rev && hash != r.Hash() {
		return e.conflict(ctx, p, l, r, rem) // a revision never goes down but when a server loses what it had
	}
	changedHere := hash != b.Hash
	changedThere := r.ID != b.NodeID || (r.Rev != b.Rev && r.Hash() != b.Hash)
	switch {
	case !changedHere && !changedThere:
		if r.Rev != b.Rev || l.mtime != b.Mtime || l.read != 0 {
			e.base[p] = e.entry(p, r, hash, l)
		}
		return nil
	case changedHere && !changedThere:
		// A rename can raise the revision without changing the bytes.
		b.Rev = r.Rev
		return e.send(ctx, p, l, rem, &b)
	case !changedHere && changedThere:
		return e.bring(ctx, p, r, l)
	case hash == r.Hash():
		e.base[p] = e.entry(p, r, hash, l)
		return nil
	}
	return e.conflict(ctx, p, l, r, rem)
}

// conflict keeps both: what is here is renamed to a conflict copy and sent to the server as a new file;
// the server's comes here in its place.
func (e *Engine) conflict(ctx context.Context, p string, l *local, r Node, rem map[string]Node) error {
	if e.changedTree(p) {
		return nil
	}
	copyRel, err := e.freeConflictName(p, rem)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(e.abs(copyRel)); err == nil {
		return errors.New("its conflict copy's name is taken; the next pass looks again") // never written over
	}
	// If we stop after the rename, the missing original must never
	// send the server copy to the trash.
	if _, known := e.base[p]; known {
		if err := e.setEntries(map[string]*Entry{p: nil}, p, copyRel); err != nil {
			return err
		}
	}
	if err := renameNew(e.abs(p), e.abs(copyRel)); err != nil {
		return err
	}
	e.report.Conflicts++
	e.note(Conflicted, p, copyRel)
	if l.dir {
		// A folder here against a file there: the folder keeps its new name, sent in the next pass.
		return e.bring(ctx, p, r, nil)
	}
	fi, err := os.Stat(e.abs(copyRel))
	if err != nil {
		return err
	}
	moved := &local{size: fi.Size(), mtime: fi.ModTime().UnixNano(), ctime: ctimeAt(e.abs(copyRel), fi), ino: inode(fi)}
	if err := e.send(ctx, copyRel, moved, rem, nil); err != nil {
		e.problem(copyRel, words(err))
	}
	if e.changedSinceScan(p) {
		return nil
	}
	return e.bring(ctx, p, r, nil)
}

// freeConflictName is p's conflict copy's path, numbered when the name is taken here or on the server: a
// second conflict in the same minute must not take the first one's place.
func (e *Engine) freeConflictName(p string, rem map[string]Node) (string, error) {
	dir, name, now := path.Dir(p), path.Base(p), e.Now()
	at := func(n string) string {
		if dir == "." {
			return n
		}
		return path.Join(dir, n)
	}
	for i := 1; ; i++ {
		candidate := conflictName(name, e.what.ending(name), e.F.Device, now, i)
		_, there := rem[at(candidate)]
		_, known := e.base[at(candidate)]
		if _, err := names.Clean(candidate); err != nil {
			return "", err
		}
		if _, err := os.Lstat(e.abs(at(candidate))); errors.Is(err, fs.ErrNotExist) {
			if !there && !known {
				return at(candidate), nil
			}
		} else if err != nil {
			return "", err
		}
	}
}

// conflictName is "name (conflict, device, 2026-12-01 14.05).ext", and with " (2)" before the ending for the second.
func conflictName(name, ext, device string, at time.Time, n int) string {
	if device == "" {
		device = "this computer"
	}
	number := ""
	if n > 1 {
		number = fmt.Sprintf(" (%d)", n)
	}
	return names.Fit(strings.TrimSuffix(name, ext), fmt.Sprintf(" (conflict, %s, %s)%s%s", device, at.Format("2006-01-02 15.04"), number, ext))
}

// goneHere is a path deleted here: to the server's trash, unless it changed there since, which then comes
// back here. A folder goes whole: what changed in it was brought back first (deepest first), which keeps it.
func (e *Engine) goneHere(ctx context.Context, p string, r Node, b Entry) error {
	same := r.ID == b.NodeID && r.Rev == b.Rev
	if same && r.IsDir() == b.Dir {
		e.wrote = true
		if err := e.transfer(p, func() error { return e.R.trashEmpty(ctx, r.ID, b.Rev) }); err != nil {
			if IsStatus(err, 404) {
				delete(e.base, p) // gone there too, with its folder
				return nil
			}
			return err
		}
		dir := e.base[p].Dir
		delete(e.base, p)
		e.report.TrashedThere++
		e.noteOf(WentThere, p, "", dir)
		return nil
	}
	return e.bring(ctx, p, r, nil) // changed there: it comes back rather than be lost
}

// goneThere is a path deleted on the server: moved here into the engine's trash, unless it changed here
// since, which then goes back to the server as new.
func (e *Engine) goneThere(ctx context.Context, p string, l *local, b Entry, rem map[string]Node) error {
	if !l.dir {
		hash, err := e.hashOf(p, l)
		if err != nil {
			return err
		}
		if hash != b.Hash {
			delete(e.base, p)
			return e.send(ctx, p, l, rem, nil)
		}
		if _, err := e.checkFile(p, b); err != nil {
			return err
		}
	} else {
		left, err := os.ReadDir(e.abs(p))
		if err != nil {
			return err
		}
		if slices.ContainsFunc(left, func(d fs.DirEntry) bool { return d.IsDir() || !systems(d.Name()) }) {
			if e.onlyAside(p) {
				delete(e.base, p)
				return nil
			}
			return errors.New("this folder still has local files. It stays here")
		}
	}
	at := ""
	if err := e.toTrash(p, func(src, dst string) error { at = dst; return renameNew(src, dst) }); err != nil {
		return err
	}
	e.wentAway(at, b)
	dir := e.base[p].Dir
	delete(e.base, p)
	e.report.TrashedHere++
	e.noteOf(WentHere, p, "", dir)
	return nil
}

func (e *Engine) trash(p string) error {
	return e.toTrash(p, renameNew)
}

func (e *Engine) toTrash(p string, move func(string, string) error) error {
	dir := path.Join(Kept, "trash", e.Now().Format("2006-01-02T15.04.05"), path.Dir(p))
	if err := e.plain(dir); err != nil {
		return err
	}
	to := e.abs(path.Join(dir, path.Base(p)))
	e.disturb("trash")
	if err := e.makeHere(dir, 0o700); err != nil {
		return err
	}
	for i := 1; ; i++ {
		dst := to
		if i > 1 {
			dst = filepath.Join(filepath.Dir(to), names.Numbered(filepath.Base(to), i, false))
		}
		err := move(e.abs(p), dst)
		if err == nil && e.F.OnDemand {
			e.rememberCopy(p, dst)
		}
		if !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
}
