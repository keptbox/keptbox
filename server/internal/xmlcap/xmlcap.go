// Package xmlcap is an xml.Decoder with a bound for each token.
package xmlcap

import (
	"bufio"
	"encoding/xml"
	"errors"
	"io"
)

// ErrLimit: a tag or a text longer than allowed.
var ErrLimit = errors.New("xml token limit exceeded")

// Decoder is an xml.Decoder of which one token takes no more than a bound.
type Decoder struct {
	dec *xml.Decoder
	in  counted
}

// NewDecoder reads r. tag bounds a tag, a comment and a directive, text a run of text and a CDATA section, in bytes.
func NewDecoder(r io.Reader, tag, text int) *Decoder {
	d := &Decoder{in: counted{r: bufio.NewReader(r), tag: tag, text: text}}
	d.dec = xml.NewDecoder(&d.in) // reads by the byte, and none ahead, as it can be asked for one
	return d
}

// Lax is xml.Decoder's Strict turned off.
func (d *Decoder) Lax() { d.dec.Strict = false }

func (d *Decoder) Token() (xml.Token, error)    { d.next(); return d.dec.Token() }
func (d *Decoder) RawToken() (xml.Token, error) { d.next(); return d.dec.RawToken() }

func (d *Decoder) next() {
	d.in.n = 0
	if d.in.read > d.dec.InputOffset() {
		d.in.count(d.in.last) // the "<" that ended a text was read with it, and belongs to what follows
	}
}

type counted struct {
	r         *bufio.Reader
	tag, text int
	read      int64 // in all
	last      byte
	n, most   int // of this token
	bang      bool
}

func (c *counted) ReadByte() (byte, error) {
	b, err := c.r.ReadByte()
	if err != nil {
		return 0, err
	}
	c.read++
	c.last = b
	return b, c.count(b)
}

func (c *counted) count(b byte) error {
	switch c.n++; c.n {
	case 1:
		if c.most = c.text; b == '<' {
			c.most = c.tag
		}
	case 2:
		c.bang = b == '!' && c.most == c.tag
	case 3:
		if c.bang && b == '[' {
			c.most = c.text // a CDATA section
		}
	}
	if c.n > c.most {
		return ErrLimit
	}
	return nil
}

// Read is there for xml.NewDecoder to take this, and is counted too.
func (c *counted) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	b, err := c.ReadByte()
	if err != nil {
		return 0, err
	}
	p[0] = b
	return 1, nil
}
