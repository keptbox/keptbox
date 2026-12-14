package api

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func seeker(ctx context.Context, r io.Reader, size int64, slots *int) *entrySeeker {
	return &entrySeeker{ctx: ctx, r: r, size: size, takeSlot: func(context.Context) (func(), error) {
		*slots++
		return func() { *slots-- }, nil
	}}
}

// Reaching a position is real work on an untrusted file: it takes a slot, gives it
// back, and must not pretend that an archive holds more than it does.
func TestEntrySeeker(t *testing.T) {
	slots := 0
	e := seeker(t.Context(), strings.NewReader("0123456789"), 10, &slots)
	if end, _ := e.Seek(0, io.SeekEnd); end != 10 {
		t.Fatalf("end: %d", end)
	}
	if _, err := e.Seek(4, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	during := -1
	e.takeSlot = func(context.Context) (func(), error) {
		during = 1
		return func() { during = 0 }, nil
	}
	got := make([]byte, 3)
	if _, err := io.ReadFull(e, got); err != nil || string(got) != "456" || during != 0 {
		t.Fatalf("%q, %v, slot %d", got, err, during)
	}
	e.Seek(0, io.SeekStart)
	if _, err := e.Read(got); err == nil {
		t.Fatal("went backwards")
	}

	// The header said 100 bytes, there are 10: no silent end of file at the wrong place.
	short := seeker(t.Context(), strings.NewReader("0123456789"), 100, &slots)
	short.Seek(50, io.SeekStart)
	if n, err := short.Read(got); err == nil || n != 0 {
		t.Fatalf("short archive: %d, %v", n, err)
	}
	if slots != 0 {
		t.Fatalf("slots left taken: %d", slots)
	}

	// A player dropped the request: stop unpacking.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	gone := seeker(ctx, strings.NewReader(strings.Repeat("x", 1<<20)), 1<<20, &slots)
	gone.Seek(1<<19, io.SeekStart)
	if _, err := gone.Read(got); !errors.Is(err, context.Canceled) {
		t.Fatalf("after the client left: %v", err)
	}
	if gone.pos != 0 {
		t.Fatalf("unpacked %d bytes for nobody", gone.pos)
	}
	if slots != 0 {
		t.Fatalf("slots left taken: %d", slots)
	}
	full := errors.New("no slot")
	busy := seeker(t.Context(), strings.NewReader("0123"), 4, &slots)
	busy.takeSlot = func(context.Context) (func(), error) { return nil, full }
	busy.Seek(2, io.SeekStart)
	if _, err := busy.Read(got); !errors.Is(err, full) {
		t.Fatalf("without a slot: %v", err)
	}
}
