package backup

import (
	"bytes"
	"io"
	"testing"
)

// What lies at the place may be changed by whoever keeps it. However it is cut, mixed or taken from elsewhere, it opens to what was sealed under that name or to nothing.
func FuzzSealedIsWholeOrNothing(f *testing.F) {
	k := Keys{bytes.Repeat([]byte{7}, 32)}
	sizes := []int{0, 1, 100, chunkSize - 1, chunkSize, chunkSize + 1, 2 * chunkSize, 2*chunkSize + 9}
	type sealed struct {
		name         string
		plain, bytes []byte
	}
	var all []sealed
	for i, n := range sizes {
		for _, name := range []string{"a", "b"} {
			plain := bytes.Repeat([]byte{byte(i + 1), name[0]}, n/2+1)[:n]
			var out bytes.Buffer
			if err := k.seal(&out, bytes.NewReader(plain), name); err != nil {
				f.Fatal(err)
			}
			if int64(out.Len()) != SealedSize(int64(n)) {
				f.Fatal(n, out.Len(), SealedSize(int64(n)))
			}
			all = append(all, sealed{name, plain, out.Bytes()})
		}
	}
	const whole = chunkSize + tagSize
	head := len(magic) + saltSize
	// Each step is three bytes: what is done, and with what.
	f.Add(uint8(0), []byte{})
	f.Add(uint8(12), []byte{1, 0, 1})          // a chunk of it twice
	f.Add(uint8(14), []byte{2, 1, 0})          // the last chunk away
	f.Add(uint8(10), []byte{3, 9, 0})          // the head of another
	f.Add(uint8(12), []byte{4, 0, 1})          // two chunks the other way round
	f.Add(uint8(6), []byte{5, 0, 3, 0, 40, 1}) // a bit
	f.Fuzz(func(t *testing.T, which uint8, steps []byte) {
		s := all[int(which)%len(all)]
		b := bytes.Clone(s.bytes)
		chunk := func(b []byte, i int) (from, to int) {
			from = min(head+i*whole, len(b))
			return from, min(from+whole, len(b))
		}
		for ; len(steps) >= 3 && len(b) > head; steps = steps[3:] {
			x, y := int(steps[1]), int(steps[2])
			n := (len(b) - head + whole - 1) / whole
			i, j := x%n, y%n
			a0, a1 := chunk(b, i)
			b0, b1 := chunk(b, j)
			switch steps[0] % 8 {
			case 0:
				b = b[:max(0, len(b)-1-x-y<<8)]
			case 1: // chunk i once more, before j
				b = bytes.Join([][]byte{b[:b0], bytes.Clone(b[a0:a1]), b[b0:]}, nil)
			case 2:
				b = bytes.Join([][]byte{b[:a0], b[a1:]}, nil)
			case 3:
				copy(b[:head], all[x%len(all)].bytes[:head])
			case 4:
				one, two := bytes.Clone(b[a0:a1]), bytes.Clone(b[b0:b1])
				if i < j {
					b = bytes.Join([][]byte{b[:a0], two, b[a1:b0], one, b[b1:]}, nil)
				}
			case 5:
				b[(x<<13|y<<3)%len(b)] ^= 1 << (y % 8)
			case 6:
				o := all[x%len(all)].bytes
				c0, c1 := chunk(o, y%3)
				b = bytes.Join([][]byte{b[:a0], o[c0:c1], b[a1:]}, nil)
			case 7:
				b = append(b, steps[1:3]...)
			}
		}
		for _, name := range []string{"a", "b"} {
			var out bytes.Buffer
			if err := k.open(&out, bytes.NewReader(b), name); err == nil && (name != s.name || !bytes.Equal(out.Bytes(), s.plain)) {
				t.Errorf("%s of %d bytes opens as %q with %d", s.name, len(s.plain), name, out.Len())
			} else if err != nil && name == s.name && bytes.Equal(b, s.bytes) {
				t.Errorf("as it was sealed: %v", err)
			}
		}
		if k.open(io.Discard, bytes.NewReader(b), "c") == nil {
			t.Error("opens under a name nothing has")
		}
	})
}
