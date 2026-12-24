package desktop

import (
	"context"
	"sync"
)

// atOnce is how many files a pass sends and brings together: small ones wait mostly for the server's answers,
// and a few on the way at once make use of that time.
const atOnce = 4

// hands do work of a pass beside it. Each holds e.mu but while it waits for the network or reads a file
// (unlocked), as the pass itself does: what the engine knows is only ever touched by one of them.
type hands struct {
	e    *Engine
	free chan struct{}
	wg   sync.WaitGroup
}

func (e *Engine) hire() *hands {
	e.together = true
	return &hands{e: e, free: make(chan struct{}, atOnce)}
}

// give waits for a free hand and has it run. The caller holds e.mu, and does not while it waits: what it
// read before is to be read again in run. It reports false when the pass was stopped first.
func (h *hands) give(ctx context.Context, run func()) bool {
	h.e.mu.Unlock()
	defer h.e.mu.Lock()
	select {
	case h.free <- struct{}{}:
	case <-ctx.Done():
		return false
	}
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		defer func() { <-h.free }()
		h.e.mu.Lock()
		defer h.e.mu.Unlock()
		run()
	}()
	return true
}

// done waits for all that was given. The caller holds e.mu.
func (h *hands) done() {
	h.e.mu.Unlock()
	h.wg.Wait()
	h.e.mu.Lock()
	h.e.together = false
}

// apart says whether p can go beside the pass: a file on one side only, nothing known of it. It has no other
// path to agree with but its parents, and those come before it.
func (e *Engine) apart(p string, loc map[string]*local, rem map[string]Node) bool {
	l, inL := loc[p]
	r, inR := rem[p]
	b, inB := e.base[p]
	if e.blind(p) {
		return false
	}
	switch {
	case inL && !inR:
		return !inB && !l.dir
	case inR && !inL:
		return (!inB || b.Online) && !r.IsDir() && (!e.F.OnDemand || e.pinned(p))
	}
	return false
}
