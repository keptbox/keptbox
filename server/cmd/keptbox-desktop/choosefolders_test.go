package main

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// rowsOf are the list's rows on the screen, by the folder's name.
func rowsOf(l *widget.List) map[string]*tapRow {
	all := map[string]*tapRow{}
	for _, o := range test.LaidOutObjects(l) {
		if r, ok := o.(*tapRow); ok && r.Visible() {
			all[r.in.(*fyne.Container).Objects[1].(*line).Text] = r
		}
	}
	return all
}

func TestChoosingFoldersInTheWindow(t *testing.T) {
	test.NewApp()
	defer test.NewApp()
	in := map[string][]named{"": {{"a", "A"}, {"b", "B"}}, "a": {{"x", "X"}, {"y", "Y"}}}
	k := newTree(map[string]string{"y": "A/Y"})
	asked := 0
	l, again := foldersList(k, func(b *branch, got func([]named)) { asked++; got(in[b.id]) })
	w := test.NewWindow(l)
	defer w.Close()
	w.Resize(fyne.NewSize(500, 500))
	k.fill(k.root, in[""])
	part := func(name string, i int) fyne.CanvasObject {
		t.Helper()
		r := rowsOf(l)[name]
		if r == nil {
			t.Fatalf("no row %s in %v", name, rowsOf(l))
		}
		return r.in.(*fyne.Container).Objects[0].(*fyne.Container).Objects[i]
	}
	state := func(name string) state3 {
		return part(name, 2).(*fyne.Container).Objects[1].(*tick).State
	}
	again()
	if state("A") != partly || state("B") != on {
		t.Fatalf("%v %v", state("A"), state("B"))
	}
	part("A", 1).(*fyne.Container).Objects[0].(*btn).Tapped(nil) // open it
	if len(rowsOf(l)) != 4 || state("X") != on || state("Y") != off || asked != 1 {
		t.Fatalf("%v, asked %d", rowsOf(l), asked)
	}
	rowsOf(l)["X"].Tapped(nil)
	part("B", 2).(*fyne.Container).Objects[1].(*tick).TypedRune(' ')
	if state("X") != off || state("B") != off || k.paths() != "A/X A/Y B" {
		t.Fatal(k.paths())
	}
	part("A", 1).(*fyne.Container).Objects[0].(*btn).Tapped(nil) // closed, and opened again without asking
	if len(rowsOf(l)) != 2 {
		t.Fatalf("%v", rowsOf(l))
	}
	part("A", 1).(*fyne.Container).Objects[0].(*btn).Tapped(nil)
	if len(rowsOf(l)) != 4 || asked != 1 {
		t.Fatalf("%v, asked %d", rowsOf(l), asked)
	}
}
