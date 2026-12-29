package desktop

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

var errSettings = errors.New("choose a folder outside the KeptBox settings")

// Called with work held. A mount can call back into the client, so never
// wait for it while holding the settings lock.
func (c *Client) startFolder(p Pair, r *Remote) (*Engine, error) {
	c.mu.Lock()
	e, device, out, what := c.engines[p.RemoteID], c.s.Device, c.s.LeftOut[p.RemoteID], c.s.Files[p.RemoteID]
	c.mu.Unlock()
	if e != nil {
		if p.Sealed() {
			e.F.Vault = c.vaultKey()
		}
		return e, nil
	}
	f := Folder{Local: p.Local, RemoteID: p.RemoteID, State: c.statePath(p.RemoteID), Device: device, OnDemand: p.OnDemand}
	if p.Sealed() {
		f.OnDemand, f.Sealed, f.Place, f.Vault = false, true, p.RemotePath, c.vaultKey()
		p.OnDemand = false
	}
	e, err := NewEngine(f, r)
	if err != nil {
		return nil, err
	}
	if p.Way == "" && e.oneWay && !p.OnDemand {
		// An older version wrote the settings since, without what it does not know. The state still says it.
		p.Way = Up
		c.mu.Lock()
		for i := range c.s.Folders {
			if c.s.Folders[i].RemoteID == p.RemoteID {
				c.s.Folders[i].Way = Up
			}
		}
		err := c.save()
		c.mu.Unlock()
		if err != nil {
			return nil, err
		}
	}
	e.F.UpOnly = p.Way == Up && !p.OnDemand && !p.Sealed()
	e.renewed = c.renewVaultKey
	e.LeaveOut(out)
	e.Choose(what)
	c.watch(e)
	if p.OnDemand {
		if err := c.recoverView(p.Local); err != nil {
			return nil, err
		}
		settings, err := canonical(filepath.Dir(f.State))
		root, rootErr := filepath.EvalSymlinks(p.Local)
		if err != nil || rootErr != nil || root != p.Local || within(settings, root) {
			return nil, errSettings
		}
		e.workContext = c.workContext
		e.result = func(path, action string, err error) { c.demandResult(p, path, action, err) }
		if err := c.mountView(e); err != nil {
			return nil, err
		}
	}
	c.mu.Lock()
	c.engines[p.RemoteID] = e
	c.mu.Unlock()
	return e, nil
}

func (c *Client) stopFolder(id string) error {
	c.mu.Lock()
	e := c.engines[id]
	c.mu.Unlock()
	if e != nil && e.unmount != nil {
		if err := e.unmount(); err != nil {
			return fmt.Errorf("close files in this folder and try again: %w", err)
		}
	}
	c.mu.Lock()
	delete(c.engines, id)
	c.mu.Unlock()
	return nil
}

func (c *Client) stopFolders() error {
	var errs []error
	for _, p := range c.Settings().Folders {
		if err := c.stopFolder(p.RemoteID); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// SetOnDemand keeps the same base in both modes. In full mode the next
// pass brings online files back, even if that takes several tries.
func (c *Client) SetOnDemand(id string, on bool) error {
	c.lockWindow(true)
	defer c.work.Unlock()
	for i, p := range c.Settings().Folders {
		if p.RemoteID != id {
			continue
		}
		if p.OnDemand == on {
			return nil
		}
		if p.Sealed() {
			return errVaultOther
		}
		if on && within(c.path, p.Local) {
			return errSettings
		}
		var kept []Out // by themselves, in it
		if !on {
			full := p
			full.OnDemand, full.Way = false, Both
			var err error
			if kept, err = c.keptIn(full, true); err != nil { // of what was shown nothing is only here
				return err
			}
		}
		if err := c.stopFolder(id); err != nil {
			return err
		}
		c.mu.Lock()
		c.s.Folders[i].OnDemand = on
		if on {
			c.s.Folders[i].Way = Both
		}
		out, what := c.s.LeftOut[id], c.s.Files[id]
		if on { // all of it is shown now, and none of it downloaded
			c.setOut(id, nil)
			c.setFiles(id, Choice{})
		} else {
			c.setOut(id, kept)
		}
		err := c.save()
		if err != nil {
			c.s.Folders[i] = p
			c.setOut(id, out)
			c.setFiles(id, what)
		}
		c.mu.Unlock()
		c.set(func(s *Status) {
			if err == nil {
				s.forgetFailures(id)
			}
			s.State = c.stateNow()
		})
		c.marksChanged(p.Local)
		c.SyncNow()
		return err
	}
	return ErrNoFolder
}

// setOut keeps the list; the caller holds c.mu and saves.
func (c *Client) setOut(id string, out []Out) {
	all := maps.Clone(c.s.LeftOut)
	if all == nil {
		all = map[string][]Out{}
	}
	if delete(all, id); len(out) > 0 {
		all[id] = slices.Clone(out)
	}
	c.s.LeftOut = all
}

var errOutOnDemand = errors.New("This folder has files on demand. All of it is shown, and nothing takes space until it is opened.")

// SetLeftOut says which folders in a kept folder are not kept on this computer. Those newly in the list
// leave: their files go from here once the server has them for certain. Those no longer in it come back.
func (c *Client) SetLeftOut(id string, out []Out) error {
	c.lockWindow(false)
	defer c.work.Unlock()
	c.mu.Lock()
	i := slices.IndexFunc(c.s.Folders, func(p Pair) bool { return p.RemoteID == id })
	if i < 0 {
		c.mu.Unlock()
		return ErrNoFolder
	}
	if c.s.Folders[i].OnDemand {
		c.mu.Unlock()
		return errOutOnDemand
	}
	p := c.s.Folders[i]
	c.mu.Unlock()
	if p.Sealed() {
		return errVaultOther
	}
	if p.Way != Up {
		if err := c.staysOut(p, out); err != nil {
			return err
		}
	}
	c.mu.Lock()
	was := c.s.LeftOut[id]
	c.setOut(id, out)
	err := c.save()
	if err != nil {
		c.setOut(id, was)
	} else {
		delete(c.engines, id) // it has no mount; it starts anew with the list
	}
	c.mu.Unlock()
	c.SyncNow()
	return err
}

// setFiles keeps the choice, none when it is all of them; the caller holds c.mu and saves.
func (c *Client) setFiles(id string, what Choice) {
	all := maps.Clone(c.s.Files)
	if all == nil {
		all = map[string]Choice{}
	}
	if delete(all, id); !what.Clean().All() {
		all[id] = what.Clean()
	}
	c.s.Files = all
}

// SetChoice says which files of a kept folder are synced from now on. It removes nothing: what is no longer synced stays on both sides,
// and what is synced again is put together as at the first pass.
func (c *Client) SetChoice(id string, what Choice) error {
	c.lockWindow(false)
	defer c.work.Unlock()
	c.mu.Lock()
	i := slices.IndexFunc(c.s.Folders, func(p Pair) bool { return p.RemoteID == id })
	if i < 0 {
		c.mu.Unlock()
		return ErrNoFolder
	}
	if c.s.Folders[i].OnDemand {
		c.mu.Unlock()
		return errOutOnDemand
	}
	local, was := c.s.Folders[i].Local, c.s.Files[id]
	c.setFiles(id, what)
	err := c.save()
	if err != nil {
		c.setFiles(id, was)
	} else {
		delete(c.engines, id) // it has no mount; it starts anew with the choice
	}
	c.mu.Unlock()
	if err == nil {
		c.set(func(s *Status) { s.forgetFailures(id) }) // some may be about files that are left aside now; the rest is said again
	}
	c.marksChanged(local)
	c.SyncNow()
	return err
}

// SetWay says whether a kept folder goes both ways or is only backed up. It removes nothing: from a backup to both ways, the two sides are
// put together as at the first pass.
func (c *Client) SetWay(id, way string) error {
	c.lockWindow(false)
	defer c.work.Unlock()
	c.mu.Lock()
	i := slices.IndexFunc(c.s.Folders, func(p Pair) bool { return p.RemoteID == id })
	if i < 0 {
		c.mu.Unlock()
		return ErrNoFolder
	}
	if c.s.Folders[i].OnDemand && way == Up {
		c.mu.Unlock()
		return errOutOnDemand
	}
	if c.s.Folders[i].Sealed() || way == InVault {
		c.mu.Unlock()
		return errVaultOther
	}
	was, out := c.s.Folders[i], c.s.LeftOut[id]
	var kept []Out // by themselves, in it
	if was.Way == Up && way != Up {
		c.mu.Unlock()
		now := was
		now.Way = way
		var err error
		if kept, err = c.keptIn(now, false); err != nil {
			return err
		}
		c.mu.Lock()
	}
	c.s.Folders[i].Way = way
	c.setOut(id, kept) // a backup brings no folder, and a file here under the name of one left out is backed up too
	err := c.save()
	if err == nil && (was.Way == Up) != (way == Up) {
		err = parted(c.statePath(id))
	}
	if err != nil {
		c.s.Folders[i] = was
		c.setOut(id, out)
		c.save()
	} else {
		delete(c.engines, id) // it has no mount; it starts anew the other way
	}
	c.mu.Unlock()
	if err == nil {
		c.set(func(s *Status) { s.forgetFailures(id) })
	}
	c.marksChanged(was.Local)
	c.SyncNow()
	return err
}

// parted writes in a folder's state that its two sides are not kept the same any more. From here on nothing in it says that a file is to be
// deleted: not even when it goes both ways again before a pass was made the other way.
func parted(state string) error {
	if _, err := os.Stat(state); errors.Is(err, fs.ErrNotExist) {
		return nil // no pass was made yet
	}
	e, err := NewEngine(Folder{State: state}, nil)
	if err != nil {
		return err
	}
	e.oneWay, e.review = true, nil
	return e.save()
}

// LeftOutNow is the list with each folder's path as it is on the server now. One that is not in the kept
// folder any more is not in it.
func (c *Client) LeftOutNow(ctx context.Context, id string) ([]Out, error) {
	r := c.Remote()
	if r == nil {
		return nil, errors.New("not signed in")
	}
	var now []Out
	for _, o := range c.Settings().LeftOut[id] {
		p, at := "", o.ID
		for range 256 {
			n, err := r.Get(ctx, at)
			if IsStatus(err, 404) {
				break
			}
			if err != nil {
				return nil, err
			}
			if p = path.Join(n.Name, p); n.ParentID == nil {
				break
			}
			if at = *n.ParentID; at == id {
				now = append(now, Out{ID: o.ID, Path: p})
				break
			}
		}
	}
	return now, nil
}

func (c *Client) demandPath(p string) (*Engine, Pair, string) {
	if !filepath.IsAbs(p) || filepath.Clean(p) != p || strings.ContainsRune(p, 0) {
		return nil, Pair{}, ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, pair := range c.s.Folders {
		if pair.OnDemand && within(p, pair.Local) {
			rel := relOf(pair.Local, p)
			if rel == "" || validPath(rel) {
				return c.engines[pair.RemoteID], pair, rel
			}
		}
	}
	return nil, Pair{}, ""
}

// SetKept handles the same choice in the window and the file manager.
func (c *Client) SetKept(ctx context.Context, p string, keep bool) error {
	ctx, done := c.workContext(ctx)
	defer done()
	c.work.Lock()
	defer c.work.Unlock()
	e, pair, rel := c.demandPath(p)
	if e == nil {
		return errNoDemand
	}
	err := e.availability(ctx, rel, keep)
	c.marksChanged(pair.Local)
	c.set(func(*Status) {})
	return err
}

// Items returns the last listing for the window. No preview opens a file.
func (c *Client) Items(root string) []string {
	e, pair, _ := c.demandPath(root)
	if e == nil || root != pair.Local {
		return nil
	}
	list := []string{""}
	for p := range e.seen.Load().base {
		list = append(list, p)
	}
	sort.Strings(list)
	return list
}

// End requests from the window and the mount as well as the pass before
// waiting for work. The window can start a request without a deadline.
func (c *Client) interruptWork() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cancelWork()
	c.workCtx, c.cancelWork = context.WithCancel(context.Background())
}

func (c *Client) workContext(ctx context.Context) (context.Context, func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	child, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(c.workCtx, cancel)
	return child, func() { stop(); cancel() }
}

// Give a window action the next turn, even if a tick is already queued.
// Only interrupt mount requests when a mount may be going away.
func (c *Client) lockWindow(unmount bool) {
	c.mu.Lock()
	c.waiting++
	if c.cancelPass != nil {
		c.cancelPass()
	}
	c.mu.Unlock()
	if unmount {
		c.interruptWork()
	}
	c.work.Lock()
	c.mu.Lock()
	c.waiting--
	c.mu.Unlock()
}
