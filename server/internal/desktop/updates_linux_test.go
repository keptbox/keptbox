package desktop

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/update"
)

// The signed updates of the desktop program (ADR 0083), against a server that is not to be trusted. A small script
// stands for the AppImage: it says its version, as the program does.

func scriptOf(version string) string {
	return "#!/bin/sh\n[ \"$1\" = version ] || exit 3\necho ran >> \"${0%/*}/ran\"\necho keptbox-desktop " + version + "\n"
}

type release struct {
	t     *testing.T
	key   ed25519.PrivateKey
	m     update.Manifest
	file  string // what is sent as the AppImage
	list  func(http.ResponseWriter, *http.Request)
	ups   *Updates
	image string
}

const oldOne = "#!/bin/sh\n[ \"$1\" = version ] || exit 3\necho keptbox-desktop 1.0.0\n"

func newRelease(t *testing.T, version string) *release {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	r := &release{t: t, key: key, file: scriptOf(version), image: filepath.Join(t.TempDir(), "Kept Box.AppImage")}
	if err := os.WriteFile(r.image, []byte(oldOne), 0o755); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch {
		case q.URL.Path == "/file":
			fmt.Fprint(w, r.file)
		case r.list != nil:
			r.list(w, q)
		default:
			json.NewEncoder(w).Encode(r.m)
		}
	}))
	t.Cleanup(srv.Close)
	client := srv.Client()
	client.CheckRedirect = httpsOnly
	r.ups = &Updates{Address: srv.URL, Current: "1.0.0", Image: r.image, Keys: []ed25519.PublicKey{pub}, Client: client}
	r.m = update.Manifest{Version: version, URL: "https://example.org/" + version, Files: map[string]update.File{}}
	r.add(UpdatePlatform, srv.URL+"/file")
	return r
}

// add signs the file for a platform, and the release.
func (r *release) add(platform, address string) {
	f := update.File{URL: address, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(r.file))), Size: int64(len(r.file))}
	f.Signature = update.Sign(r.key, r.m.Version, platform, f)
	r.m.Files[platform] = f
	r.m.Signature = update.SignRelease(r.key, r.m)
}

// asItWas says that the AppImage is the old one, and nothing is left beside it.
func (r *release) asItWas(ran bool) {
	r.t.Helper()
	if b, err := os.ReadFile(r.image); err != nil || string(b) != oldOne {
		r.t.Fatalf("the AppImage: %q %v", b, err)
	}
	left, _ := os.ReadDir(filepath.Dir(r.image))
	want := 1
	if ran {
		want = 2
	}
	if len(left) != want {
		r.t.Fatalf("beside it: %v", left)
	}
}

func TestANewVersionIsPutInTheAppImagesPlace(t *testing.T) {
	r := newRelease(t, "1.1.0")
	n, err := r.ups.Look(t.Context())
	if err != nil || n == nil || n.Version != "1.1.0" || n.Page != "https://example.org/1.1.0" || !n.Install {
		t.Fatal(n, err)
	}
	r.asItWas(false) // only looked: nothing is fetched or run before the person says so
	if err := r.ups.Install(t.Context(), n); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(r.image)
	info, _ := os.Stat(r.image)
	if err != nil || string(b) != scriptOf("1.1.0") || info.Mode().Perm() != 0o755 {
		t.Fatal(string(b), info.Mode(), err)
	}
	if left, _ := os.ReadDir(filepath.Dir(r.image)); len(left) != 2 { // it, and "ran" of the trial
		t.Fatal(left)
	}
	if n, err := r.ups.Look(t.Context()); n != nil || err != nil {
		t.Fatal("offered again before the restart: ", n, err)
	}
}

// The person said yes to a version newer than the one that runs. Another one put there meanwhile, by hand or by a second window, is not
// replaced for that: it may be newer still.
func TestAnotherVersionPutThereMeanwhileStays(t *testing.T) {
	r := newRelease(t, "1.1.0")
	n, err := r.ups.Look(t.Context())
	if err != nil || n == nil {
		t.Fatal(n, err)
	}
	other := strings.Replace(oldOne, "1.0.0", "1.2.0", 1)
	if err := os.WriteFile(r.image, []byte(other), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.ups.Install(t.Context(), n); !errors.Is(err, update.ErrAnotherVersion) {
		t.Error("it says", err)
	}
	if b, err := os.ReadFile(r.image); err != nil || string(b) != other {
		t.Errorf("in its place: %q %v", b, err)
	}
}

func TestNoOtherVersionIsOffered(t *testing.T) {
	signature := errors.New("any")
	for name, c := range map[string]struct {
		version string
		change  func(*release)
		err     error
	}{
		"older":      {"0.9.9", func(*release) {}, nil},
		"the same":   {"1.0.0", func(*release) {}, nil},
		"no desktop": {"1.1.0", func(r *release) { delete(r.m.Files, UpdatePlatform); r.add("linux-amd64", "https://example.org/kept") }, nil},
		"another key": {"1.1.0", func(r *release) {
			_, r.key, _ = ed25519.GenerateKey(nil)
			r.add(UpdatePlatform, r.m.Files[UpdatePlatform].URL)
		}, update.ErrSignature},
		"not signed":      {"1.1.0", func(r *release) { r.m.Signature = "" }, update.ErrSignature},
		"another page":    {"1.1.0", func(r *release) { r.m.URL = "https://example.net/" }, update.ErrSignature},
		"another version": {"1.1.0", func(r *release) { r.m.Version = "1.2.0" }, update.ErrSignature},
		"the server's file": {"1.1.0", func(r *release) {
			r.add("linux-amd64", r.m.Files[UpdatePlatform].URL)
			r.m.Files[UpdatePlatform] = r.m.Files["linux-amd64"]
		}, update.ErrSignature},
		"not a list": {"1.1.0", func(r *release) { r.list = func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>") } }, signature},
		"sent on to http": {"1.1.0", func(r *release) {
			r.list = func(w http.ResponseWriter, q *http.Request) { http.Redirect(w, q, "http://"+q.Host+"/", 302) }
		}, signature},
		"sent on for ever": {"1.1.0", func(r *release) {
			r.list = func(w http.ResponseWriter, q *http.Request) { http.Redirect(w, q, "/again", 302) }
		}, signature},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRelease(t, c.version)
			c.change(r)
			n, err := r.ups.Look(t.Context())
			if n != nil || (err == nil) != (c.err == nil) || c.err != nil && c.err != signature && !errors.Is(err, c.err) {
				t.Fatal(n, err)
			}
			r.asItWas(false)
		})
	}
}

func TestAFailedInstallLeavesTheAppImageAsItWas(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*release)
		ran    bool
	}{
		"other bytes": {func(r *release) { r.file = strings.Replace(r.file, "exit 3", "exit 4", 1) }, false},
		"cut short":   {func(r *release) { r.file = r.file[:20] }, false},
		"too long":    {func(r *release) { r.file += "\n" }, false},
		"will not start": {func(r *release) {
			r.file = "#!/bin/sh\nexit 1\n"
			r.add(UpdatePlatform, r.m.Files[UpdatePlatform].URL)
		}, false},
		"says 11.1.0": {func(r *release) {
			r.file = scriptOf("11.1.0")
			r.add(UpdatePlatform, r.m.Files[UpdatePlatform].URL)
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRelease(t, "1.1.0")
			if name == "will not start" || name == "says 11.1.0" {
				c.change(r)
			}
			n, err := r.ups.Look(t.Context())
			if err != nil || n == nil {
				t.Fatal(n, err)
			}
			if name != "will not start" && name != "says 11.1.0" {
				c.change(r) // after it was offered
			}
			if err := r.ups.Install(t.Context(), n); err == nil {
				t.Fatal("installed")
			}
			r.asItWas(c.ran)
		})
	}
	t.Run("no right to write", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root may write anywhere")
		}
		r := newRelease(t, "1.1.0")
		n, err := r.ups.Look(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Dir(r.image)
		os.Chmod(dir, 0o555)
		defer os.Chmod(dir, 0o755)
		if err := r.ups.Install(t.Context(), n); err == nil {
			t.Fatal("installed")
		}
		r.asItWas(false)
	})
	t.Run("a package", func(t *testing.T) {
		r := newRelease(t, "1.1.0")
		r.ups.Image = ""
		n, err := r.ups.Look(t.Context())
		if err != nil || n == nil || n.Install {
			t.Fatal(n, err)
		}
		if err := r.ups.Install(t.Context(), n); err == nil {
			t.Fatal("installed")
		}
	})
}

func TestNewVersionsAreLookedForWhileWanted(t *testing.T) {
	r := newRelease(t, "1.1.0")
	asked := make(chan struct{}, 100)
	r.list = func(w http.ResponseWriter, _ *http.Request) {
		asked <- struct{}{}
		json.NewEncoder(w).Encode(r.m)
	}
	path := filepath.Join(t.TempDir(), "desktop.json")
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetUpdates(false); err != nil {
		t.Fatal(err)
	}
	if again, err := Open(path); err != nil || !again.Settings().NoUpdates {
		t.Fatal("not kept", err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	told := make(chan string, 100)
	go c.lookEach(ctx, r.ups, 20*time.Millisecond, func(n *Update) { told <- n.Version })
	time.Sleep(150 * time.Millisecond)
	if len(asked) != 0 {
		t.Fatal("asked though it is turned off")
	}
	if err := c.SetUpdates(true); err != nil {
		t.Fatal(err)
	}
	select {
	case v := <-told:
		if v != "1.1.0" {
			t.Fatal(v)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("not told")
	}
	for range 3 { // it goes on looking
		select {
		case <-asked:
		case <-time.After(5 * time.Second):
			t.Fatal("it stopped looking")
		}
	}
	if len(told) != 0 {
		t.Fatal("told of the same one twice")
	}
	if err := c.SignOut(); err != nil || c.Settings().NoUpdates {
		t.Fatal(err)
	}
	c.SetUpdates(false)
	if err := c.SignOut(); err != nil || !c.Settings().NoUpdates {
		t.Fatal("signing out turned it on: ", err)
	}
}

func TestWhichAppImageItIs(t *testing.T) {
	const exe = "/tmp/.mount_KeptBo/" + packaged
	for _, c := range []struct{ exe, image, dir, want string }{
		{exe, "/home/a/Kept Box.AppImage", "/tmp/.mount_KeptBo", "/home/a/Kept Box.AppImage"},
		{exe, "", "/tmp/.mount_KeptBo", ""},
		{exe, "/home/a/k.AppImage", "", ""},
		{exe, "k.AppImage", "/tmp/.mount_KeptBo", ""},
		{exe, "/home/a/k\nExec=evil", "/tmp/.mount_KeptBo", ""},
		{"/" + packaged, "/home/a/editor.AppImage", "/tmp/.mount_editor", ""}, // started from another AppImage's terminal
		{"/home/a/keptbox-desktop", "/home/a/editor.AppImage", "/tmp/.mount_editor", ""},
	} {
		if got := appImage(c.exe, c.image, c.dir); got != c.want {
			t.Errorf("%q %q %q: %q", c.exe, c.image, c.dir, got)
		}
	}
}

func TestStartedAgainWithoutTheOldOnesNames(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	program := filepath.Join(dir, "new one")
	os.WriteFile(program, []byte("#!/bin/sh\necho \"$APPIMAGE$APPDIR$OWD$ARGV0|$KEPT_STAYS|$PWD|$#\" > '"+out+".part'\nmv '"+out+".part' '"+out+"'\n"), 0o755)
	for _, v := range []string{"APPIMAGE", "APPDIR", "OWD", "ARGV0", "KEPT_STAYS"} {
		t.Setenv(v, "old")
	}
	t.Setenv("HOME", dir)
	if err := StartAgain(program); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if b, err := os.ReadFile(out); err == nil {
			if string(b) != "|old|"+dir+"|0\n" {
				t.Fatalf("%q", b)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("not started")
}

// What the AppImage set for its own libraries does not reach the programs it opens; the person's own paths do.
func TestTheAppImagesLibrariesStayItsOwn(t *testing.T) {
	for paths, want := range map[string]string{
		"/tmp/.mount_K/usr/lib/more/libXi:/opt/lib": "/opt/lib",
		"/tmp/.mount_K/a:/tmp/.mount_K/b":           "",
		"/tmp/.mount_K2/a:":                         "/tmp/.mount_K2/a",
		"":                                          "",
	} {
		if got := librariesOutside(paths, "/tmp/.mount_K"); got != want {
			t.Errorf("%q: %q", paths, got)
		}
	}
}

// GitHub sends on to where it keeps its files: followed there, and not to a connection anybody can read or for ever.
func TestSentOnOnlyToHTTPS(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { t.Error("asked in the open") }))
	defer plain.Close()
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, map[string]string{"/open": plain.URL, "/round": "/round", "/on": "/there"}[r.URL.Path], http.StatusFound)
	}))
	defer s.Close()
	c := s.Client()
	c.CheckRedirect = httpsOnly
	for path, sent := range map[string]string{"/open": "not https", "/round": "too often"} {
		if _, err := c.Get(s.URL + path); err == nil || !strings.Contains(err.Error(), sent) {
			t.Errorf("%s: %v", path, err)
		}
	}
}

// The AppImage's runtime unmounts it when the last holder of a pipe it handed down is gone: a program started from here, the new
// version above all, must not be one, or the old one stays mounted for as long as it runs.
func TestWhatWasHandedDownIsNotPassedOn(t *testing.T) {
	var p [2]int
	if err := syscall.Pipe(p[:]); err != nil { // open in children, as the runtime's is
		t.Fatal(err)
	}
	defer syscall.Close(p[0])
	defer syscall.Close(p[1])
	holds := func() bool {
		out, err := exec.Command("sh", "-c", fmt.Sprintf("[ -e /proc/$$/fd/%d ] && echo yes || echo no", p[1])).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out)) == "yes"
	}
	if !holds() {
		t.Fatal("the test's own pipe does not reach a child")
	}
	keepOpenFiles()
	if holds() {
		t.Fatal("passed on")
	}
	if _, err := syscall.Write(p[1], []byte("x")); err != nil {
		t.Fatal("closed here: ", err)
	}
}

// The settings say when it was last looked, and what came of it; the person can have it look now.
func TestTheLastLookIsKept(t *testing.T) {
	r := newRelease(t, "1.0.0")
	if at, _ := r.ups.LastLook(); !at.IsZero() {
		t.Fatal("looked before it was started: ", at)
	}
	c, _ := Open(filepath.Join(t.TempDir(), "desktop.json"))
	looked := make(chan struct{}, 8)
	r.ups.Looked = func() { looked <- struct{}{} }
	wait := func() (time.Time, error) {
		t.Helper()
		select {
		case <-looked:
		case <-time.After(10 * time.Second):
			t.Fatal("no look")
		}
		return r.ups.LastLook()
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	told := make(chan string, 8)
	go c.lookEach(ctx, r.ups, time.Hour, func(n *Update) { told <- n.Version })
	first, err := wait()
	if err != nil || time.Since(first) > time.Minute {
		t.Fatalf("%v %v", first, err)
	}
	r.list = func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "busy", http.StatusServiceUnavailable) }
	c.LookNow()
	if at, err := wait(); err == nil || !at.Equal(first) {
		t.Fatalf("a look that failed: %v %v", at, err)
	}
	r.list = nil
	r.m.Version = "1.1.0"
	r.m.Files = map[string]update.File{}
	r.add(UpdatePlatform, r.ups.Address+"/file")
	c.LookNow()
	if at, err := wait(); err != nil || !at.After(first) {
		t.Fatalf("a look that went well again: %v %v", at, err)
	}
	if v := <-told; v != "1.1.0" {
		t.Fatal(v)
	}
}
