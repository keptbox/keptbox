package desktop

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// Transfer is a file on its way.
type Transfer struct {
	Local, Path string // the kept folder here, and the file in it
	Up          bool   // to the server
	Done, Size  int64
}

// Work is what a pass found to do, and how much of it is done: files to send or bring, and their bytes.
type Work struct {
	Files, FilesDone int
	Bytes, BytesDone int64
}

// TimeLeft is about how long the pass still needs, 0 when that cannot be told.
func (s Status) TimeLeft() time.Duration {
	left := s.Work.Bytes - s.Work.BytesDone
	if s.Speed <= 0 || left <= 0 {
		return 0
	}
	return time.Duration(float64(left) / s.Speed * float64(time.Second))
}

// going is what is on its way now, counted as the bytes go and told a few times a second: a listener a
// piece would be too many.
type going struct {
	mu      sync.Mutex
	files   map[*Transfer]bool
	order   []*Transfer
	settled Work // of the pass, without the files on their way
	moved   int64
	ticks   []tick // the last few seconds, for the speed
	told    bool   // something was told that is to be taken back at the end
}

type tick struct {
	at    time.Time
	moved int64
}

// speedOver is how far back the speed looks: shorter, and it jumps with each file.
const speedOver = 5 * time.Second

func (g *going) begin(t Transfer) *Transfer {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.files == nil {
		g.files = map[*Transfer]bool{}
	}
	f := &t
	g.files[f] = true
	g.order = append(g.order, f)
	return f
}

// at hears that f has come to done bytes. What an upload goes on from was not moved now.
func (g *going) at(f *Transfer, done int64, moved int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.files[f] {
		f.Done = min(done, f.Size)
		g.moved += int64(moved)
	}
}

func (g *going) end(f *Transfer) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.files, f)
	for i, o := range g.order {
		if o == f {
			g.order = append(g.order[:i:i], g.order[i+1:]...)
			break
		}
	}
}

func (g *going) work(w Work) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.settled = w
}

// look is what to tell now; changed is false when there is nothing, and was nothing.
func (g *going) look(now time.Time) (files []Transfer, w Work, speed float64, changed bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	w = g.settled
	if len(g.order) == 0 && w == (Work{}) {
		changed = g.told
		g.told, g.ticks = false, nil
		return nil, w, 0, changed
	}
	for _, f := range g.order {
		files = append(files, *f)
		w.BytesDone += f.Done
	}
	w.BytesDone = min(w.BytesDone, w.Bytes)
	g.ticks = append(g.ticks, tick{now, g.moved})
	for len(g.ticks) > 2 && now.Sub(g.ticks[1].at) >= speedOver {
		g.ticks = g.ticks[1:]
	}
	if first := g.ticks[0]; now.Sub(first.at) >= 900*time.Millisecond {
		speed = float64(g.moved-first.moved) / now.Sub(first.at).Seconds()
	}
	g.told = true
	return files, w, speed, true
}

// tell puts what is going in the status.
func (c *Client) tell() {
	files, w, speed, changed := c.going.look(time.Now())
	if changed {
		c.set(func(s *Status) { s.Going, s.Work, s.Speed = files, w, speed })
	}
}

// tellGoing tells while ctx lasts.
func (c *Client) tellGoing(ctx context.Context) {
	t := time.NewTicker(300 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.tell()
		}
	}
}

// watch makes the engine say what it moves.
func (c *Client) watch(e *Engine) {
	e.Work = c.going.work
	e.Began = func(p string, up bool, size int64) (func(int64, int), func()) {
		f := c.going.begin(Transfer{Local: filepath.Clean(e.F.Local), Path: p, Up: up, Size: size})
		return func(done int64, moved int) { c.going.at(f, done, moved) }, func() { c.going.end(f) }
	}
}

// began tells of a file on its way: how to say how far it is, and that it ended.
func (e *Engine) began(ctx context.Context, p string, up bool, size int64) (context.Context, func()) {
	if e.Began == nil {
		return ctx, func() {}
	}
	at, end := e.Began(p, up, size)
	return context.WithValue(ctx, meterKey{}, at), end
}

type meterKey struct{}

// metered reads a file's bytes on their way: held to the limit, and told of. from is where they begin.
func (r *Remote) metered(ctx context.Context, body io.Reader, l *limit, from int64, moved func()) io.Reader {
	at, _ := ctx.Value(meterKey{}).(func(int64, int))
	if at != nil {
		at(from, 0)
	}
	return &meter{ctx: ctx, r: body, l: l, at: from, tell: at, moved: moved}
}

type meter struct {
	ctx   context.Context
	r     io.Reader
	l     *limit
	at    int64
	tell  func(int64, int)
	moved func()
}

func (m *meter) Read(b []byte) (int, error) {
	if m.l.perSecond.Load() > 0 && len(b) > 16<<10 {
		b = b[:16<<10] // small pieces: a low limit flows rather than jumps
	}
	n, err := m.r.Read(b)
	if n > 0 {
		m.at += int64(n)
		m.moved()
		if m.tell != nil {
			m.tell(m.at, n)
		}
		if werr := m.l.wait(m.ctx, n); werr != nil && err == nil {
			err = werr
		}
	}
	return n, err
}

// limit holds a way (up or down) to so many bytes a second, all files together. 0 is none.
type limit struct {
	perSecond atomic.Int64
	mu        sync.Mutex
	next      time.Time // when what went so far is paid for
}

func (l *limit) wait(ctx context.Context, n int) error {
	per := l.perSecond.Load()
	if per <= 0 {
		return nil
	}
	l.mu.Lock()
	now := time.Now()
	if spare := now.Add(-300 * time.Millisecond); l.next.Before(spare) {
		l.next = spare // what a late timer or a slow disk cost is made up for, a pause is not
	}
	l.next = l.next.Add(time.Duration(float64(n) / float64(per) * float64(time.Second)))
	until := l.next.Sub(now)
	l.mu.Unlock()
	if until < time.Millisecond {
		return nil
	}
	t := time.NewTimer(until)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Limit holds what is sent and what is brought to so many bytes a second; 0 is no limit.
func (r *Remote) Limit(up, down int64) {
	r.up.perSecond.Store(max(up, 0))
	r.down.perSecond.Store(max(down, 0))
}

// SetLimits keeps the limits, in kB a second (0: none), and holds to them from now on.
func (c *Client) SetLimits(up, down int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.s.UpLimit, c.s.DownLimit = max(up, 0), max(down, 0)
	c.applyLimits()
	return c.save()
}

// applyLimits is called with mu held, whenever there is a new session.
func (c *Client) applyLimits() {
	if c.remote != nil {
		c.remote.Limit(int64(c.s.UpLimit)*1000, int64(c.s.DownLimit)*1000)
	}
}

// The activity: what the passes did, kept beside the settings so that a start does not empty the list.
// It is the person's alone (0600), and goes when they sign out.

func (c *Client) activityPath() string { return filepath.Join(filepath.Dir(c.path), "activity.json") }

func (c *Client) readActivity() {
	var was []Happened
	if b, err := os.ReadFile(c.activityPath()); err == nil && json.Unmarshal(b, &was) == nil {
		c.status.Recent = was[:min(len(was), RecentKept)]
	}
}

func (c *Client) saveActivity() {
	b, err := json.Marshal(c.Status().Recent)
	if err != nil {
		return
	}
	tmp := c.activityPath() + ".new"
	if os.WriteFile(tmp, b, 0o600) == nil {
		replaceFile(tmp, c.activityPath())
	}
}

// KeptIn is how many files a kept folder has here, their bytes, and how many are only on the server.
func (c *Client) KeptIn(remoteID string) (files int, bytes int64, online int) {
	c.mu.Lock()
	e := c.engines[remoteID]
	c.mu.Unlock()
	if e == nil {
		return 0, 0, 0
	}
	if lk := e.seen.Load(); lk != nil {
		for _, b := range lk.base {
			switch {
			case b.Dir || !b.kept():
			case b.Online:
				online++
			default:
				files++
				bytes += b.Size
			}
		}
	}
	return files, bytes, online
}
