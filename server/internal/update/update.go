// Package update tells administrators when a newer version exists, and installs one when asked
// (install.go). The notice reads the release's signed manifest once a day (ADR 0021, ADR 0049): what
// it shows is only believed when the release's own signature checks with a built-in key.
package update

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Release is what the notice tells about the newest version.
type Release struct {
	Version   string `json:"version"`
	URL       string `json:"url,omitempty"` // what changed; https, or empty
	Important bool   `json:"important"`     // it fixes a security flaw
	// App is where the release's Android app is downloaded (https), if its build is signed too.
	App string `json:"-"`
}

// AppPlatform names the Android app's entry in a manifest.
const AppPlatform = "android"

// maxBody bounds a manifest.
const maxBody = 64 << 10

// Check reads the manifest at address (https, or a local file) and returns the release it names,
// if one of the keys signed it and what it says can be shown.
func Check(ctx context.Context, client *http.Client, address string, keys []ed25519.PublicKey) (Release, error) {
	if len(keys) == 0 {
		return Release{}, ErrNoKey
	}
	m, err := Fetch(ctx, client, address)
	if err != nil {
		return Release{}, err
	}
	if err := m.Trusted(keys); err != nil {
		return Release{}, err
	}
	if m.URL != "" {
		u, err := url.Parse(m.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return Release{}, errors.New("update check: the link is not https")
		}
	}
	if _, ok := parse(m.Version); !ok {
		return Release{}, errors.New("update check: not a version number")
	}
	r := Release{Version: m.Version, URL: m.URL, Important: m.Important}
	if f, err := m.Verified(AppPlatform, keys); err == nil {
		if u, err := url.Parse(f.URL); err == nil && u.Scheme == "https" && u.Host != "" && beside(f.URL, m.URL) {
			r.App = f.URL
		}
	}
	return r, nil
}

// beside says whether a file is offered where the release's notes are: on the same site and, on one that belongs to many, in the same
// project. The signature covers the address of the notes and what is in a file, not where the file lies; a phone opens that address in its
// browser, where nothing looks at the file's signature before the person does.
func beside(file, notes string) bool {
	f, ferr := url.Parse(file)
	n, nerr := url.Parse(notes)
	if ferr != nil || nerr != nil || notes == "" || !strings.EqualFold(f.Host, n.Host) || f.User != nil {
		return false
	}
	project, _, many := strings.Cut(n.Path, "/releases/")
	return !many || strings.HasPrefix(path.Clean(f.Path), project+"/releases/")
}

func parse(v string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || strings.Trim(p, "0123456789") != "" { // Atoi takes +1 and -0 too
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// Versioned says whether v is a release's number (1.2.3), so that what is newer can be told. A build
// without one (dev, a commit) never asks.
func Versioned(v string) bool {
	_, ok := parse(v)
	return ok
}

// Newer reports whether latest is later than current. A build without a
// release number, such as "dev", is never told to update.
func Newer(latest, current string) bool {
	a, ok := parse(latest)
	b, ok2 := parse(current)
	if !ok || !ok2 {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

// Watcher keeps the answer. A failed check keeps the last one and is only logged:
// nothing here may disturb the server.
type Watcher struct {
	Address string
	Current string
	Keys    []ed25519.PublicKey
	Client  *http.Client
	Log     *slog.Logger
	// Enabled is the administrator's setting, read before each check; nil means on.
	Enabled func(context.Context) bool

	mu     sync.Mutex
	latest *Release // newer than this server
	known  *Release // the newest release, newer or not: the app compares its own version
}

// Available returns the release to tell about, if any.
func (w *Watcher) Available() *Release {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.latest
}

// App returns the newest release's Android app, if the release has one: its version and where it is
// downloaded. The app tells whether that is newer than itself.
func (w *Watcher) App() (version, address string) {
	if w == nil {
		return "", ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.known == nil || w.known.App == "" {
		return "", ""
	}
	return w.known.Version, w.known.App
}

// CheckNow asks once and remembers the answer.
func (w *Watcher) CheckNow(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if w.Enabled != nil && !w.Enabled(ctx) {
		w.mu.Lock()
		w.latest, w.known = nil, nil // turned off: nothing to tell, nothing asked
		w.mu.Unlock()
		return
	}
	r, err := Check(ctx, w.Client, w.Address, w.Keys)
	if err != nil {
		w.Log.Debug("update check failed", "err", err)
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.known != nil && Newer(w.known.Version, r.Version) {
		return // an older release handed out again takes back nothing that is known
	}
	w.latest, w.known = nil, &r
	if Newer(r.Version, w.Current) {
		w.latest = &r
	}
}

// Loop checks once a day, until ctx ends.
func (w *Watcher) Loop(ctx context.Context) {
	w.CheckNow(ctx)
	tick := time.NewTicker(24 * time.Hour)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			w.CheckNow(ctx)
		}
	}
}
