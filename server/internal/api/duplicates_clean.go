package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// Background cleaning of all duplicate groups for one account (at most one run at a time).
// The job is kept in memory: it keeps going when the browser or phone closes, and does not
// survive a server restart (copies already moved stay in the trash, remaining files stay
// untouched, and starting again is never blocked by a stale run).

var errCleanRunning = errors.New("cleaning up extra copies is already running; wait for it or stop it")

// errCleanSignedOut stops a run whose session ended (signed out, account disabled or deleted): it moves
// nothing more on that account's behalf.
var errCleanSignedOut = errors.New("the session that started the clean-up has ended")

// maxCleanRefusals limits how many individual refusal entries are kept in the status payload;
// RefusedCount always carries the true count.
const maxCleanRefusals = 100

// onDuplicateGroup is a test hook called before each group is processed.
var onDuplicateGroup func(ctx context.Context, index int)

// onDuplicatePlan and onSingleClean are test hooks: before a background run plans, and while a one-group
// clean-up holds its place.
var (
	onDuplicatePlan func(ctx context.Context)
	onSingleClean   func()
)

// duplicateCleanJob is the progress and result of a user's background duplicate cleanup.
type duplicateCleanJob struct {
	State         string    `json:"state"` // running, done, stopped, failed
	TotalGroups   int       `json:"total_groups"`
	DoneGroups    int       `json:"done_groups"`
	Trashed       int       `json:"trashed"`
	FreedBytes    int64     `json:"freed_bytes"`
	SkippedGroups int       `json:"skipped_groups"`
	RefusedCount  int       `json:"refused_count"`
	Refused       []refusal `json:"refused"`
	Error         string    `json:"error,omitempty"`
	StartedAt     int64     `json:"started_at"`
	FinishedAt    int64     `json:"finished_at,omitempty"`
}

func (j *duplicateCleanJob) clone() *duplicateCleanJob {
	if j == nil {
		return nil
	}
	c := *j
	c.Refused = make([]refusal, len(j.Refused))
	copy(c.Refused, j.Refused)
	return &c
}

type duplicateCleaner struct {
	drive *drive.Drive
	log   *slog.Logger

	mu     sync.Mutex
	jobs   map[string]*duplicateCleanJob
	cancel map[string]context.CancelFunc
	done   map[string]chan struct{}
	single map[string]int // one-group clean-ups going (many.go): the background run waits for them, as they for it
}

// beginSingle marks a one-group clean-up as going, unless a background run is: then it answers false.
func (c *duplicateCleaner) beginSingle(userID string) (end func(), ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if j := c.jobs[userID]; j != nil && j.State == "running" {
		return nil, false
	}
	if c.single == nil {
		c.single = map[string]int{}
	}
	c.single[userID]++
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.single[userID]--; c.single[userID] <= 0 {
			delete(c.single, userID)
		}
	}, true
}

func (c *duplicateCleaner) status(userID string) *duplicateCleanJob {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.jobs[userID].clone()
}

// running says whether a background run is going for userID.
func (c *duplicateCleaner) stop(userID string) {
	c.mu.Lock()
	cancel := c.cancel[userID]
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// stopAndWait cancels any running job for userID and waits until its goroutine exits.
func (c *duplicateCleaner) stopAndWait(userID string) {
	c.mu.Lock()
	cancel := c.cancel[userID]
	done := c.done[userID]
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

// drop forgets the stored job state for a deleted user.
func (c *duplicateCleaner) drop(userID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.jobs, userID)
	delete(c.cancel, userID)
	delete(c.done, userID)
}

// start begins a run. allowed answers whether the session that asked is still signed in and its account
// enabled: it is asked before planning and before every group, so a sign-out or a disable that came while
// the request was on its way still stops it.
func (c *duplicateCleaner) start(userID string, keepIDs []string, codeOf func(error) (string, string), allowed func(context.Context) error) (*duplicateCleanJob, error) {
	c.mu.Lock()
	if c.jobs == nil {
		c.jobs = map[string]*duplicateCleanJob{}
		c.cancel = map[string]context.CancelFunc{}
		c.done = map[string]chan struct{}{}
	}
	was := c.jobs[userID]
	if (was != nil && was.State == "running") || c.single[userID] > 0 {
		c.mu.Unlock()
		return nil, errCleanRunning
	}
	runCtx, cancel := context.WithCancel(context.Background())
	doneCh := make(chan struct{})
	job := &duplicateCleanJob{
		State:     "running",
		Refused:   []refusal{},
		StartedAt: time.Now().UnixMilli(),
	}
	c.jobs[userID] = job
	c.cancel[userID] = cancel
	c.done[userID] = doneCh
	c.mu.Unlock()

	err := allowed(runCtx)
	var plans []drive.DuplicateGroupPlan
	if hook := onDuplicatePlan; hook != nil && err == nil {
		hook(runCtx)
	}
	if err == nil {
		plans, _, err = c.drive.AllDuplicateGroups(runCtx, userID)
	}
	if err != nil && errors.Is(err, context.Canceled) && runCtx.Err() != nil {
		// Stopped while it was planning (rev-dupes2 2): a stopped run, not the last one's result again.
		c.mu.Lock()
		job.State, job.FinishedAt = "stopped", time.Now().UnixMilli()
		delete(c.cancel, userID)
		delete(c.done, userID)
		snap := job.clone()
		c.mu.Unlock()
		close(doneCh)
		return snap, nil
	}
	if err != nil {
		cancel()
		close(doneCh)
		c.mu.Lock()
		if c.jobs[userID] == job {
			if was != nil {
				c.jobs[userID] = was
			} else {
				delete(c.jobs, userID)
			}
			delete(c.cancel, userID)
			delete(c.done, userID)
		}
		c.mu.Unlock()
		return nil, err
	}

	c.mu.Lock()
	job.TotalGroups = len(plans)
	if len(plans) == 0 {
		job.State = "done"
		job.FinishedAt = time.Now().UnixMilli()
		cancel()
		delete(c.cancel, userID)
		delete(c.done, userID)
		snap := job.clone()
		c.mu.Unlock()
		close(doneCh)
		return snap, nil
	}
	snap := job.clone()
	c.mu.Unlock()

	keepSet := make(map[string]bool, len(keepIDs))
	for _, id := range keepIDs {
		if id != "" {
			keepSet[id] = true
		}
	}
	go c.run(runCtx, userID, job, plans, keepSet, codeOf, allowed, doneCh)
	return snap, nil
}

func (c *duplicateCleaner) run(ctx context.Context, userID string, job *duplicateCleanJob, plans []drive.DuplicateGroupPlan, keepSet map[string]bool, codeOf func(error) (string, string), allowed func(context.Context) error, doneCh chan struct{}) {
	defer close(doneCh)

	type pendingGroup struct {
		group       drive.DuplicateTrashGroup
		sameRefused []drive.TrashRefusal
	}
	const maxBatchGroups = 32
	const maxBatchFiles = 32
	const maxBatchAge = 50 * time.Millisecond

	var pending []pendingGroup
	pendingFiles := 0
	lastFlush := time.Now()

	flush := func() error {
		if len(pending) == 0 {
			return nil
		}
		var groups []drive.DuplicateTrashGroup
		for _, p := range pending {
			if len(p.group.Items) > 0 {
				groups = append(groups, p.group)
			}
		}
		var trashed []drive.Node
		var trashRefused []drive.TrashRefusal
		var trashErr error
		if len(groups) > 0 {
			// What was moved before an error is counted all the same: it is in the trash.
			trashed, trashRefused, trashErr = c.drive.TrashDuplicateGroups(ctx, userID, groups)
		}
		trashRefusedByID := make(map[string]drive.TrashRefusal, len(trashRefused))
		for _, r := range trashRefused {
			trashRefusedByID[r.ID] = r
		}
		var freed int64
		for _, n := range trashed {
			freed += n.Size
		}
		skipped := 0
		var allRefused []drive.TrashRefusal
		for _, p := range pending {
			groupFailed := len(p.sameRefused) > 0
			allRefused = append(allRefused, p.sameRefused...)
			for _, it := range p.group.Items {
				if r, ok := trashRefusedByID[it.Node.ID]; ok {
					groupFailed = true
					allRefused = append(allRefused, r)
				}
			}
			if groupFailed {
				skipped++
			}
		}

		done := len(pending)
		if trashErr != nil {
			// A chunk that failed was rolled back: only groups whose copies all went (or had none) are done.
			went := make(map[string]bool, len(trashed))
			for _, n := range trashed {
				went[n.ID] = true
			}
			done = 0
			for _, p := range pending {
				all := true
				for _, it := range p.group.Items {
					all = all && went[it.Node.ID]
				}
				if all {
					done++
				}
			}
		}
		c.mu.Lock()
		job.DoneGroups += done
		job.Trashed += len(trashed)
		job.FreedBytes += freed
		job.SkippedGroups += skipped
		job.RefusedCount += len(allRefused)
		for _, f := range allRefused {
			if len(job.Refused) >= maxCleanRefusals {
				break
			}
			code, msg := codeOf(f.Err)
			job.Refused = append(job.Refused, refusal{ID: f.ID, Code: code, Message: msg})
		}
		c.mu.Unlock()

		pending = pending[:0]
		pendingFiles = 0
		lastFlush = time.Now()
		return trashErr
	}

	var runErr error
	for i, plan := range plans {
		if err := ctx.Err(); err != nil {
			runErr = err
			break
		}
		if hook := onDuplicateGroup; hook != nil {
			hook(ctx, i)
			if err := ctx.Err(); err != nil {
				runErr = err
				break
			}
		}
		if err := allowed(ctx); err != nil {
			runErr = errCleanSignedOut
			break
		}
		copies, err := c.drive.DuplicateCopies(ctx, userID, plan.IDs)
		if err != nil {
			runErr = err
			break
		}
		if len(copies) < 2 {
			pending = append(pending, pendingGroup{})
		} else {
			keepIdx := 0
			if len(keepSet) > 0 {
				for idx, n := range copies {
					if keepSet[n.ID] {
						keepIdx = idx
						break
					}
				}
			}
			keepNode := copies[keepIdx]
			copyIDs := make([]string, 0, len(copies)-1)
			for idx, n := range copies {
				// Every copy the person chose to keep stays, not only the first of them.
				if idx != keepIdx && !keepSet[n.ID] {
					copyIDs = append(copyIDs, n.ID)
				}
			}
			group, sameRefused, err := c.drive.SameGroup(ctx, userID, keepNode.ID, copyIDs)
			if err != nil {
				runErr = err
				break
			}
			pending = append(pending, pendingGroup{group: group, sameRefused: sameRefused})
			pendingFiles += len(group.Items)
		}
		if len(pending) >= maxBatchGroups || pendingFiles >= maxBatchFiles || time.Since(lastFlush) >= maxBatchAge || onDuplicateGroup != nil || i == len(plans)-1 {
			if err := flush(); err != nil {
				runErr = err
				break
			}
		}
	}
	if runErr == nil && len(pending) > 0 {
		runErr = flush()
	}

	c.mu.Lock()
	job.FinishedAt = time.Now().UnixMilli()
	switch {
	case runErr == nil:
		job.State = "done"
	case errors.Is(runErr, errCleanSignedOut):
		job.State = "stopped"
		job.Error = runErr.Error()
	case errors.Is(runErr, context.Canceled) || ctx.Err() != nil:
		job.State = "stopped"
	default:
		job.State = "failed"
		_, job.Error = codeOf(runErr)
	}
	if cancel := c.cancel[userID]; cancel != nil {
		cancel()
		delete(c.cancel, userID)
	}
	delete(c.done, userID)
	doneGroups, totalGroups, trashed, freed, state := job.DoneGroups, job.TotalGroups, job.Trashed, job.FreedBytes, job.State
	c.mu.Unlock()

	if c.log != nil {
		c.log.Info("duplicate cleanup ended", "user", userID, "state", state, "done_groups", doneGroups, "total_groups", totalGroups, "trashed", trashed, "freed_bytes", freed)
	}
}

// duplicateCleaningStatus reports the person's running or most recent background duplicate cleanup.
func (s *server) duplicateCleaningStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"job": s.dupClean.status(userFrom(r.Context()).ID)})
}

// duplicateCleaningStart begins cleaning all duplicate groups for the person in the background.
func (s *server) duplicateCleaningStart(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Keep []string `json:"keep"`
		// Account is the account the person saw the list for: a tab left open while another account
		// signed in must not clean that one (rev-dupes 5). Older clients leave it out.
		Account string `json:"account"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("invalid JSON body: %v", err))
		return
	}
	if len(bytes.TrimSpace(body)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("invalid JSON body: %v", err))
			return
		}
		if _, err := dec.Token(); !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "bad_request", "unexpected data after JSON body")
			return
		}
	}
	if !allowedStill(w, r) {
		return
	}
	if len(in.Keep) > maxMany {
		writeError(w, http.StatusBadRequest, "bad_request", "at most 10000 at a time")
		return
	}
	codeOf := func(err error) (string, string) {
		for _, m := range errorMap {
			if errors.Is(err, m.err) {
				return m.code, err.Error()
			}
		}
		if s.Log != nil {
			s.Log.Error("duplicate cleanup failed", "err", err)
		}
		return "internal", "something went wrong on the server"
	}
	user := userFrom(r.Context())
	if in.Account != "" && in.Account != user.ID {
		writeError(w, http.StatusConflict, "account_changed", "another account signed in since this list was shown; reload it")
		return
	}
	token := tokenFrom(r)
	allowed := func(ctx context.Context) error {
		u, _, err := s.Auth.AuthenticateSession(ctx, token)
		if err == nil && u.ID != user.ID {
			err = errCleanSignedOut
		}
		return err
	}
	job, err := s.dupClean.start(user.ID, in.Keep, codeOf, allowed)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

// duplicateCleaningStop stops a running background duplicate cleanup; copies already moved stay in the trash.
func (s *server) duplicateCleaningStop(w http.ResponseWriter, r *http.Request) {
	s.dupClean.stop(userFrom(r.Context()).ID)
	w.WriteHeader(http.StatusNoContent)
}
