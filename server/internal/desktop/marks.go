package desktop

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// What a file or folder in a kept folder is, for the file manager's marks (K1815, ADR 0046).
const (
	MarkOnline   = "online"   // Only the server has the bytes.
	MarkNone     = ""         // not in a kept folder, or never kept by design (the engine's own folder, lock files)
	MarkKept     = "kept"     // the same here and on the server, as the last pass left it
	MarkGoing    = "going"    // to be sent or brought: new, changed since, or not looked at yet
	MarkConflict = "conflict" // a conflict copy: what was here when both sides changed
	MarkProblem  = "problem"  // cannot be kept: a link, or a name the server refuses; a folder holding one
	MarkPaused   = "paused"   // would be going, and the person paused the sync
)

// look is what a pass left, for the marks: read while the next pass runs, so never changed once made.
type look struct {
	online  map[string][]string // Names in each folder, for the mount.
	clouds  map[string]bool     // Folders with online files below them.
	base    map[string]Entry
	skipped map[string]bool
	what    Choice
	aside   map[string]bool // left aside here, whatever their names say
	lone    map[string]bool // folders here with nothing in them that is synced
	done    bool            // a pass ended well: what is not in the base is not kept yet
}

// publish makes what the engine knows now the marks' to read.
func (e *Engine) publish(done bool) {
	base := make(map[string]Entry, len(e.base))
	for k, v := range e.base {
		base[k] = v
	}
	skipped := make(map[string]bool, len(e.skipped))
	for k := range e.skipped {
		skipped[k] = true
	}
	if !done {
		if was := e.seen.Load(); was != nil && was.done {
			done = true // a pass that failed leaves the base as true as it was
		}
	}
	online := map[string][]string{}
	clouds := map[string]bool{}
	for p, b := range base {
		if b.Online {
			dir := path.Dir(p)
			if dir == "." {
				dir = ""
			}
			online[dir] = append(online[dir], path.Base(p))
			clouds[""] = true
			for dir != "" && dir != "." && !clouds[dir] {
				clouds[dir] = true
				dir = path.Dir(dir)
			}
		}
	}
	e.seen.Store(&look{base: base, skipped: skipped, what: e.what, aside: maps.Clone(e.aside), lone: maps.Clone(e.lone), done: done, online: online, clouds: clouds})
	e.fresh.Clear()
}

// live sets an entry the view must see before the batch that changes it publishes. The caller holds mu.
func (e *Engine) live(p string, b Entry) {
	e.base[p] = b
	e.fresh.Store(p, b)
}

// follow keeps what the view sees of p true to the base, when the view has it ahead of the look. The caller
// holds mu.
func (e *Engine) follow(p string) {
	if _, ok := e.fresh.Load(p); !ok {
		return
	}
	if b, ok := e.base[p]; ok {
		e.fresh.Store(p, b)
	} else {
		e.fresh.Delete(p)
	}
}

func relOf(root, p string) string {
	rel, _ := filepath.Rel(root, p)
	if rel == "." {
		return "" // the folder itself
	}
	return filepath.ToSlash(rel)
}

// conflictCopy is a name conflictName made, numbered or not.
var conflictCopy = regexp.MustCompile(`\(conflict, [^()]*, \d{4}-\d{2}-\d{2} \d{2}\.\d{2}\)( \(\d+\))?(\.[^/]*)?$`)

// Mark is what rel ("/" between names, "" for the folder itself) is now. It reads the last pass's look and
// the file's size and time here, nothing more: it is asked for every file a window shows.
func (e *Engine) Mark(rel string) string {
	lk := e.seen.Load()
	if lk == nil {
		return MarkGoing
	}
	if rel != "" {
		for _, name := range strings.Split(rel, "/") {
			if ignored(name) {
				return MarkNone
			}
		}
	}
	for d := path.Dir(rel); d != "." && d != "/"; d = path.Dir(d) {
		if lk.skipped[d] { // a link, for one: what lies behind it is not of this folder
			return MarkNone
		}
	}
	fi, err := os.Lstat(e.abs(rel))
	if errors.Is(err, os.ErrNotExist) && lk.base[rel].Online {
		return MarkOnline
	}
	if err != nil {
		return MarkNone
	}
	if lk.skipped[rel] {
		return MarkProblem
	}
	if rel != "" && (lk.lone[rel] || in(rel, lk.aside) || lk.what.leaves(rel, fi.IsDir())) {
		return MarkNone
	}
	if fi.Mode()&os.ModeSymlink != 0 || (!fi.IsDir() && !fi.Mode().IsRegular()) {
		return MarkProblem // not looked at yet, and will not be kept
	}
	if rel != "" && conflictCopy.MatchString(path.Base(rel)) {
		return MarkConflict
	}
	if rel != "" && lk.base[rel].Gone {
		return MarkNone // deleted on the server, from a folder that is only backed up: it is only here now
	}
	if !fi.IsDir() {
		b, ok := lk.base[rel]
		if ok && !b.Dir && !b.Online && b.kept() && b.Size == fi.Size() && b.Mtime == fi.ModTime().UnixNano() {
			return MarkKept
		}
		return MarkGoing
	}
	if rel != "" {
		if b, ok := lk.base[rel]; !ok || !b.Dir {
			return MarkGoing
		}
	}
	if lk.clouds[rel] && !lk.done {
		return MarkOnline
	}
	if !lk.done {
		return MarkGoing // what is in it is not known yet
	}
	for p := range lk.skipped {
		if rel == "" || strings.HasPrefix(p, rel+"/") {
			return MarkProblem
		}
	}
	if lk.clouds[rel] {
		return MarkOnline
	}
	return MarkKept
}

// Mark is what the file or folder at p (an absolute path) is now, MarkNone outside the kept folders.
func (c *Client) Mark(p string) string {
	if !filepath.IsAbs(p) {
		return MarkNone
	}
	p = filepath.Clean(p)
	c.mu.Lock()
	var e *Engine
	var root string
	found := false
	for _, f := range c.s.Folders {
		if l := filepath.Clean(f.Local); within(p, l) {
			e, root, found = c.engines[f.RemoteID], l, true
			break
		}
	}
	paused := c.held()
	touched := false
	for t := range c.touched {
		if t == p || strings.HasPrefix(t, p+string(filepath.Separator)) {
			touched = true
			break
		}
	}
	c.mu.Unlock()
	if !found {
		return MarkNone
	}
	m := MarkGoing // no pass has looked at it yet
	if e != nil {
		m = e.Mark(relOf(root, p))
	} else if _, err := os.Lstat(p); err != nil {
		return MarkNone
	}
	if (m == MarkKept || m == MarkOnline) && touched && (p == root || e.seen.Load().base[relOf(root, p)].Dir) {
		m = MarkGoing // something in it changed since the last pass
	}
	if m == MarkGoing && paused {
		m = MarkPaused
	}
	return m
}

// OnMarks hears that marks may have changed: in the kept folder root, at any depth.
func (c *Client) OnMarks(f func(root string)) {
	c.mu.Lock()
	c.marksHeard = append(c.marksHeard, f)
	c.mu.Unlock()
}

// hearer is one who hears marks and status for a while.
type hearer struct {
	marks  func(root string)
	status func(Status)
}

// hearMarks is OnMarks and OnChange until ctx ends.
func (c *Client) hearMarks(ctx context.Context, marks func(root string), status func(Status)) {
	c.mu.Lock()
	c.hearerN++
	id := c.hearerN
	c.hearers[id] = hearer{marks, status}
	c.mu.Unlock()
	go func() {
		<-ctx.Done()
		c.mu.Lock()
		delete(c.hearers, id)
		c.mu.Unlock()
	}()
}

func (c *Client) marksChanged(roots ...string) {
	c.mu.Lock()
	hs := append([]func(string){}, c.marksHeard...)
	for _, h := range c.hearers {
		hs = append(hs, h.marks)
	}
	c.mu.Unlock()
	for _, r := range roots {
		for _, h := range hs {
			h(r)
		}
	}
}

// touch notes that p changed here, as the watcher heard: its folders are going until a pass has looked.
// It says which kept folder it is in.
func (c *Client) touch(p string, at time.Time) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, f := range c.s.Folders {
		if l := filepath.Clean(f.Local); within(p, l) {
			c.touched[filepath.Clean(p)] = at
			return l
		}
	}
	return ""
}

// looked forgets what changed in root before a pass that ended well began.
func (c *Client) looked(root string, began time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for t, at := range c.touched {
		if at.Before(began) && within(t, root) {
			delete(c.touched, t)
		}
	}
}

// What the file manager's menu asks to see on the web (K1817).
const (
	SeeFolder   = "web"      // the file in its folder, opened; a folder, opened
	SeeShare    = "share"    // its share dialog
	SeeVersions = "versions" // a file's version history
)

// ErrNotThereYet is a path the server does not have yet: nothing to show of it on the web.
var ErrNotThereYet = errors.New("this is not on the server yet")

// node is what the last pass knew rel to be there, from its look.
func (e *Engine) node(rel string) (Entry, bool) {
	if b, ok := e.fresh.Load(rel); ok {
		return b.(Entry), true
	}
	lk := e.seen.Load()
	if lk == nil {
		return Entry{}, false
	}
	b, ok := lk.base[rel]
	return b, ok && b.kept()
}

// WebAddress is the web app's address that shows p (absolute, in a kept folder) as see asks.
func (c *Client) WebAddress(p, see string) (string, error) {
	if see != SeeFolder && see != SeeShare && see != SeeVersions {
		return "", fmt.Errorf("nothing to show as %q", see)
	}
	if !filepath.IsAbs(p) {
		return "", ErrNotThereYet
	}
	p = filepath.Clean(p)
	c.mu.Lock()
	server := c.s.Server
	var e *Engine
	var pair Pair
	found := false
	for _, f := range c.s.Folders {
		if within(p, filepath.Clean(f.Local)) {
			e, pair, found = c.engines[f.RemoteID], f, true
			break
		}
	}
	c.mu.Unlock()
	if !found || server == "" {
		return "", ErrNotThereYet
	}
	if pair.Sealed() { // the web shows the vault as one, and only to who opens it there
		if see == SeeFolder {
			return server + "/vault", nil
		}
		return "", errVaultSee
	}
	rel := relOf(filepath.Clean(pair.Local), p)
	idOf := func(rel string) (string, bool, bool) {
		if rel == "" {
			return pair.RemoteID, true, true
		}
		if e == nil {
			return "", false, false
		}
		b, ok := e.node(rel)
		return b.NodeID, b.Dir, ok
	}
	id, dir, ok := idOf(rel)
	if !ok {
		return "", ErrNotThereYet
	}
	if see == SeeVersions && dir {
		return "", errors.New("a folder has no versions")
	}
	if dir && see == SeeFolder || rel == "" {
		if rel == "" && see == SeeShare {
			// the kept folder itself: shown in its own folder on the server would need its parent; opened instead
			return "", errors.New("share the kept folder itself from the web")
		}
		return server + "/folder/" + url.PathEscape(id), nil
	}
	parent := path.Dir(rel)
	if parent == "." {
		parent = ""
	}
	pid, _, ok := idOf(parent)
	if !ok {
		return "", ErrNotThereYet
	}
	q := url.Values{"show": {id}}
	switch see {
	case SeeFolder:
		q.Set("open", "")
	case SeeShare, SeeVersions:
		q.Set("do", see)
	}
	return server + "/folder/" + url.PathEscape(pid) + "?" + q.Encode(), nil
}

// Kept is how many files, and how many bytes, the last passes left the same here and on the server: what
// the window says is kept.
func (c *Client) Kept() (files int, bytes int64) {
	c.mu.Lock()
	var es []*Engine
	for _, f := range c.s.Folders {
		if e := c.engines[f.RemoteID]; e != nil {
			es = append(es, e)
		}
	}
	c.mu.Unlock()
	for _, e := range es {
		if lk := e.seen.Load(); lk != nil {
			for _, b := range lk.base {
				if !b.Dir && !b.Online && b.kept() {
					files++
					bytes += b.Size
				}
			}
		}
	}
	return files, bytes
}
