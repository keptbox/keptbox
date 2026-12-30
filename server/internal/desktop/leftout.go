package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"path"
	"sort"
	"syscall"
)

// A folder of the server's can be left out: kept there, not on this computer. It is known by its node, so it
// stays left out under another name or in another place of the kept folder.
//
// Left out while it is here, it leaves: what is new or changed here goes to the server first, as ever; then a
// file goes from here only once the server has just read the same bytes from its own disk. What the server
// does not have stays, and the folder with it. The base says which of the two it is: as long as it knows
// anything of the folder, it is leaving; then it has left, and nothing at its place is touched, on either
// side. A lost state is therefore the safe one.

// Out is a folder left out: its node, and its path when it was chosen, to show.
type Out struct {
	ID   string `json:"id"`
	Path string `json:"path"` // in the kept folder, "/" between names
}

const (
	errOutTaken = "This folder is not kept on this computer, so what is here under its name is not synced. Give it another name to sync it."
	errOutStays = "This folder has files that are not on the server, such as links or temporary files. It stays here."
)

// LeaveOut sets the folders left out, before the first pass.
func (e *Engine) LeaveOut(folders []Out) {
	e.out = map[string]bool{}
	if e.F.OnDemand {
		return // every name is shown, nothing is downloaded: there is nothing to leave out
	}
	for _, o := range folders {
		if o.ID != "" && o.ID != e.F.RemoteID {
			e.out[o.ID] = true
		}
	}
}

// takeBack forgets what is known of folders no longer left out: what already went from here is no deletion.
// Both sides are put together again as at the first pass, where nothing is ever removed.
func (e *Engine) takeBack() error {
	same := len(e.wasOut) == len(e.out)
	for id := range e.wasOut {
		if e.out[id] {
			continue
		}
		same = false
		for p, b := range e.base {
			if b.NodeID == id {
				e.forget(p)
			}
		}
	}
	if same {
		return nil
	}
	e.wasOut = e.out
	e.remoteCache = nil
	return e.save() // before anything goes from here
}

func (e *Engine) forget(p string) {
	for q := range e.base {
		if under(q, p) {
			delete(e.base, q)
		}
	}
}

// knows says whether the base holds anything of the server's folder id, at p there now.
func (e *Engine) knows(id, p string) bool {
	for q, b := range e.base {
		if b.NodeID == id || under(q, p) {
			return true
		}
	}
	return false
}

// findOut notes where the folders left out are now.
func (e *Engine) findOut(loc map[string]*local, rem map[string]Node) {
	e.leaving, e.left = map[string]bool{}, map[string]bool{}
	if len(e.out) == 0 {
		return
	}
	for p, n := range rem {
		if !e.out[n.ID] || !n.IsDir() {
			continue
		}
		if e.knows(n.ID, p) {
			e.leaving[p] = true
			continue
		}
		e.left[p] = true
		if _, here := loc[p]; here {
			if e.onlyAside(p) {
				e.aside[p] = true
			} else {
				e.skipped[p] = true // the file manager's mark
			}
		}
	}
}

// in says whether p is one of the folders or in one.
func in(p string, folders map[string]bool) bool {
	if len(folders) == 0 {
		return false
	}
	for ; p != "." && p != ""; p = path.Dir(p) {
		if folders[p] {
			return true
		}
	}
	return false
}

// holdsOut says whether a folder left out is in p.
func (e *Engine) holdsOut(p string) bool {
	for _, m := range []map[string]bool{e.leaving, e.left} {
		for q := range m {
			if under(q, p) {
				return true
			}
		}
	}
	return false
}

// leaveAtOnce is how many files go between two saves of the state.
const leaveAtOnce = 100

// leave takes the leaving folders' files from here, those the server has for certain, then the folders that
// are empty.
func (e *Engine) leave(ctx context.Context, rem map[string]Node) error {
	if len(e.leaving) == 0 {
		return nil
	}
	var files, dirs []string
	for p, b := range e.base {
		if !in(p, e.leaving) || in(p, e.left) || e.blind(p) {
			continue
		}
		if b.Dir {
			dirs = append(dirs, p)
		} else if n, there := rem[p]; there && n.ID == b.NodeID && n.Rev == b.Rev {
			files = append(files, p)
		}
	}
	sort.Slice(files, func(i, j int) bool { return depthThenName(files[i], files[j]) })
	for len(files) > 0 {
		some := files[:min(leaveAtOnce, len(files))]
		files = files[len(some):]
		sure := map[string]fs.FileInfo{}
		met := len(e.report.failures)
		beside := e.hire()
		for _, p := range some {
			if !beside.give(ctx, func() {
				fi, err := e.sure(ctx, p, e.base[p])
				if err == nil {
					sure[p] = fi
				} else if ctx.Err() == nil && !errors.Is(err, fs.ErrNotExist) {
					e.problem(p, words(err))
				}
			}) {
				break
			}
		}
		beside.done()
		e.report.inOrder(met)
		if err := ctx.Err(); err != nil {
			return err
		}
		// Forgotten first, on the disk too: gone from here and still known, they would be deleted there.
		was := map[string]Entry{}
		for p := range sure {
			was[p] = e.base[p]
			delete(e.base, p)
		}
		if err := e.save(); err != nil {
			for p, b := range was {
				e.base[p] = b
			}
			return err
		}
		for p, fi := range sure {
			if err := e.takeAway(ctx, p, was[p], fi); err != nil {
				e.base[p] = was[p]
				if ctx.Err() == nil {
					e.problem(p, words(err))
				}
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if err := e.folderHere(); err != nil {
		return err
	}
	sort.Slice(dirs, func(i, j int) bool { return depthThenName(dirs[j], dirs[i]) }) // deepest first
	for _, p := range dirs {
		if e.plain(p) != nil {
			continue // a link or a file in its place: the next pass looks
		}
		err := syscall.Rmdir(e.abs(p))
		if err == nil || errors.Is(err, fs.ErrNotExist) || e.onlyAside(p) {
			delete(e.base, p)
			if e.leaving[p] {
				e.noteOf(LeftHere, p, "", true)
			}
		} else if e.leaving[p] {
			e.problem(p, errOutStays)
		}
	}
	return nil
}

// sure reports the file at p when its bytes are those the base knows and the server has just read the same
// from its disk.
func (e *Engine) sure(ctx context.Context, p string, b Entry) (fs.FileInfo, error) {
	sum := sha256.New()
	fi, err := e.checkBytes(p, p, b, sum)
	if err != nil {
		return nil, err
	}
	n, err := e.getNode(ctx, p, b.NodeID)
	if err != nil {
		return nil, err
	}
	if n.ID != b.NodeID || n.IsDir() || n.Hash() != b.Hash || n.Size != b.Size {
		return nil, errors.New("the server has a different copy. Sync first")
	}
	if n.Size == 0 {
		return fi, nil
	}
	want := hex.EncodeToString(sum.Sum(nil))
	err = e.transfer(p, func() error {
		err := e.R.verifyCopy(ctx, n, want)
		if errors.Is(err, errUnverified) {
			return e.R.readsAs(ctx, n, want) // too many of that size for the server to look through
		}
		return err
	})
	return fi, err
}
