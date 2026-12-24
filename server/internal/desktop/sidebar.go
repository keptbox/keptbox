package desktop

import (
	"errors"
	"runtime"
	"slices"
	"sync/atomic"
)

// Sidebar is the system's file manager's list of places: the Finder's sidebar, the Explorer's, with "This PC" (ADR 0091). Put adds a folder
// and Take takes one away; neither minds one that is there, or not there, already.
type Sidebar struct {
	Put, Take func(folder string) error
	Again     bool // what an entry says may be another in a new version of the program: they are put again
}

// SetInSidebar keeps whether the kept folders are to be among the file manager's places. KeepSidebar sees to it.
func (c *Client) SetInSidebar(on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.s.InSidebar = on
	return c.save()
}

// KeepSidebar has the file manager's places be the kept folders while the person wants it, and none of them when not. Only what this program
// put there is taken away, and what the person took away is not put back.
func (c *Client) KeepSidebar(b Sidebar) error {
	c.sidebar.Lock()
	defer c.sidebar.Unlock()
	s := c.Settings()
	var want []string
	if s.InSidebar {
		want = c.roots()
	}
	has := slices.Clone(s.Sidebar)
	var failed error
	for _, f := range s.Sidebar {
		if slices.Contains(want, f) {
			continue
		}
		if err := b.Take(f); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		has = slices.DeleteFunc(has, func(h string) bool { return h == f })
	}
	for _, f := range want {
		there := slices.Contains(has, f)
		if there && !b.Again {
			continue
		}
		if err := b.Put(f); err != nil {
			failed = errors.Join(failed, err)
		} else if !there {
			has = append(has, f)
		}
	}
	if slices.Equal(has, s.Sidebar) {
		return failed
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.s.Sidebar = has
	return errors.Join(failed, c.save())
}

// StartByItself calls on, which has the computer start KeptBox, once there is a folder to keep. Once: the person's choice stands after that.
func (c *Client) StartByItself(on func() error) error {
	if s := c.Settings(); s.StartSet || len(s.Folders) == 0 {
		return nil
	}
	if err := on(); err != nil {
		return err
	}
	return c.StartChosen()
}

// StartChosen notes that whether to start with the computer is decided.
func (c *Client) StartChosen() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.s.StartSet = true
	return c.save()
}

// marksWhenAsked: the part of the file manager's that marks the files comes with the program and is always there, so it hears of the folders
// only while the person wants marks. Dolphin's plugins are put in place when they do, and taken away (fileman_linux.go).
var marksWhenAsked atomic.Bool

func init() { marksWhenAsked.Store(runtime.GOOS != "linux") }

// marked are the folders the file manager is told of.
func (c *Client) marked() []string {
	if marksWhenAsked.Load() && !c.Settings().InFileManager {
		return nil
	}
	return c.roots()
}
