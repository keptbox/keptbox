package desktop

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// Failure identifies the file and the operation that needs another try.
type Failure struct {
	Pair         Pair
	Path, Reason string
	action       string
}

func (e *Engine) problem(p, reason string) {
	e.recordFailure(p, reason, "")
}

func (e *Engine) recordFailure(p, reason, action string) {
	f := Failure{Path: p, Reason: reason, action: action}
	e.report.failures = append(e.report.failures, f)
	e.report.Problems = append(e.report.Problems, f.said())
}

func (f Failure) said() string {
	if f.Path == "" {
		return f.Reason
	}
	return f.Path + ": " + f.Reason
}

// inOrder puts the problems met since from in their paths' order: files on their way together end in any.
func (r *Report) inOrder(from int) {
	some := r.failures[from:]
	slices.SortStableFunc(some, func(a, b Failure) int { return strings.Compare(a.Path, b.Path) })
	for i, f := range some {
		r.Problems[from+i] = f.said()
	}
}

// Keep earlier failures if the pass could not check the whole folder.
func (s *Status) updateFailures(f FolderStatus, e *Engine) {
	var next []Failure
	for _, old := range s.Failures {
		if old.Pair.RemoteID != f.Pair.RemoteID || e == nil || f.Err != "" || f.Report.busy[old.Path] {
			next = append(next, old)
			continue
		}
		b, exists := e.seen.Load().base[old.Path]
		if exists && (old.action == "free" && !b.Online || (old.action == "keep" || old.action == "open") && b.Online) {
			next = append(next, old)
		}
	}
	for _, item := range f.Report.failures {
		item.Pair = f.Pair
		if f.Err == "" || !slices.Contains(next, item) {
			next = append(next, item)
		}
	}
	s.Failures = next
}

func (s *Status) forgetFailures(id string) {
	var next []Failure
	for _, item := range s.Failures {
		if item.Pair.RemoteID != id {
			next = append(next, item)
		}
	}
	s.Failures = next
}

// Opening a file and changing its availability happen outside a sync.
// A successful listing alone cannot clear an unsuccessful open.
func (c *Client) demandResult(pair Pair, p, action string, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	matches := func(old Failure) bool {
		if old.Pair != pair || old.Path != p || old.action == "" || old.action == "restore" {
			return false
		}
		return action != "open" || old.action != "free"
	}
	if err == nil && !slices.ContainsFunc(c.Status().Failures, matches) {
		return
	}
	c.set(func(s *Status) {
		var next []Failure
		for _, old := range s.Failures {
			if !matches(old) {
				next = append(next, old)
			}
		}
		if err != nil {
			next = append(next, Failure{pair, p, words(err), action})
		}
		s.Failures = next
		if s.State == Idle || s.State == Trouble && s.Err == "" {
			s.State = c.stateNow()
		}
	})
}

// Retry uses the normal guarded pass for sync errors. A failed explicit
// request for file contents or space is retried only for that file.
func (c *Client) Retry(ctx context.Context, item Failure) error {
	if !slices.Contains(c.Status().Failures, item) {
		return nil
	}
	if item.action == "restore" {
		for _, f := range c.Status().Folders {
			if f.Pair == item.Pair && f.Review != nil {
				return c.ResolveDeletions(f.Pair.RemoteID, f.Review, true)
			}
		}
		return nil
	}
	ctx, done := c.workContext(ctx)
	defer done()
	c.work.Lock()
	defer c.work.Unlock()
	c.mu.Lock()
	e := c.engines[item.Pair.RemoteID]
	c.mu.Unlock()
	if e == nil {
		return ErrNoFolder
	}
	if !slices.Contains(c.Status().Failures, item) {
		return nil
	}
	if item.action == "" {
		if s := c.Status(); c.Settings().Paused || s.Resting {
			return errors.New("Resume sync to try again.")
		}
		e.mu.Lock()
		e.retryFirst = item.Path
		e.mu.Unlock()
		c.SyncNow()
		return nil
	}
	defer c.marksChanged(item.Pair.Local)
	if item.action == "open" {
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.fetch(ctx, item.Path)
	}
	return e.availability(ctx, item.Path, item.action == "keep")
}
