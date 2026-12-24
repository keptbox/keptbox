package drive

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"testing"
)

func aFilm(n int) []byte {
	b := append([]byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"), bytes.Repeat([]byte{7}, n)...)
	return b
}

func aJPEG(xmp string) []byte {
	seg := append([]byte("http://ns.adobe.com/xap/1.0/\x00"), xmp...)
	b := []byte{0xff, 0xd8, 0xff, 0xe1, 0, 0}
	binary.BigEndian.PutUint16(b[4:], uint16(len(seg)+2))
	b = append(b, seg...)
	return append(b, append(bytes.Repeat([]byte{3}, 5000), 0xff, 0xd9)...)
}

// samsungEnd is what Samsung puts behind a picture: the things, then the list of them.
func samsungEnd(film []byte) []byte {
	le := binary.LittleEndian
	thing := func(name string, data []byte) []byte {
		b := le.AppendUint32([]byte{0, 0, 0x30, 0x0a}, uint32(len(name)))
		return append(append(b, name...), data...)
	}
	a, m := thing("Image_UTC_Data", []byte("1670000000000")), thing("MotionPhoto_Data", film)
	out := append(append([]byte{}, a...), m...)
	list := le.AppendUint32(le.AppendUint32([]byte("SEFH"), 107), 2)
	for _, e := range [][2]int{{len(out), len(a)}, {len(m), len(m)}} {
		list = le.AppendUint32(le.AppendUint32(append(list, 0, 0, 0x30, 0x0a), uint32(e[0])), uint32(e[1]))
	}
	out = append(out, list...)
	return append(le.AppendUint32(out, uint32(len(list))), "SEFT"...)
}

func TestMotionFindsTheFilmPhonesPutInAPhoto(t *testing.T) {
	film := aFilm(3000)
	google := `<Container:Item Item:Mime="image/jpeg" Item:Semantic="Primary" Item:Length="0" Item:Padding="0"/>` +
		`<Container:Item Item:Mime="image/jpeg" Item:Semantic="GainMap" Item:Length="900"/>` +
		`<Container:Item Item:Mime="video/mp4" Item:Semantic="MotionPhoto" Item:Length="%d" Item:Padding="0"/>`
	join := func(p ...[]byte) []byte { return bytes.Join(p, nil) }
	for name, file := range map[string][]byte{
		"google":        join(aJPEG(fmt.Sprintf(google, len(film))), make([]byte, 900), film),
		"google, older": join(aJPEG(fmt.Sprintf(`GCamera:MicroVideo="1" GCamera:MicroVideoOffset="%d"`, len(film))), film),
		"samsung":       join(aJPEG(""), samsungEnd(film)),
		"heic":          join(box("ftyp", []byte("heic\x00\x00\x00\x00mif1heic")), box("meta", make([]byte, 700)), box("mdat", make([]byte, 9000)), box("mpvd", film)),
	} {
		at, n, err := Motion(bytes.NewReader(file), int64(len(file)))
		if err != nil || !bytes.Equal(file[at:at+n], film) {
			t.Errorf("%s: at %d, %d bytes, %v", name, at, n, err)
		}
	}
	// The film before something else.
	between := join(aJPEG(fmt.Sprintf(`<Container:Item Item:Semantic="MotionPhoto" Item:Length="%d" Item:Padding="4"/><Container:Item Item:Semantic="Depth" Item:Length="100"/>`, len(film))), film, make([]byte, 104))
	if at, n, err := Motion(bytes.NewReader(between), int64(len(between))); err != nil || !bytes.Equal(between[at:at+n], film) {
		t.Errorf("not the last: %d %d %v", at, n, err)
	}
}

func TestMotionBelievesNothingTheFileSays(t *testing.T) {
	film := aFilm(3000)
	bad := samsungEnd(film)
	cut := append(aJPEG(""), bad[:len(bad)-300]...)
	huge := append([]byte{}, bad...)
	binary.LittleEndian.PutUint32(huge[len(huge)-8:], 1<<31)
	many := samsungEnd(film)
	binary.LittleEndian.PutUint32(many[bytes.LastIndex(many, []byte("SEFH"))+8:], 1<<32-1)
	for name, file := range map[string][]byte{
		"empty": {}, "short": {0xff, 0xd8}, "an ordinary photo": aJPEG("<x/>"),
		"longer than the file":    append(aJPEG(`MicroVideoOffset="999999999999"`), film...),
		"no film there":           append(aJPEG(`MicroVideoOffset="2000"`), make([]byte, 3000)...),
		"nothing long":            append(aJPEG(`Item:Item Semantic="MotionPhoto" Length="0">`), film...),
		"all of the file":         append(aJPEG(fmt.Sprintf(`MicroVideoOffset="%d"`, 1<<40)), film...),
		"samsung, cut":            cut,
		"samsung, a list of 2 GB": append(aJPEG(""), huge...),
		"a film alone":            film,
		"a box longer than told":  append(box("ftyp", []byte("heic")), 0xff, 0xff, 0xff, 0xff, 'm', 'p', 'v', 'd'),
		"boxes of nothing":        append(box("ftyp", []byte("heic")), make([]byte, 4000)...),
		"text":                    []byte("MotionPhoto_Data ftyp SEFT"),
	} {
		if at, n, err := Motion(bytes.NewReader(file), int64(len(file))); !errors.Is(err, ErrNotMotion) {
			t.Errorf("%s: at %d, %d bytes, %v", name, at, n, err)
		}
	}
	// A count that lies does not keep it from what is there.
	many = append(aJPEG(""), many...)
	if _, n, err := Motion(bytes.NewReader(many), int64(len(many))); err != nil || n != int64(len(film)) {
		t.Errorf("many: %d %v", n, err)
	}
}

func FuzzMotion(f *testing.F) {
	film := aFilm(300)
	f.Add(append(aJPEG(`<C:Item Semantic="MotionPhoto" Length="324"/>`), film...))
	f.Add(append(aJPEG(""), samsungEnd(film)...))
	f.Add(append(box("ftyp", []byte("heic")), box("mpvd", film)...))
	f.Fuzz(func(t *testing.T, b []byte) {
		at, n, err := Motion(bytes.NewReader(b), int64(len(b)))
		if err == nil && (at <= 0 || n < minFilm || at+n > int64(len(b))) {
			t.Fatalf("outside the file: %d %d of %d", at, n, len(b))
		}
	})
}
