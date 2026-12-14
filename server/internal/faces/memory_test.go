package faces

import "testing"

// The choice by memory (the owner, 2026-12-09): none on a small board, Light on a usual machine, ArcFace with
// 8 GB or more, as such machines report their memory (a little under what is written on them).
func TestTheChoiceFollowsTheMemory(t *testing.T) {
	const gb = int64(1) << 30
	for _, c := range []struct {
		memory int64
		want   string
	}{
		{0, Light},                // not known
		{1 * gb, Off},             // a 1 GB VPS
		{1900 << 20, Off},         // a 2 GB board, as it reports itself
		{2900 << 20, Light},       // a 3 GB one
		{3800 << 20, Light},       // a 4 GB Raspberry Pi
		{7 * gb, Light},           // a 7 GB machine
		{7800 << 20, ArcFaceName}, // an 8 GB machine, its graphics' share taken
		{16 * gb, ArcFaceName},
	} {
		if got := Recommended(c.memory); got != c.want {
			t.Errorf("Recommended(%d MB) = %q, want %q", c.memory>>20, got, c.want)
		}
	}
}
