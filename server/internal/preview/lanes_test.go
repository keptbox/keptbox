package preview

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// Who looks goes before the work done ahead, the last to ask first; every fourth place is for the one who
// waited longest.
func TestLanesWhoGoesFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLanes(1)
		hold, err := l.take(t.Context(), false)
		if err != nil {
			t.Fatal(err)
		}
		var mu sync.Mutex
		var order []int
		ask := func(n int, ahead bool) {
			go func() {
				done, err := l.take(t.Context(), ahead)
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				order = append(order, n)
				mu.Unlock()
				time.Sleep(time.Second)
				done()
			}()
			synctest.Wait()
		}
		ask(100, true)
		for n := range 6 {
			ask(n, false)
		}
		l.turn = 0
		hold()
		time.Sleep(10 * time.Second)
		synctest.Wait()
		want := []int{5, 4, 3, 0, 2, 1, 100}
		if len(order) != len(want) {
			t.Fatalf("%v", order)
		}
		for i := range want {
			if order[i] != want[i] {
				t.Fatalf("order %v, want %v", order, want)
			}
		}
	})
}

// The work done ahead leaves half of the places free, so that a picture asked for need not wait for it.
func TestLanesKeepRoomForWhoLooks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLanes(4)
		ctx, cancel := context.WithCancel(t.Context())
		for range 10 {
			go l.take(ctx, true) // never given back
		}
		synctest.Wait()
		if l.ahead != 2 || l.free != 2 {
			t.Fatalf("%d ahead, %d free", l.ahead, l.free)
		}
		for range 2 {
			if _, err := l.take(t.Context(), false); err != nil {
				t.Fatal(err)
			}
		}
		cancel()
		synctest.Wait()
		if len(l.behind) != 0 {
			t.Fatalf("%d still waiting after they went", len(l.behind))
		}
	})
}

// Someone who goes away while waiting leaves no place taken, however it falls.
func TestLanesLoseNoPlace(t *testing.T) {
	l := newLanes(3)
	var all sync.WaitGroup
	for i := range 2000 {
		all.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(i%7)*50*time.Microsecond)
			defer cancel()
			done, err := l.take(ctx, i%3 == 0)
			if err != nil {
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Error(err)
				}
				return
			}
			time.Sleep(20 * time.Microsecond)
			done()
			done() // twice does nothing more
		})
	}
	all.Wait()
	if l.free != 3 || l.ahead != 0 || len(l.asked) != 0 || len(l.behind) != 0 {
		t.Fatalf("%+v", l)
	}
}
