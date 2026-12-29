package vaultdrop

import (
	"cmp"
	"context"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/bits"
	"sync/atomic"

	"github.com/zeebo/blake3"
)

// A sealed file: "KBV1", 16 bytes of file ID, 60 for a wrapped key (zeros here: the key goes in the name), then chunks of 1 MiB, each
// with AES-256-GCM under the file's own key, its place in the nonce and in the data that is signed along.
const (
	chunk       = 1 << 20
	tag         = 16
	idBytes     = 16
	headerBytes = 4 + idBytes + 12 + 32 + tag
)

var magic = []byte("KBV1")

// ErrChanged: the file is not what it was when its key was made.
var ErrChanged = errors.New("it changed while it was sent; the next pass sends it")

// padded is the size a file is sealed at, so that the server learns little from it (PADMÉ): paddedSize in the web app and the phone's.
func padded(size int64) int64 {
	l := max(size, 256)
	e := bits.Len64(uint64(l)) - 1
	s := bits.Len(uint(e))
	step := int64(1) << (e - s)
	return (l + step - 1) / step * step
}

func chunksOf(size int64) int64 { return max(1, (size+chunk-1)/chunk) }

func sealedSize(size int64) int64 {
	p := padded(size)
	return headerBytes + p + chunksOf(p)*tag
}

// Sealed is one file sealed under a key of its own. The key is bound to what the file was when it was made: the SHA-256 of each chunk is
// known before the first of them is sealed for the server, and a chunk is only ever sealed when it still is that. So the same key and place
// never seal two contents, however often the server has a piece sent again, and whatever becomes of the file meanwhile.
type Sealed struct {
	size   int64
	key    []byte
	id     []byte
	chunks [][sha256.Size]byte
	Plain  string // BLAKE3 of the file, hex
	Sum    string // BLAKE3 of the sealed file, hex: what the server must say it has
}

// Seal reads a file of this size through once, and gives it a key.
func Seal(ctx context.Context, f io.ReaderAt, size int64) (*Sealed, error) {
	s := &Sealed{size: size, key: random(32), id: random(idBytes)}
	plain, sum := blake3.New(), blake3.New()
	sum.Write(s.header())
	g := gcm(s.key)
	buf, out := make([]byte, chunk), make([]byte, 0, chunk+tag)
	for i := range chunksOf(padded(size)) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		own, whole, err := s.read(f, i, buf)
		if err != nil {
			return nil, err
		}
		plain.Write(own)
		s.chunks = append(s.chunks, sha256.Sum256(whole))
		sum.Write(s.sealChunk(g, i, whole, out))
	}
	s.Plain, s.Sum = hex.EncodeToString(plain.Sum(nil)), hex.EncodeToString(sum.Sum(nil))
	return s, nil
}

// header has zeros where a wrapped key would be: nothing can be wrapped without the vault's keys.
func (s *Sealed) header() []byte {
	h := make([]byte, headerBytes)
	copy(h, magic)
	copy(h[len(magic):], s.id)
	return h
}

// read is a chunk of the file: its own bytes, and those with the zeros that pad it.
func (s *Sealed) read(f io.ReaderAt, i int64, buf []byte) (own, whole []byte, err error) {
	at := i * chunk
	whole = buf[:min(chunk, padded(s.size)-at)]
	own = whole[:min(int64(len(whole)), max(0, s.size-at))]
	if len(own) > 0 {
		if n, err := f.ReadAt(own, at); n < len(own) {
			if err == nil || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil, nil, ErrChanged
			}
			return nil, nil, err
		}
	}
	clear(whole[len(own):])
	return own, whole, nil
}

func (s *Sealed) sealChunk(g cipher.AEAD, i int64, whole, out []byte) []byte {
	last := byte(0)
	if i == chunksOf(padded(s.size))-1 {
		last = 1
	}
	nonce := make([]byte, 12)
	nonce[0] = last
	binary.BigEndian.PutUint64(nonce[4:], uint64(i))
	place := make([]byte, 0, len(magic)+idBytes+9)
	place = append(append(place, magic...), s.id...)
	place = append(binary.BigEndian.AppendUint64(place, uint64(i)), last)
	return g.Seal(out[:0], nonce, whole, place)
}

// Size is how many bytes the sealed file has.
func (s *Sealed) Size() int64 { return sealedSize(s.size) }

// Same says whether two are of the same content, whatever their keys.
func (s *Sealed) Same(o *Sealed) bool {
	if s.size != o.size || s.Plain != o.Plain || len(s.chunks) != len(o.chunks) {
		return false
	}
	for i := range s.chunks {
		if s.chunks[i] != o.chunks[i] {
			return false
		}
	}
	return true
}

// Meta is m with what belongs to this file in it.
func (s *Sealed) Meta(m Meta) Meta {
	m.FileID, m.FileKey, m.Size = b64(s.id), b64(s.key), s.size
	return m
}

// Source gives the sealed bytes of f, from any place on and as often as they are asked for.
type Source struct {
	ctx    context.Context
	s      *Sealed
	f      io.ReaderAt
	broken atomic.Pointer[error]
}

func (s *Sealed) Source(ctx context.Context, f io.ReaderAt) *Source {
	return &Source{ctx: ctx, s: s, f: f}
}

// Broken is why it can give no more, if it cannot: asking again is of no use then.
func (c *Source) Broken() error {
	if err := c.broken.Load(); err != nil {
		return *err
	}
	return nil
}

// At reads from this place on. Each has all of its own: a request that was given up may still read from the one before.
func (c *Source) At(offset int64) io.Reader {
	return &reader{c: c, g: gcm(c.s.key), pos: offset, at: -1, buf: make([]byte, chunk), out: make([]byte, 0, chunk+tag)}
}

type reader struct {
	c   *Source
	g   cipher.AEAD
	pos int64
	at  int64 // the chunk in now; -1: none
	now []byte
	buf []byte
	out []byte
}

func (r *reader) Read(b []byte) (int, error) {
	c, s := r.c, r.c.s
	if err := c.Broken(); err != nil {
		return 0, err
	}
	if r.pos < 0 || r.pos >= s.Size() {
		return 0, io.EOF
	}
	if r.pos < headerBytes {
		n := copy(b, s.header()[r.pos:])
		r.pos += int64(n)
		return n, nil
	}
	i, in := (r.pos-headerBytes)/(chunk+tag), (r.pos-headerBytes)%(chunk+tag)
	if i != r.at {
		if err := c.ctx.Err(); err != nil {
			return 0, err
		}
		r.at = -1
		_, whole, err := s.read(c.f, i, r.buf)
		if err == nil && sha256.Sum256(whole) != s.chunks[i] {
			err = ErrChanged
		}
		if err != nil {
			c.broken.Store(&err)
			return 0, err
		}
		r.now, r.at = s.sealChunk(r.g, i, whole, r.out), i
	}
	n := copy(b, r.now[in:])
	r.pos += int64(n)
	return n, nil
}

// record is what is kept of one on its way, to go on after the program was closed.
type record struct {
	Size   int64  `json:"size"`
	Key    []byte `json:"key"`
	ID     []byte `json:"id"`
	Chunks []byte `json:"chunks"`
	Plain  string `json:"plain"`
	Sum    string `json:"sum"`
}

const resumeLabel = "KBD1 resume"

func (d *Dropper) resumeKey() []byte { return derive(d.Seed, make([]byte, 32), resumeLabel) }

// Keep is s sealed for this computer alone: it has the file's key in it, and lies in a file here while the upload is on its way.
func (d *Dropper) Keep(s *Sealed) (string, error) {
	r := record{Size: s.size, Key: s.key, ID: s.id, Plain: s.Plain, Sum: s.Sum}
	for _, c := range s.chunks {
		r.Chunks = append(r.Chunks, c[:]...)
	}
	b, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	return b64(seal(d.resumeKey(), b, resumeLabel)), nil
}

// Kept is what Keep made, read again.
func (d *Dropper) Kept(text string) (*Sealed, error) {
	b, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return nil, err
	}
	if b, err = open(d.resumeKey(), b, resumeLabel); err != nil {
		return nil, err
	}
	var r record
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	s := &Sealed{size: r.Size, key: r.Key, id: r.ID, Plain: r.Plain, Sum: r.Sum}
	if cmp.Or(r.Size < 0, len(r.Key) != 32, len(r.ID) != idBytes, int64(len(r.Chunks)) != chunksOf(padded(r.Size))*sha256.Size) {
		return nil, errors.New("not whole")
	}
	for at := 0; at < len(r.Chunks); at += sha256.Size {
		s.chunks = append(s.chunks, [sha256.Size]byte(r.Chunks[at:at+sha256.Size]))
	}
	return s, nil
}
