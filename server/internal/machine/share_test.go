package machine

import "testing"

func TestEachProgramsShareOfTheMemory(t *testing.T) {
	const mb, gb = 1 << 20, 1 << 30
	for _, c := range []struct {
		memory int64
		atOnce int
		want   int64
	}{
		{0, 4, gb},            // not known
		{gb, 2, 384 * mb},     // a small Raspberry Pi: a 4K film still gets its picture
		{4 * gb, 4, 512 * mb}, //
		{16 * gb, 8, gb},      //
		{64 * gb, 4, gb},      // no more than an 8K film needs
		{8 * gb, 0, gb},       // nonsense for a number
	} {
		if got := share(c.memory, c.atOnce); got != c.want {
			t.Errorf("%d MB, %d at once: %d MB, not %d", c.memory/mb, c.atOnce, got/mb, c.want/mb)
		}
	}
}
