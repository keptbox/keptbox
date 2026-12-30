package desktop

import (
	"context"
	"errors"
	"maps"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/names"
)

// A folder that is only backed up (ADR 0106): what is here goes to the server, and nothing comes from there.
//
//   - Deleted here, a file stays on the server. Made again here, it goes there as a new version.
//   - Changed here, it goes there as a new version, whatever happened to it there meanwhile.
//   - Deleted, changed or added there, nothing happens here. What was deleted there is not sent again until
//     it changes here.
//   - Renamed or moved there, it is still the same file: what changes here goes to it where it is now.
//   - Renamed here, it is renamed there. Only when it is surely the same: a new file can have the identity
//     of a deleted one, and the deleted one is to stay.
//
// This pass has its own code because of what that code does not have: nothing in it writes in the folder or
// takes anything away on the server, whatever the two sides look like.

// mirror is the server's side in such a pass.
type mirror struct {
	nodes map[string]Node   // by path there
	at    map[string]string // a node's path there
	of    map[string]string // a node's path here: whose it is
	names map[string]string // the paths there as the server compares them: "Photos" is taken when "photos" is there
	held  map[string]string // the same of what is on its way there, and whose it is
}

func mirrorOf(nodes map[string]Node) *mirror {
	m := &mirror{nodes: nodes, at: make(map[string]string, len(nodes)), names: make(map[string]string, len(nodes)), held: map[string]string{}}
	for p, n := range nodes {
		m.at[n.ID], m.names[fold(p)] = p, p
	}
	return m
}

func (m *mirror) put(at string, n Node) {
	m.nodes[at], m.at[n.ID], m.names[fold(at)] = n, at, at
}

func (m *mirror) drop(at string) {
	delete(m.nodes, at)
	if key := fold(at); m.names[key] == at {
		delete(m.names, key)
	}
}

// taken says whether something is at this path there, or on its way.
func (m *mirror) taken(at string) bool {
	key := fold(at)
	_, there := m.names[key]
	_, held := m.held[key]
	return there || held
}

// place is the name p gets in the folder dir there: its own, or with a number when that is something else's. When what has the name is
// nobody's here and fits, it is n.
func (m *mirror) place(p, dir string, isDir bool, fits func(Node) bool) (name string, n Node, there bool) {
	name = path.Base(p)
	for i := 2; ; i++ {
		at := path.Join(dir, name)
		if !m.taken(at) {
			return name, Node{}, false
		}
		if n, there := m.nodes[m.names[fold(at)]]; there && !m.others(n.ID, p) && fits(n) && (i == 2 || !isDir) {
			return n.Name, n, true
		}
		name = names.Numbered(path.Base(p), i, isDir)
	}
}

// hold keeps a path there for p while it is on its way.
func (m *mirror) hold(at, p string) (done func()) {
	key := fold(at)
	m.held[key] = p
	return func() { delete(m.held, key) }
}

// upListsEvery is how often the server's side is listed when there is nothing to send, and something changed there.
var upListsEvery = time.Hour

// backUp runs one pass. The caller holds e.mu.
func (e *Engine) backUp(ctx context.Context) error {
	e.oneWay = true // from now on in the state too
	e.review = nil  // nothing is deleted, so there is nothing to ask
	if err := e.sameFolder(); err != nil {
		return err
	}
	if err := e.putAside(); err != nil {
		return err
	}
	e.prepare() // What it makes tells the folder from an empty one in its place. One that cannot be written in is backed up without.
	loc, err := e.scanLocal()
	if err != nil {
		return err
	}
	if err := e.there(ctx); err != nil {
		return err
	}
	head, at, changed, back, err := e.journal(ctx)
	if err != nil {
		return err
	}
	if changed {
		e.remoteCache, e.behind = nil, true
	}
	// What changed there does not matter until something is to go: only what is known to be there may be old.
	fresh := !e.behind && !e.spot.foreign || time.Since(e.listedAt) < upListsEvery
	if !back && len(e.lost) == 0 && fresh && e.nothingNew(loc) {
		if changed {
			if _, err := e.children(ctx, e.F.RemoteID); err != nil {
				return err // the folder itself is gone there
			}
		}
		e.forgetMissing(loc)
		e.noteCtimes(loc)
		e.cursor, e.atHead = head, at
		return e.save()
	}
	nodes := e.remoteCache
	if nodes == nil || e.listAgain() {
		began := time.Now()
		if nodes, err = e.listThere(ctx); err != nil {
			return err
		}
		e.behind, e.listedAt, e.listTook = false, began, time.Since(began)
		e.report.Listed = true
	}
	e.remoteCache = nil // until this pass ends well
	m := mirrorOf(nodes)
	e.whose(m)
	if back || len(e.lost) > 0 {
		if back {
			e.problem("", "The server is as it was some time ago. Missing files will be sent again.")
		}
		for p, b := range e.base {
			at, there := m.at[b.NodeID]
			switch {
			case b.Gone, !back && !e.lost[b.NodeID]:
			case !there:
				e.forgetOne(m, p)
			case !b.Dir && m.nodes[at].Hash() != b.Hash: // an older version, whatever its number is by now
				b.Hash = ""
				e.base[p] = b
			}
		}
		e.back = false
		e.forgetLost()
	}
	e.renamedHere(ctx, loc, m)
	e.forgetMissing(loc)
	e.whose(m)
	e.mixedThere = nil
	e.prune(loc, m.nodes)
	maps.Copy(m.nodes, e.pruned) // nothing comes from there, but their names are taken

	all := map[string]bool{}
	for p := range loc {
		all[p] = true
	}
	paths, first := e.inOrder(all)
	for _, p := range paths { // a folder's own name first: another one here may differ from it only in the size of its letters
		if _, known := e.base[p]; !known && loc[p].dir {
			at := e.where(m, p)
			if n, there := m.nodes[at]; there && n.IsDir() && !m.others(n.ID, p) {
				e.know(m, p, path.Dir(at), n, Entry{NodeID: n.ID, Rev: n.Rev, Dir: true})
			}
		}
	}
	moved, noWork := e.tellWork(e.toSend(paths, loc, m))
	defer noWork()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	err = e.each(ctx, stop, paths, e.steps(ctx, len(paths)), func(p string) {
		if e.blind(p) {
			return // it could not be looked at here: what is not here says nothing then
		}
		if err := e.up(ctx, p, loc, m); err != nil {
			e.problem(p, words(err))
		}
		moved(p)
	}, func(p string) bool {
		_, known := e.base[p]
		if p == first || loc[p].dir || known || e.blind(p) {
			return false
		}
		in, ready := e.base[path.Dir(p)]
		return !m.taken(e.where(m, p)) && (ready && !in.Gone || path.Dir(p) == ".")
	})
	if err != nil {
		e.noteTail(ctx)
		e.save()
		return err
	}
	if e.Progress != nil {
		e.Progress(len(paths), len(paths))
	}
	e.cleanCopies(ctx) // of the time before, when it was kept in sync
	e.noteInodes()
	e.noteCtimes(loc)
	e.cursor, e.atHead = head, at
	e.noteTail(ctx)
	if r := e.report; len(r.Problems) == 0 && !(e.spot.foreign && r.Uploaded+r.Moved > 0) {
		e.remoteCache = m.nodes
	}
	return e.save()
}

// forgetMissing forgets what was deleted here. What is there of it stays, and is nobody's here from now on: back again, it is a new one.
func (e *Engine) forgetMissing(loc map[string]*local) {
	for p := range e.base {
		if _, here := loc[p]; !here && !e.blind(p) {
			delete(e.base, p)
		}
	}
}

// nothingNew says whether all that is here is as it was last sent.
func (e *Engine) nothingNew(loc map[string]*local) bool {
	for p, l := range loc {
		if b, known := e.base[p]; !known || b.Dir != l.dir || !l.dir && !asRead(b, l) {
			return false
		}
	}
	return true
}

// listThere is all that is in the server's folder, whatever its names: they are taken.
func (e *Engine) listThere(ctx context.Context) (map[string]Node, error) {
	out, seen := map[string]Node{}, map[string]bool{}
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
			p := path.Join(prefix, n.Name)
			if _, dup := out[p]; dup || n.Name == "" || n.Name == "." || n.Name == ".." || strings.Contains(n.Name, "/") {
				return errTwice // it would hide a file here that is not there yet
			}
			out[p] = n
			if n.IsDir() {
				if err := walk(n.ID, p); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return out, walk(e.F.RemoteID, "")
}

// whose notes which path here each node is of.
func (e *Engine) whose(m *mirror) {
	m.of = map[string]string{}
	for p, b := range e.base {
		m.of[b.NodeID] = p
	}
}

// where is the path on the server of what is here at p: where its own file or folder is now, else its name in
// where its folder is.
func (e *Engine) where(m *mirror, p string) string {
	if p == "." {
		return ""
	}
	if b, known := e.base[p]; known {
		if at, there := m.at[b.NodeID]; there {
			return at
		}
	}
	return path.Join(e.where(m, path.Dir(p)), path.Base(p))
}

// know notes that p is n, which is in the folder dir there.
func (e *Engine) know(m *mirror, p, dir string, n Node, b Entry) {
	e.base[p] = b
	m.put(path.Join(dir, n.Name), n)
	m.of[n.ID] = p
}

// others says whether a node is of another path here than p.
func (m *mirror) others(id, p string) bool {
	owner, owned := m.of[id]
	return owned && owner != p
}

func (e *Engine) forgetOne(m *mirror, p string) {
	if id := e.base[p].NodeID; m.of[id] == p {
		delete(m.of, id)
	}
	delete(e.base, p)
}

// up makes the server have p as it is here.
func (e *Engine) up(ctx context.Context, p string, loc map[string]*local, m *mirror) error {
	l := loc[p]
	b, known := e.base[p]
	if known && b.Dir != l.dir {
		e.forgetOne(m, p)
		b, known = Entry{}, false
	}
	at := e.where(m, p)
	r, there := m.nodes[at]
	mine := known && there && r.ID == b.NodeID
	if there && m.others(r.ID, p) {
		there = false // another file or folder of this one has that name there
	}
	if l.dir {
		switch {
		case mine && b.Rev == r.Rev && !b.Gone:
		case there && r.IsDir():
			e.know(m, p, path.Dir(at), r, Entry{NodeID: r.ID, Rev: r.Rev, Dir: true})
		case known: // deleted there: made again when something new goes into it
			b.Gone = true
			e.base[p] = b
		default:
			_, err := e.folderThere(ctx, p, m)
			return err
		}
		return nil
	}
	if known && emptied(b, l) {
		return errEmptied
	}
	hash, err := e.hashOf(p, l)
	if err != nil {
		return err
	}
	there = there && !r.IsDir()
	switch {
	case there && r.Hash() == hash:
		if !mine || b.Gone || b.Rev != r.Rev || b.Hash != hash || b.Mtime != l.mtime || l.read != 0 {
			e.know(m, p, path.Dir(at), r, e.entry(p, r, hash, l))
		}
		return nil
	case known && b.Hash == hash && !(mine && r.Rev < b.Rev): // a revision only goes down when a server loses what it had
		if b.Gone == mine || b.Mtime != l.mtime || l.read != 0 {
			b = e.entry(p, Node{ID: b.NodeID, Rev: b.Rev}, hash, l)
			b.Gone = !mine
			e.base[p] = b
		}
		return nil
	}
	name, dir := path.Base(p), ""
	var parent string
	var was *Entry
	if there {
		name, dir, was = r.Name, path.Dir(at), &Entry{NodeID: r.ID, Rev: r.Rev}
		if r.ParentID != nil {
			parent = *r.ParentID
		}
	} else {
		if parent, err = e.folderThere(ctx, path.Dir(p), m); err != nil {
			return err
		}
		dir = e.where(m, path.Dir(p))
		var sent bool // before, under this name, and the answer did not come
		if name, r, sent = m.place(p, dir, false, func(n Node) bool { return !n.IsDir() && n.Hash() == hash }); sent {
			e.know(m, p, dir, r, e.entry(p, r, hash, l))
			return nil
		}
		defer m.hold(path.Join(dir, name), p)()
	}
	if known { // Until it is certain what is there: else a send cut off, and the file put back as it was here, would look like a change made there.
		b.Hash = ""
		e.base[p] = b
	}
	n, hash, err := e.put(ctx, p, l, parent, name, was)
	if was != nil && IsStatus(err, 412) && !isCode(err, "tus_version") {
		return errors.New("The file moved or was deleted on the server. Sync again.")
	}
	if err != nil {
		return err
	}
	switch {
	case n.ID == "" || n.IsDir() || n.Hash() != hash || was != nil && n.ID != was.NodeID:
		return errors.New("the server has different bytes. The next pass will check again")
	case m.others(n.ID, p): // it was given this name there since the listing
		return errors.New("Another file took its name on the server. The next pass will check again.")
	case parent != "" && (n.ParentID == nil || *n.ParentID != parent):
		e.base[p], m.of[n.ID] = Entry{NodeID: n.ID, Rev: n.Rev}, p // known, so that it is not sent as another one
		return errors.New("The file moved on the server. The next pass will check again.")
	}
	e.know(m, p, dir, n, e.entry(p, n, hash, l)) // under another name, when something there has its own
	e.report.Uploaded++
	e.note(Sent, p, "")
	return nil
}

// folderThere is the server's folder for the folder p here, made when it is not there.
func (e *Engine) folderThere(ctx context.Context, p string, m *mirror) (string, error) {
	if p == "." {
		return e.F.RemoteID, nil
	}
	if n, ok := m.nodes[e.where(m, p)]; ok && n.IsDir() && !m.others(n.ID, p) {
		return n.ID, nil
	}
	parent, err := e.folderThere(ctx, path.Dir(p), m)
	if err != nil {
		return "", err
	}
	dir := e.where(m, path.Dir(p))
	name, n, there := m.place(p, dir, true, Node.IsDir)
	if !there {
		done := m.hold(path.Join(dir, name), p)
		n, err = e.mkdir(ctx, parent, path.Join(dir, name), m.nodes)
		done()
		if err != nil {
			return "", err
		}
		if n.ID == "" || !n.IsDir() || m.others(n.ID, p) || n.ParentID == nil || *n.ParentID != parent {
			return "", errors.New("Another folder took its name on the server. The next pass will check again.")
		}
	}
	e.know(m, p, dir, n, Entry{NodeID: n.ID, Rev: n.Rev, Dir: true})
	return n.ID, nil
}

// renamedHere follows renames on the server. What cannot be followed is new to the pass, and what it was
// before stays there.
func (e *Engine) renamedHere(ctx context.Context, loc map[string]*local, m *mirror) {
	gone := map[uint64]string{}
	for p, b := range e.base {
		if _, here := loc[p]; !here && b.Ino != 0 && !e.blind(p) {
			gone[b.Ino] = p
		}
	}
	if len(gone) == 0 {
		return
	}
	var fresh []string
	for p := range loc {
		if _, known := e.base[p]; !known {
			fresh = append(fresh, p)
		}
	}
	sort.Slice(fresh, func(i, j int) bool { return depthThenName(fresh[i], fresh[j]) })
	for _, p := range fresh {
		l := loc[p]
		if l.ino == 0 {
			l.ino = fileID(e.abs(p)) // not in the listing on Windows
		}
		q, ok := gone[l.ino]
		if !ok || l.ino == 0 {
			continue
		}
		if _, known := e.base[p]; known {
			continue // came along with its folder
		}
		b, known := e.base[q]
		at, there := m.at[b.NodeID]
		to := e.where(m, p)
		taken := m.taken(to) && m.names[fold(to)] != at
		if !known || !there || taken || !e.sameThing(q, p, b, loc) {
			continue
		}
		parent, err := e.folderThere(ctx, path.Dir(p), m)
		if err != nil {
			continue
		}
		e.wrote = true
		n, err := e.R.Move(ctx, b.NodeID, parent, path.Base(p), m.nodes[at].Rev)
		if err != nil {
			continue // it goes there as a new one
		}
		e.sent = append(e.sent, n.ID)
		to = path.Join(e.where(m, path.Dir(p)), n.Name)
		if b.Dir {
			for old, node := range maps.Clone(m.nodes) {
				if under(old, at) {
					m.drop(old)
					m.put(to+strings.TrimPrefix(old, at), node)
				}
			}
		}
		if m.at[n.ID] == at {
			m.drop(at)
		}
		m.put(to, n)
		e.rekey(q, p)
		b.Rev = n.Rev
		e.base[p] = b
		if m.of[n.ID] = p; b.Dir {
			e.whose(m)
		}
		delete(gone, l.ino)
		e.report.Moved++
		e.noteOf(Renamed, q, p, b.Dir)
	}
}

// sameThing says whether what is at p now is surely what was at q, and not something new with the identity of
// what was deleted: disks give those again at once. A file is known by its bytes, a folder by those of one file in it.
func (e *Engine) sameThing(q, p string, b Entry, loc map[string]*local) bool {
	l := loc[p]
	if l.dir != b.Dir {
		return false
	}
	if !l.dir {
		if l.size != b.Size || l.mtime != b.Mtime {
			return false
		}
		hash, err := e.hashOf(p, l)
		return err == nil && hash == b.Hash
	}
	var like []string // the files in it that look the same, by their old names
	for f, was := range e.base {
		if was.Dir || was.Ino == 0 || !strings.HasPrefix(f, q+"/") {
			continue
		}
		n, here := loc[p+strings.TrimPrefix(f, q)]
		if !here || n.dir || n.size != was.Size || n.mtime != was.Mtime {
			continue
		}
		if n.ino == 0 {
			n.ino = fileID(e.abs(p + strings.TrimPrefix(f, q)))
		}
		if n.ino == was.Ino {
			like = append(like, f)
		}
	}
	// The smallest first, as one is enough. An empty one tells nothing by its bytes: it comes last.
	sort.Slice(like, func(i, j int) bool {
		a, b := e.base[like[i]].Size, e.base[like[j]].Size
		if (a == 0) != (b == 0) {
			return b == 0
		}
		return a < b || a == b && like[i] < like[j]
	})
	same := false
	for _, f := range like {
		now, was := p+strings.TrimPrefix(f, q), e.base[f]
		hash, err := e.hashOf(now, loc[now])
		if err != nil {
			continue // it cannot be read now: another one tells
		}
		if hash != was.Hash {
			return false // it only looks the same, and so may the others
		}
		if same = true; was.Size > 0 {
			break
		}
	}
	return same
}

// toSend is what a pass is about to send, by path, as far as the listings tell.
func (e *Engine) toSend(paths []string, loc map[string]*local, m *mirror) (map[string]int64, Work) {
	todo, work := map[string]int64{}, Work{}
	for _, p := range paths {
		l, here := loc[p]
		if !here || l.dir || e.blind(p) {
			continue
		}
		b, known := e.base[p]
		if _, taken := m.nodes[e.where(m, p)]; known && (asRead(b, l) || l.size == b.Size && l.mtime == b.Mtime) || !known && taken {
			continue
		}
		todo[p] = l.size
		work.Files++
		work.Bytes += l.size
	}
	return todo, work
}

// meetAgain is for the first pass that keeps a folder in sync after it was only backed up. What is different
// on the two sides now is no change and no deletion to follow: what only one side has goes to the other, and
// of a file that differs both are kept, as at a first pass.
func (e *Engine) meetAgain(loc map[string]*local, rem map[string]Node) {
	for p, b := range e.base {
		l, here := loc[p]
		r, there := rem[p]
		if !here || !there || r.ID != b.NodeID || l.dir != b.Dir || r.IsDir() != b.Dir || !b.Dir && r.Hash() != b.Hash {
			delete(e.base, p)
			continue
		}
		b.Rev, b.Gone = r.Rev, false
		e.base[p] = b
	}
	e.oneWay = false
}
