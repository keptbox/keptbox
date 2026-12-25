package desktop_test

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// flaky is a network that fails now and then, in each of the ways a real one does: the request never
// leaves, the answer never comes back (the server did it all the same), or an upload is cut mid-way.
type flaky struct {
	mu  sync.Mutex
	rnd *rand.Rand
	on  bool
}

var errNetwork = errors.New("the network went away")

func (f *flaky) roll() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.on {
		return 99
	}
	return f.rnd.Intn(100)
}

func (f *flaky) RoundTrip(r *http.Request) (*http.Response, error) {
	switch n := f.roll(); {
	case n < 6:
		if r.Body != nil {
			r.Body.Close()
		}
		return nil, errNetwork
	case n < 12:
		res, err := http.DefaultTransport.RoundTrip(r)
		if err == nil {
			io.Copy(io.Discard, res.Body)
			res.Body.Close()
		}
		return nil, errNetwork // done there, not known here
	case n < 18 && r.Method == http.MethodPatch && r.Body != nil:
		r.Body = io.NopCloser(io.MultiReader(io.LimitReader(r.Body, 1), errReader{}))
	}
	return http.DefaultTransport.RoundTrip(r)
}

// computer is one more computer syncing the same server folder, on its own network.
type computer struct {
	local string
	e     *desktop.Engine
	net   *flaky
}

func newComputer(t *testing.T, w *world, device string, seed int64) *computer {
	net := &flaky{rnd: rand.New(rand.NewSource(seed))}
	r, err := desktop.SignIn(w.ctx, w.url, "alice", "correct horse battery", "", &http.Client{Transport: net})
	if err != nil {
		t.Fatal(err)
	}
	c := &computer{local: t.TempDir(), net: net}
	c.e, err = desktop.NewEngine(desktop.Folder{Local: c.local, RemoteID: w.synced.ID, State: filepath.Join(t.TempDir(), "state.json"), Device: device}, r)
	if err != nil {
		t.Fatal(err)
	}
	c.e.Now = func() time.Time { return time.Date(2026, 12, 1, 14, 5, 0, 0, time.UTC) }
	return c
}

// contents are the contents of every file under root, the engine's own trash and the server's versions
// and trash among them.
func contents(root string) map[string]bool {
	out := map[string]bool{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil && fi.Size() < 64 {
				b, _ := os.ReadFile(p)
				out[string(b)] = true
			}
		}
		return nil
	})
	return out
}

func listing(root string) map[string]string {
	out := map[string]string{}
	filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil || p == root {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if rel == desktop.Kept || strings.HasPrefix(rel, desktop.Kept+"/") {
			return filepath.SkipDir
		}
		if fi.IsDir() {
			out[rel] = "/"
		} else {
			b, _ := os.ReadFile(p)
			out[rel] = string(b)
		}
		return nil
	})
	return out
}

// The seeds of a random walk: n of them, or KEPT_SEEDS=200 for a long run, from KEPT_SEED on (1).
func seeds(n int64) []int64 {
	from := int64(1)
	if v, err := strconv.ParseInt(os.Getenv("KEPT_SEEDS"), 10, 64); err == nil {
		n = v
	}
	if v, err := strconv.ParseInt(os.Getenv("KEPT_SEED"), 10, 64); err == nil {
		from = v
	}
	s := make([]int64, n)
	for i := range s {
		s[i] = from + int64(i)
	}
	return s
}

// Two computers and the server, each changing the same few names, on networks that fail one request in
// six or so (ADR 0033). Once the network is well again and both have looked, all three are the same,
// and nothing is lost but what the person wrote over or deleted on a computer: every other content
// written is somewhere, here, there, in a trash, or among the server's versions.
func TestTwoComputersOnABadNetworkEndTheSameAndLoseNothing(t *testing.T) {
	for _, seed := range seeds(4) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			w := newWorld(t)
			rnd := rand.New(rand.NewSource(seed))
			a, b := newComputer(t, w, "laptop", seed*7), newComputer(t, w, "desktop", seed*13)
			paths := []string{"a.txt", "b.txt", "D/x.txt", "D/y.txt", "E/z.txt"}
			token := 0
			next := func() string { token++; return fmt.Sprintf("v%d", token) }
			made := map[string]bool{}    // every content written, here or there
			dropped := map[string]bool{} // what the person wrote over or deleted on a computer themselves
			change := func(local string) {
				p := paths[rnd.Intn(len(paths))]
				full := filepath.Join(local, filepath.FromSlash(p))
				op := rnd.Intn(4)
				if b, err := os.ReadFile(full); err == nil && op <= 2 {
					dropped[string(b)] = true
				}
				switch op {
				case 0, 1:
					os.MkdirAll(filepath.Dir(full), 0o755)
					v := next()
					made[v] = true
					os.WriteFile(full, []byte(v), 0o644)
					later := time.Now().Add(time.Duration(token) * time.Second)
					os.Chtimes(full, later, later)
				case 2:
					os.Remove(full)
				case 3:
					to := filepath.Join(local, filepath.FromSlash(paths[rnd.Intn(len(paths))]))
					if _, err := os.Lstat(to); err != nil {
						os.MkdirAll(filepath.Dir(to), 0o755)
						os.Rename(full, to)
					}
				}
			}
			there := func() {
				p := paths[rnd.Intn(len(paths))]
				parts := strings.Split(p, "/")
				dir := w.synced
				for _, d := range parts[:len(parts)-1] {
					n, err := w.d.Mkdir(w.ctx, w.user.ID, dir.ID, d, true)
					if err != nil {
						return // a file of that name is there
					}
					dir = n
				}
				if rnd.Intn(3) == 0 {
					if n, ok := child(w, dir.ID, parts[len(parts)-1]); ok && !n.IsDir() {
						w.d.Trash(w.ctx, w.user.ID, n.ID, n.Rev)
					}
					return
				}
				v := next()
				u, err := w.d.CreateUpload(w.ctx, w.user.ID, dir.ID, parts[len(parts)-1], int64(len(v)), "replace")
				if err != nil {
					return
				}
				if _, _, err := w.d.WriteUpload(w.ctx, w.user.ID, u.ID, 0, strings.NewReader(v)); err == nil {
					made[v] = true
				}
			}
			pass := func(c *computer) {
				if _, err := c.e.Sync(w.ctx); errors.Is(err, desktop.ErrManyGone) {
					c.e.AllowManyGone = true
					c.e.Sync(w.ctx)
				}
			}
			a.net.on, b.net.on = true, true
			for round := 0; round < 30; round++ {
				for i := rnd.Intn(3); i >= 0; i-- {
					switch rnd.Intn(3) {
					case 0:
						change(a.local)
					case 1:
						change(b.local)
					default:
						there()
					}
				}
				pass(a)
				pass(b)
			}
			// The network well again: both look until nothing more moves.
			a.net.on, b.net.on = false, false
			for i := 0; i < 6; i++ {
				pass(a)
				pass(b)
			}
			for _, c := range []*computer{a, b} {
				rep, err := c.e.Sync(w.ctx)
				if err != nil || len(rep.Problems) > 0 {
					t.Fatalf("%v %v", err, rep.Problems)
				}
				if rep.Uploaded+rep.Downloaded+rep.TrashedHere+rep.TrashedThere+rep.Conflicts+rep.Moved > 0 {
					t.Fatalf("still moving after it was quiet: %+v", rep)
				}
			}
			ha, hb, s := listing(a.local), listing(b.local), w.there()
			for name, side := range map[string]map[string]string{"laptop": ha, "desktop": hb} {
				if fmt.Sprint(side) != fmt.Sprint(s) {
					t.Fatalf("%s:\n%v\nthe server:\n%v", name, side, s)
				}
			}
			all := contents(w.data)
			for k := range contents(a.local) {
				all[k] = true
			}
			for k := range contents(b.local) {
				all[k] = true
			}
			for v := range made {
				if !all[v] && !dropped[v] {
					t.Errorf("%s is lost", v)
				}
			}
		})
	}
}
