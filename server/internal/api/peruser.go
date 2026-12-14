package api

import (
	"context"
	"io"
	"sync"
)

// perUser is how many of one thing an account may have going on at once. The rest of its requests wait, or are
// told, and the others on the server go on as before.
type perUser struct {
	most int
	mu   sync.Mutex
	m    map[string]*userTurns
}

type userTurns struct {
	taken chan struct{}
	here  int // who has a turn or waits for one
}

func (p *perUser) of(user string) *userTurns {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.m == nil {
		p.m = map[string]*userTurns{}
	}
	t := p.m[user]
	if t == nil {
		t = &userTurns{taken: make(chan struct{}, p.most)}
		p.m[user] = t
	}
	t.here++
	return t
}

func (p *perUser) leave(user string, t *userTurns) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if t.here--; t.here == 0 {
		delete(p.m, user)
	}
}

// try takes a turn if there is one.
func (p *perUser) try(user string) (release func(), ok bool) {
	t := p.of(user)
	select {
	case t.taken <- struct{}{}:
		return func() { <-t.taken; p.leave(user, t) }, true
	default:
		p.leave(user, t)
		return nil, false
	}
}

// wait takes a turn, waiting for one as long as the client does.
func (p *perUser) wait(ctx context.Context, user string) (release func(), err error) {
	t := p.of(user)
	select {
	case t.taken <- struct{}{}:
		return func() { <-t.taken; p.leave(user, t) }, nil
	case <-ctx.Done():
		p.leave(user, t)
		return nil, ctx.Err()
	}
}

// whileAsked reads until the one who asked is gone.
type whileAsked struct {
	ctx context.Context
	r   io.Reader
}

func (a whileAsked) Read(p []byte) (int, error) {
	if err := a.ctx.Err(); err != nil {
		return 0, err
	}
	return a.r.Read(p)
}
