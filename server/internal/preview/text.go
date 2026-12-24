package preview

import (
	"bytes"
	"errors"
	"io"
	"unicode/utf8"
)

var ErrNotText = errors.New("this file is not text")

// MaxText is how much of a text file is shown.
const MaxText = 1 << 20

// ReadText returns the beginning of a UTF-8 text file. It decides by
// content, not by extension: files with NUL bytes or invalid UTF-8 are
// binary. The result is shown as plain text only, never interpreted.
func ReadText(r io.Reader) (text string, truncated, bom bool, err error) {
	buf, err := io.ReadAll(io.LimitReader(r, MaxText+utf8.UTFMax))
	if err != nil {
		return "", false, false, err
	}
	if len(buf) > MaxText {
		buf, truncated = buf[:MaxText], true
		// Do not cut a character in half.
		for i := 0; i < utf8.UTFMax && len(buf) > 0 && !utf8.Valid(buf); i++ {
			buf = buf[:len(buf)-1]
		}
	}
	buf, bom = bytes.CutPrefix(buf, []byte{0xEF, 0xBB, 0xBF})
	if bytes.IndexByte(buf, 0) >= 0 || !utf8.Valid(buf) {
		return "", false, false, ErrNotText
	}
	return string(buf), truncated, bom, nil
}
