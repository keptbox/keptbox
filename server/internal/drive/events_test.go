package drive

import (
	"testing"
	"time"
)

func TestForHowLongNothingChanged(t *testing.T) {
	h := newHub()
	h.born = time.Now().Add(-time.Hour)
	h.last["alice"] = time.Now().Add(-time.Minute)
	near := func(got, want time.Duration) bool { return got >= want && got < want+10*time.Second }
	if q := h.Quiet("bob"); !near(q, time.Hour) {
		t.Errorf("nothing ever: %v", q)
	}
	if q := h.Quiet("bob", "alice"); !near(q, time.Minute) {
		t.Errorf("one of two: %v", q)
	}
	h.publish("bob")
	if q := h.Quiet("bob", "alice"); !near(q, 0) {
		t.Errorf("just now: %v", q)
	}
	if q := h.Quiet("alice"); !near(q, time.Minute) {
		t.Errorf("another's change is not theirs: %v", q)
	}
}
