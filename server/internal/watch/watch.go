// Package watch tells what changes in a folder and everything below it, without reading the disk to find
// out: the kernel says it (ADR 0096). It also says when it cannot be sure of having seen everything, so that
// whoever relies on it knows when looking for oneself is still needed.
package watch

import (
	"errors"
	"path/filepath"
	"sync/atomic"
)

// ErrUnsupported is returned where folders cannot be watched like this.
var ErrUnsupported = errors.New("folders are not watched on this system")

// What an Event says.
type Kind int

const (
	Changed Kind = iota // something at Path was made, written, renamed or removed
	Walked              // every folder is watched from now on, as far as Whole says
	Lost                // changes came faster than they were read: some are not known
	Gone                // the folder itself is away: unmounted, moved or deleted
)

type Event struct {
	Kind Kind
	Path string // below the root, for Changed
}

// Tree watches one folder. It must be closed.
type Tree struct {
	root   string
	pass   func(path string) bool
	events chan Event
	quit   chan struct{}
	closed atomic.Bool
	holes  atomic.Bool
	walked atomic.Bool
	count  atomic.Int64
	system
}

// Events gives what changed. It must be read all the time, and is closed after Close.
func (t *Tree) Events() <-chan Event { return t.events }

// Whole reports whether every folder is watched, so that no change made on this machine is missed. A folder the
// server may not read does not count: a scan sees nothing in it either.
func (t *Tree) Whole() bool { return t.walked.Load() && !t.holes.Load() }

// Folders is how many are watched.
func (t *Tree) Folders() int { return int(t.count.Load()) }

func (t *Tree) send(e Event) {
	select {
	case t.events <- e:
	case <-t.quit:
	}
}

func (t *Tree) skips(path string) bool { return t.pass != nil && path != t.root && t.pass(path) }

func newTree(root string, pass func(string) bool) *Tree {
	return &Tree{root: filepath.Clean(root), pass: pass, events: make(chan Event, 64), quit: make(chan struct{})}
}
