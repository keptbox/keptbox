package api

import (
	"context"
	"testing"
	"time"
)

// One account waits for its own turns only, gives up when its client does, and leaves nothing behind.
func TestTurnsArePerAccount(t *testing.T) {
	p := perUser{most: 2}
	var done []func()
	for range 2 {
		release, err := p.wait(t.Context(), "ada")
		if err != nil {
			t.Fatal(err)
		}
		done = append(done, release)
	}
	if _, ok := p.try("ada"); ok {
		t.Fatal("a third turn")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := p.wait(ctx, "ada"); err == nil {
		t.Fatal("a third turn, waited for")
	}
	release, ok := p.try("bob")
	if !ok {
		t.Fatal("somebody else waits for ada")
	}
	release()
	left := make(chan struct{}) // the turn is free before the one who had it is out of the book
	time.AfterFunc(20*time.Millisecond, func() { done[0](); close(left) })
	third, err := p.wait(t.Context(), "ada")
	if err != nil {
		t.Fatal(err)
	}
	third()
	done[1]()
	<-left
	if len(p.m) != 0 {
		t.Errorf("%d accounts kept", len(p.m))
	}
}
