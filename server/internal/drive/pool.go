package drive

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/keptbox/keptbox/server/internal/disks"
	"github.com/keptbox/keptbox/server/internal/names"
)

// A pool shows the folders of several disks as one (Unraid's /mnt/user, mergerfs), and a folder has no number of its own there: it is made from
// where the folder is, or given for as long as the pool is mounted. Moved, the folder has another one, and what comes in its place may have the one
// it had. So on a pool a folder is known by what is in it. A file has the number of its disk, and is known by that as everywhere.

// onPool says whether dir is on such a pool.
func onPool(dir string) bool { return disks.Now().Pool(realOr(dir)) }

// poolAt says whether what is at path, below files/ or on an attached disk, is on one.
func (d *Drive) poolAt(path string) bool {
	if m, ok := d.diskAt(path); ok {
		return d.renumbers(m.Path)
	}
	return d.renumbers(filepath.Dir(path))
}

// foldersInTrash are the names of the folders in the trash that what is at path goes to, on a pool; elsewhere none, as nobody has to ask there.
func (d *Drive) foldersInTrash(p *plan, path string) map[string]bool {
	m, onDisk := d.diskAt(path)
	in, ok := p.inTrash[m.Path]
	if ok {
		return in
	}
	if p.inTrash == nil {
		p.inTrash = map[string]map[string]bool{}
	}
	if d.poolAt(path) {
		trash := d.trashDir
		if onDisk && m.Writable {
			trash = filepath.Join(m.Path, keptOnDisk, "trash")
		}
		in = map[string]bool{}
		all, _ := os.ReadDir(trash) // none, or away
		for _, e := range all {
			if e.IsDir() {
				in[e.Name()] = true
			}
		}
	}
	p.inTrash[m.Path] = in
	return in
}

// newOnPool finds which of the folders that are gone from their place a new one is.
type newOnPool struct {
	d     *Drive
	lost  map[uint64]planItem // by their number: lostByInode
	byID  map[string]planItem // the folders among them
	seen  map[string]string   // path → the ID of the folder it was, "" for none
	on    map[string]bool     // whether what is in a folder is on a pool
	empty map[string]bool     // those with nothing in them
	at    map[int64][]string  // by their time: emptyOne
}

func (d *Drive) newOnPool(lost map[uint64]planItem) *newOnPool {
	n := &newOnPool{d: d, lost: lost, byID: map[string]planItem{}, seen: map[string]string{}, on: map[string]bool{}, empty: map[string]bool{}}
	for _, m := range lost {
		if m.node.IsDir() {
			n.byID[m.node.ID] = m
		}
	}
	return n
}

// was is the folder that the new one at path was before it was moved.
func (n *newOnPool) was(ctx context.Context, path string, e diskEntry) (planItem, bool, error) {
	if len(n.byID) == 0 {
		return planItem{}, false, nil
	}
	at := filepath.Dir(path)
	on, ok := n.on[at]
	if !ok {
		on = n.d.poolAt(path)
		n.on[at] = on
	}
	if !on {
		return planItem{}, false, nil
	}
	id, err := n.find(ctx, path, e)
	m, ok := n.byID[id]
	return m, ok && err == nil, err
}

// find says which folder that is by what is in it: all that was in the one it was, and nothing else. A file is known by its number, its size and its time, a
// folder in it the same way as this one. With less it may be another that only got some of its files. An empty folder is the
// one with its name in the folder around it, and else the one with its time: a program makes many in the same moment.
func (n *newOnPool) find(ctx context.Context, path string, e diskEntry) (string, error) {
	if id, ok := n.seen[path]; ok {
		return id, nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	n.seen[path] = ""
	var p plan
	in, err := n.d.listDisk(path, nil, &p)
	if err != nil || len(p.skipped) > 0 {
		return "", nil // away again, and the next scan looks; or there is something in it that is not listed, which the other may not have had
	}
	if len(in) == 0 {
		n.empty[path] = true
		id, err := n.emptyOne(ctx, e)
		n.seen[path] = id
		return id, err
	}
	was, here := "", map[string]bool{} // the folder they were in, and what of it is here
	var bare []bareFolder              // the empty folders in here
	for _, c := range in {
		var t tracked
		if c.isDir {
			at := filepath.Join(path, c.name)
			id, err := n.find(ctx, at, c)
			if err != nil {
				return "", err
			}
			if n.empty[at] {
				bare = append(bare, bareFolder{at, names.Key(c.name), id})
				continue
			}
			t = n.byID[id].node
		} else if m, ok := n.lost[c.ino]; ok && c.ino != 0 && !m.node.IsDir() && m.node.matches(c) {
			t = m.node
		}
		if t.ParentID == nil || was != "" && was != *t.ParentID {
			return "", nil
		}
		was = *t.ParentID
		here[t.ID] = true
	}
	for _, e := range bare {
		if p := n.byID[e.id].node.ParentID; len(here) == 0 && p != nil { // there is nothing else to go by
			if was != "" && was != *p {
				return "", nil
			}
			was = *p
		}
	}
	if _, ok := n.byID[was]; !ok {
		return "", nil // it is where it was
	}
	known, err := n.d.trackedChildren(ctx, was)
	if err != nil || len(known) != len(in) {
		return "", err
	}
	is := map[string]string{} // which of those that were in it an empty folder in here is
	for _, byName := range []bool{true, false} {
		for _, k := range known {
			if here[k.ID] || !k.IsDir() {
				continue
			}
			i := slices.IndexFunc(bare, func(e bareFolder) bool {
				return is[e.path] == "" && (byName && e.key == names.Key(k.Name) || !byName && e.id == k.ID)
			})
			if i < 0 {
				continue
			}
			below, err := n.d.trackedChildren(ctx, k.ID)
			if err != nil {
				return "", err
			}
			if len(below) == 0 {
				is[bare[i].path], here[k.ID] = k.ID, true
			}
		}
	}
	if len(here) != len(known) {
		return "", nil
	}
	maps.Copy(n.seen, is)
	n.seen[path] = was
	return was, nil
}

// bareFolder is one with nothing in it: where it is, its name as names are compared, and the one that is gone that had its time.
type bareFolder struct{ path, key, id string }

// emptyOne is the empty folder that is gone and had this one's time. Two of the same time say nothing.
func (n *newOnPool) emptyOne(ctx context.Context, e diskEntry) (string, error) {
	if n.at == nil {
		n.at = map[int64][]string{}
		for id, m := range n.byID {
			if m.node.mtime.Valid {
				n.at[m.node.mtime.Int64] = append(n.at[m.node.mtime.Int64], id)
			}
		}
	}
	found := ""
	for _, id := range n.at[e.mtime] {
		known, err := n.d.trackedChildren(ctx, id)
		if err != nil {
			return "", err
		}
		if len(known) > 0 {
			continue
		}
		if found != "" {
			return "", nil
		}
		found = id
	}
	return found, nil
}

// holdsAsKnown says whether what is in the folder at path is what is known to be in t: its files by their number, its folders by their name.
func (d *Drive) holdsAsKnown(ctx context.Context, t tracked, path string) (bool, error) {
	known, err := d.trackedChildren(ctx, t.ID)
	if err != nil {
		return false, err
	}
	in, err := d.listDisk(path, nil, &plan{})
	if err != nil || len(in) != len(known) {
		return false, nil // away again: the next scan looks
	}
	for _, k := range known {
		e, ok := in[names.Key(k.Name)]
		if !ok || e.isDir != k.IsDir() || !e.isDir && !k.matches(e) {
			return false, nil
		}
	}
	return true, nil
}

// lostOnPool is lostFolder for a pool: whether one of the first files in the folder at path is one that root's owner has elsewhere, as far as the list says.
func (d *Drive) lostOnPool(ctx context.Context, root Node, path string) (bool, error) {
	if !d.poolAt(path) {
		return false, nil
	}
	const folders, files = 20, 200
	args, look := []any{root.OwnerID}, []string{path}
	for i := 0; i < len(look) && i < folders && len(args) == 1; i++ {
		in, err := d.listDisk(look[i], nil, &plan{})
		if err != nil {
			continue
		}
		for _, e := range in {
			if e.isDir {
				look = append(look, filepath.Join(look[i], e.name))
			} else if e.ino != 0 && len(args) <= files {
				args = append(args, int64(e.ino))
			}
		}
	}
	if len(args) == 1 {
		return false, nil
	}
	var there bool
	err := d.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM nodes WHERE owner_id = ? AND kind = 'file' AND trashed_at IS NULL
		AND disk_ino IN (?`+strings.Repeat(", ?", len(args)-2)+`))`, args...).Scan(&there)
	return there, err
}
