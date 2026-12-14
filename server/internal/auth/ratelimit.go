package auth

import (
	"sync"
	"time"
)

// Limiter is a small in-memory token bucket per key (e.g. client IP), used to
// slow down password guessing without any external service.
type Limiter struct {
	mu      sync.Mutex
	rate    float64 // tokens per second
	burst   float64
	buckets map[string]*bucket
	now     func() time.Time
	lastGC  time.Time
	gcRuns  int // for tests
}

// gcEvery is how often idle buckets may be collected. Collecting scans the
// whole table, so doing it for every new key while many clients arrive would
// cost quadratic time under the lock.
const gcEvery = 10 * time.Second

// mostBuckets is how many keys are kept at most. Whoever has many addresses would else fill the memory, as a
// bucket not yet full is never collected.
var mostBuckets = 100_000

type bucket struct {
	tokens float64
	last   time.Time
}

func NewLimiter(perMinute, burst int) *Limiter {
	return &Limiter{rate: float64(perMinute) / 60, burst: float64(burst), buckets: map[string]*bucket{}, now: time.Now}
}

// NewSlowLimiter is for what should not add up over days: burst tries, and one more each time every has passed.
func NewSlowLimiter(every time.Duration, burst int) *Limiter {
	l := NewLimiter(0, burst)
	l.rate = 1 / every.Seconds()
	return l
}

// Allow takes one token for key and reports whether one was available.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) > 10_000 && now.Sub(l.lastGC) >= gcEvery {
			l.gc(now)
		}
		if len(l.buckets) >= mostBuckets {
			l.dropOne(now)
		}
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	b.tokens = min(l.burst, b.tokens+now.Sub(b.last).Seconds()*l.rate)
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// GiveBack returns a token Allow took, when what it was for turned out not to count. Taking it first and giving
// it back is what keeps many tries at the same moment from all passing before the first one is counted.
func (l *Limiter) GiveBack(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b, ok := l.buckets[key]; ok {
		b.tokens = min(l.burst, b.tokens+1)
	}
}

// dropOne makes room for a key: of a few, the one that has used the least. A flood of new keys then pushes out
// its own, not the one who has spent their tries.
func (l *Limiter) dropOne(now time.Time) {
	var key string
	most, seen := -1.0, 0
	for k, b := range l.buckets {
		if tokens := b.tokens + now.Sub(b.last).Seconds()*l.rate; tokens > most {
			key, most = k, tokens
		}
		if seen++; seen == 16 {
			break
		}
	}
	delete(l.buckets, key)
}

func (l *Limiter) gc(now time.Time) {
	l.gcRuns++
	l.lastGC = now
	full := time.Duration(l.burst/l.rate) * time.Second
	for k, b := range l.buckets {
		if now.Sub(b.last) > full {
			delete(l.buckets, k)
		}
	}
}

// Available reports whether key has a token left, without taking it. Used
// to block a client only after it has failed too often.
func (l *Limiter) Available(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		return true
	}
	return min(l.burst, b.tokens+l.now().Sub(b.last).Seconds()*l.rate) >= 1
}
