package main

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// grown is a tree with A (A/one, A/two, A/two/deep), B, all of it opened.
func grown(out ...string) (*tree, map[string]*branch) {
	list := map[string]string{}
	for _, p := range out {
		list["id "+p] = p
	}
	t := newTree(list)
	all := map[string]*branch{}
	add := func(b *branch, names ...string) {
		var kids []named
		for _, n := range names {
			p := strings.TrimPrefix(b.path+"/"+n, "/")
			kids = append(kids, named{"id " + p, n})
		}
		t.fill(b, kids)
		for _, k := range b.kids {
			all[k.path] = k
		}
	}
	add(t.root, "A", "B")
	add(all["A"], "one", "two")
	add(all["A/two"], "deep")
	return t, all
}

func (t *tree) paths() string { return strings.Join(slices.Sorted(maps.Values(t.out)), " ") }

func TestChoosingFoldersInTheTree(t *testing.T) {
	k, b := grown()
	is := func(want ...state3) {
		t.Helper()
		for i, p := range []string{"A", "A/one", "A/two", "A/two/deep", "B"} {
			if got := k.state(b[p]); got != want[i] {
				t.Fatalf("%s is %v, not %v (left out: %s)", p, got, want[i], k.paths())
			}
		}
	}
	is(on, on, on, on, on)
	k.tap(b["A/two/deep"])
	is(partly, on, partly, off, on)
	k.tap(b["A/two"]) // in part: all of it
	is(on, on, on, on, on)
	k.tap(b["A/two/deep"])
	k.tap(b["A/one"])
	k.tap(b["A"]) // in part again
	is(on, on, on, on, on)
	k.tap(b["A/one"])
	k.tap(b["A"])
	k.tap(b["A"])
	is(off, off, off, off, on)
	if k.paths() != "A" {
		t.Fatalf("%s", k.paths()) // the folder, not each in it
	}
	// One in a folder left out: the folder comes, and what is beside it stays out.
	k.tap(b["A/two/deep"])
	is(partly, off, on, on, on)
	if k.paths() != "A/one" {
		t.Fatalf("%s", k.paths())
	}
	k.tap(b["A/one"])
	is(on, on, on, on, on)
}

// What was left out before is shown so, before it is opened too.
func TestTheTreeShowsWhatWasLeftOut(t *testing.T) {
	k, b := grown("A/two/deep/er", "B")
	for p, want := range map[string]state3{"A": partly, "A/one": on, "A/two": partly, "A/two/deep": partly, "B": off} {
		if got := k.state(b[p]); got != want {
			t.Errorf("%s is %v, not %v", p, got, want)
		}
	}
}
