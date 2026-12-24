package main

import (
	"path"
	"strings"
)

// tree is the server's folders in a kept folder, to choose those kept here. A folder left out leaves out all
// in it. Folders are asked for as they are opened.
type tree struct {
	root *branch
	out  map[string]string // the folders left out: node ID to path
}

type branch struct {
	id, name, path string
	up             *branch
	kids           []*branch
	known, open    bool // its folders are known; shown
}

type named struct{ id, name string }

// state3 is a folder's: kept here, kept but for some in it, or left out.
type state3 int

const (
	off state3 = iota
	partly
	on
)

func newTree(out map[string]string) *tree {
	return &tree{root: &branch{open: true}, out: out}
}

func (t *tree) fill(b *branch, kids []named) {
	b.known, b.kids = true, nil
	for _, k := range kids {
		b.kids = append(b.kids, &branch{id: k.id, name: k.name, path: path.Join(b.path, k.name), up: b})
	}
}

// cut is the folder that leaves b out: b, or one it is in; nil when it is kept.
func (t *tree) cut(b *branch) *branch {
	for ; b != nil; b = b.up {
		if _, ok := t.out[b.id]; ok {
			return b
		}
	}
	return nil
}

func (t *tree) state(b *branch) state3 {
	if t.cut(b) != nil {
		return off
	}
	for _, p := range t.out {
		if strings.HasPrefix(p, b.path+"/") {
			return partly
		}
	}
	return on
}

// tap leaves a kept folder out, and keeps any other whole.
func (t *tree) tap(b *branch) {
	was := t.state(b)
	for id, p := range t.out {
		if strings.HasPrefix(p, b.path+"/") {
			delete(t.out, id)
		}
	}
	if was == on {
		t.out[b.id] = b.path
		return
	}
	top := t.cut(b)
	if top == nil {
		return
	}
	// The folder around it comes then; what is beside it on the way there does not.
	delete(t.out, top.id)
	for ; b != top; b = b.up {
		for _, k := range b.up.kids {
			if k != b {
				t.out[k.id] = k.path
			}
		}
	}
}

// rows are the folders shown, each under the one it is in.
func (t *tree) rows() []*branch {
	var all []*branch
	var walk func(b *branch)
	walk = func(b *branch) {
		for _, k := range b.kids {
			if all = append(all, k); k.open {
				walk(k)
			}
		}
	}
	walk(t.root)
	return all
}

func (b *branch) depth() int {
	n := -1
	for ; b.up != nil; b = b.up {
		n++
	}
	return n
}
