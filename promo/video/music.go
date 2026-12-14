// The promo video's music, made here note by note, so that nobody else's rights are in it: no samples, only
// oscillators, noise, filters and echo. It is written to the film's own scenes (beats at 111 a minute, the film
// starts on beat 0). Standard library only:
//
//	go run promo/video/music.go OUT.wav
package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand"
	"os"
)

const (
	rate  = 48000
	bpm   = 111.0
	beat  = 60 / bpm
	drop  = 23.0  // "With KeptBox": the drums come in
	back  = 95.0  // "Written in Go": they are back
	rush  = 114.0 // the last rush of pictures, with no voice
	last  = 122.0 // the last hit, which rings out
	total = 136.0
)

type stereo struct{ l, r []float64 }

func track() stereo {
	n := at(total)
	return stereo{make([]float64, n), make([]float64, n)}
}
func (s stereo) add(i int, v, pan float64) { // pan -1 to 1
	if i >= 0 && i < len(s.l) {
		s.l[i] += v * math.Sqrt((1-pan)/2) * 1.414
		s.r[i] += v * math.Sqrt((1+pan)/2) * 1.414
	}
}
func (s stereo) mix(o stereo, g float64) {
	for i := range s.l {
		s.l[i] += o.l[i] * g
		s.r[i] += o.r[i] * g
	}
}

func hz(midi float64) float64 { return 440 * math.Pow(2, (midi-69)/12) }
func at(b float64) int        { return int(b * beat * rate) }

// A saw without the harshness of a plain one (polyBLEP).
func saw(ph, inc float64) float64 {
	v := 2*ph - 1
	if ph < inc {
		t := ph / inc
		v -= t + t - t*t - 1
	} else if ph > 1-inc {
		t := (ph - 1) / inc
		v -= t*t + t + t + 1
	}
	return v
}

// A low-pass that can ring a little (state variable, stable at any setting).
type filter struct{ a, b float64 }

func (f *filter) low(x, cut, q float64) float64 {
	g := math.Tan(math.Pi * math.Min(cut, rate*0.45) / rate)
	k := 1 / q
	a1 := 1 / (1 + g*(g+k))
	v3 := x - f.b
	v1 := a1*f.a + g*a1*v3
	v2 := f.b + g*v1
	f.a, f.b = 2*v1-f.a, 2*v2-f.b
	return v2
}
func (f *filter) band(x, cut, q float64) float64 {
	g := math.Tan(math.Pi * math.Min(cut, rate*0.45) / rate)
	k := 1 / q
	a1 := 1 / (1 + g*(g+k))
	v3 := x - f.b
	v1 := a1*f.a + g*a1*v3
	v2 := f.b + g*v1
	f.a, f.b = 2*v1-f.a, 2*v2-f.b
	return v1 * k
}

var rnd = rand.New(rand.NewSource(7))

func noise() float64 { return rnd.Float64()*2 - 1 }

// Several saws a little apart, wide, through a filter that closes after the start.
func saws(out stereo, b, beats, midi, gain, from, to, fall, attack, release float64, n int, spread float64) {
	start, hold := at(b), int(beats*beat*rate)
	tail := int(release * rate)
	var fl, fr filter
	ph := make([]float64, n)
	for i := range ph {
		ph[i] = rnd.Float64()
	}
	for i := 0; i < hold+tail; i++ {
		t := float64(i) / rate
		l, r := 0.0, 0.0
		for k := range ph {
			d := 0.0
			if n > 1 {
				d = (float64(k)/float64(n-1)*2 - 1)
			}
			inc := hz(midi+d*spread) / rate
			ph[k] += inc
			if ph[k] >= 1 {
				ph[k]--
			}
			v := saw(ph[k], inc)
			l += v * (1 - 0.7*d)
			r += v * (1 + 0.7*d)
		}
		env := math.Min(1, t/attack)
		if i > hold {
			env *= math.Exp(-float64(i-hold) / rate / release * 4)
		}
		cut := to + (from-to)*math.Exp(-t/fall)
		g := gain * env / math.Sqrt(float64(n))
		if j := start + i; j >= 0 && j < len(out.l) {
			out.l[j] += fl.low(l, cut, 0.9) * g
			out.r[j] += fr.low(r, cut, 0.9) * g
		}
	}
}

// A bell-like pluck: a sine bent by another, both dying away.
func bell(out stereo, b, midi, gain, pan, length float64) {
	f := hz(midi)
	for i := 0; i < int(length*4*rate); i++ {
		t := float64(i) / rate
		v := math.Sin(2*math.Pi*f*t + 2.2*math.Exp(-t*9)*math.Sin(2*math.Pi*f*2*t))
		v += 0.35 * math.Exp(-t*14) * math.Sin(2*math.Pi*f*4*t)
		out.add(at(b)+i, v*gain*math.Exp(-t/length)*math.Min(1, t/0.002), pan)
	}
}

func kick(out stereo, b, gain float64, soft bool) {
	ph := 0.0
	for i := 0; i < int(0.42*rate); i++ {
		t := float64(i) / rate
		f := 47 + 120*math.Exp(-t*38)
		ph += f / rate
		v := math.Sin(2*math.Pi*ph) * math.Exp(-t*7.5)
		if !soft {
			v += 0.5*math.Exp(-t*260)*noise() + 0.25*math.Sin(2*math.Pi*ph*2)*math.Exp(-t*30)
		}
		out.add(at(b)+i, math.Tanh(v*1.6)*gain, 0)
	}
}

func clap(out stereo, b, gain float64) {
	var f, g filter
	for i := 0; i < int(0.32*rate); i++ {
		t := float64(i) / rate
		e := math.Exp(-t * 17)
		for _, d := range []float64{0, 0.011, 0.023} { // a few hands, not all at once
			if t >= d && t < d+0.011 {
				e = math.Max(e, math.Exp(-(t-d)*160))
			}
		}
		out.add(at(b)+i, f.band(noise(), 1500, 0.9)*e*gain*1.5, -0.12)
		out.add(at(b)+i, g.band(noise(), 2400, 0.8)*e*gain*1.2, 0.12)
	}
}

func hat(out stereo, b, gain, length, pan float64) {
	var f filter
	for i := 0; i < int(length*6*rate); i++ {
		t := float64(i) / rate
		x := noise()
		out.add(at(b)+i, (x-f.low(x, 7500, 0.7))*math.Exp(-t/length)*gain, pan)
	}
}

func snare(out stereo, b, gain float64) {
	var f filter
	for i := 0; i < int(0.2*rate); i++ {
		t := float64(i) / rate
		out.add(at(b)+i, (f.band(noise(), 2800, 0.6)*1.3*math.Exp(-t*24)+0.5*math.Sin(2*math.Pi*195*t)*math.Exp(-t*32))*gain, 0)
	}
}

func crash(out stereo, b, gain float64) {
	var f, g filter
	for i := 0; i < int(3.2*rate); i++ {
		t := float64(i) / rate
		x, y := noise(), noise()
		e := gain * math.Exp(-t*1.7)
		if j := at(b) + i; j < len(out.l) {
			out.l[j] += (x - f.low(x, 4200, 0.7)) * e
			out.r[j] += (y - g.low(y, 4200, 0.7)) * e
		}
	}
}

// Noise and a tone that climb until beat `to`, and stop there.
func riser(out stereo, from, to, gain float64) {
	var f, g filter
	n, ph := at(to)-at(from), 0.0
	for i := 0; i < n; i++ {
		x := float64(i) / float64(n)
		cut := 300 * math.Pow(26, x)
		e := gain * x * x
		ph += hz(57+24*x) / rate
		tone := 0.18 * saw(ph-math.Floor(ph), hz(57+24*x)/rate)
		out.l[at(from)+i] += (f.band(noise(), cut, 1.6)*1.6 + tone) * e
		out.r[at(from)+i] += (g.band(noise(), cut, 1.6)*1.6 + tone) * e
	}
}

func boom(out stereo, b, gain float64) {
	ph := 0.0
	for i := 0; i < int(2.2*rate); i++ {
		t := float64(i) / rate
		ph += (34 + 46*math.Exp(-t*5)) / rate
		out.add(at(b)+i, math.Tanh(1.5*math.Sin(2*math.Pi*ph))*math.Exp(-t*2)*gain*math.Min(1, t/0.004), 0)
	}
}

// A room: combs and all-passes, as Freeverb has them.
func room(in stereo) stereo {
	out := track()
	for ch, src := range [][]float64{in.l, in.r} {
		dst := out.l
		if ch == 1 {
			dst = out.r
		}
		for _, d := range []int{1215, 1293, 1390, 1476, 1548, 1623, 1695, 1760} {
			buf, p, low := make([]float64, d+ch*25), 0, 0.0
			for i, x := range src {
				y := buf[p]
				low = y*0.72 + low*0.28
				buf[p] = x*0.02 + low*0.86
				if p++; p == len(buf) {
					p = 0
				}
				dst[i] += y
			}
		}
		for _, d := range []int{605, 480, 371, 245} {
			buf, p := make([]float64, d+ch*25), 0
			for i, x := range dst {
				y := buf[p]
				buf[p] = x + y*0.5
				dst[i] = y - x
				if p++; p == len(buf) {
					p = 0
				}
			}
		}
	}
	return out
}

// An echo from side to side, three sixteenths apart.
func echo(in stereo) stereo {
	out := track()
	d := at(0.75)
	for i := d; i < len(in.l); i++ {
		out.l[i] = in.r[i-d]*0.5 + out.r[i-d]*0.42
		out.r[i] = in.l[i-d]*0.5 + out.l[i-d]*0.42
	}
	return out
}

type bar struct {
	b, beats float64
	bass     float64
	notes    []float64
}

func main() {
	f := bar{bass: 41, notes: []float64{53, 57, 60, 67}}
	g := bar{bass: 43, notes: []float64{55, 59, 62, 67}}
	a := bar{bass: 45, notes: []float64{57, 60, 64, 67}}
	c := bar{bass: 36, notes: []float64{55, 60, 64, 67}}
	var bars []bar
	put := func(b, beats float64, chord bar) { chord.b, chord.beats = b, beats; bars = append(bars, chord) }
	put(0, 3, a)
	for i, ch := range []bar{f, g, a, c, g} {
		put(3+4*float64(i), 4, ch)
	}
	for i := 0; i < 12; i++ { // the first half, from the drums on
		put(drop+4*float64(i), 4, []bar{f, g, a, c}[i%4])
	}
	for i, ch := range []bar{a, f, c, g, a, g} { // the vault and the family, quieter
		put(71+4*float64(i), 4, ch)
	}
	for i, ch := range []bar{f, g, a, c} {
		put(back+4*float64(i), 4, ch)
	}
	put(111, 3, g)
	put(rush, 4, f)
	put(rush+4, 4, g)

	drums, bass, music, lead, fx := track(), track(), track(), track(), track()
	var kicks []float64
	thump := func(b, gain float64, soft bool) { kick(drums, b, gain, soft); kicks = append(kicks, b) }

	// Which parts play on a beat.
	loud := func(b float64) bool { return (b >= 27 && b < 35) || b >= rush }             // no voice: all of it
	full := func(b float64) bool { return b >= drop && b < 71 || b >= back && b < last } // drums, bass and all
	quiet := func(b float64) bool { return b >= 71 && b < back }                         // the vault, the family
	for b := 0.0; b < last; b++ {
		switch {
		case b < 19:
			thump(b, 0.42, true)
		case b < 21: // the build: quicker and quicker
			thump(b, 0.5, true)
		case full(b):
			thump(b, 0.95, false)
			if b == rush+6 || b == rush+7 {
				thump(b+0.5, 0.8, false)
			}
		case quiet(b) && b < 91 && math.Mod(b-71, 2) == 0:
			thump(b, 0.6, true)
		}
		if full(b) {
			if math.Mod(b-drop, 2) == 1 && b < rush || b > rush && math.Mod(b-rush, 2) == 1 {
				clap(drums, b, 0.62)
			}
			hat(drums, b+0.5, 0.30, 0.045, 0.1)
			for _, s := range []float64{0, 0.25, 0.75} {
				hat(drums, b+s, 0.11+0.05*rnd.Float64(), 0.016, -0.25)
			}
			if math.Mod(b-drop, 8) == 7 && b < rush { // a small turn at the end of every second bar
				snare(drums, b+0.75, 0.25)
			}
		} else if b >= 6 && b < 21 {
			hat(drums, b+0.5, 0.13, 0.02, 0.3)
			hat(drums, b+0.25, 0.06, 0.012, -0.3)
			hat(drums, b+0.75, 0.06, 0.012, -0.3)
		} else if b >= 84 && b < back {
			hat(drums, b+0.5, 0.15, 0.025, 0.25)
		}
	}
	for s := 0.0; s < 4; s += 0.25 { // rolls into the two places where the drums come in
		if s < 3.5 {
			snare(drums, 19+s, 0.06+0.07*s)
			snare(drums, back-4+s, 0.05+0.07*s)
		}
	}
	for s := 0.0; s < 2; s += 0.25 {
		snare(drums, last-2+s, 0.16+0.14*s)
	}
	riser(fx, 15, drop-0.25, 0.5)
	riser(fx, back-5, back-0.25, 0.45)
	riser(fx, rush+3, last-0.1, 0.4)
	for _, b := range []float64{drop, 27, back, rush, last} {
		crash(fx, b, 0.22)
		boom(fx, b, 0.5)
	}
	crash(fx, 35, 0.1)
	crash(fx, 71, 0.1)

	for _, x := range bars {
		for k := 0.0; k < x.beats*4; k++ {
			b := x.b + k/4
			step := int(k)
			note := x.notes[[]int{0, 2, 1, 3, 2, 1, 3, 2, 0, 3, 1, 2, 3, 1, 2, 3}[step%16]]
			switch { // the arpeggio, all the way through, opening up as the film does
			case b < drop:
				open := 700 + 2300*b/drop
				saws(music, b, 0.2, note+12, 0.17, open*1.8, open*0.5, 0.07, 0.002, 0.12, 2, 0.06)
			case quiet(b):
				if step%2 == 0 {
					bell(lead, b, note+12, 0.10, 0.35*math.Sin(b*1.7), 0.28)
				}
			default:
				g, o := 0.14, 3200.0
				if loud(b) {
					g, o = 0.17, 6000
				}
				saws(music, b, 0.2, note+12, g, o, 600, 0.06, 0.002, 0.1, 3, 0.09)
			}
		}
		// Long chords: far back under the voice, wide open where nobody talks.
		for _, n := range x.notes {
			switch {
			case x.b < drop:
				saws(music, x.b, x.beats, n, 0.07, 500, 500+40*x.b, 1, 0.25, 0.5, 5, 0.12)
			case quiet(x.b):
				saws(music, x.b, x.beats, n, 0.10, 900, 900, 1, 0.3, 0.6, 5, 0.12)
			case loud(x.b):
				saws(music, x.b, x.beats, n, 0.15, 5200, 3000, 0.8, 0.01, 0.25, 7, 0.17)
				saws(music, x.b, x.beats, n+12, 0.08, 6000, 3500, 0.8, 0.01, 0.25, 7, 0.17)
			default:
				saws(music, x.b, x.beats, n, 0.10, 2600, 1300, 0.5, 0.02, 0.3, 5, 0.14)
				if x.b >= back {
					saws(music, x.b, x.beats, n+12, 0.04, 3000, 2000, 0.5, 0.02, 0.3, 5, 0.14)
				}
			}
		}
		// The bass: off the beat with the drums, one long note without.
		for k := 0.0; k < x.beats*2; k++ {
			b := x.b + k/2
			if full(b) {
				g := 0.30
				if int(k)%2 == 0 {
					g = 0.17 // under the kick
				}
				saws(bass, b, 0.36, x.bass, g, 1400, 260, 0.09, 0.003, 0.05, 2, 0.05)
				for i := 0; i < at(0.45); i++ {
					t := float64(i) / rate
					bass.add(at(b)+i, math.Sin(2*math.Pi*hz(x.bass)*t)*g*0.9*math.Min(1, t/0.004)*math.Min(1, (0.45*beat-t)/0.02), 0)
				}
			}
		}
		if !full(x.b) && x.b >= 3 && x.b != 19 {
			for i := 0; i < int(x.beats*beat*rate); i++ {
				t := float64(i) / rate
				bass.add(at(x.b)+i, math.Sin(2*math.Pi*hz(x.bass)*t)*0.16*math.Min(1, t/0.05)*math.Min(1, (x.beats*beat-t)/0.08), 0)
			}
		}
	}

	// The tune, where nobody talks: two bars, and again an octave up at the end.
	tune := []float64{81, 0, 79, 76, 0, 79, 81, 0, 84, 0, 81, 79, 0, 76, 79, 74}
	for i, n := range tune {
		if n == 0 {
			continue
		}
		for _, from := range []float64{27, rush} {
			b := from + float64(i)/2
			saws(lead, b, 0.42, n, 0.15, 7000, 2600, 0.12, 0.003, 0.14, 3, 0.10)
			bell(lead, b, n, 0.13, 0, 0.25)
			if from == rush {
				bell(lead, b, n+12, 0.07, 0.2, 0.2)
			}
		}
	}
	for i, n := range []float64{76, 79, 81, 79, 84} { // a few bells over the family
		bell(lead, 84+float64(i)*1.5, n, 0.11, 0.3-0.15*float64(i), 0.6)
	}

	// The last hit: the home chord, wide, ringing.
	for _, n := range []float64{48, 55, 60, 64, 67, 74} {
		saws(music, last, 2.2, n, 0.17, 6500, 500, 0.7, 0.004, 1.8, 7, 0.16)
		bell(lead, last, n+12, 0.09, 0, 1.3)
	}
	kick(drums, last, 1, false)

	// The chords and the bass make room for the kick.
	duck := func(s stereo, depth float64) {
		for _, b := range kicks {
			if b < drop {
				continue
			}
			for i := 0; i < int(0.36*rate); i++ {
				t := float64(i) / rate
				g := 1 - depth*math.Exp(-math.Pow(t/0.13, 2))
				if j := at(b) + i; j < len(s.l) {
					s.l[j] *= g
					s.r[j] *= g
				}
			}
		}
	}
	duck(music, 0.6)
	duck(bass, 0.7)

	send := track()
	send.mix(music, 0.35)
	send.mix(lead, 0.6)
	send.mix(drums, 0.06)
	send.mix(fx, 0.4)
	around := track()
	around.mix(music, 0.22)
	around.mix(lead, 0.5)

	out, wet := track(), room(send)
	parts := []struct {
		name string
		s    stereo
		gain float64
	}{{"drums", drums, 0.52}, {"bass", bass, 0.42}, {"music", music, 0.64}, {"lead", lead, 0.66}, {"fx", fx, 0.42}, {"echo", echo(around), 0.34}, {"room", wet, 0.9}}
	for _, p := range parts {
		out.mix(p.s, p.gain)
	}
	// The whole of it grows with the film: held back before the drums, again for the vault, open at the end.
	level := func(b float64) float64 {
		at := [][2]float64{{0, 0.5}, {15, 0.62}, {22.9, 0.8}, {23, 1}, {70.5, 1}, {71.5, 0.72}, {88, 0.72}, {94.9, 0.85}, {95, 1}, {rush - 0.1, 1}, {rush, 1.15}, {total, 1.15}}
		for i := 1; i < len(at); i++ {
			if b < at[i][0] {
				x := (b - at[i-1][0]) / (at[i][0] - at[i-1][0])
				return at[i-1][1] + x*(at[i][1]-at[i-1][1])
			}
		}
		return at[len(at)-1][1]
	}
	for i := range out.l {
		g := level(float64(i) / rate / beat)
		out.l[i] *= g
		out.r[i] *= g
	}
	if len(os.Args) > 2 { // any second word: how loud each part is, scene by scene
		for _, p := range parts {
			fmt.Printf("%-6s", p.name)
			for _, r := range [][2]float64{{0, 15}, {15, 23}, {27, 35}, {35, 71}, {71, 84}, {84, 95}, {95, 114}, {114, 122}, {122, 130}} {
				e := 0.0
				for i := at(r[0]); i < at(r[1]); i++ {
					e += p.s.l[i]*p.s.l[i] + p.s.r[i]*p.s.r[i]
				}
				fmt.Printf("%7.1f", 10*math.Log10(e/2/float64(at(r[1])-at(r[0]))*p.gain*p.gain+1e-12))
			}
			fmt.Println()
		}
	}

	peak := 0.0
	for _, ch := range [][]float64{out.l, out.r} {
		prev, hp := 0.0, 0.0
		for i, x := range ch { // nothing below what a speaker can give, then gently rounded off
			hp = 0.9965 * (hp + x - prev)
			prev = x
			ch[i] = math.Tanh(hp * 1.1)
			peak = math.Max(peak, math.Abs(ch[i]))
		}
	}
	file, err := os.Create(os.Args[1])
	if err != nil {
		panic(err)
	}
	w := bufio.NewWriter(file)
	n := len(out.l)
	w.WriteString("RIFF")
	binary.Write(w, binary.LittleEndian, uint32(36+n*4))
	w.WriteString("WAVEfmt ")
	binary.Write(w, binary.LittleEndian, []uint32{16, 1 | 2<<16, rate, rate * 4, 4 | 16<<16})
	w.WriteString("data")
	binary.Write(w, binary.LittleEndian, uint32(n*4))
	for i := range out.l {
		binary.Write(w, binary.LittleEndian, [2]int16{int16(out.l[i] / peak * 30000), int16(out.r[i] / peak * 30000)})
	}
	if err := w.Flush(); err != nil {
		panic(err)
	}
	if err := file.Close(); err != nil {
		panic(err)
	}
	fmt.Printf("%s: %.2f s, %g a minute, the drums at %.3f s, the last hit at %.3f s, peak before %.2f\n", os.Args[1], total*beat, bpm, drop*beat, last*beat, peak)
}
