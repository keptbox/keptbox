package main

import (
	"testing"
	"time"
)

func TestPreviewsMakeRoomForAnImport(t *testing.T) {
	for _, c := range []struct {
		small, importing bool
		want             time.Duration
	}{{false, false, 0}, {true, false, time.Second}, {false, true, 4 * time.Second}, {true, true, 4 * time.Second}} {
		if got := restAfter(time.Second, c.small, c.importing); got != c.want {
			t.Errorf("small %v, importing %v: rests %v, want %v", c.small, c.importing, got, c.want)
		}
	}
}
