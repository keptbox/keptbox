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
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/keptbox/keptbox/server/internal/names"
	"github.com/zeebo/blake3"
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
var ErrManyGone = errors.New("many files are gone at once; the sync waits for you to say it is right")

// Entry is what a path was when both sides were last the same.
type Entry struct {
	NodeID string `json:"node"`
	Rev    int64  `json:"rev"`
	Dir    bool   `json:"dir,omitempty"`
	Hash   string `json:"hash,omitempty"`  // BLAKE3, hex, as the server's
	Read   int64  `json:"read,omitempty"`  // nanoseconds, when the file here was last read whole for its hash
	Ctime  int64  `json:"ctime,omitempty"` // nanoseconds, the last change of any kind, where the system tells it
	Size   int64  `json:"size,omitempty"`
	Mtime  int64  `json:"mtime,omitempty"` // nanoseconds, the local file's
	Ino    uint64 `json:"ino,omitempty"`   // the local file's identity, to follow a rename (K1805)
}

// Folder is one folder kept in sync: where it is here, which folder on the server.
type Folder struct {
	Local    string // an absolute path on this computer
	RemoteID string // the server folder's ID
	State    string // the file the base is kept in, outside the folder
	Device   string // this computer's name, in conflict copies' names
}

// Report says what a pass did.
type Report struct {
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
)

// Event is one file a pass did something to, its path in the folder ("/" between names).
type Event struct {
	What, Path, To string
}

// recentKept bounds the events one report keeps: the last ones.
const recentKept = 50

func (e *Engine) note(what, p, to string) {
	e.report.Recent = append(e.report.Recent, Event{What: what, Path: p, To: to})
	if len(e.report.Recent) > recentKept {
		e.report.Recent = e.report.Recent[len(e.report.Recent)-recentKept:]
	}
}

// Engine runs the passes of one folder. It is not safe to run two passes of one folder at once.
type Engine struct {
	F     Folder
	R     *Remote
	Now   func() time.Time
	Guard int // how many may go at once without asking; 0: max(50, a quarter of the base)
	// AllowManyGone lets the next pass go on past the guard, once the person said it is right.
	AllowManyGone bool
	// Progress hears how far a pass is: the paths looked at, of all there are.
	Progress    func(done, total int)
	saveEvery   time.Duration // what is done kept this often during a pass: a long first one stopped goes on
	base        map[string]Entry
	cursor      int64           // where in the server's change journal the last pass began (K1806)
	atHead      string          // the node of the journal's entry there: another one, and the server went back
	remoteCache map[string]Node // the server's side as the last pass listed it
	sinceListed int             // passes since the server's side was last listed in full
	report      *Report
	beforePlace func(rel string) // tests: runs as a file brought here is about to take its place
	skipped     map[string]bool  // what the last look here could not keep: links, names the server refuses
	seen        atomic.Pointer[look]
}

// NewEngine reads the folder's base.
func NewEngine(f Folder, r *Remote) (*Engine, error) {
	e := &Engine{F: f, R: r, Now: time.Now, base: map[string]Entry{}, saveEvery: 30 * time.Second}
	b, err := os.ReadFile(f.State)
	if err == nil {
		var st state
		if err := json.Unmarshal(b, &st); err == nil && st.Base != nil {
			e.base, e.cursor, e.atHead = st.Base, st.Cursor, st.Head
		} else if err := json.Unmarshal(b, &e.base); err != nil { // as the first alpha kept it
			return nil, fmt.Errorf("the sync's state %s is damaged: %w", f.State, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for p := range e.base {
		if !filepath.IsLocal(filepath.FromSlash(p)) {
			delete(e.base, p) // never one of this folder's, whatever wrote it
		}
	}
	e.publish(false)
	return e, nil
}

// state is what the state file holds.
type state struct {
	Cursor int64            `json:"cursor"`
	Head   string           `json:"head,omitempty"` // the node the entry at Cursor was about
	Base   map[string]Entry `json:"base"`
}

// FullListingEvery bounds how many passes go on the journal alone: changes others make in a folder shared
// with the person are written in its owner's journal, not theirs, and are seen at the next full listing.
const FullListingEvery = 10

// journal reads the server's change journal from where the last pass began to its end: where it ends, and
// whether anything was written in it since.
//
// The entry the last pass ended at is read again: when it is not there, or is about something else, the
// server is not as it was then but as it was before (a backup restored). back says so.
func (e *Engine) journal(ctx context.Context) (head int64, at string, changed, back bool, err error) {
	cursor, at, first := e.cursor, e.atHead, e.atHead != ""
	if first {
		cursor--
	}
	for {
		entries, next, more, err := e.R.Changes(ctx, cursor)
		if err != nil {
			return 0, "", false, false, err
		}
		if first {
			if len(entries) == 0 || entries[0].Seq != e.cursor || entries[0].NodeID != e.atHead {
				back = true
				changed = true
				// Where it ends now: from the start, as nothing else is known of it.
				e.cursor, e.atHead, cursor, at, first = 0, "", 0, "", false
				continue
			}
			entries, first = entries[1:], false
		}
		if len(entries) > 0 {
			changed, at = true, entries[len(entries)-1].NodeID
		}
		cursor = next
		if !more {
			return cursor, at, changed, back, nil
		}
	}
}

func (e *Engine) save() error {
	b, err := json.Marshal(state{Cursor: e.cursor, Head: e.atHead, Base: e.base})
	if err != nil {
		return err
	}
	tmp := e.F.State + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, e.F.State)
}

// ignored is what is never sent nor brought: the engine's own folder, office lock files and temporary
// files, and the system's clutter.
func ignored(name string) bool {
	low := strings.ToLower(name)
	switch {
	case name == Kept, low == ".ds_store", low == "thumbs.db", low == "desktop.ini", low == ".localized", name == ".directory":
		return true
	case strings.HasPrefix(name, "~$"), strings.HasPrefix(name, ".~lock."), strings.HasPrefix(name, "._"):
		return true
	case strings.HasSuffix(low, ".tmp"), strings.HasSuffix(low, ".part"), strings.HasSuffix(low, ".crdownload"), strings.HasSuffix(low, ".kept-partial"):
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
	e.skipped = map[string]bool{}
	root := e.F.Local
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("the folder %s is not there: %w", root, err)
	}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p != root {
			return nil // deleted while it was listed
		}
		if err != nil {
			if p == root {
				return err
			}
			e.report.Problems = append(e.report.Problems, err.Error()+"; it is left as it is on the server")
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
		if d.Type()&fs.ModeSymlink != 0 || (!d.IsDir() && !d.Type().IsRegular()) {
			e.report.Skipped++ // links are not followed, devices and pipes mean nothing here
			e.skipped[relOf(root, p)] = true
			return nil
		}
		if clean, err := names.Clean(d.Name()); err != nil || clean != d.Name() {
			e.report.Skipped++
			e.skipped[relOf(root, p)] = true
			e.report.Problems = append(e.report.Problems, p+": a name the server cannot hold")
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		fi, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			e.report.Problems = append(e.report.Problems, err.Error()+"; it is left as it is on the server")
			e.skipped[rel] = true
			return nil
		}
		l := &local{dir: d.IsDir(), ino: inode(fi)}
		if !l.dir {
			l.size, l.mtime, l.ctime = fi.Size(), fi.ModTime().UnixNano(), ctime(fi)
		}
		out[rel] = l
		return nil
	})
	return out, err
}

// blind reports whether p is, or is in, something that could not be looked at here in this pass: what is
// or is not there says nothing then.
func (e *Engine) blind(p string) bool {
	for ; p != "." && p != ""; p = path.Dir(p) {
		if e.skipped[p] {
			return true
		}
	}
	return false
}

// settled is how old a file's time must be when it is read for the pair of size and time to tell a later
// save from this one: disks keep times in steps, up to two seconds on a USB stick.
const settled = int64(2 * time.Second)

// asRead reports whether a file looks exactly as it did when its hash was taken, in a way that a save since
// then could not.
func asRead(b Entry, l *local) bool {
	if b.Dir || b.Hash == "" || b.Size != l.size || b.Mtime != l.mtime {
		return false
	}
	if b.Ctime != 0 && l.ctime != 0 && b.Ctime != l.ctime {
		return false // a program may put a file's time back; this one it cannot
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
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	if fi, err := f.Stat(); err != nil || fi.Size() != l.size || fi.ModTime().UnixNano() != l.mtime {
		return "", errors.New("it changed while it was looked at; the next pass looks again")
	}
	l.hash = hex.EncodeToString(h.Sum(nil))
	return l.hash, nil
}

// scanRemote lists the server's folder: path to node.
func (e *Engine) scanRemote(ctx context.Context) (map[string]Node, error) {
	out := map[string]Node{}
	var walk func(id, prefix string) error
	walk = func(id, prefix string) error {
		kids, err := e.R.Children(ctx, id)
		if err != nil {
			return err
		}
		for _, n := range kids {
			if ignored(n.Name) {
				continue
			}
			if clean, err := names.Clean(n.Name); err != nil || clean != n.Name {
				e.report.Skipped++
				e.report.Problems = append(e.report.Problems, "a name on the server that cannot be kept here: "+strconv.Quote(n.Name))
				continue
			}
			rel := path.Join(prefix, n.Name)
			out[rel] = n
			if n.IsDir() {
				if err := walk(n.ID, rel); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return out, walk(e.F.RemoteID, "")
}

func (e *Engine) abs(rel string) string { return filepath.Join(e.F.Local, filepath.FromSlash(rel)) }

// sameFolder looks whether the folder is the one the last passes kept: there, and with the engine's own
// folder in it. A disk that is not mounted leaves an empty folder in its place, and a pass over that would
// empty the server's.
func (e *Engine) sameFolder() error {
	if fi, err := os.Stat(e.F.Local); err != nil || !fi.IsDir() {
		return fmt.Errorf("the folder %s is not there: %w", e.F.Local, cmp.Or(err, fs.ErrNotExist))
	}
	if len(e.base) == 0 || e.AllowManyGone {
		return nil
	}
	if _, err := os.Lstat(filepath.Join(e.F.Local, Kept)); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for p := range e.base {
		if _, err := os.Lstat(e.abs(p)); err == nil {
			return nil // only the engine's folder was deleted
		}
	}
	return fmt.Errorf("%w: %s is empty; is its disk connected?", ErrManyGone, e.F.Local)
}

// sweep takes away what an earlier run, ended in the middle, left of a file on its way here.
func (e *Engine) sweep() {
	left, _ := filepath.Glob(filepath.Join(e.F.Local, Kept, "tmp", "in-*"))
	for _, p := range left {
		os.Remove(p)
	}
}

// Sync runs one pass: both sides listed, compared with the base, made the same.
func (e *Engine) Sync(ctx context.Context) (rep Report, err error) {
	defer func() { e.publish(err == nil) }() // what is kept, for the file manager's marks (K1815)
	e.report = &Report{}
	if err := e.sameFolder(); err != nil {
		return *e.report, err
	}
	if err := os.MkdirAll(filepath.Join(e.F.Local, Kept, "tmp"), 0o700); err != nil {
		return *e.report, err
	}
	e.sweep()
	loc, err := e.scanLocal()
	if err != nil {
		return *e.report, err
	}
	// The server's side: listed again only when its journal says something happened since the last pass
	// (or every FullListingEvery passes, K1806); else as the last pass left it. A change made after the
	// journal is read is in the next pass's.
	head, at, changed, back, err := e.journal(ctx)
	if err != nil {
		return *e.report, err
	}
	if back {
		e.report.Problems = append(e.report.Problems, "the server is as it was some time ago, as after a backup was restored; what it lost is sent again, and nothing here is written over")
	}
	var rem map[string]Node
	if !changed && e.remoteCache != nil && e.sinceListed < FullListingEvery {
		rem = make(map[string]Node, len(e.remoteCache))
		for k, v := range e.remoteCache {
			rem[k] = v
		}
		e.sinceListed++
	} else {
		if rem, err = e.scanRemote(ctx); err != nil {
			return *e.report, err
		}
		e.sinceListed = 0
		e.report.Listed = true
	}
	// Renames first, on either side (K1805): a file keeps who it is, its versions and its shares, rather
	// than be deleted and added. Both sides are listed again after them.
	if back {
		e.wentBack(loc, rem)
	}
	if e.moves(ctx, loc, rem) {
		if loc, err = e.scanLocal(); err != nil {
			return *e.report, err
		}
		if rem, err = e.scanRemote(ctx); err != nil {
			return *e.report, err
		}
	}
	if !e.AllowManyGone {
		if err := e.guard(loc, rem); err != nil {
			return *e.report, err
		}
	}
	e.AllowManyGone = false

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
	paths := make([]string, 0, len(all))
	for p := range all {
		paths = append(paths, p)
	}
	// Parents before what is in them; deletions deepest first come from the same order run backwards.
	sort.Slice(paths, func(i, j int) bool { return depthThenName(paths[i], paths[j]) })

	var deletions []string
	saved := time.Now()
	step := func(done int) error {
		if e.Progress != nil && done >= 0 {
			e.Progress(done, len(paths))
		}
		if err := ctx.Err(); err != nil {
			e.save() // what is done so far, kept: the next pass goes on from there
			return err
		}
		if time.Since(saved) >= e.saveEvery {
			saved = time.Now()
			return e.save()
		}
		return nil
	}
	for i, p := range paths {
		if err := step(i); err != nil {
			return *e.report, err
		}
		if e.blind(p) {
			if _, there := rem[p]; there && e.skipped[p] {
				e.report.Problems = append(e.report.Problems, p+": a link or something unreadable is here in its place; the server's is left as it is")
			}
			continue
		}
		l, inL := loc[p]
		r, inR := rem[p]
		b, inB := e.base[p]
		var err error
		switch {
		case inB && !inL && !inR:
			delete(e.base, p)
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
			e.report.Problems = append(e.report.Problems, p+": "+err.Error())
		}
	}
	// Deepest first, each looked at again as it is now: what was brought back into a folder deleted here,
	// or sent again into one deleted there, keeps that folder.
	for i := len(deletions) - 1; i >= 0; i-- {
		if err := step(-1); err != nil { // the deletions were counted as they were met
			return *e.report, err
		}
		p := deletions[i]
		b := e.base[p]
		r, inR := rem[p]
		fi, lerr := os.Lstat(e.abs(p))
		inL := lerr == nil
		var err error
		switch {
		case inL && inR:
			if fi.IsDir() && r.IsDir() {
				e.base[p] = Entry{NodeID: r.ID, Rev: r.Rev, Dir: true}
			}
		case !inL && inR:
			err = e.goneHere(ctx, p, r, b)
		case inL && !inR:
			l := loc[p]
			if l == nil || l.dir != fi.IsDir() {
				l = &local{dir: fi.IsDir(), size: fi.Size(), mtime: fi.ModTime().UnixNano(), ctime: ctime(fi)}
			}
			err = e.goneThere(ctx, p, l, b, rem)
		default:
			delete(e.base, p)
		}
		if err != nil {
			e.report.Problems = append(e.report.Problems, p+": "+err.Error())
		}
	}
	if e.Progress != nil {
		e.Progress(len(paths), len(paths))
	}
	e.noteInodes()
	e.cursor, e.atHead = head, at
	e.remoteCache = rem // what this pass changed there is in the journal: the next pass lists again
	return *e.report, e.save()
}

// wentBack makes the base forget what the server lost: files it has no more, or has older than they were
// seen, are no change made there. They are then new here, or differ with nothing known of them, and both
// are kept.
func (e *Engine) wentBack(loc map[string]*local, rem map[string]Node) {
	for p, b := range e.base {
		r, there := rem[p]
		if _, here := loc[p]; here && (!there || r.ID != b.NodeID || r.Rev < b.Rev) {
			delete(e.base, p)
		}
	}
}

// noteInodes keeps each known path's identity here, to know it again under another name: read for what
// this pass wrote down anew (its identity not known yet), kept for the rest.
func (e *Engine) noteInodes() {
	for p, b := range e.base {
		if b.Ino == 0 {
			b.Ino = fileID(e.abs(p))
			e.base[p] = b
		}
	}
}

// rekey moves what the base knows under from (itself and what is in it) to under to.
func (e *Engine) rekey(from, to string) {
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
		if _, known := e.base[p]; !known {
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
		if !ok || l.ino == 0 {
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
		parent, err := e.parentID(ctx, p, rem)
		if err != nil {
			e.report.Problems = append(e.report.Problems, p+": "+err.Error())
			continue
		}
		n, err := e.R.Move(ctx, r.ID, parent, path.Base(p), r.Rev)
		if err != nil {
			e.report.Problems = append(e.report.Problems, p+": "+err.Error())
			continue
		}
		e.rekey(q, p)
		nb := e.base[p]
		nb.Rev = n.Rev
		e.base[p] = nb
		delete(byIno, l.ino)
		e.report.Moved++
		e.note(Renamed, q, p)
		moved = true
	}
	// There → here.
	for _, p := range newThere {
		r := rem[p]
		q, ok := byID[r.ID]
		if !ok {
			continue
		}
		if _, known := e.base[p]; known {
			continue
		}
		b, known := e.base[q]
		l, here := loc[q]
		if !known || !here || b.Dir != r.IsDir() || l.dir != b.Dir {
			continue
		}
		// Changed here meanwhile, it still follows the rename: the pass then sends the change (or keeps both,
		// when it changed there too).
		dst := e.abs(p)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			continue
		}
		if err := renameHere(e.abs(q), dst); errors.Is(err, fs.ErrExist) {
			continue // something took that name here since the listing: never written over
		} else if err != nil {
			e.report.Problems = append(e.report.Problems, p+": "+err.Error())
			continue
		}
		e.rekey(q, p) // its revision stays the one seen: a change made there with the move still comes here
		delete(byID, r.ID)
		e.report.Moved++
		e.note(Renamed, q, p)
		moved = true
	}
	return moved
}

// renameHere renames from to to, unless something else has that name. On a disk that does not tell large
// letters from small ones, "Photos" is there when "photos" is, and is the same: it goes by a name between.
func renameHere(from, to string) error {
	there, err := os.Lstat(to)
	if err != nil {
		return os.Rename(from, to)
	}
	own, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if !os.SameFile(own, there) || !strings.EqualFold(from, to) {
		return fs.ErrExist
	}
	between := to + ".keptbox-renaming"
	if err := os.Rename(from, between); err != nil {
		return err
	}
	if err := os.Rename(between, to); err != nil {
		os.Rename(between, from)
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

// guard stops a pass in which a large part of what was there is gone from one side.
func (e *Engine) guard(loc map[string]*local, rem map[string]Node) error {
	limit := e.Guard
	if limit == 0 {
		limit = max(50, len(e.base)/4)
	}
	goneHere, goneThere := 0, 0
	for p := range e.base {
		if _, ok := loc[p]; !ok && !e.blind(p) {
			goneHere++
		}
		if _, ok := rem[p]; !ok {
			goneThere++
		}
	}
	if goneHere > limit || goneThere > limit {
		return fmt.Errorf("%w (%d here, %d on the server)", ErrManyGone, goneHere, goneThere)
	}
	return nil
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
	n, err := e.R.Mkdir(ctx, up, path.Base(dir))
	if err != nil {
		return "", err
	}
	rem[dir] = n
	e.base[dir] = Entry{NodeID: n.ID, Rev: n.Rev, Dir: true}
	return n.ID, nil
}

// entry is what the base keeps of a file that is the same on both sides.
func (e *Engine) entry(p string, n Node, hash string, l *local) Entry {
	read := l.read
	if b, ok := e.base[p]; ok && read == 0 {
		read = b.Read // believed, not read again
	}
	return Entry{NodeID: n.ID, Rev: n.Rev, Hash: hash, Read: read, Size: l.size, Mtime: l.mtime, Ctime: l.ctime}
}

// send puts what is here on the server: a folder made, a file uploaded (replacing when it was known there).
func (e *Engine) send(ctx context.Context, p string, l *local, rem map[string]Node, was *Entry) error {
	parent, err := e.parentID(ctx, p, rem)
	if err != nil {
		return err
	}
	if l.dir {
		n, err := e.R.Mkdir(ctx, parent, path.Base(p))
		if err != nil {
			return err
		}
		e.base[p] = Entry{NodeID: n.ID, Rev: n.Rev, Dir: true}
		rem[p] = n
		return nil
	}
	hash, err := e.hashOf(p, l)
	if err != nil {
		return err
	}
	f, err := os.Open(e.abs(p))
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if fi.Size() != l.size || fi.ModTime().UnixNano() != l.mtime {
		return errors.New("it changed while it was looked at; the next pass sends it")
	}
	id, err := e.R.Upload(ctx, parent, path.Base(p), f, l.size, fi.ModTime(), was != nil)
	if err != nil {
		return err
	}
	n, err := e.R.Get(ctx, id)
	if err != nil {
		return err
	}
	e.base[p] = e.entry(p, n, hash, l)
	rem[p] = n
	e.report.Uploaded++
	e.note(Sent, p, "")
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
	dst := e.abs(p)
	if err := e.plain(path.Dir(p)); err != nil {
		return err
	}
	if n.IsDir() {
		if err := e.plain(p); err != nil {
			return err
		}
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return err
		}
		e.base[p] = Entry{NodeID: n.ID, Rev: n.Rev, Dir: true}
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Join(e.F.Local, Kept, "tmp"), "in-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h, read := blake3.New(), time.Now().UnixNano()
	if err := e.R.Download(ctx, n.ID, io.MultiWriter(tmp, h)); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	tmp.Close()
	if n.Mtime > 0 {
		t := time.UnixMilli(n.Mtime)
		os.Chtimes(tmp.Name(), t, t)
	}
	if e.beforePlace != nil {
		e.beforePlace(p)
	}
	// What is in its place now must be what this pass saw there.
	fi, err := os.Lstat(dst)
	switch {
	case want == nil && err == nil:
		return errors.New("something appeared here meanwhile; the next pass looks again")
	case want != nil && (err != nil || fi.Size() != want.size || fi.ModTime().UnixNano() != want.mtime):
		return errors.New("it changed here meanwhile; the next pass looks again")
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return err
	}
	fi, err = os.Stat(dst)
	if err != nil {
		return err
	}
	e.base[p] = Entry{NodeID: n.ID, Rev: n.Rev, Hash: hex.EncodeToString(h.Sum(nil)), Read: read, Ctime: ctime(fi), Size: fi.Size(), Mtime: fi.ModTime().UnixNano()}
	e.report.Downloaded++
	e.note(Brought, p, "")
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
	copyRel := e.freeConflictName(p, rem)
	if _, err := os.Lstat(e.abs(copyRel)); err == nil {
		return errors.New("its conflict copy's name is taken; the next pass looks again") // never written over
	}
	if err := os.Rename(e.abs(p), e.abs(copyRel)); err != nil {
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
	moved := &local{size: fi.Size(), mtime: fi.ModTime().UnixNano(), ctime: ctime(fi), hash: l.hash, read: l.read}
	if err := e.send(ctx, copyRel, moved, rem, nil); err != nil {
		return err
	}
	return e.bring(ctx, p, r, nil)
}

// freeConflictName is p's conflict copy's path, numbered when the name is taken here or on the server: a
// second conflict in the same minute must not take the first one's place.
func (e *Engine) freeConflictName(p string, rem map[string]Node) string {
	dir, name := path.Dir(p), conflictName(path.Base(p), e.F.Device, e.Now())
	at := func(n string) string {
		if dir == "." {
			return n
		}
		return path.Join(dir, n)
	}
	for i := 1; ; i++ {
		candidate := name
		if i > 1 {
			candidate = names.Numbered(name, i, false)
		}
		_, there := rem[at(candidate)]
		_, known := e.base[at(candidate)]
		if _, err := os.Lstat(e.abs(at(candidate))); errors.Is(err, fs.ErrNotExist) && !there && !known {
			return at(candidate)
		}
	}
}

// conflictName is "name (conflict, device, 2026-12-01 14.05).ext".
func conflictName(name, device string, at time.Time) string {
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if device == "" {
		device = "this computer"
	}
	return fmt.Sprintf("%s (conflict, %s, %s)%s", stem, device, at.Format("2006-01-02 15.04"), ext)
}

// goneHere is a path deleted here: to the server's trash, unless it changed there since, which then comes
// back here. A folder goes whole: what changed in it was brought back first (deepest first), which keeps it.
func (e *Engine) goneHere(ctx context.Context, p string, r Node, b Entry) error {
	same := r.ID == b.NodeID && (b.Dir || r.Rev == b.Rev || (!r.IsDir() && r.Hash() == b.Hash))
	if same && r.IsDir() == b.Dir {
		if err := e.R.Trash(ctx, r.ID, r.Rev); err != nil {
			if IsStatus(err, 404) {
				delete(e.base, p) // gone there too, with its folder
				return nil
			}
			return err
		}
		delete(e.base, p)
		e.report.TrashedThere++
		e.note(WentThere, p, "")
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
	}
	to := filepath.Join(e.F.Local, Kept, "trash", e.Now().Format("2006-01-02T15.04.05"), filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if err := os.Rename(e.abs(p), to); err != nil {
		return err
	}
	delete(e.base, p)
	e.report.TrashedHere++
	e.note(WentHere, p, "")
	return nil
}
