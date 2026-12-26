package preview

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"image"
	"image/png"
	"io"

	"github.com/klauspost/compress/zstd"
)

const (
	blendSide = 1024    // the largest picture taken; Blender writes 128 or 256 a side
	blendRead = 8 << 20 // the picture stands at the beginning: no more of the file is unpacked to find it
)

// BlendPicture takes the small picture out of a .blend file that Blender put there when it was saved, as a PNG; nil where there
// is none. The scene itself is not read: only Blender can draw it (ADR 0111).
func BlendPicture(f io.Reader) []byte {
	in := bufio.NewReader(f)
	switch magic, _ := in.Peek(4); {
	case bytes.HasPrefix(magic, []byte{0x1f, 0x8b}):
		z, err := gzip.NewReader(in)
		if err != nil {
			return nil
		}
		in = bufio.NewReader(z)
	case bytes.Equal(magic, []byte{0x28, 0xb5, 0x2f, 0xfd}): // since Blender 3.0
		z, err := zstd.NewReader(in, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true), zstd.WithDecoderMaxWindow(blendRead))
		if err != nil {
			return nil
		}
		defer z.Close()
		in = bufio.NewReader(z)
	}
	r := io.LimitReader(in, blendRead)
	order, next := blendBlocks(r)
	if next == nil {
		return nil
	}
	for { // a block for each scene comes first, then the picture, then what the whole file has in common; it ends with r at the latest
		code, size := next()
		if code != "TEST" {
			if code == "" || code == "GLOB" || size < 0 {
				return nil
			}
			if n, err := io.CopyN(io.Discard, r, size); err != nil || n != size {
				return nil
			}
			continue
		}
		var side [2]uint32
		if binary.Read(r, order, &side) != nil || side[0] == 0 || side[1] == 0 || side[0] > blendSide || side[1] > blendSide || size < 8+4*int64(side[0])*int64(side[1]) {
			return nil
		}
		img := image.NewNRGBA(image.Rect(0, 0, int(side[0]), int(side[1])))
		for y := int(side[1]) - 1; y >= 0; y-- { // from the bottom up
			if _, err := io.ReadFull(r, img.Pix[y*img.Stride:][:img.Stride]); err != nil {
				return nil
			}
		}
		var out bytes.Buffer
		if png.Encode(&out, img) != nil {
			return nil
		}
		return out.Bytes()
	}
}

// blendBlocks reads the header, and says how to read what each block begins with: its name and its size. Three ways, for
// addresses of 32 and of 64 bits, and the one since Blender 5.0.
func blendBlocks(r io.Reader) (binary.ByteOrder, func() (string, int64)) {
	var h [12]byte
	if _, err := io.ReadFull(r, h[:]); err != nil || string(h[:7]) != "BLENDER" {
		return nil, nil
	}
	size, at, mark := 0, 4, h[8]
	switch h[7] {
	case '_':
		size = 20
	case '-':
		size = 24
	case '1': // "BLENDER17-01v0500"
		var more [5]byte
		if _, err := io.ReadFull(r, more[:]); err != nil || string(h[7:12]) != "17-01" {
			return nil, nil
		}
		size, at, mark = 32, 16, more[0]
	default:
		return nil, nil
	}
	var order binary.ByteOrder = binary.LittleEndian
	switch mark {
	case 'v':
	case 'V':
		order = binary.BigEndian
	default:
		return nil, nil
	}
	return order, func() (string, int64) {
		b := make([]byte, size)
		if _, err := io.ReadFull(r, b); err != nil {
			return "", 0
		}
		if size == 32 {
			return string(b[:4]), int64(order.Uint64(b[at:]))
		}
		return string(b[:4]), int64(int32(order.Uint32(b[at:])))
	}
}
