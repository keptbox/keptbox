package main

import (
	"fmt"
	"image/color"
	"path"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	fdesktop "fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The window's own parts, beside Fyne's: text that is cut to its room, buttons, the switch, cards, bars.
// Each asks the theme for its colours when it is drawn, so that light and dark change under it.

// ic is one of the strokes as a picture in a colour of the theme.
func ic(name string, colour fyne.ThemeColorName) fyne.Resource {
	return drawn(name, theme.Color(colour))
}

var drawings sync.Map // name and colour -> the resource, one of each

func drawn(name string, c color.Color) fyne.Resource {
	r, g, b, _ := c.RGBA()
	key := fmt.Sprintf("%s-%02x%02x%02x.svg", name, r>>8, g>>8, b>>8)
	if had, ok := drawings.Load(key); ok {
		return had.(fyne.Resource)
	}
	res := fyne.NewStaticResource(key, []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="#%02x%02x%02x" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">%s</svg>`,
		r>>8, g>>8, b>>8, strokes[name])))
	drawings.Store(key, res)
	return res
}

// line is one line of text in a colour of the theme. It is cut with "…" to its room; a whole one takes
// the room it needs.
type line struct {
	widget.BaseWidget
	Text   string
	Colour fyne.ThemeColorName
	Pt     float32
	Bold   bool
	Whole  bool
	Align  fyne.TextAlign
}

func text(s string, colour fyne.ThemeColorName, size float32, bold bool) *line {
	l := &line{Text: s, Colour: colour, Pt: size, Bold: bold}
	l.ExtendBaseWidget(l)
	return l
}

func whole(s string, colour fyne.ThemeColorName, size float32, bold bool) *line {
	l := text(s, colour, size, bold)
	l.Whole = true
	return l
}

func (l *line) SetText(s string) {
	if l.Text != s {
		l.Text = s
		l.Refresh()
	}
}

func (l *line) CreateRenderer() fyne.WidgetRenderer {
	r := &lineRenderer{l: l, t: canvas.NewText("", color.Black)}
	r.Refresh()
	return r
}

type lineRenderer struct {
	l *line
	t *canvas.Text
}

func (r *lineRenderer) style() fyne.TextStyle { return fyne.TextStyle{Bold: r.l.Bold} }
func (r *lineRenderer) Destroy()              {}
func (r *lineRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.t}
}

func (r *lineRenderer) MinSize() fyne.Size {
	s := fyne.MeasureText(orSpace(r.l.Text), r.l.Pt, r.style())
	if !r.l.Whole {
		s.Width = min(s.Width, 24)
	}
	return s
}

func orSpace(s string) string {
	if s == "" {
		return " "
	}
	return s
}

func (r *lineRenderer) Layout(s fyne.Size) {
	r.t.Text = fit(r.l.Text, s.Width, r.l.Pt, r.style())
	r.t.Resize(s)
}

func (r *lineRenderer) Refresh() {
	r.t.Color, r.t.TextSize, r.t.TextStyle, r.t.Alignment = theme.Color(r.l.Colour), r.l.Pt, r.style(), r.l.Align
	r.Layout(r.l.Size())
	r.t.Refresh()
}

// fit cuts s with "…" to the room there is.
func fit(s string, room, size float32, style fyne.TextStyle) string {
	wide := func(s string) bool { return fyne.MeasureText(s, size, style).Width > room+0.5 }
	if room <= 0 || !wide(s) {
		return s
	}
	rs := []rune(s)
	lo, hi := 0, len(rs)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if wide(string(rs[:mid]) + "…") {
			hi = mid - 1
		} else {
			lo = mid
		}
	}
	return strings.TrimRight(string(rs[:lo]), " ") + "…"
}

// para is text over as many lines as it needs. Its height follows from its width: known once it is laid out.
type para struct {
	widget.BaseWidget
	Text   string
	Colour fyne.ThemeColorName
	Pt     float32
	Center bool
	width  float32
}

func words(s string, colour fyne.ThemeColorName, size float32) *para {
	p := &para{Text: s, Colour: colour, Pt: size, width: 420}
	p.ExtendBaseWidget(p)
	return p
}

func (p *para) SetText(s string) {
	if p.Text != s {
		p.Text = s
		p.Refresh()
	}
}

func (p *para) CreateRenderer() fyne.WidgetRenderer {
	r := &paraRenderer{p: p}
	r.lay()
	return r
}

type paraRenderer struct {
	p     *para
	lines []fyne.CanvasObject
}

func (r *paraRenderer) Destroy()                     {}
func (r *paraRenderer) Objects() []fyne.CanvasObject { return r.lines }
func (r *paraRenderer) step() float32 {
	return fyne.MeasureText("Ag", r.p.Pt, fyne.TextStyle{}).Height + 2
}

func (r *paraRenderer) MinSize() fyne.Size {
	return fyne.NewSize(40, float32(len(r.lines))*r.step())
}

func (r *paraRenderer) Layout(s fyne.Size) {
	if s.Width > 0 && s.Width != r.p.width {
		r.p.width = s.Width
		r.lay()
	}
	for i, o := range r.lines {
		o.Resize(fyne.NewSize(s.Width, r.step()))
		o.Move(fyne.NewPos(0, float32(i)*r.step()))
	}
}

func (r *paraRenderer) Refresh() {
	r.lay()
	r.Layout(r.p.Size())
	canvas.Refresh(r.p)
}

func (r *paraRenderer) lay() {
	r.lines = nil
	for _, s := range wrap(r.p.Text, r.p.width, r.p.Pt) {
		t := canvas.NewText(s, theme.Color(r.p.Colour))
		t.TextSize = r.p.Pt
		if r.p.Center {
			t.Alignment = fyne.TextAlignCenter
		}
		r.lines = append(r.lines, t)
	}
}

// wrap breaks text at spaces to a width; a word wider than it (a path) is broken where it must be.
func wrap(s string, width, size float32) []string {
	wide := func(s string) bool { return fyne.MeasureText(s, size, fyne.TextStyle{}).Width > width }
	var out []string
	for _, part := range strings.Split(s, "\n") {
		now := ""
		for _, w := range strings.Fields(part) {
			with := w
			if now != "" {
				with = now + " " + w
			}
			if !wide(with) {
				now = with
				continue
			}
			if now != "" {
				out = append(out, now)
			}
			for wide(w) {
				rs, n := []rune(w), 1
				for n < len(rs) && !wide(string(rs[:n+1])) {
					n++
				}
				if n == len(rs) {
					break
				}
				out = append(out, string(rs[:n]))
				w = string(rs[n:])
			}
			now = w
		}
		out = append(out, now)
	}
	return out
}

// box is a rounded ground in colours of the theme, with or without an edge.
type box struct {
	widget.BaseWidget
	Fill, Edge fyne.ThemeColorName
	Radius     float32
}

func ground(fill, edge fyne.ThemeColorName, radius float32) *box {
	b := &box{Fill: fill, Edge: edge, Radius: radius}
	b.ExtendBaseWidget(b)
	return b
}

func (b *box) CreateRenderer() fyne.WidgetRenderer {
	r := &boxRenderer{b: b, r: canvas.NewRectangle(color.Transparent)}
	r.Refresh()
	return r
}

type boxRenderer struct {
	b *box
	r *canvas.Rectangle
}

func (r *boxRenderer) Destroy()                     {}
func (r *boxRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.r} }
func (r *boxRenderer) MinSize() fyne.Size           { return fyne.Size{} }
func (r *boxRenderer) Layout(s fyne.Size)           { r.r.Resize(s) }
func (r *boxRenderer) Refresh() {
	r.r.FillColor, r.r.CornerRadius = theme.Color(r.b.Fill), r.b.Radius
	r.r.StrokeWidth = 0
	if r.b.Edge != "" {
		r.r.StrokeColor, r.r.StrokeWidth = theme.Color(r.b.Edge), 1
	}
	r.r.Refresh()
}

// pic is a stroke in a colour of the theme, square.
type pic struct {
	widget.BaseWidget
	Name   string
	Colour fyne.ThemeColorName
	side   float32
}

func icon_(name string, colour fyne.ThemeColorName, side float32) *pic {
	p := &pic{Name: name, Colour: colour, side: side}
	p.ExtendBaseWidget(p)
	return p
}

func (p *pic) CreateRenderer() fyne.WidgetRenderer {
	img := canvas.NewImageFromResource(ic(p.Name, p.Colour))
	img.FillMode = canvas.ImageFillContain
	return &picRenderer{p, img}
}

type picRenderer struct {
	p   *pic
	img *canvas.Image
}

func (r *picRenderer) Destroy()                     {}
func (r *picRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.img} }
func (r *picRenderer) MinSize() fyne.Size           { return fyne.NewSquareSize(r.p.side) }
func (r *picRenderer) Layout(s fyne.Size) {
	r.img.Resize(fyne.NewSquareSize(r.p.side))
	r.img.Move(fyne.NewPos((s.Width-r.p.side)/2, (s.Height-r.p.side)/2))
}
func (r *picRenderer) Refresh() {
	r.img.Resource = ic(r.p.Name, r.p.Colour)
	r.img.Refresh()
}

// btn is a button: "main" (the accent), "plain" (an edge), "quiet" (nothing until the pointer is on it) or
// "danger". It is reached with Tab, and pressed with Space or Enter.
type btn struct {
	widget.DisableableWidget
	Text, Icon     string
	Kind           string
	OnTapped       func()
	hover, focused bool
}

func button(label, icon, kind string, tapped func()) *btn {
	b := &btn{Text: label, Icon: icon, Kind: kind, OnTapped: tapped}
	b.ExtendBaseWidget(b)
	return b
}

func (b *btn) SetText(s string) {
	if b.Text != s {
		b.Text = s
		b.Refresh()
	}
}

func (b *btn) Tapped(*fyne.PointEvent) {
	if !b.Disabled() && b.OnTapped != nil {
		b.OnTapped()
	}
}
func (b *btn) MouseIn(*fdesktop.MouseEvent)    { b.hover = true; b.Refresh() }
func (b *btn) MouseMoved(*fdesktop.MouseEvent) {}
func (b *btn) MouseOut()                       { b.hover = false; b.Refresh() }
func (b *btn) FocusGained()                    { b.focused = true; b.Refresh() }
func (b *btn) FocusLost()                      { b.focused = false; b.Refresh() }
func (b *btn) TypedRune(r rune) {
	if r == ' ' {
		b.Tapped(nil)
	}
}
func (b *btn) TypedKey(e *fyne.KeyEvent) {
	if e.Name == fyne.KeyReturn || e.Name == fyne.KeyEnter {
		b.Tapped(nil)
	}
}
func (b *btn) Cursor() fdesktop.Cursor {
	if b.Disabled() {
		return fdesktop.DefaultCursor
	}
	return fdesktop.PointerCursor
}

func (b *btn) CreateRenderer() fyne.WidgetRenderer {
	r := &btnRenderer{b: b, r: canvas.NewRectangle(color.Transparent), ring: canvas.NewRectangle(color.Transparent), t: canvas.NewText("", color.Black), img: canvas.NewImageFromResource(nil)}
	r.img.FillMode = canvas.ImageFillContain
	r.t.TextSize, r.t.TextStyle = 13.5, fyne.TextStyle{Bold: true}
	r.Refresh()
	return r
}

type btnRenderer struct {
	b       *btn
	r, ring *canvas.Rectangle
	t       *canvas.Text
	img     *canvas.Image
}

func (r *btnRenderer) Destroy() {}
func (r *btnRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.r, r.ring, r.img, r.t}
}

func (r *btnRenderer) inside() (w, tw float32) {
	if r.b.Text != "" {
		tw = fyne.MeasureText(r.b.Text, r.t.TextSize, r.t.TextStyle).Width
		w = tw
	}
	if r.b.Icon != "" {
		w += 17
		if r.b.Text != "" {
			w += 7
		}
	}
	return w, tw
}

func (r *btnRenderer) MinSize() fyne.Size {
	if r.b.Text == "" {
		return fyne.NewSquareSize(34)
	}
	w, _ := r.inside()
	return fyne.NewSize(w+28, 36)
}

func (r *btnRenderer) Layout(s fyne.Size) {
	r.r.Resize(s)
	r.ring.Resize(s)
	w, tw := r.inside()
	x := (s.Width - w) / 2
	if r.b.Icon != "" {
		r.img.Resize(fyne.NewSquareSize(17))
		r.img.Move(fyne.NewPos(x, (s.Height-17)/2))
		x += 24
	}
	h := fyne.MeasureText("Ag", r.t.TextSize, r.t.TextStyle).Height
	r.t.Resize(fyne.NewSize(tw, h))
	r.t.Move(fyne.NewPos(x, (s.Height-h)/2))
}

func (r *btnRenderer) Refresh() {
	fill, edge, fg := cClear, fyne.ThemeColorName(""), cText
	over := r.b.hover && !r.b.Disabled()
	switch r.b.Kind {
	case "main":
		fill, fg = cAccent, cOnAccent
		if over {
			fill = cAccentOver
		}
	case "chosen":
		fill, fg = cAccentSoft, cAccent
	case "plain", "danger":
		fill, edge = cCard, cStrong
		if r.b.Kind == "danger" {
			fg = cBad
		}
		if over {
			fill = cHover
		}
	default:
		fg = cMuted
		if over {
			fill, fg = cHover, cText
		}
	}
	if r.b.Disabled() {
		fg = cFaint
		if r.b.Kind == "main" {
			fill = cHover
		}
	}
	r.r.FillColor, r.r.CornerRadius, r.r.StrokeWidth = theme.Color(fill), 8, 0
	if edge != "" {
		r.r.StrokeColor, r.r.StrokeWidth = theme.Color(edge), 1
	}
	r.ring.CornerRadius, r.ring.StrokeWidth, r.ring.StrokeColor = 8, 2, theme.Color(theme.ColorNameFocus)
	r.ring.Hidden = !r.b.focused
	r.t.Text, r.t.Color = r.b.Text, theme.Color(fg)
	r.img.Hidden = r.b.Icon == ""
	if r.b.Icon != "" {
		r.img.Resource = ic(r.b.Icon, fg)
		r.img.Refresh()
	}
	r.Layout(r.b.Size())
	canvas.Refresh(r.b)
}

// toggle is a switch, on or off.
type toggle struct {
	widget.DisableableWidget
	On        bool
	OnChanged func(bool)
	focused   bool
}

func newToggle(on bool, changed func(bool)) *toggle {
	t := &toggle{On: on, OnChanged: changed}
	t.ExtendBaseWidget(t)
	return t
}

func (t *toggle) Tapped(*fyne.PointEvent) {
	if t.Disabled() {
		return
	}
	t.On = !t.On
	t.Refresh()
	if t.OnChanged != nil {
		t.OnChanged(t.On)
	}
}
func (t *toggle) FocusGained() { t.focused = true; t.Refresh() }
func (t *toggle) FocusLost()   { t.focused = false; t.Refresh() }
func (t *toggle) TypedRune(r rune) {
	if r == ' ' {
		t.Tapped(nil)
	}
}
func (t *toggle) TypedKey(*fyne.KeyEvent) {}
func (t *toggle) Cursor() fdesktop.Cursor { return fdesktop.PointerCursor }
func (t *toggle) CreateRenderer() fyne.WidgetRenderer {
	r := &toggleRenderer{t: t, track: canvas.NewRectangle(color.Transparent), knob: canvas.NewCircle(color.White)}
	r.Refresh()
	return r
}

type toggleRenderer struct {
	t     *toggle
	track *canvas.Rectangle
	knob  *canvas.Circle
}

func (r *toggleRenderer) Destroy()                     {}
func (r *toggleRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.track, r.knob} }
func (r *toggleRenderer) MinSize() fyne.Size           { return fyne.NewSize(40, 24) }
func (r *toggleRenderer) Layout(s fyne.Size) {
	at := fyne.NewPos((s.Width-40)/2, (s.Height-24)/2)
	r.track.Resize(fyne.NewSize(40, 24))
	r.track.Move(at)
	r.knob.Resize(fyne.NewSquareSize(18))
	x := float32(3)
	if r.t.On {
		x = 19
	}
	r.knob.Move(at.AddXY(x, 3))
}
func (r *toggleRenderer) Refresh() {
	fill := cStrong
	if r.t.On {
		fill = cAccent
	}
	r.track.FillColor, r.track.CornerRadius = theme.Color(fill), 12
	if r.t.Disabled() {
		r.track.FillColor = theme.Color(cHover)
	}
	r.track.StrokeWidth = 0
	if r.t.focused {
		r.track.StrokeWidth, r.track.StrokeColor = 2, theme.Color(theme.ColorNameFocus)
	}
	r.Layout(r.t.Size())
	canvas.Refresh(r.t)
}

// bar is a thin line that fills up, from 0 to 1.
type bar struct {
	widget.BaseWidget
	Value  float64
	Colour fyne.ThemeColorName
	thick  float32
}

func newBar(v float64, colour fyne.ThemeColorName, thick float32) *bar {
	b := &bar{Value: v, Colour: colour, thick: thick}
	b.ExtendBaseWidget(b)
	return b
}

func (b *bar) Set(v float64) {
	if v != b.Value {
		b.Value = v
		b.Refresh()
	}
}

func (b *bar) CreateRenderer() fyne.WidgetRenderer {
	r := &barRenderer{b, canvas.NewRectangle(color.Transparent), canvas.NewRectangle(color.Transparent)}
	r.Refresh()
	return r
}

type barRenderer struct {
	b           *bar
	track, fill *canvas.Rectangle
}

func (r *barRenderer) Destroy()                     {}
func (r *barRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.track, r.fill} }
func (r *barRenderer) MinSize() fyne.Size           { return fyne.NewSize(40, r.b.thick) }
func (r *barRenderer) Layout(s fyne.Size) {
	y, v := (s.Height-r.b.thick)/2, float32(min(max(r.b.Value, 0), 1))
	r.track.Resize(fyne.NewSize(s.Width, r.b.thick))
	r.track.Move(fyne.NewPos(0, y))
	w := s.Width * v
	if v > 0 {
		w = max(w, r.b.thick)
	}
	r.fill.Resize(fyne.NewSize(w, r.b.thick))
	r.fill.Move(fyne.NewPos(0, y))
	r.fill.Hidden = v == 0
}
func (r *barRenderer) Refresh() {
	r.track.FillColor, r.fill.FillColor = theme.Color(cHover), theme.Color(r.b.Colour)
	r.track.CornerRadius, r.fill.CornerRadius = r.b.thick/2, r.b.thick/2
	r.Layout(r.b.Size())
	canvas.Refresh(r.b)
}

// ring shows the state at a glance: a round ground with its sign, and, while files go, a ring that fills
// up round it, or turns when it is not known yet how far it is.
type ring struct {
	widget.BaseWidget
	Icon        string
	Fore, Soft  fyne.ThemeColorName
	Value       float64 // of the ring; below 0 it turns, over 1 there is none
	turn        float32
	anim        *fyne.Animation
	side, thick float32
}

func newRing(side float32) *ring {
	r := &ring{Icon: "check", Fore: cGood, Soft: cGoodSoft, Value: 2, side: side, thick: 5}
	r.ExtendBaseWidget(r)
	return r
}

func (r *ring) Set(icon string, fore, soft fyne.ThemeColorName, v float64) {
	if r.Icon == icon && r.Fore == fore && r.Soft == soft && r.Value == v {
		return
	}
	r.Icon, r.Fore, r.Soft, r.Value = icon, fore, soft, v
	if v < 0 && r.anim == nil {
		r.anim = &fyne.Animation{Duration: 1200 * time.Millisecond, RepeatCount: fyne.AnimationRepeatForever, Curve: fyne.AnimationLinear,
			Tick: func(f float32) { r.turn = 360 * f; r.Refresh() }}
		r.anim.Start()
	} else if v >= 0 && r.anim != nil {
		r.anim.Stop()
		r.anim = nil
	}
	r.Refresh()
}

func (r *ring) CreateRenderer() fyne.WidgetRenderer {
	q := &ringRenderer{r: r, disc: canvas.NewCircle(color.Transparent), track: &canvas.Arc{CutoutRatio: 1}, arc: &canvas.Arc{CutoutRatio: 1}, img: canvas.NewImageFromResource(ic(r.Icon, r.Fore)), t: canvas.NewText("", color.Black)}
	q.img.FillMode = canvas.ImageFillContain
	q.Refresh()
	return q
}

type ringRenderer struct {
	r          *ring
	disc       *canvas.Circle
	track, arc *canvas.Arc
	img        *canvas.Image
	t          *canvas.Text
}

func (q *ringRenderer) Destroy() {}
func (q *ringRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{q.track, q.arc, q.disc, q.img, q.t}
}
func (q *ringRenderer) MinSize() fyne.Size { return fyne.NewSquareSize(q.r.side) }
func (q *ringRenderer) Layout(s fyne.Size) {
	d := q.r.side
	at := fyne.NewPos((s.Width-d)/2, (s.Height-d)/2)
	for _, a := range []*canvas.Arc{q.track, q.arc} {
		a.Resize(fyne.NewSquareSize(d))
		a.Move(at)
	}
	in := float32(0)
	if q.r.Value <= 1 {
		in = q.r.thick + 3
	}
	q.disc.Resize(fyne.NewSquareSize(d - 2*in))
	q.disc.Move(at.AddXY(in, in))
	i := d * 0.42
	q.img.Resize(fyne.NewSquareSize(i))
	q.img.Move(at.AddXY((d-i)/2, (d-i)/2))
	h := fyne.MeasureText("0", q.t.TextSize, q.t.TextStyle).Height
	q.t.Resize(fyne.NewSize(d, h))
	q.t.Move(at.AddXY(0, (d-h)/2))
}
func (q *ringRenderer) Refresh() {
	r := q.r
	q.disc.FillColor = theme.Color(r.Soft)
	q.img.Resource = ic(r.Icon, r.Fore)
	q.img.Refresh()
	q.t.Text, q.t.Color = "", theme.Color(cText)
	if r.Value > 0 && r.Value <= 1 {
		q.t.Text = fmt.Sprintf(T("%d%%"), int(100*r.Value))
	}
	q.t.TextSize, q.t.TextStyle, q.t.Alignment = r.side*0.24, fyne.TextStyle{Bold: true}, fyne.TextAlignCenter
	q.img.Hidden = q.t.Text != ""
	cut := 1 - 2*r.thick/r.side
	q.track.CutoutRatio, q.arc.CutoutRatio = cut, cut
	q.track.FillColor, q.track.StartAngle, q.track.EndAngle = theme.Color(cHover), 0, 360
	q.arc.FillColor, q.arc.CornerRadius = theme.Color(r.Fore), r.thick/2
	q.arc.StartAngle, q.arc.EndAngle = 0, float32(360*min(max(r.Value, 0), 1))
	if r.Value < 0 {
		q.arc.StartAngle, q.arc.EndAngle = r.turn, r.turn+90
	}
	q.track.Hidden = r.Value > 1
	q.arc.Hidden = r.Value > 1 || r.Value == 0
	q.Layout(r.Size())
	canvas.Refresh(r)
}

// sheet is a file's picture: a page in its type's colour with the type's letters, as in the web app and
// the phone's; a folder's is the yellow folder.
type sheet struct {
	widget.BaseWidget
	kind string
	side float32
}

func filePic(name string, dir bool, side float32) *sheet {
	s := &sheet{kind: kindOf(name, dir), side: side}
	s.ExtendBaseWidget(s)
	return s
}

func (s *sheet) Set(name string, dir bool) {
	if k := kindOf(name, dir); k != s.kind {
		s.kind = k
		s.Refresh()
	}
}

func kindOf(name string, dir bool) string {
	if dir {
		return "folder"
	}
	if k, ok := kinds[strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))]; ok {
		return k
	}
	return "other"
}

func sheetPic(kind string) fyne.Resource {
	key := "sheet-" + kind + ".svg"
	if had, ok := drawings.Load(key); ok {
		return had.(fyne.Resource)
	}
	in := `<path fill="#f7be31" d="M2 6a2 2 0 0 1 2-2h5l3 3h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2Z"/><path fill="#fccf5e" d="M2 11a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2Z"/>`
	if b, ok := badges[kind]; ok {
		in = `<path fill="` + b[0] + `" d="M6 2h8l5 5v13a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2Z"/><path fill="#ffffff" fill-opacity="0.45" d="M14 2v4a1 1 0 0 0 1 1h4Z"/>`
		switch b[1] {
		case "▶":
			in += `<path fill="#ffffff" d="M9.5 12 15.5 15.5 9.5 19Z"/>`
		case "♪":
			in += `<ellipse fill="#ffffff" cx="8.9" cy="18" rx="2" ry="1.6"/><ellipse fill="#ffffff" cx="14.4" cy="16.7" rx="2" ry="1.6"/><path fill="#ffffff" d="M9.8 10.5 16.4 9V16.7H15.3V11.7L10.9 12.7V18H9.8Z"/>`
		}
	}
	res := fyne.NewStaticResource(key, []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24">`+in+`</svg>`))
	drawings.Store(key, res)
	return res
}

func (s *sheet) CreateRenderer() fyne.WidgetRenderer {
	r := &sheetRenderer{s: s, img: canvas.NewImageFromResource(sheetPic(s.kind)), t: canvas.NewText("", color.White)}
	r.img.FillMode = canvas.ImageFillContain
	r.t.TextStyle, r.t.Alignment = fyne.TextStyle{Bold: true}, fyne.TextAlignCenter
	r.Refresh()
	return r
}

type sheetRenderer struct {
	s   *sheet
	img *canvas.Image
	t   *canvas.Text
}

func (r *sheetRenderer) Destroy()                     {}
func (r *sheetRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.img, r.t} }
func (r *sheetRenderer) MinSize() fyne.Size           { return fyne.NewSquareSize(r.s.side) }
func (r *sheetRenderer) Layout(s fyne.Size) {
	d := r.s.side
	at := fyne.NewPos((s.Width-d)/2, (s.Height-d)/2)
	r.img.Resize(fyne.NewSquareSize(d))
	r.img.Move(at)
	h := fyne.MeasureText("Ag", r.t.TextSize, r.t.TextStyle).Height
	r.t.Resize(fyne.NewSize(d, h))
	r.t.Move(at.AddXY(-d*0.02, d*0.65-h/2))
}
func (r *sheetRenderer) Refresh() {
	r.img.Resource = sheetPic(r.s.kind)
	r.img.Refresh()
	letters := badges[r.s.kind][1]
	if letters == "▶" || letters == "♪" {
		letters = ""
	}
	r.t.Text = letters
	r.t.TextSize = r.s.side * 0.235
	if len(letters) > 3 {
		r.t.TextSize = r.s.side * 0.19
	}
	r.Layout(r.s.Size())
	canvas.Refresh(r.s)
}

// tapRow is a row that lights up under the pointer, opens with a tap and has its menu on the other button.
type tapRow struct {
	widget.BaseWidget
	in    fyne.CanvasObject
	tap   func()
	menu  func() *fyne.Menu
	hover bool
}

func newRow(in fyne.CanvasObject, tap func(), menu func() *fyne.Menu) *tapRow {
	r := &tapRow{in: in, tap: tap, menu: menu}
	r.ExtendBaseWidget(r)
	return r
}

func (r *tapRow) Tapped(*fyne.PointEvent) {
	if r.tap != nil {
		r.tap()
	}
}
func (r *tapRow) TappedSecondary(e *fyne.PointEvent) {
	if r.menu != nil {
		popMenu(r, r.menu(), e.AbsolutePosition)
	}
}
func (r *tapRow) MouseIn(*fdesktop.MouseEvent)    { r.hover = true; r.Refresh() }
func (r *tapRow) MouseMoved(*fdesktop.MouseEvent) {}
func (r *tapRow) MouseOut()                       { r.hover = false; r.Refresh() }
func (r *tapRow) CreateRenderer() fyne.WidgetRenderer {
	return &rowRenderer{r, ground(cClear, "", 8)}
}

type rowRenderer struct {
	r  *tapRow
	bg *box
}

func (q *rowRenderer) Destroy()                     {}
func (q *rowRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{q.bg, q.r.in} }
func (q *rowRenderer) MinSize() fyne.Size           { return q.r.in.MinSize().AddWidthHeight(20, 14) }
func (q *rowRenderer) Layout(s fyne.Size) {
	q.bg.Resize(s)
	q.r.in.Resize(s.SubtractWidthHeight(20, 14))
	q.r.in.Move(fyne.NewPos(10, 7))
}
func (q *rowRenderer) Refresh() {
	q.bg.Fill = cClear
	if q.r.hover {
		q.bg.Fill = cHover
	}
	q.bg.Refresh()
	q.r.in.Refresh()
}

func popMenu(over fyne.CanvasObject, m *fyne.Menu, at fyne.Position) {
	if c := fyne.CurrentApp().Driver().CanvasForObject(over); c != nil && m != nil {
		widget.ShowPopUpMenuAtPosition(m, c, at)
	}
}

// menuButton opens a menu under itself.
func menuButton(label, icon, kind string, menu func() *fyne.Menu) *btn {
	b := button(label, icon, kind, nil)
	b.OnTapped = func() {
		at := fyne.CurrentApp().Driver().AbsolutePositionForObject(b)
		popMenu(b, menu(), at.AddXY(0, b.Size().Height+4))
	}
	return b
}

// navItem is an entry of the side menu.
type navItem struct {
	widget.BaseWidget
	Text, Icon             string
	Count                  int // what waits for the person there; 0 shows nothing
	Chosen, hover, focused bool
	tapped                 func()
}

func newNav(label, icon string, tapped func()) *navItem {
	n := &navItem{Text: label, Icon: icon, tapped: tapped}
	n.ExtendBaseWidget(n)
	return n
}

func (n *navItem) Tapped(*fyne.PointEvent)         { n.tapped() }
func (n *navItem) MouseIn(*fdesktop.MouseEvent)    { n.hover = true; n.Refresh() }
func (n *navItem) MouseMoved(*fdesktop.MouseEvent) {}
func (n *navItem) MouseOut()                       { n.hover = false; n.Refresh() }
func (n *navItem) FocusGained()                    { n.focused = true; n.Refresh() }
func (n *navItem) FocusLost()                      { n.focused = false; n.Refresh() }
func (n *navItem) Cursor() fdesktop.Cursor         { return fdesktop.PointerCursor }
func (n *navItem) TypedRune(r rune) {
	if r == ' ' {
		n.tapped()
	}
}
func (n *navItem) TypedKey(e *fyne.KeyEvent) {
	if e.Name == fyne.KeyReturn || e.Name == fyne.KeyEnter {
		n.tapped()
	}
}

func (n *navItem) CreateRenderer() fyne.WidgetRenderer {
	r := &navRenderer{n: n, bg: ground(cClear, "", 8), img: icon_(n.Icon, cMuted, 18), t: text(n.Text, cText, 14, false),
		dot: ground(cBad, "", 9), num: whole("", cOnAccent, 11, true)}
	r.num.Align = fyne.TextAlignCenter
	r.Refresh()
	return r
}

type navRenderer struct {
	n       *navItem
	bg, dot *box
	img     *pic
	t, num  *line
}

func (r *navRenderer) Destroy() {}
func (r *navRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bg, r.img, r.t, r.dot, r.num}
}
func (r *navRenderer) MinSize() fyne.Size { return fyne.NewSize(150, 38) }
func (r *navRenderer) Layout(s fyne.Size) {
	r.bg.Resize(s)
	r.img.Resize(fyne.NewSquareSize(18))
	r.img.Move(fyne.NewPos(12, (s.Height-18)/2))
	h := r.t.MinSize().Height
	r.t.Resize(fyne.NewSize(s.Width-42-34, h))
	r.t.Move(fyne.NewPos(42, (s.Height-h)/2))
	w := max(r.num.MinSize().Width+10, 18)
	r.dot.Resize(fyne.NewSize(w, 18))
	r.dot.Move(fyne.NewPos(s.Width-w-10, (s.Height-18)/2))
	nh := r.num.MinSize().Height
	r.num.Resize(fyne.NewSize(w, nh))
	r.num.Move(fyne.NewPos(s.Width-w-10, (s.Height-nh)/2))
}
func (r *navRenderer) Refresh() {
	r.bg.Fill, r.bg.Edge, r.img.Colour, r.t.Colour, r.t.Bold = cClear, "", cMuted, cText, false
	switch {
	case r.n.Chosen:
		r.bg.Fill, r.img.Colour, r.t.Colour, r.t.Bold = cAccentSoft, cAccent, cAccent, true
	case r.n.hover:
		r.bg.Fill = cHover
	}
	if r.n.focused {
		r.bg.Edge = theme.ColorNameFocus
	}
	r.dot.Hidden, r.num.Hidden = r.n.Count == 0, r.n.Count == 0
	r.num.Text = fmt.Sprint(r.n.Count)
	if r.n.Count > 99 {
		r.num.Text = "99+"
	}
	for _, o := range []fyne.CanvasObject{r.bg, r.img, r.t, r.dot, r.num} {
		o.Refresh()
	}
	r.Layout(r.n.Size())
}

// card puts content on a rounded ground with an edge, colour by colour of the theme.
func card(fill, edge fyne.ThemeColorName, pad float32, in fyne.CanvasObject) *fyne.Container {
	return container.NewStack(ground(fill, edge, 12), container.New(layout.NewCustomPaddedLayout(pad, pad, pad, pad), in))
}

func column(gap float32, in ...fyne.CanvasObject) *fyne.Container {
	return container.New(layout.NewCustomPaddedVBoxLayout(gap), in...)
}

func across(gap float32, in ...fyne.CanvasObject) *fyne.Container {
	return container.New(layout.NewCustomPaddedHBoxLayout(gap), in...)
}

func pad(top, bottom, left, right float32, in fyne.CanvasObject) *fyne.Container {
	return container.New(layout.NewCustomPaddedLayout(top, bottom, left, right), in)
}

// middle keeps in at its own height, in the middle of the row.
func middle(in fyne.CanvasObject) *fyne.Container {
	return container.NewVBox(layout.NewSpacer(), in, layout.NewSpacer())
}

// widthOf holds what is in it to a width: exactly, or, with most, up to it and in the middle.
type widthOf struct {
	w    float32
	most bool
}

func (l widthOf) MinSize(in []fyne.CanvasObject) fyne.Size {
	s := in[0].MinSize()
	if !l.most {
		s.Width = l.w
	}
	return s
}

func (l widthOf) Layout(in []fyne.CanvasObject, s fyne.Size) {
	w := min(l.w, s.Width)
	in[0].Resize(fyne.NewSize(w, s.Height))
	in[0].Move(fyne.NewPos((s.Width-w)/2, 0))
}

func wideAs(w float32, in fyne.CanvasObject) *fyne.Container {
	return container.New(widthOf{w: w}, in)
}

func upTo(w float32, in fyne.CanvasObject) *fyne.Container {
	return container.New(widthOf{w: w, most: true}, in)
}

// sides puts a picture at the left, something at the right, and between them what takes the room.
func sides(gap float32, left, mid, right fyne.CanvasObject) *fyne.Container {
	return container.New(sidesLayout{gap}, left, mid, right)
}

type sidesLayout struct{ gap float32 }

func (l sidesLayout) MinSize(in []fyne.CanvasObject) fyne.Size {
	s := in[1].MinSize()
	for _, i := range []int{0, 2} {
		if in[i].Visible() {
			m := in[i].MinSize()
			s.Width += m.Width + l.gap
			s.Height = max(s.Height, m.Height)
		}
	}
	return s
}

func (l sidesLayout) Layout(in []fyne.CanvasObject, s fyne.Size) {
	place := func(o fyne.CanvasObject, x, w float32) {
		h := min(o.MinSize().Height, s.Height)
		o.Resize(fyne.NewSize(w, h))
		o.Move(fyne.NewPos(x, (s.Height-h)/2))
	}
	from, to := float32(0), s.Width
	if in[0].Visible() {
		w := in[0].MinSize().Width
		place(in[0], 0, w)
		from = w + l.gap
	}
	if in[2].Visible() {
		w := in[2].MinSize().Width
		place(in[2], s.Width-w, w)
		to -= w + l.gap
	}
	place(in[1], from, max(to-from, 0))
}
