package backup

import (
	"testing"
	"time"
)

func TestTheNightlyRunIsAtTheHourChosen(t *testing.T) {
	at := func(day, h, m int) time.Time { return time.Date(2026, 11, day, h, m, 0, 0, time.Local) }
	for _, c := range []struct {
		now  time.Time
		want time.Time
	}{
		{at(16, 2, 59), at(15, 3, 0)}, // before the hour: the night before's
		{at(16, 3, 0), at(16, 3, 0)},
		{at(16, 3, 1), at(16, 3, 0)},
		{at(16, 23, 0), at(16, 3, 0)},
	} {
		if got := Slot(c.now, 3); !got.Equal(c.want) {
			t.Fatalf("Slot(%v) = %v, want %v", c.now, got, c.want)
		}
	}
	if got := Slot(at(1, 1, 0), 3); !got.Equal(time.Date(2026, 10, 31, 3, 0, 0, 0, time.Local)) {
		t.Fatalf("across a month: %v", got)
	}
}
