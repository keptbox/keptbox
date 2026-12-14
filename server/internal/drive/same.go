package drive

import (
	"bytes"
	"context"
	"errors"
	"io"
)

// ErrNotSame is a copy that is not, byte for byte, the file kept: it stays (K1775).
var ErrNotSame = errors.New("this is not the same as the one kept, byte for byte; it was not moved")

// SameAs checks that a file is the same as the one kept, before it goes as a copy of it (K1775): both the
// user's, alive, files, neither in the vault, of one size and one content hash, and then read through and
// compared byte for byte. A hash can be stale until the scanner sees a change made outside KeptBox, and a
// user's files are not to go on its word alone. It answers the copy, at its revision now.
func (d *Drive) SameAs(ctx context.Context, userID, keepID, copyID string) (Node, error) {
	if keepID == copyID {
		return Node{}, ErrNotSame
	}
	keep, keepPath, err := d.fileAt(ctx, userID, keepID)
	if err != nil {
		return Node{}, err
	}
	other, otherPath, err := d.fileAt(ctx, userID, copyID)
	if err != nil {
		return Node{}, err
	}
	if keep.Size != other.Size || keep.ContentHash == nil || other.ContentHash == nil || *keep.ContentHash != *other.ContentHash {
		return Node{}, ErrNotSame
	}
	same, err := d.sameBytes(keepPath, otherPath, keep.Size)
	if err != nil {
		return Node{}, err
	}
	if !same {
		return Node{}, ErrNotSame
	}
	return other, nil
}

// fileAt is a live file of the user's, not in the vault, and where it is on the disk.
func (d *Drive) fileAt(ctx context.Context, userID, id string) (Node, string, error) {
	n, anc, err := d.live(ctx, d.db, userID, id)
	if err != nil {
		return Node{}, "", err
	}
	if n.IsDir() {
		return Node{}, "", ErrNotSame
	}
	var sealed int
	if err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM vault_items WHERE node_id = ?`, id).Scan(&sealed); err != nil {
		return Node{}, "", err
	}
	if sealed > 0 {
		return Node{}, "", ErrNotFound
	}
	p, err := d.diskPath(ctx, d.db, anc)
	return n, p, err
}

// sameBytes reads both files through and says whether they hold the same bytes, and size bytes each.
func (d *Drive) sameBytes(a, b string, size int64) (bool, error) {
	fa, err := d.openRead(a)
	if err != nil {
		return false, err
	}
	defer fa.Close()
	fb, err := d.openRead(b)
	if err != nil {
		return false, err
	}
	defer fb.Close()
	const chunk = 1 << 20
	ba, bb := make([]byte, chunk), make([]byte, chunk)
	var read int64
	for {
		na, ea := io.ReadFull(fa, ba)
		nb, eb := io.ReadFull(fb, bb)
		if na != nb || !bytes.Equal(ba[:na], bb[:nb]) {
			return false, nil
		}
		read += int64(na)
		endA := errors.Is(ea, io.EOF) || errors.Is(ea, io.ErrUnexpectedEOF)
		endB := errors.Is(eb, io.EOF) || errors.Is(eb, io.ErrUnexpectedEOF)
		if ea != nil && !endA {
			return false, ea
		}
		if eb != nil && !endB {
			return false, eb
		}
		if endA || endB {
			return endA && endB && read == size, nil
		}
	}
}
