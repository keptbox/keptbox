package main

import (
	"context"
	"fmt"
	"image/color"
	"sort"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	fdesktop "fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// tick is a box to tick, that can be ticked in part.
type tick struct {
	widget.BaseWidget
	State   state3
	Round   bool // one of several, of which one is chosen
	tapped  func()
	focused bool
}

func newTick(tapped func()) *tick {
	t := &tick{tapped: tapped}
	t.ExtendBaseWidget(t)
	return t
}

func (t *tick) Tapped(*fyne.PointEvent) { t.tapped() }
func (t *tick) FocusGained()            { t.focused = true; t.Refresh() }
func (t *tick) FocusLost()              { t.focused = false; t.Refresh() }
func (t *tick) TypedRune(r rune) {
	if r == ' ' {
		t.tapped()
	}
}
func (t *tick) TypedKey(*fyne.KeyEvent) {}
func (t *tick) Cursor() fdesktop.Cursor { return fdesktop.PointerCursor }
func (t *tick) CreateRenderer() fyne.WidgetRenderer {
	r := &tickRenderer{t: t, box: canvas.NewRectangle(color.Transparent), sign: canvas.NewImageFromResource(nil)}
	r.box.CornerRadius = 5
	r.Refresh()
	return r
}

type tickRenderer struct {
	t    *tick
	box  *canvas.Rectangle
	sign *canvas.Image
}

func (r *tickRenderer) Destroy()                     {}
func (r *tickRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.box, r.sign} }
func (r *tickRenderer) MinSize() fyne.Size           { return fyne.NewSquareSize(18) }
func (r *tickRenderer) Layout(s fyne.Size) {
	at := fyne.NewPos((s.Width-18)/2, (s.Height-18)/2)
	r.box.Resize(fyne.NewSquareSize(18))
	r.box.Move(at)
	r.sign.Resize(fyne.NewSquareSize(14))
	r.sign.Move(at.AddXY(2, 2))
}
func (r *tickRenderer) Refresh() {
	r.box.FillColor, r.box.StrokeColor, r.box.StrokeWidth = theme.Color(cAccent), theme.Color(cAccent), 1.5
	if r.t.Round {
		r.box.CornerRadius = 9
	}
	name := "check"
	switch r.t.State {
	case partly:
		name = "minus"
	case off:
		r.box.FillColor, r.box.StrokeColor = color.Transparent, theme.Color(cFaint)
	}
	if r.t.focused {
		r.box.StrokeWidth, r.box.StrokeColor = 2, theme.Color(theme.ColorNameFocus)
	}
	r.sign.Hidden = r.t.State == off
	r.sign.Resource = drawn(name, color.White)
	r.sign.Refresh()
	r.Layout(r.t.Size())
	canvas.Refresh(r.t)
}

// folderRow is one folder of the tree.
type folderRow struct {
	row    *tapRow
	indent *canvas.Rectangle
	more   *btn
	tick   *tick
	name   *line
	b      *branch
}

// low gives what is in it a height of its own in the row, less than it has.
type low float32

func (l low) MinSize(in []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(in[0].MinSize().Width, float32(l))
}
func (l low) Layout(in []fyne.CanvasObject, s fyne.Size) {
	h := in[0].MinSize().Height
	in[0].Resize(fyne.NewSize(s.Width, h))
	in[0].Move(fyne.NewPos(0, (s.Height-h)/2))
}

// foldersList draws the tree. ask brings the folders in one on the server, and calls back in the window's turn;
// again shows the tree as it is now.
func foldersList(t *tree, ask func(b *branch, got func([]named))) (list *widget.List, again func()) {
	shown := t.rows()
	again = func() {
		shown = t.rows()
		list.Refresh()
	}
	open := func(b *branch) {
		b.open = !b.open
		if b.open && !b.known {
			ask(b, func(kids []named) { t.fill(b, kids); again() })
		}
		again()
	}
	rows := map[fyne.CanvasObject]*folderRow{}
	list = widget.NewList(func() int { return len(shown) }, func() fyne.CanvasObject {
		r := &folderRow{indent: canvas.NewRectangle(color.Transparent), name: text("", cText, 14, false)}
		tap := func() { t.tap(r.b); again() }
		r.more = button("", "chevron-right", "quiet", func() { open(r.b) })
		r.tick = newTick(tap)
		left := across(8, r.indent, container.New(low(26), r.more), middle(r.tick), middle(filePic("", true, 26)))
		r.row = newRow(sides(10, left, r.name, blank()), tap, nil)
		rows[r.row] = r
		return r.row
	}, func(i widget.ListItemID, o fyne.CanvasObject) {
		if i >= len(shown) {
			return
		}
		r := rows[o]
		r.b = shown[i]
		r.indent.SetMinSize(fyne.NewSize(float32(r.b.depth())*24, 1))
		r.more.Icon = "chevron-right"
		if r.b.open {
			r.more.Icon = "chevron-down"
		}
		if r.b.known && len(r.b.kids) == 0 {
			r.more.Icon = "" // nothing in it to open
		}
		r.more.Refresh()
		if r.tick.State = t.state(r.b); r.tick.State == off {
			r.name.Colour = cMuted
		} else {
			r.name.Colour = cText
		}
		r.tick.Refresh()
		r.name.SetText(r.b.name)
		r.row.Refresh()
	})
	list.HideSeparators = true
	return list, again
}

// chooseFolders shows the folders of the server's folder id and has the person say which are kept here.
func (u *ui) chooseFolders(id string, out []desktop.Out, chosen func([]desktop.Out)) {
	r := u.c.Remote()
	if r == nil {
		return
	}
	list := map[string]string{}
	for _, o := range out {
		list[o.ID] = o.Path
	}
	t := newTree(list)
	wrong := newTrouble("")
	ask := func(b *branch, got func([]named)) {
		at := b.id
		if b == t.root {
			at = id
		}
		go func() {
			kids, err := r.Children(context.Background(), at)
			var folders []named
			for _, n := range kids {
				if n.IsDir() {
					folders = append(folders, named{n.ID, n.Name})
				}
			}
			fyne.Do(func() {
				if err != nil {
					b.open = b == t.root // to be opened again
					wrong.Say(said(err))
				} else {
					wrong.Say("")
				}
				if err == nil {
					got(folders)
				}
			})
		}()
	}
	content, begin, _ := foldersToChoose(t, ask, wrong.box)
	d := dialog.NewCustomConfirm(T("Folders on this computer"), T("Save"), T("Cancel"), content, func(ok bool) {
		if !ok {
			return
		}
		var now []desktop.Out
		for id, p := range t.out {
			now = append(now, desktop.Out{ID: id, Path: p})
		}
		sort.Slice(now, func(i, j int) bool { return now[i].Path < now[j].Path })
		chosen(now)
	}, u.w)
	d.Resize(fyne.NewSize(520, 540))
	begin()
	d.Show()
}

// foldersToChoose is what the question holds; begin asks for the first folders, again shows
// the tree as it is now.
func foldersToChoose(t *tree, ask func(*branch, func([]named)), wrong fyne.CanvasObject) (content fyne.CanvasObject, begin, again func()) {
	list, again := foldersList(t, ask)
	none := container.NewCenter(whole(T("Loading…"), cMuted, 14, false))
	begin = func() {
		ask(t.root, func(kids []named) {
			t.fill(t.root, kids)
			none.Hidden = len(kids) > 0
			if len(kids) == 0 {
				none.Objects = []fyne.CanvasObject{whole(T("There are no folders in it."), cMuted, 14, false)}
			}
			none.Refresh()
			again()
		})
	}
	about := words(T("Folders you untick stay on the server. Their files go from this computer once the server is sure to have them."), cMuted, 13)
	return container.NewBorder(pad(0, 10, 0, 0, about), wrong, nil, nil, container.NewStack(list, none)), begin, again
}

// comeHere is leftOutSays before the folder is kept: what will happen, not what is.
func comeHere(out []desktop.Out) string {
	if len(out) == 0 {
		return T("All of them come to this computer")
	}
	return leftOutSays(out)
}

// leftOutSays is what a kept folder's card says of the folders chosen in it.
func leftOutSays(out []desktop.Out) string {
	switch len(out) {
	case 0:
		return T("All folders are on this computer")
	case 1:
		return fmt.Sprintf(T("“%s” is only on the server"), out[0].Path)
	}
	return fmt.Sprintf(T("%d folders are only on the server"), len(out))
}
