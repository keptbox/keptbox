package desktop

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/keptbox/keptbox/server/internal/update"
	"github.com/keptbox/keptbox/server/internal/version"
)

// New versions of the desktop program (ADR 0083), by the same signed list of releases as the server's (ADR 0049). An
// AppImage can put the new one in its own place, when the person says so; any other is told about, with its page.

// UpdatePlatform is the program's name in the list: the AppImage's on Linux, the installer's on Windows. A server's build
// of the same release has another, so neither can be put in the place of the other.
const UpdatePlatform = "desktop-" + runtime.GOOS + "-" + runtime.GOARCH

// Updates looks for new versions and installs them.
type Updates struct {
	Address string
	Current string
	Image   string // the AppImage to replace; "" when it is not one
	Keys    []ed25519.PublicKey
	Client  *http.Client

	Looked func() // after each look of Watch's

	mu     sync.Mutex // of what follows, and of Current, which an install raises while the next look may read it
	at     time.Time
	failed error
}

// LastLook is when the list was last read, zero when not since the start, and why the last try did not, if it did not.
func (u *Updates) LastLook() (time.Time, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.at, u.failed
}

func (u *Updates) looked(err error) {
	u.mu.Lock()
	if u.failed = err; err == nil {
		u.at = time.Now()
	}
	u.mu.Unlock()
	if u.Looked != nil {
		u.Looked()
	}
}

// Update is a newer version, by a signed release.
type Update struct {
	Version string
	Page    string // what is new in it, and its files
	Install bool   // whether it can be put in place from here
	from    update.Manifest
}

// NewUpdates is for this program. Nil when it is a build of no release, which cannot tell what is newer.
func NewUpdates() *Updates {
	keys, err := update.ParseKeys(update.PublicKeys)
	if err != nil || len(keys) == 0 || !update.Versioned(version.Version) {
		return nil
	}
	return &Updates{Address: update.Official, Current: version.Version, Image: AppImage(), Keys: keys, Client: &http.Client{CheckRedirect: httpsOnly}}
}

// httpsOnly follows GitHub to where it keeps its files, and never to a connection that anybody can read.
func httpsOnly(r *http.Request, via []*http.Request) error {
	if r.URL.Scheme != "https" {
		return errors.New("sent on to an address that is not https")
	}
	if len(via) >= 10 {
		return errors.New("sent on too often")
	}
	return nil
}

func (u *Updates) installer() update.Installer {
	return update.Installer{Exe: u.Image, Current: u.current(), Keys: u.Keys, Client: u.Client, Platform: UpdatePlatform, KeepNone: true}
}

// Look asks for the newest release. Nil when there is no newer one.
func (u *Updates) Look(ctx context.Context) (*Update, error) {
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	m, err := update.Fetch(ctx, u.Client, u.Address)
	if err != nil {
		return nil, err
	}
	// The version and the page first, for they are shown; the file's own signature is asked for before it is offered.
	if err := m.Trusted(u.Keys); err != nil {
		return nil, err
	}
	if !update.Newer(m.Version, u.current()) {
		return nil, nil
	}
	if _, there := m.Files[UpdatePlatform]; !there {
		return nil, nil // a release without the desktop program
	}
	if _, err := u.installer().Check(m); err != nil {
		return nil, err
	}
	return &Update{Version: m.Version, Page: m.URL, Install: u.Image != "", from: m}, nil
}

// Install puts n in the AppImage's place: fetched beside it, checked, started once, then one rename. The running program
// goes on until it is started again, and from any failure the file is as it was.
func (u *Updates) Install(ctx context.Context, n *Update) error {
	if u.Image == "" {
		return errors.New("only an AppImage can be replaced from here")
	}
	if err := u.installer().Install(ctx, n.from); err != nil {
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.Current = n.Version // what is on the disk now: the same one is not offered again
	return nil
}

func (u *Updates) current() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.Current
}

// Watch looks now and once a day while the person wants it, and at once when they turn it on; tell is called with each newer version
// once. A server that does not answer is asked again the next day: nobody has to know.
func (c *Client) Watch(ctx context.Context, u *Updates, tell func(*Update)) {
	c.lookEach(ctx, u, 24*time.Hour, tell)
}

func (c *Client) lookEach(ctx context.Context, u *Updates, every time.Duration, tell func(*Update)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	told := ""
	for {
		if !c.Settings().NoUpdates {
			n, err := u.Look(ctx)
			if ctx.Err() != nil {
				return
			}
			if err == nil && n != nil && n.Version != told {
				told = n.Version
				tell(n)
			}
			u.looked(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-c.look:
		}
	}
}

// LookNow has Watch look at once.
func (c *Client) LookNow() {
	select {
	case c.look <- struct{}{}:
	default: // it is about to
	}
}

// SetUpdates keeps whether new versions are looked for on this computer, whoever is signed in.
func (c *Client) SetUpdates(on bool) error {
	c.mu.Lock()
	was := c.s.NoUpdates
	c.s.NoUpdates = !on
	err := c.save()
	if err != nil {
		c.s.NoUpdates = was
	}
	c.mu.Unlock()
	if on && err == nil {
		c.LookNow()
	}
	return err
}

// StartAgain starts program in place of this one, which is ending: called last, with its folders let go and its socket
// closed. What the old AppImage said of itself is not passed on.
func StartAgain(program string) error {
	cmd := exec.Command(program)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return slices.Contains([]string{"APPIMAGE", "APPDIR", "ARGV0", "OWD"}, name)
	})
	if home, err := os.UserHomeDir(); err == nil && runtime.GOOS == "linux" {
		cmd.Dir = home // not the old AppImage's folder, which would stay busy
	}
	onItsOwn(cmd)
	return cmd.Start()
}
