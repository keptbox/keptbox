package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/text/unicode/norm"
)

// Sending from the system's Share menu (ADR 0098): files and folders of anywhere on the computer, sent once into a folder on the server.
// Nothing here is kept the same afterwards, nothing on the computer is changed, and nothing on the server is replaced: a file of a name
// that is there is numbered beside it, and a folder's files go into the one of its name.

// SendTo is a folder on the server, and its name to show.
type SendTo struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

// SetSendTo keeps where it was sent, for the next time.
func (c *Client) SetSendTo(to SendTo) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.s.SendTo = to
	return c.save()
}

// Sending is what was chosen, looked through.
type Sending struct {
	Files   int
	Folders int
	Bytes   int64
	Left    int         // links and what is not a file, in the folders chosen: they stay
	Why     []NotSent   // of what Send gives back: why
	items   []sendEntry // each folder before what is in it
}

// NotSent is a file that did not go, or a folder that could not be made or read.
type NotSent struct {
	Path string
	Err  error
}

type sendEntry struct {
	from string // here
	to   string // there, below the folder chosen, with /
	dir  bool
	size int64
}

// SendProgress is how far it is.
type SendProgress struct {
	Done int
	Sent int64
	Name string // the file that began last
}

// ErrChangedMeanwhile is a file written to while it was sent.
var ErrChangedMeanwhile = errors.New("the file was changed while it was sent")

// Gather looks through what was chosen. A link the person chose is what it leads to; one inside a folder is not followed.
func Gather(ctx context.Context, paths []string) (*Sending, error) {
	s := &Sending{}
	for _, p := range paths {
		p, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		fi, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		name := norm.NFC.String(filepath.Base(p))
		if !fi.IsDir() {
			if fi.Mode().IsRegular() {
				s.file(p, name, fi.Size())
			} else {
				s.Left++
			}
			continue
		}
		root := p
		if real, err := filepath.EvalSymlinks(p); err == nil {
			root = real // WalkDir does not go into a link
		}
		err = filepath.WalkDir(root, func(at string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			rel, rerr := filepath.Rel(root, at)
			if rerr != nil {
				return rerr
			}
			to := path.Join(name, norm.NFC.String(filepath.ToSlash(rel)))
			switch {
			case err != nil:
				s.Why = append(s.Why, NotSent{at, err})
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
			case at != root && systems(d.Name()):
				if d.IsDir() {
					return fs.SkipDir
				}
			case d.IsDir():
				s.items = append(s.items, sendEntry{from: at, to: to, dir: true})
				s.Folders++
			case d.Type().IsRegular():
				fi, err := d.Info()
				if err != nil {
					s.Why = append(s.Why, NotSent{at, err})
					return nil
				}
				s.file(at, to, fi.Size())
			default:
				s.Left++
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Sending) file(from, to string, size int64) {
	s.items = append(s.items, sendEntry{from: from, to: to, size: size})
	s.Files++
	s.Bytes += size
}

// Send sends it into the folder to, a few files at once, and gives back what did not go, to be sent again; nil when all did. on hears how
// far it is, one call at a time.
func (r *Remote) Send(ctx context.Context, to string, s *Sending, on func(SendProgress)) *Sending {
	var mu sync.Mutex
	var now SendProgress
	tell := func(change func()) {
		mu.Lock()
		defer mu.Unlock()
		change()
		if on != nil {
			on(now)
		}
	}
	left := make([]error, len(s.items))
	made, refused := map[string]string{".": to}, map[string]bool{}
	free := make(chan struct{}, atOnce)
	var wg sync.WaitGroup
	for i, it := range s.items {
		up := path.Dir(it.to)
		if refused[up] { // its folder could not be made: said once, there
			left[i] = errNoParent
			refused[it.to] = it.dir
			continue
		}
		parent := made[up]
		if parent == "" { // sent again: the folder was made the first time
			n, err := r.folders(ctx, to, up, made)
			if err != nil {
				left[i] = err
				refused[it.to] = it.dir
				continue
			}
			parent = n
		}
		if it.dir {
			n, err := r.Mkdir(ctx, parent, path.Base(it.to))
			if err != nil {
				left[i], refused[it.to] = err, true
				continue
			}
			made[it.to] = n.ID
			continue
		}
		free <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-free; wg.Done() }()
			tell(func() { now.Name = path.Base(it.to) })
			var sent int64
			err := r.sendFile(context.WithValue(ctx, meterKey{}, func(at int64, _ int) {
				tell(func() { now.Sent += at - sent; sent = at }) // back too, where it goes on from after a cut
			}), parent, it)
			if err != nil {
				tell(func() { now.Sent -= sent })
				left[i] = err
				return
			}
			tell(func() { now.Done++; now.Sent += it.size - sent })
		}()
	}
	wg.Wait()
	rest := &Sending{}
	for i, it := range s.items {
		if left[i] == nil {
			continue
		}
		if it.dir {
			rest.items = append(rest.items, it)
			rest.Folders++
		} else {
			rest.file(it.from, it.to, it.size)
		}
		if !errors.Is(left[i], errNoParent) {
			rest.Why = append(rest.Why, NotSent{it.from, left[i]})
		}
	}
	if len(rest.items) == 0 {
		return nil
	}
	return rest
}

var errNoParent = errors.New("the folder it is in could not be made")

// folders are the folders of p below to, each made or found.
func (r *Remote) folders(ctx context.Context, to, p string, made map[string]string) (string, error) {
	if id := made[p]; id != "" {
		return id, nil
	}
	parent, err := r.folders(ctx, to, path.Dir(p), made)
	if err != nil {
		return "", err
	}
	n, err := r.Mkdir(ctx, parent, path.Base(p))
	if err != nil {
		return "", err
	}
	made[p] = n.ID
	return n.ID, nil
}

func (r *Remote) sendFile(ctx context.Context, parent string, it sendEntry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := os.Open(it.from)
	if err != nil {
		return err
	}
	defer f.Close()
	was, err := f.Stat()
	if err != nil {
		return err
	}
	if !was.Mode().IsRegular() {
		return fs.ErrInvalid
	}
	// As long as it was when it began: what is written to it meanwhile would make it another file.
	_, err = r.Upload(ctx, parent, path.Base(it.to), io.NewSectionReader(f, 0, was.Size()), was.Size(), was.ModTime(), nil)
	if now, serr := f.Stat(); serr == nil && (now.Size() != was.Size() || !now.ModTime().Equal(was.ModTime())) {
		return ErrChangedMeanwhile
	}
	return err
}

// The menu starts a second KeptBox with the files chosen. It leaves them in a folder beside the settings for the one that runs, or for
// itself when none does, and asks for the window.

type handed struct {
	Paths []string `json:"paths"`
}

// handedFor is how long they wait: a KeptBox that did not start then does not ask about them days later.
const handedFor = 2 * time.Minute

func sendFolder(settings string) string { return filepath.Join(filepath.Dir(settings), "send") }

// HandIn leaves the files for the KeptBox with these settings.
func HandIn(settings string, paths []string) error {
	dir := sendFolder(settings)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(handed{paths})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "*.new")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), f.Name()+".json") // whole, or not there
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// HandedIn takes the files left, each once; nil for none.
func (c *Client) HandedIn() []string {
	dir := sendFolder(c.path)
	all, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var paths []string
	seen := map[string]bool{} // thousands may be chosen at once
	for _, d := range all {
		name := filepath.Join(dir, d.Name())
		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		late := time.Since(fi.ModTime()) > handedFor
		if filepath.Ext(name) != ".json" && !late { // still written
			continue
		}
		b, err := os.ReadFile(name)
		if os.Remove(name) != nil || err != nil || late { // one that cannot be taken away would be asked about each time
			continue
		}
		var h handed
		if json.Unmarshal(b, &h) != nil {
			continue
		}
		for _, p := range h.Paths {
			if filepath.IsAbs(p) && !seen[p] {
				seen[p] = true
				paths = append(paths, p)
			}
		}
	}
	return paths
}
