package drive

import (
	"archive/zip"
	"errors"
	"io"
)

// maxZipDirBytes bounds what archive/zip may read while it loads a zip's central directory, which it
// keeps in memory in full and reads until it meets something else, whatever the end record claims
// (K1790, audit A15). A header takes at least 46 bytes on disk and some 250 in memory: 8 MiB is at most
// ~180,000 entries, some 45 MB, well above the 20,000 an unpacking takes. A variable so tests can lower it.
var maxZipDirBytes int64 = 8 << 20

// errZipDirTooBig is a central directory longer than maxZipDirBytes.
var errZipDirTooBig = errors.New("the zip's list of contents is too long")

// openZipCapped opens a zip, refusing one whose central directory would take too much memory to load.
// Its entries are then read through the same reader, without the cap.
func openZipCapped(r io.ReaderAt, size int64) (*zip.Reader, error) {
	c := &cappedReader{r: r, left: maxZipDirBytes + 128<<10} // the end record's search reads up to 66 KiB first
	z, err := zip.NewReader(c, size)
	if err != nil {
		if errors.Is(err, errZipDirTooBig) {
			return nil, errZipDirTooBig
		}
		return nil, err
	}
	c.off = true
	return z, nil
}

// cappedReader fails reads once left bytes have been read, until it is switched off.
type cappedReader struct {
	r    io.ReaderAt
	left int64
	off  bool
}

func (c *cappedReader) ReadAt(p []byte, off int64) (int, error) {
	if !c.off {
		if int64(len(p)) > c.left {
			return 0, errZipDirTooBig
		}
		c.left -= int64(len(p))
	}
	return c.r.ReadAt(p, off)
}
