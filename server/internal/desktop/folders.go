package desktop

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

var errSettings = errors.New("choose a folder outside the KeptBox settings")

// Called with work held. A mount can call back into the client, so never
// wait for it while holding the settings lock.
func (c *Client) startFolder(p Pair, r *Remote) (*Engine, error) {
	c.mu.Lock()
	e, device := c.engines[p.RemoteID], c.s.Device
	c.mu.Unlock()
	if e != nil {
		return e, nil
	}
	f := Folder{Local: p.Local, RemoteID: p.RemoteID, State: c.statePath(p.RemoteID), Device: device, OnDemand: p.OnDemand}
	e, err := NewEngine(f, r)
	if err != nil {
		return nil, err
	}
	if p.OnDemand {
		if err := c.recoverView(p.Local); err != nil {
			return nil, err
		}
		settings, err := canonical(filepath.Dir(f.State))
		root, rootErr := filepath.EvalSymlinks(p.Local)
		if err != nil || rootErr != nil || root != p.Local || within(settings, root) {
			return nil, errSettings
		}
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
	c.work.Lock()
	defer c.work.Unlock()
	for i, p := range c.Settings().Folders {
		if p.RemoteID != id {
			continue
		}
		if p.OnDemand == on {
			return nil
		}
		if on && within(c.path, p.Local) {
			return errSettings
		}
		if err := c.stopFolder(id); err != nil {
			return err
		}
		c.mu.Lock()
		c.s.Folders[i].OnDemand = on
		err := c.save()
		if err != nil {
			c.s.Folders[i] = p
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
