package desktop

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// Disk is a disk of the server the person reaches beside KeptBox's own room (ADR 0044): a folder of its own, not in My files' list.
type Disk struct {
	NodeID string `json:"node_id"`
	Name   string `json:"name"`
	Online bool   `json:"online"`
	Free   int64  `json:"free"`
	Total  int64  `json:"total"`
	Write  bool   `json:"write"`
	Limit  *int64 `json:"limit"`
	Used   int64  `json:"used"`
	Owner  string `json:"owner"` // whose files it is in, when not the person's own
}

// Room is how much the person can still put there.
func (d Disk) Room() int64 {
	if d.Limit != nil {
		return max(0, min(d.Free, *d.Limit-d.Used))
	}
	return d.Free
}

// ErrDiskAway is said of a folder whose disk is not connected to the server now. Nothing of it is changed on either side until it is back.
var ErrDiskAway = errors.New("The disk of this folder is not connected to the server.")

// Disks are the server's disks the person reaches; none on a server older than disks.
func (r *Remote) Disks(ctx context.Context) ([]Disk, error) {
	var out struct {
		Items []Disk `json:"items"`
	}
	err := r.json(ctx, http.MethodGet, "/api/v1/me/disks", nil, &out, nil)
	if IsStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	return out.Items, err
}

// Room is how much the person can still put in My files; -1 when the server does not say.
func (r *Remote) Room(ctx context.Context) (int64, error) {
	out := struct {
		Free *int64 `json:"free_bytes"`
	}{}
	if err := r.json(ctx, http.MethodGet, "/api/v1/me/storage?summary=1", nil, &out, nil); err != nil {
		return -1, err
	}
	if out.Free == nil {
		return -1, nil
	}
	return *out.Free, nil
}

// above is a folder and all it is in, the nearest first, as far up as the person may look: of a disk somebody else's files hold, up to
// the disk.
func (r *Remote) above(ctx context.Context, id string) ([]string, error) {
	chain, err := r.chain(ctx, id)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(chain))
	for _, n := range chain {
		ids = append(ids, n.ID)
	}
	return ids, nil
}

// chain is above, with the folders themselves.
func (r *Remote) chain(ctx context.Context, id string) ([]Node, error) {
	chain := []Node{}
	for range 256 {
		n, err := r.Get(ctx, id)
		if len(chain) > 0 && (IsStatus(err, http.StatusNotFound) || IsStatus(err, http.StatusForbidden)) {
			break
		}
		if err != nil {
			return nil, err
		}
		n.ID = id
		chain = append(chain, n)
		if n.ParentID == nil {
			break
		}
		id = *n.ParentID
	}
	return chain, nil
}

// spot is where on the server the engine's folder is. It is asked once.
type spot struct {
	known   bool
	disk    string // the disk's folder, or "" in KeptBox's own room
	foreign bool   // in somebody else's files: the person's own journal of changes does not have what happens there
}

// foreignFor is how long a listing of a folder in somebody else's files holds. One that takes long holds longer.
var foreignFor = time.Minute

// there finds out where the folder is, and says when it is on a disk that is not connected.
func (e *Engine) there(ctx context.Context) error {
	return e.unlocked(func() error {
		if e.spot.known && e.spot.disk == "" {
			return nil
		}
		disks, err := e.R.Disks(ctx)
		if err != nil {
			return err
		}
		if len(disks) == 0 && e.spot.disk == "" {
			return nil // no disks: nothing more to find out
		}
		if !e.spot.known {
			root, err := e.R.Root(ctx)
			if err != nil {
				return err
			}
			chain, err := e.R.above(ctx, e.F.RemoteID)
			if IsStatus(err, http.StatusNotFound) {
				return nil // the pass itself says that the folder is gone
			}
			if err != nil {
				return err
			}
			p := spot{known: true, foreign: true}
			for _, id := range chain {
				if id == root {
					p.foreign = false
				}
				for _, d := range disks {
					if d.NodeID == id {
						p.disk = id
					}
				}
			}
			e.spot = p
		}
		for _, d := range disks {
			if e.spot.disk != "" && d.NodeID == e.spot.disk && !d.Online {
				return ErrDiskAway
			}
		}
		return nil
	})
}

// listAgain says whether what is known of a folder in somebody else's files is too old.
func (e *Engine) listAgain() bool {
	return e.spot.foreign && time.Since(e.listedAt) > max(foreignFor, 20*e.listTook)
}
