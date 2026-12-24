package desktop

import (
	"context"
	"errors"
	"os"
	"path"
	"sort"
)

// DeletionReview belongs to one pair. A true value means the file
// disappeared on the server. Keep the exact paths across restarts.
type DeletionReview struct {
	Missing     map[string]bool `json:"missing"`
	Here, There int
}

func (e *Engine) guard(loc map[string]*local, rem map[string]Node, approved bool) error {
	type count struct{ files, here, there int }
	folders := map[string]*count{}
	plan := &DeletionReview{Missing: map[string]bool{}}
	for p, b := range e.base {
		l, here := loc[p]
		r, there := rem[p]
		// Only count files that this pass would remove. An edit wins.
		missingHere := !here && !b.Online && there && r.ID == b.NodeID && r.Rev == b.Rev && !e.blind(p) && !in(p, e.leaving)
		missingThere := !there && (here || b.Online) && !e.blind(p)
		if e.changedSinceScan(p) {
			missingHere, missingThere = false, false
		}
		if missingThere && here && !l.dir {
			hash, err := e.hashOf(p, l)
			missingThere = err == nil && hash == b.Hash && e.open[l.ino] == 0
		}
		if missingThere || missingHere {
			plan.Missing[p] = missingThere
		}
		if b.Dir {
			continue
		}
		for dir := path.Dir(p); ; dir = path.Dir(dir) {
			c := folders[dir]
			if c == nil {
				c = &count{}
				folders[dir] = c
			}
			c.files++
			if missingHere {
				c.here++
			}
			if missingThere {
				c.there++
			}
			if dir == "." {
				break
			}
		}
	}
	ask := false
	for dir, c := range folders {
		if dir == "." {
			plan.Here, plan.There = c.here, c.there
		}
		limit := min(50, c.files/3)
		if e.Guard > 0 {
			limit = e.Guard
		}
		if max(c.here, c.there) > limit {
			ask = true
		}
	}
	if approved && e.review != nil {
		ask = false
		for p, side := range plan.Missing {
			if old, ok := e.review.Missing[p]; !ok || old != side {
				ask = true
				break
			}
		}
	}
	e.review = nil
	if !ask {
		return nil
	}
	e.review = plan
	if err := e.save(); err != nil {
		return err
	}
	return ErrManyGone
}

// Put parents back first. Restoring a folder can restore its children too.
// Forget the old comparison before syncing again. Any collision then keeps
// both files. A failed download can no longer look like a local deletion.
func (e *Engine) putBack(ctx context.Context) error {
	// A second deletion can happen while the question is open.
	e.skipped = map[string]bool{}
	live, err := e.scanRemote(ctx)
	if err != nil {
		return err
	}
	ids := map[string]bool{}
	for _, n := range live {
		ids[n.ID] = true
	}
	var paths []string
	for p := range e.review.Missing {
		if !ids[e.base[p].NodeID] {
			paths = append(paths, p)
		}
	}
	sort.Slice(paths, func(i, j int) bool { return depthThenName(paths[i], paths[j]) })
	for _, p := range paths {
		b := e.base[p]
		if b.NodeID == "" {
			return errors.New("The sync record is missing. Check this folder.")
		}
		if e.changedTree(p) {
			return errors.New("The folder changed. Check it again.")
		}
		err := e.transfer(p, func() error { return e.R.restore(ctx, b.NodeID) })
		if isCode(err, "not_in_trash") {
			continue
		}
		if IsStatus(err, 404) && !b.Online {
			// A purged item can still be sent from a real local copy.
			if fi, statErr := os.Lstat(e.abs(p)); statErr == nil && (fi.IsDir() || fi.Mode().IsRegular()) {
				continue
			}
		}
		if err != nil {
			e.recordFailure(p, words(err), "restore")
		}
	}
	if len(e.report.Problems) > 0 {
		return errors.New("Some files could not be restored. Try again.")
	}
	for p := range e.review.Missing {
		if !e.changedTree(p) {
			delete(e.base, p)
		}
	}
	e.review = nil
	e.remoteCache = nil
	return e.save()
}

// ResolveDeletions applies only to the review the window displayed.
func (c *Client) ResolveDeletions(id string, review *DeletionReview, putBack bool) error {
	c.lockWindow(false)
	defer c.work.Unlock()
	c.mu.Lock()
	e := c.engines[id]
	c.mu.Unlock()
	if e == nil || review == nil {
		return ErrNoFolder
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if review != e.review {
		return errors.New("The list changed. Check it again.")
	}
	e.restoreMany = putBack
	e.AllowManyGone = !putBack
	c.SyncNow()
	return nil
}
