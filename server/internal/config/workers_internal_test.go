package config

import "testing"

func TestDefaultPreviewWorkers(t *testing.T) {
	const gib = int64(1) << 30
	for _, c := range []struct {
		cpus   int
		memory int64
		want   int
	}{
		// Not told how much memory, or little of it: half the cores, two to four.
		{1, 0, 1}, {2, 0, 2}, {4, 0, 2}, {6, 0, 3}, {8, 0, 4}, {16, 0, 4}, {64, 0, 4},
		{4, 2 * gib, 2}, {4, 4*gib - 1, 2},
		// Enough of it: four, never more than there are cores.
		{1, 8 * gib, 1}, {2, 8 * gib, 2}, {3, 4 * gib, 3}, {4, 4 * gib, 4}, {4, 16 * gib, 4}, {8, 6 * gib, 4}, {16, 6 * gib, 4},
		// A big machine: half the cores, up to eight.
		{8, 8 * gib, 4}, {12, 8 * gib, 6}, {16, 8*gib - 200<<20, 8}, {16, 64 * gib, 8}, {64, 64 * gib, 8},
	} {
		if got := defaultPreviewWorkers(c.cpus, c.memory); got != c.want {
			t.Errorf("%d CPUs, %d bytes: %d, want %d", c.cpus, c.memory, got, c.want)
		}
	}
}

func TestMemoryOf(t *testing.T) {
	for text, want := range map[string]int64{
		"MemTotal:       16273120 kB\nMemFree:  100 kB\n": 16273120 << 10,
		"Other: 1 kB\nMemTotal: 2048 kB\n":                2048 << 10,
		"":                                                0,
		"MemTotal:\n":                                     0,
		"MemTotal: lots kB\n":                             0,
		"MemTotal: -5 kB\n":                               0,
	} {
		if got := memoryOf(text); got != want {
			t.Errorf("%q: %d, want %d", text, got, want)
		}
	}
}
