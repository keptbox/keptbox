package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/ids"
)

// Moves and copies that go on by themselves (ADR 0104). Asked for with "background", one that is over within a
// moment is answered as ever; a longer one is answered with where to look how far it is, goes on when the page or
// the app is closed, and can be stopped. They are kept in memory: after a restart what had not begun is where it
// was, and a half-made copy is taken away as after any other stop.

// moment is how long a request waits for its work before it answers that it goes on. A variable for the tests.
var moment = time.Second

// onWork is a test hook, called as a work in the background begins.
var onWork func(ctx context.Context)

// workKept is how long the result of a work that is over can be asked for.
const workKept = 10 * time.Minute

// mostWorks is how many one account can have waiting and going.
const mostWorks = 50

// mostOver is how many that are over are kept for an account, and mostTold how many items they tell of between them:
// what went is held in memory, and ten thousand items are some megabytes. The last one is always kept.
const mostOver, mostTold = 20, 20000

// workNow is what the apps are told of a work.
type workNow struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`  // move, copy, arrange
	State      string `json:"state"` // running, done, stopped, failed
	Items      int    `json:"items"` // asked for
	ParentID   string `json:"parent_id"`
	Folder     string `json:"folder"` // the name of where they go
	Went       int    `json:"went"`   // once it is over: how many did, and how many did not
	Refused    int    `json:"refused"`
	StartedAt  int64  `json:"started_at"`
	FinishedAt int64  `json:"finished_at,omitempty"`
	Code       string `json:"code,omitempty"` // why it failed as a whole
	Message    string `json:"message,omitempty"`
	drive.ProgressNow
}

type work struct {
	now      workNow // but the progress, which is asked for
	progress *drive.Progress
	stop     context.CancelFunc
	over     chan struct{}
	nodes    []drive.Node // what went, as it is now
	refused  []refusal
	err      error
}

type works struct {
	mu     sync.Mutex
	of     map[string][]*work // by account, oldest first
	closed map[string]bool    // accounts disabled or going away: nothing begins for them
}

// errTooMuchWork is a move or a copy asked for while many others wait.
var errTooMuchWork = errors.New("too much is being moved and copied already; wait for some of it")

func (ws *works) add(user string, w *work) error {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if ws.closed[user] { // let in just before it was disabled
		return errNotAllowed
	}
	if ws.of == nil {
		ws.of = map[string][]*work{}
	}
	ws.forget(user)
	going := 0
	for _, o := range ws.of[user] {
		if o.now.State == "running" {
			going++
		}
	}
	if going >= mostWorks {
		return errTooMuchWork
	}
	ws.of[user] = append(ws.of[user], w)
	return nil
}

// forget lets go of what has been over for long, and of the oldest where there is much of it. ws.mu is held.
func (ws *works) forget(user string) {
	old := time.Now().Add(-workKept).UnixMilli()
	over := []*work{}
	for _, w := range ws.of[user] {
		if w.now.State != "running" {
			over = append(over, w)
		}
	}
	slices.SortStableFunc(over, func(a, b *work) int { return cmp.Compare(b.now.FinishedAt, a.now.FinishedAt) }) // the last first
	gone, told := map[*work]bool{}, 0
	for i, w := range over {
		told += len(w.nodes) + len(w.refused)
		gone[w] = w.now.FinishedAt < old || i > 0 && (i >= mostOver || told > mostTold)
	}
	left := slices.DeleteFunc(ws.of[user], func(w *work) bool { return gone[w] })
	if len(left) == 0 {
		delete(ws.of, user)
		return
	}
	ws.of[user] = left
}

func (ws *works) list(user string) []workNow {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	ws.forget(user)
	out := []workNow{}
	for _, w := range ws.of[user] {
		out = append(out, w.told())
	}
	return out
}

func (ws *works) find(user, id string) *work {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	for _, w := range ws.of[user] {
		if w.now.ID == id {
			return w
		}
	}
	return nil
}

// shut stops an account's works, waits until they are, and lets none begin until open.
func (ws *works) shut(user string) {
	ws.mu.Lock()
	if ws.closed == nil {
		ws.closed = map[string]bool{}
	}
	ws.closed[user] = true
	all := slices.Clone(ws.of[user])
	ws.mu.Unlock()
	for _, w := range all {
		w.stop()
		<-w.over
	}
}

func (ws *works) open(user string) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	delete(ws.closed, user)
}

// drop forgets an account that is gone.
func (ws *works) drop(user string) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	delete(ws.of, user)
	delete(ws.closed, user)
}

func (w *work) told() workNow {
	n := w.now
	n.ProgressNow = w.progress.Now()
	return n
}

// mostSaid is how many of the photos that could not be put in order are named.
const mostSaid = 100

// manyDone answers a move or a copy of several, or photos put in order.
func manyDone(kind string, went int, nodes []drive.Node, refused []refusal) map[string]any {
	if kind == "arrange" { // up to a whole library: how many went is said, not each
		return map[string]any{"went": went, "refused": refused[:min(len(refused), mostSaid)]}
	}
	if nodes == nil {
		nodes = []drive.Node{}
	}
	return map[string]any{map[string]string{"move": "moved", "copy": "copied"}[kind]: nodes, "refused": refused}
}

// work does what is asked, in the background if the request says so. do answers what went and what did not;
// when its context ends in the middle, what went until then.
func (s *server) work(w http.ResponseWriter, r *http.Request, kind, parentID string, items int, background bool, do func(r *http.Request) ([]drive.Node, []refusal, error)) {
	user := userFrom(r.Context()).ID
	if !background {
		nodes, refused, err := do(r.WithContext(context.WithoutCancel(r.Context()))) // done to its end, whoever leaves
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, manyDone(kind, len(nodes), nodes, refused))
		return
	}
	ctx, stop := context.WithCancel(context.WithoutCancel(r.Context()))
	job := &work{progress: &drive.Progress{}, stop: stop, over: make(chan struct{}),
		now: workNow{ID: ids.New(), Kind: kind, State: "running", Items: items, ParentID: parentID, StartedAt: time.Now().UnixMilli()}}
	if owner, err := s.copySide(r, user, parentID, false); err == nil { // what they may not see is refused below
		if folder, err := s.Drive.Get(ctx, owner, parentID); err == nil {
			job.now.Folder = folder.Name
		}
	}
	if err := s.works.add(user, job); err != nil {
		stop()
		s.fail(w, r, err)
		return
	}
	s.background(func(ending context.Context) {
		defer close(job.over)
		defer stop()
		defer context.AfterFunc(ending, stop)()
		var nodes []drive.Node
		var refused []refusal
		release, err := s.working.wait(ctx, user)
		if err == nil {
			defer release()
			nodes, refused, err = s.unharmed(r, func() ([]drive.Node, []refusal, error) {
				if onWork != nil {
					onWork(ctx)
				}
				return do(r.WithContext(drive.WithProgress(ctx, job.progress)))
			})
		}
		s.works.mu.Lock()
		defer s.works.mu.Unlock()
		job.now.Went, job.now.Refused, job.now.FinishedAt = len(nodes), len(refused), time.Now().UnixMilli()
		if kind == "arrange" {
			nodes, refused = nil, slices.Clone(refused[:min(len(refused), mostSaid)])
		}
		job.nodes, job.refused, job.err = nodes, refused, err
		switch {
		case err == nil:
			job.now.State = "done"
		case ctx.Err() != nil && errors.Is(err, context.Canceled):
			job.now.State, job.err = "stopped", nil
		default:
			job.now.State = "failed"
			job.now.Code, job.now.Message = s.errorCode(r, err)
		}
		s.works.forget(user)
		time.AfterFunc(workKept+time.Second, func() { // also when they ask for nothing any more
			s.works.mu.Lock()
			defer s.works.mu.Unlock()
			s.works.forget(user)
		})
	})
	t := time.NewTimer(moment)
	defer t.Stop()
	select {
	case <-job.over:
	case <-t.C:
	}
	s.answerWork(w, r, job)
}

// answerWork answers how far it is, or how it ended, also when that was in the very moment nobody waited for it any longer.
func (s *server) answerWork(w http.ResponseWriter, r *http.Request, job *work) {
	s.works.mu.Lock()
	now := job.told()
	s.works.mu.Unlock()
	if now.State == "running" {
		writeJSON(w, http.StatusAccepted, map[string]any{"work": now})
		return
	}
	<-job.over
	if job.err != nil {
		s.fail(w, r, job.err)
		return
	}
	writeJSON(w, http.StatusOK, manyDone(now.Kind, now.Went, job.nodes, job.refused))
}

// unharmed is do, with a fault in it as an error: outside a request nothing else would keep it from ending the server.
func (s *server) unharmed(r *http.Request, do func() ([]drive.Node, []refusal, error)) (nodes []drive.Node, refused []refusal, err error) {
	defer func() {
		if v := recover(); v != nil {
			s.Log.Error("panic in background work", "path", logPath(r), "panic", v, "stack", string(debug.Stack()))
			err = errors.New("internal server error")
		}
	}()
	return do()
}

// background runs work so that a stopping server waits for it, told by its context to come to an end.
func (s *server) background(work func(ending context.Context)) {
	if s.Background != nil {
		s.Background(work)
		return
	}
	go work(context.Background())
}

// listWork answers what is being moved and copied for the person, and what of it was over in the last minutes.
func (s *server) listWork(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"items": s.works.list(userFrom(r.Context()).ID)})
}

// getWork answers one of them, once it is over with what went and what did not.
func (s *server) getWork(w http.ResponseWriter, r *http.Request) {
	job := s.works.find(userFrom(r.Context()).ID, r.PathValue("work"))
	if job == nil {
		s.fail(w, r, drive.ErrNotFound)
		return
	}
	s.works.mu.Lock()
	now, out := job.told(), map[string]any{}
	if now.State != "running" {
		out = manyDone(now.Kind, now.Went, job.nodes, job.refused)
	}
	s.works.mu.Unlock()
	out["work"] = now
	writeJSON(w, http.StatusOK, out)
}

// stopWork stops one. What went stays where it went; the rest is where it was.
func (s *server) stopWork(w http.ResponseWriter, r *http.Request) {
	job := s.works.find(userFrom(r.Context()).ID, r.PathValue("work"))
	if job == nil {
		s.fail(w, r, drive.ErrNotFound)
		return
	}
	job.stop()
	w.WriteHeader(http.StatusNoContent)
}

// copyLanes is how many of the items chosen are copied at once: many small files are mostly waiting for the disk.
const copyLanes = 3

// copyMany copies these into one folder, each under a free name. As one copy alone (copyNode): out of a folder
// shared with the person too, and into one with the right to add there.
func (s *server) copyMany(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs        []string `json:"ids"`
		ParentID   string   `json:"parent_id"`
		Background bool     `json:"background"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.IDs) > maxMany || in.ParentID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "send parent_id and at most 10000 items")
		return
	}
	me := userFrom(r.Context()).ID
	to, err := s.copySide(r, me, in.ParentID, true)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.work(w, r, "copy", in.ParentID, len(in.IDs), in.Background, func(r *http.Request) ([]drive.Node, []refusal, error) {
		return s.copyThese(r, me, to, in.IDs, in.ParentID)
	})
}

func (s *server) copyThese(r *http.Request, me, to string, items []string, parentID string) ([]drive.Node, []refusal, error) {
	ctx := drive.WithActor(r.Context(), me) // on a disk with a limit for each, the copies count towards theirs (ADR 0044)
	from := make([]string, len(items))
	why := make([]error, len(items))
	for i, id := range items {
		if from[i], why[i] = s.copySide(r, me, id, false); why[i] == nil {
			s.Drive.Expect(ctx, from[i], []string{id})
		}
	}
	made := make([]drive.Node, len(items))
	next := make(chan int)
	var lanes sync.WaitGroup
	for range min(copyLanes, len(items)) {
		lanes.Go(func() {
			for i := range next {
				// Asked anew for each: a right can be taken back while they wait and go.
				if from[i], why[i] = s.copySide(r, me, items[i], false); why[i] == nil {
					_, why[i] = s.copySide(r, me, parentID, true)
				}
				if why[i] == nil {
					made[i], why[i] = s.copyWhole(ctx, from[i], to, items[i], parentID)
				}
			}
		})
	}
	for i := range items {
		if why[i] == nil && ctx.Err() == nil {
			next <- i
		} else if why[i] == nil {
			why[i] = ctx.Err()
		}
	}
	close(next)
	lanes.Wait()
	nodes, refused := []drive.Node{}, []drive.TrashRefusal{}
	for i, id := range items {
		switch {
		case why[i] == nil:
			nodes = append(nodes, made[i])
		case ctx.Err() == nil || !errors.Is(why[i], context.Canceled):
			refused = append(refused, drive.TrashRefusal{ID: id, Err: why[i]})
		}
	}
	return nodes, s.said(r, refused), ctx.Err()
}

// copyWhole copies one item, or nothing of it: a folder that could not be finished looks like the whole one, so
// it goes to the trash.
func (s *server) copyWhole(ctx context.Context, from, to, id, parentID string) (drive.Node, error) {
	n, err := s.Drive.CopyAcross(ctx, from, to, id, parentID)
	if err == nil || n.ID == "" {
		return n, err
	}
	after := context.WithoutCancel(ctx)
	half, gerr := s.Drive.Get(after, to, n.ID)
	if gerr == nil {
		gerr = s.Drive.Trash(after, to, half.ID, half.Rev)
	}
	if gerr != nil {
		s.Log.Warn("a folder half copied could not go to the trash", "node", n.ID, "err", gerr)
	}
	return drive.Node{}, err
}
