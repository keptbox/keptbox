package ids

import (
	"bytes"
	"sync"
	"testing"

	"github.com/oklog/ulid/v2"
)

// The library's own numbers come from a generator that begins in one of about two billion places: whoever saw one number
// could work out where, and with it every number the server gives, also that of another person's upload through the same link.
func TestOneNumberDoesNotGiveAwayTheNext(t *testing.T) {
	compared := 0
	for i := 0; i < 100000 && compared < 5; i++ {
		ours, theirs := ulid.MustParseStrict(New()), ulid.Make()
		if ours.Time() != theirs.Time() {
			continue // in one millisecond numbers of one source follow each other
		}
		compared++
		if bytes.Equal(ours.Entropy()[:5], theirs.Entropy()[:5]) {
			t.Fatalf("%s and %s come from one source, the library's", ours, theirs)
		}
	}
	if compared == 0 {
		t.Fatal("never two in one millisecond")
	}
}

func TestNumbersAreInOrderAndNeverTheSame(t *testing.T) {
	last := ""
	for range 20000 {
		id := New()
		if id <= last || !Valid(id) {
			t.Fatalf("%q after %q", id, last)
		}
		last = id
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	all := map[string]bool{}
	for range 8 {
		wg.Go(func() {
			mine := make([]string, 5000)
			for i := range mine {
				mine[i] = New()
			}
			mu.Lock()
			defer mu.Unlock()
			for _, id := range mine {
				if all[id] {
					t.Errorf("%s twice", id)
				}
				all[id] = true
			}
		})
	}
	wg.Wait()
}
