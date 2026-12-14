package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestAServerStartsAgainWhenItsDiskIsBack(t *testing.T) {
	var away atomic.Bool
	restarted := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go watchDisk(ctx, time.Millisecond, func() error {
		if away.Load() {
			return errors.New("away")
		}
		return nil
	}, func() { restarted <- struct{}{} })

	time.Sleep(20 * time.Millisecond)
	select {
	case <-restarted:
		t.Fatal("restarted with nothing wrong")
	default:
	}
	away.Store(true)
	time.Sleep(20 * time.Millisecond)
	select {
	case <-restarted:
		t.Fatal("restarted with the disk still away")
	default:
	}
	away.Store(false)
	select {
	case <-restarted:
	case <-time.After(2 * time.Second):
		t.Fatal("did not restart")
	}
}
