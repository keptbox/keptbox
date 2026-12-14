package drive

import (
	"context"
	"errors"
	"io"

	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/names"
)

// ErrImportLonger: the other service sent more than it said the file holds.
var ErrImportLonger = errors.New("the other service sent more than the file it named")

// BringIn stores what r holds as a new file in parentID, numbered when the name is taken, dated
// mtime (ms) when it is given: a file brought in from another service (K1041). size is what the other
// side says it holds, checked against the room first and while it comes; -1 when it said nothing.
func (d *Drive) BringIn(ctx context.Context, userID, parentID, name string, r io.Reader, size, mtime int64) (Node, error) {
	clean, err := names.Clean(name)
	if err != nil {
		return Node{}, err
	}
	var h *Hold // a disk's limit too (K1785)
	if size >= 0 {
		if h, err = d.HoldIn(ctx, userID, parentID, size); err == nil {
			r = io.LimitReader(r, size+1)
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
	n, err := io.Copy(tmp, r)
	if err == nil && size >= 0 && n > size {
		err = ErrImportLonger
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
	sum, err := d.hashFile(tmp.Name())
	if err != nil {
		return Node{}, err
	}
	u := Upload{ID: ids.New(), UserID: userID, ParentID: parentID, Name: clean, Size: n, OnConflict: "rename", Mtime: mtime}
	return d.commitFile(WithHold(ctx, h), u, tmp.Name(), sum, d.detectMime(tmp.Name(), clean))
}

// NewFolder makes a folder in parentID named name, or "name (2)" and on when it is taken.
func (d *Drive) NewFolder(ctx context.Context, userID, parentID, name string) (Node, error) {
	return d.newFolder(ctx, userID, parentID, name)
}
