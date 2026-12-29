package desktop

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"time"
)

// On the server one kept folder may be in another: a computer's backup in "My files", when all of that is kept the same too (ADR 0123).
// The outer one leaves the inner out, so nothing is on this computer twice. With files on demand it shows it and downloads nothing of it,
// and to a backup nothing comes anyway. Leaving out takes files from here, though, which nobody asked for: with files of it here, it is for
// the person to do.

// AlsoHereError says that the server's folder Name has files in the kept folder Local too.
type AlsoHereError struct{ Name, Local string }

func (e *AlsoHereError) Error() string {
	return fmt.Sprintf("“%s” has files in %s on this computer too. Leave it out there first, with “Choose folders…”.", e.Name, e.Local)
}

// KeptApartError says that the server's folder Name is kept by itself, at Local, and so not in the one it is in as well.
type KeptApartError struct{ Name, Local string }

func (e *KeptApartError) Error() string {
	return fmt.Sprintf("“%s” is already kept on this computer, in %s. It stays left out here.", e.Name, e.Local)
}

// inner is a kept folder that is in another on the server: it, and what it is in, the nearest first.
type inner struct {
	Pair
	chain []Node
}

// hold finds which of the kept folders are in the server's folder id. One the server does not have any more is in none.
func (c *Client) hold(ctx context.Context, r *Remote, id string) ([]inner, error) {
	var in []inner
	for _, p := range c.Settings().Folders {
		if p.RemoteID == id || p.Sealed() {
			continue // in the vault, where no folder goes this way
		}
		chain, err := r.chain(ctx, p.RemoteID)
		if IsStatus(err, 404) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if nthOf(chain, id) > 0 {
			in = append(in, inner{p, chain})
		}
	}
	return in, nil
}

func nthOf(chain []Node, id string) int {
	return slices.IndexFunc(chain, func(n Node) bool { return n.ID == id })
}

// room says what outer has to leave out so that the first folder of chain can be kept by itself: nothing (nil) when it does not have it, or
// leaves it out already. It is the folder apart when that is in outer too, and here is whether files of it that are here do not matter.
func room(outer Pair, out []Out, chain []Node, apart string, here bool) (*Out, error) {
	at := nthOf(chain, outer.RemoteID)
	switch {
	case outer.Sealed() || at < 0:
		return nil, nil
	case at == 0:
		return nil, ErrOverlapThere
	case outer.OnDemand:
		return nil, nil
	}
	for _, n := range chain[:at] {
		if slices.ContainsFunc(out, func(o Out) bool { return o.ID == n.ID }) {
			return nil, nil
		}
	}
	i := nthOf(chain, apart)
	if i < 0 || i >= at {
		i = 0
	}
	rel := ""
	for _, n := range chain[i:at] {
		rel = path.Join(n.Name, rel)
	}
	if !here {
		switch has, err := holdsFiles(filepath.Join(outer.Local, filepath.FromSlash(rel))); {
		case err != nil:
			return nil, err
		case has && outer.Way == Up:
			return nil, ErrOverlapThere // both would send to one place, and a backup leaves nothing out
		case has:
			return nil, &AlsoHereError{Name: chain[i].Name, Local: outer.Local}
		}
	}
	if outer.Way == Up {
		return nil, nil
	}
	return &Out{ID: chain[i].ID, Path: rel}, nil
}

// apart is room for each folder kept in id already, given what id's own list leaves out: the list with what it lacked.
func apart(outer Pair, out []Out, in []inner, here bool) ([]Out, error) {
	out = slices.Clone(out)
	for _, p := range in {
		more, err := room(outer, out, p.chain, p.RemoteID, here)
		if err != nil {
			return nil, err
		}
		if more != nil {
			out = append(out, *more)
		}
	}
	return out, nil
}

// keptIn is what p has to leave out from now on, for the folders in it that are kept by themselves. Called with work held.
func (c *Client) keptIn(p Pair, here bool) ([]Out, error) {
	in, err := c.holdNow(p.RemoteID)
	if err != nil {
		return nil, err
	}
	return apart(p, nil, in, here)
}

// staysOut refuses a list for p that takes in a folder kept by itself.
func (c *Client) staysOut(p Pair, out []Out) error {
	in, err := c.holdNow(p.RemoteID)
	if err != nil {
		return err
	}
	for _, q := range in {
		if more, err := room(p, out, q.chain, q.RemoteID, true); err != nil || more != nil {
			return errors.Join(err, &KeptApartError{Name: q.chain[0].Name, Local: q.Local})
		}
	}
	return nil
}

// holdNow is hold for a change of a folder that is kept already. The server is asked only when there is another.
func (c *Client) holdNow(id string) ([]inner, error) {
	if !slices.ContainsFunc(c.Settings().Folders, func(p Pair) bool { return p.RemoteID != id && !p.Sealed() }) {
		return nil, nil
	}
	r := c.Remote()
	if r == nil {
		return nil, errors.New("not signed in")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return c.hold(ctx, r, id)
}

// holdsFiles says whether anything but folders is at p, or below it: what a system leaves in every folder is nothing.
func holdsFiles(p string) (bool, error) {
	err := filepath.WalkDir(p, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || full != p && systems(d.Name()) {
			return nil
		}
		return errNotAside
	})
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if errors.Is(err, errNotAside) {
		return true, nil
	}
	return false, err
}
