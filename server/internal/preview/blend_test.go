package preview

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"slices"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// blendOf is the beginning of a .blend file as Blender writes it: the header, one block for the scene (REND), and the small
// picture (TEST), its rows from the bottom up. header is what the file says of itself.
func blendOf(header string, w, h int, rgba []byte) []byte {
	var o binary.AppendByteOrder = binary.LittleEndian
	if bytes.Contains([]byte(header[7:]), []byte("V")) {
		o = binary.BigEndian
	}
	b := []byte(header)
	block := func(code string, body []byte) {
		b = append(b, code...)
		switch {
		case len(header) > 12: // since Blender 5.0
			b = o.AppendUint32(b, 0)
			b = o.AppendUint64(b, 1)
			b = o.AppendUint64(b, uint64(len(body)))
			b = o.AppendUint64(b, 1)
		default:
			b = o.AppendUint32(b, uint32(len(body)))
			if header[7] == '-' {
				b = o.AppendUint64(b, 1)
			} else {
				b = o.AppendUint32(b, 1)
			}
			b = o.AppendUint32(b, 0)
			b = o.AppendUint32(b, 1)
		}
		b = append(b, body...)
	}
	block("REND", make([]byte, 72))
	pic := o.AppendUint32(nil, uint32(w))
	pic = o.AppendUint32(pic, uint32(h))
	block("TEST", append(pic, rgba...))
	block("GLOB", make([]byte, 900))
	return b
}

func TestThePictureInsideABlendFile(t *testing.T) {
	red, blue := []byte{255, 0, 0, 255}, []byte{0, 0, 255, 255}
	rgba := append(append(bytes.Clone(red), red...), append(bytes.Clone(blue), blue...)...) // red at the bottom, blue at the top
	gz := func(b []byte) []byte {
		var o bytes.Buffer
		w := gzip.NewWriter(&o)
		w.Write(b)
		w.Close()
		return o.Bytes()
	}
	zst := func(b []byte) []byte {
		w, err := zstd.NewWriter(nil)
		if err != nil {
			t.Fatal(err)
		}
		return w.EncodeAll(b, nil)
	}
	for name, file := range map[string][]byte{
		"64 bits":            blendOf("BLENDER-v405", 2, 2, rgba),
		"32 bits":            blendOf("BLENDER_v249", 2, 2, rgba),
		"high byte first":    blendOf("BLENDER-V260", 2, 2, rgba),
		"since Blender 5.0":  blendOf("BLENDER17-01v0500", 2, 2, rgba),
		"packed as before 3": gz(blendOf("BLENDER-v280", 2, 2, rgba)),
		"packed since 3.0":   zst(blendOf("BLENDER-v405", 2, 2, rgba)),
		"packed, 5.0":        zst(blendOf("BLENDER17-01v0500", 2, 2, rgba)),
	} {
		got := BlendPicture(bytes.NewReader(file))
		img, err := png.Decode(bytes.NewReader(got))
		if err != nil {
			t.Errorf("%s: %v (%d bytes)", name, err, len(got))
			continue
		}
		at := func(y int) color.RGBA { return color.RGBAModel.Convert(img.At(0, y)).(color.RGBA) }
		if img.Bounds() != image.Rect(0, 0, 2, 2) || at(0) != (color.RGBA{0, 0, 255, 255}) || at(1) != (color.RGBA{255, 0, 0, 255}) {
			t.Errorf("%s: %v, top %v, bottom %v", name, img.Bounds(), at(0), at(1))
		}
	}
}

// Anyone's file is read: one that is cut off, that says it is huge, or that is no such file gives no picture, and takes no memory.
// Each scene of a file has a block of its own before the picture, and a film's file has dozens of them.
func TestTheBlendPictureOfAFileWithManyScenes(t *testing.T) {
	for _, header := range []string{"BLENDER_v279", "BLENDER-V280", "BLENDER-v405", "BLENDER17-01v0500"} {
		whole := blendOf(header, 2, 2, bytes.Repeat([]byte{255, 0, 0, 255}, 4))
		at := bytes.Index(whole, []byte("TEST"))
		scene := whole[len(header):at]
		many := slices.Concat(whole[:at], bytes.Repeat(scene, 200), whole[at:])
		if len(scene) == 0 || BlendPicture(bytes.NewReader(many)) == nil {
			t.Errorf("%s: no picture after 201 scenes", header)
		}
		// Behind what the whole file has in common there is none any more.
		late := slices.Concat(whole[:at], bytes.Replace(scene, []byte("REND"), []byte("GLOB"), 1), whole[at:])
		if BlendPicture(bytes.NewReader(late)) != nil {
			t.Errorf("%s: read on behind the head of the file", header)
		}
	}
}

func TestABlendFileWithNoPictureToShow(t *testing.T) {
	whole := blendOf("BLENDER-v405", 2, 2, make([]byte, 16))
	none := bytes.Replace(whole, []byte("TEST"), []byte("DATA"), 1)
	huge := bytes.Clone(whole)
	at := bytes.Index(huge, []byte("TEST")) + 24
	binary.LittleEndian.PutUint32(huge[at:], 1<<30)
	negative := bytes.Clone(whole)
	binary.LittleEndian.PutUint32(negative[at:], 1<<31)
	endless := bytes.Clone(whole)
	binary.LittleEndian.PutUint32(endless[12+4:], 1<<31-1) // the block before it says it is 2 GB
	for name, file := range map[string][]byte{
		"none": none, "huge": huge, "negative": negative, "a block that never ends": endless, "empty": nil, "only its header": whole[:12],
		"cut off": whole[:at+12], "another file": []byte("PK\x03\x04 something else altogether"), "header of nothing known": []byte("BLENDER99-77x"),
		"broken packing": append([]byte{0x28, 0xb5, 0x2f, 0xfd}, make([]byte, 50)...),
	} {
		if got := BlendPicture(bytes.NewReader(file)); got != nil {
			t.Errorf("%s: %d bytes", name, len(got))
		}
	}
	if n := testing.AllocsPerRun(5, func() { BlendPicture(bytes.NewReader(huge)) }); n > 200 {
		t.Errorf("%v allocations", n)
	}
}

func FuzzBlendPicture(f *testing.F) {
	f.Add(blendOf("BLENDER-v405", 2, 2, make([]byte, 16)))
	f.Add(blendOf("BLENDER17-01v0500", 2, 2, make([]byte, 16)))
	f.Fuzz(func(t *testing.T, b []byte) {
		if got := BlendPicture(bytes.NewReader(b)); got != nil {
			if _, err := png.DecodeConfig(bytes.NewReader(got)); err != nil {
				t.Fatal(err)
			}
		}
	})
}
