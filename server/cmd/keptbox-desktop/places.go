package main

import (
	"context"
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// place is where a folder can be on the server: My files, or a disk attached to it.
type place struct {
	id, name string
	note     string // the room left there, or why it cannot be chosen
	disk     bool
	off      bool // shown, and cannot be chosen
}

// placesOf are the places side by side, as the web and the phone show them. room is what is left in My files, -1 when not known.
func placesOf(root string, room int64, disks []desktop.Disk) []place {
	all := []place{{id: root, name: T("My files")}}
	if room >= 0 {
		all[0].note = fmt.Sprintf(T("%s free"), howBig(room))
	}
	for _, d := range disks {
		p := place{id: d.NodeID, name: d.Name, disk: true, off: !d.Online || !d.Write}
		switch {
		case !d.Online:
			p.note = T("Not connected")
		case !d.Write:
			p.note = T("You can only read it")
		default:
			p.note = fmt.Sprintf(T("%s free"), howBig(d.Room()))
		}
		if d.Owner != "" {
			p.note = fmt.Sprintf(T("From %s"), d.Owner) + "  ·  " + p.note
		}
		all = append(all, p)
	}
	return all
}

// inWindow has work done in the window's turn. Tests take it, as the toolkit's own stand-in does it at once, beside the test.
var inWindow = fyne.Do

// askPlaces asks the server which there are, and calls back in the window's turn.
func (u *ui) askPlaces(got func([]place, error)) {
	r := u.c.Remote()
	go func() {
		all, err := placesOn(r)
		inWindow(func() { got(all, err) })
	}()
}

func placesOn(r *desktop.Remote) ([]place, error) {
	ctx := context.Background()
	root, err := r.Root(ctx)
	if err != nil {
		return nil, err
	}
	disks, err := r.Disks(ctx)
	if err != nil {
		return nil, err
	}
	room := int64(-1)
	if len(disks) > 0 { // shown only beside a disk
		if room, err = r.Room(ctx); err != nil {
			room = -1
		}
	}
	return placesOf(root, room, disks), nil
}

// newFolderIn says where the computer's own folder is made.
func newFolderIn(p place, name string) string {
	if p.disk {
		return fmt.Sprintf(T("A new folder “%s” on “%s”"), name, p.name)
	}
	return fmt.Sprintf(T("A new folder “%s” in My files"), name)
}

// placeRow is a place to choose, with the sign of the one chosen.
type placeRow struct {
	*tapRow
	p    place
	sign *tick
}

// placeRows are the places one under the other; chosen is told when another is picked.
func placeRows(all []place, chosen func(place)) (*fyne.Container, []*placeRow) {
	var rows []*placeRow
	in := column(2)
	for i, p := range all {
		r := &placeRow{p: p}
		pick := func() {
			if p.off || r.sign.State == on {
				return
			}
			for _, o := range rows {
				o.sign.State = off
				o.sign.Refresh()
			}
			r.sign.State = on
			r.sign.Refresh()
			chosen(p)
		}
		r.sign = newTick(pick)
		r.sign.Round = true
		r.sign.State = off
		if i == 0 {
			r.sign.State = on
		}
		pic, name := "folder", cText
		if p.disk {
			pic = "hard-drive"
		}
		var end fyne.CanvasObject = middle(r.sign)
		if p.off {
			name, end = cFaint, blank()
		}
		r.tapRow = newRow(sides(12, middle(icon_(pic, cMuted, 20)), column(2, text(p.name, name, 14, false), text(p.note, cMuted, 12.5, false)), end), pick, nil)
		rows = append(rows, r)
		in.Add(r.tapRow)
	}
	return in, rows
}

// walk is the way to a folder on the server, from the place it is in.
type walk struct {
	from   place
	disks  map[string]bool // the disks' folders: each is a place of its own, and not in the list of My files
	trail  []named
	inside []desktop.Node // the folders in the last of trail
	held   []desktop.Out  // the disks in it, which are not kept with it unless the person says so
}

func newWalk(from place, all []place) *walk {
	k := &walk{from: from, disks: map[string]bool{}, trail: []named{{from.id, from.name}}}
	for _, p := range all {
		k.disks[p.id] = p.disk
	}
	return k
}

func (k *walk) at() named { return k.trail[len(k.trail)-1] }

func (k *walk) path() string {
	names := make([]string, len(k.trail))
	for i, t := range k.trail {
		names[i] = t.name
	}
	return strings.Join(names, " / ")
}

// fill takes what is in the last folder of the trail.
func (k *walk) fill(kids []desktop.Node) {
	k.inside, k.held = nil, nil
	for _, n := range kids {
		switch {
		case !n.IsDir():
		case k.disks[n.ID]:
			k.held = append(k.held, desktop.Out{ID: n.ID, Path: n.Name})
		default:
			k.inside = append(k.inside, n)
		}
	}
}

// serverFolders lets the person walk the folders of a place on the server and pick one, or make one there. without are the folders in it
// that are left on the server.
func (u *ui) serverFolders(w fyne.Window, from place, all []place, picked func(id, path string, without []desktop.Out, folders int)) {
	r := u.c.Remote()
	k := newWalk(from, all)
	wrong := newTrouble("")
	where := text(k.path(), cText, 14, true)
	var choose *widget.Button
	var up *btn
	list := widget.NewList(func() int { return len(k.inside) },
		func() fyne.CanvasObject {
			return pad(4, 4, 6, 6, sides(10, middle(filePic("", true, 26)), text("", cText, 14, false), middle(icon_("chevron-right", cFaint, 16))))
		}, nil)
	list.UpdateItem = func(i widget.ListItemID, o fyne.CanvasObject) {
		o.(*fyne.Container).Objects[0].(*fyne.Container).Objects[1].(*line).SetText(k.inside[i].Name)
	}
	turn := 0
	load := func() { // the folder is shown once what is in it has come: a folder is never chosen unseen
		turn++
		mine, id := turn, k.at().id
		wrong.Say("")
		choose.Disable()
		where.SetText(k.path())
		if len(k.trail) > 1 {
			up.Enable()
		} else {
			up.Disable()
		}
		k.fill(nil)
		list.UnselectAll()
		list.Refresh()
		go func() {
			kids, err := r.Children(context.Background(), id)
			inWindow(func() {
				if mine != turn {
					return
				}
				if err != nil {
					wrong.Say(said(err))
					return
				}
				k.fill(kids)
				choose.Enable()
				list.ScrollToTop()
				list.Refresh()
			})
		}()
	}
	list.OnSelected = func(i widget.ListItemID) {
		k.trail = append(k.trail, named{k.inside[i].ID, k.inside[i].Name})
		load()
	}
	up = button("", "chevron-left", "quiet", func() {
		if len(k.trail) > 1 {
			k.trail = k.trail[:len(k.trail)-1]
			load()
		}
	})
	fresh := button(T("New folder"), "", "plain", func() {
		name := widget.NewEntry()
		in := k.at().id
		dialog.ShowForm(T("New folder"), T("Create"), T("Cancel"), []*widget.FormItem{widget.NewFormItem(T("Name"), name)}, func(ok bool) {
			called := strings.TrimSpace(name.Text)
			if !ok || called == "" {
				return
			}
			go func() {
				n, err := r.Mkdir(context.Background(), in, called)
				inWindow(func() {
					if err != nil {
						wrong.Say(said(err))
						return
					}
					if k.at().id == in {
						k.trail = append(k.trail, named{n.ID, n.Name})
						load()
					}
				})
			}()
		}, w)
		w.Canvas().Focus(name)
	})
	var d *dialog.CustomDialog
	choose = widget.NewButton(T("Choose this folder"), func() {
		d.Hide()
		picked(k.at().id, k.path(), k.held, len(k.inside))
	})
	choose.Importance = widget.HighImportance
	content := container.NewBorder(column(8, sides(6, up, middle(where), fresh), wrong.box), nil, nil, nil, list)
	d = dialog.NewCustomWithoutButtons(T("A folder on your server"), content, w)
	d.SetButtons([]fyne.CanvasObject{widget.NewButtonWithIcon(T("Cancel"), theme.CancelIcon(), func() { d.Hide() }), choose})
	d.Resize(fyne.NewSize(460, 480))
	load()
	d.Show()
}
