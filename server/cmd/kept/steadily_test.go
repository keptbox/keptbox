package main

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestAFaultInTheBackgroundDoesNotEndTheServer(t *testing.T) {
	times := 0
	steadily(t.Context(), slog.New(slog.DiscardHandler), time.Millisecond, func() {
		if times++; times < 3 {
			var none []int
			_ = none[times]
		}
	})
	if times != 3 {
		t.Errorf("begun %d times", times)
	}
	// The server ending ends the wait too.
	ctx, stop := context.WithCancel(t.Context())
	steadily(ctx, slog.New(slog.DiscardHandler), time.Hour, func() { stop(); panic("x") })
}
