package auth

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Each Argon2 computation takes 19 MiB. Per-IP limits do not bound how many
// run at once when requests come from many addresses, so a global cap does.
func TestArgon2RunsAFewAtATime(t *testing.T) {
	var now, peak atomic.Int32
	old := argonKey
	argonKey = func(pw, salt []byte, time_, mem uint32, threads uint8, n uint32) []byte {
		if c := now.Add(1); c > peak.Load() {
			peak.Store(c)
		}
		defer now.Add(-1)
		time.Sleep(20 * time.Millisecond)
		return old(pw, salt, 1, 8, 1, n) // cheap parameters: only the concurrency is under test
	}
	defer func() { argonKey = old }()
	hash, err := HashPassword("a password")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 40 {
		wg.Add(1)
		go func() { defer wg.Done(); VerifyPassword(hash, "guess") }()
	}
	wg.Wait()
	if p := int(peak.Load()); p > maxConcurrentHashes {
		t.Fatalf("%d password hashes at once, want at most %d", p, maxConcurrentHashes)
	}
}

// Expired buckets are collected now and then, not on every new key: with
// many clients, scanning the whole table each time is quadratic.
func TestLimiterCollectsGarbageNowAndThen(t *testing.T) {
	l := NewLimiter(60, 30)
	at := time.Unix(1_000_000, 0)
	l.now = func() time.Time { return at }
	for i := range 30_000 {
		l.Allow(fmt.Sprint(i))
	}
	if l.gcRuns > 1 {
		t.Fatalf("garbage collected %d times for 30,000 new keys at one moment", l.gcRuns)
	}
	// Later, idle buckets do go.
	at = at.Add(10 * time.Minute)
	l.Allow("late")
	if len(l.buckets) > 2 {
		t.Fatalf("%d buckets left after they all went idle", len(l.buckets))
	}
}
