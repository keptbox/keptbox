package drive

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"time"

	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/names"
	"github.com/zeebo/blake3"
)

// ErrImportLonger: the other service sent more than it said the file holds.
var ErrImportLonger = errors.New("the other service sent more than the file it named")

// ErrImportShorter: it ended before all of it had come. An answer sent in chunks can end early without an error.
var ErrImportShorter = errors.New("the other service sent less than the file it named")

// BringIn stores what r holds as a new file in parentID, numbered when the name is taken, dated
// mtime (ms) when it is given: a file brought in from another service (K1041). size is what the other
// side says it holds, checked against the room first and while it comes; -1 when it said nothing.
func (d *Drive) BringIn(ctx context.Context, userID, parentID, name string, r io.Reader, size, mtime int64) (Node, error) {
	d.bringing.Add(1)
	defer func() {
		d.broughtAt.Store(time.Now().UnixNano())
		d.bringing.Add(-1)
	}()
	clean, err := names.Clean(name)
	if err != nil {
		return Node{}, err
	}
	var h *Hold // a disk's limit too (K1785)
	if size >= 0 {
		if h, err = d.HoldIn(ctx, userID, parentID, size); err == nil {
			r = fitting{io.LimitReader(r, size+1), func() error { return h.stillThere(ctx) }}
		}
	} else if h, err = d.HoldAsItComes(ctx, userID, parentID); err == nil {
		r = h.Reader(ctx, r) // and no more than there is room for, whatever the other side goes on to send
	}
	if err != nil {
		return Node{}, err
	}
	defer h.Release()
	tmp, err := d.tempFor(ctx, userID, parentID)
	if err != nil {
		return Node{}, err
	}
	defer d.remove(tmp.Name()) // does nothing once the file is in place
	// Summed up as it comes: reading it all again doubles the work of a slow disk.
	h3 := blake3.New()
	n, err := io.Copy(io.MultiWriter(tmp, h3), r)
	if err == nil && size >= 0 && n > size {
		err = ErrImportLonger
	}
	if err == nil && n < size {
		err = ErrImportShorter
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return Node{}, err
	}
	sum := hex.EncodeToString(h3.Sum(nil))
	u := Upload{ID: ids.New(), UserID: userID, ParentID: parentID, Name: clean, Size: n, OnConflict: "rename", Mtime: mtime}
	return d.commitFile(WithHold(ctx, h), u, tmp.Name(), sum, d.detectMime(tmp.Name(), clean))
}

// BringingIn says whether an import is under way: what else works through the files in the background makes room for
// it, as both want the same disk.
func (d *Drive) BringingIn() bool {
	return d.bringing.Load() > 0 || time.Since(time.Unix(0, d.broughtAt.Load())) < 5*time.Second
}

// NewFolder makes a folder in parentID named name, or "name (2)" and on when it is taken.
func (d *Drive) NewFolder(ctx context.Context, userID, parentID, name string) (Node, error) {
	return d.newFolder(ctx, userID, parentID, name)
}
