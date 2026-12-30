package update

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func script(says string) []byte {
	return fmt.Appendf(nil, "#!/bin/sh\necho 'kept %s (abc, go1)'\n", says)
}

type setup struct {
	in      Installer
	key     ed25519.PrivateKey
	binary  []byte
	hits    atomic.Int64
	server  *httptest.Server
	dir     string
	oldExe  []byte
	version string
}

func newSetup(t *testing.T) *setup {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s := &setup{key: private, binary: script("v1.1.0"), dir: t.TempDir(), oldExe: script("v1.0.0"), version: "1.1.0"}
	s.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.hits.Add(1)
		w.Write(s.binary)
	}))
	t.Cleanup(s.server.Close)
	exe := filepath.Join(s.dir, "kept")
	if err := os.WriteFile(exe, s.oldExe, 0o755); err != nil {
		t.Fatal(err)
	}
	s.in = Installer{Exe: exe, Current: "1.0.0", Schema: 12, Keys: []ed25519.PublicKey{public}, Client: s.server.Client(), Platform: "linux-test"}
	return s
}

// manifest is a correct one for what the server serves.
func (s *setup) manifest() Manifest {
	sum := sha256.Sum256(s.binary)
	f := File{URL: s.server.URL + "/kept", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(s.binary))}
	f.Signature = Sign(s.key, s.version, "linux-test", f)
	return Manifest{Version: s.version, Files: map[string]File{"linux-test": f}}
}

func (s *setup) untouched(t *testing.T) {
	t.Helper()
	got, err := os.ReadFile(s.in.Exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(s.oldExe) {
		t.Error("the binary was changed")
	}
	left, _ := filepath.Glob(filepath.Join(s.dir, ".kept-update-*"))
	if len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestInstallReplacesTheBinaryAndKeepsTheOldOne(t *testing.T) {
	s := newSetup(t)
	if err := s.in.Install(context.Background(), s.manifest()); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(s.in.Exe)
	if string(got) != string(s.binary) {
		t.Fatal("the new binary is not in place")
	}
	old, _ := os.ReadFile(s.in.Exe + previousExt)
	if string(old) != string(s.oldExe) {
		t.Fatal("the old binary was not kept")
	}
	if fi, _ := os.Stat(s.in.Exe); fi.Mode().Perm()&0o100 == 0 {
		t.Error("the new binary cannot be run")
	}
	r, err := Previous(s.in.Exe)
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != "1.0.0" || r.Schema != 12 || r.ReplacedAt == 0 {
		t.Errorf("record: %+v", r)
	}
}

// Two updates begun on the same version, the one of the older release slower: it does not go over the newer one that came first, nor over anything else.
func TestADelayedUpdateLeavesTheNewerOne(t *testing.T) {
	s := newSetup(t)
	slow, m := s.in, s.manifest()
	s.binary, s.version = script("v1.2.0"), "1.2.0"
	if err := s.in.Install(context.Background(), s.manifest()); err != nil {
		t.Fatal(err)
	}
	s.oldExe, s.binary = s.binary, script("v1.1.0")
	if err := slow.Install(context.Background(), m); !errors.Is(err, ErrAnotherVersion) {
		t.Errorf("the slow one: %v", err)
	}
	s.untouched(t)
	if r, err := Previous(s.in.Exe); err != nil || r.Version != "1.0.0" {
		t.Errorf("what going back goes back to: %+v, %v", r, err)
	}
	if s.hits.Load() != 1 {
		t.Errorf("%d downloads", s.hits.Load())
	}
}

func TestInstallFromALocalManifest(t *testing.T) {
	s := newSetup(t)
	m := s.manifest()
	f := m.Files["linux-test"]
	f.URL = "../../etc/kept-new" // only the name counts: it stays next to the manifest
	m.Files["linux-test"] = f
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kept-new"), s.binary, 0o644); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(m)
	path := filepath.Join(dir, "manifest.json")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	read, err := Fetch(context.Background(), nil, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.in.Install(context.Background(), read); err != nil {
		t.Fatal(err)
	}
	if s.hits.Load() != 0 {
		t.Error("it went to the network")
	}
}

// Each of these changes something after signing, or signs with the wrong thing. None
// may download anything, and none may touch the binary.
func TestManifestsThatMustBeRefused(t *testing.T) {
	cases := map[string]func(*setup, *Manifest){
		"signed with another key": func(s *setup, m *Manifest) {
			_, other, _ := ed25519.GenerateKey(rand.Reader)
			f := m.Files["linux-test"]
			f.Signature = Sign(other, s.version, "linux-test", f)
			m.Files["linux-test"] = f
		},
		"an old build called new": func(_ *setup, m *Manifest) { m.Version = "9.9.9" },
		"another platform's build": func(s *setup, m *Manifest) {
			f := m.Files["linux-test"]
			f.Signature = Sign(s.key, s.version, "windows-test", f)
			m.Files["linux-test"] = f
		},
		"another hash": func(_ *setup, m *Manifest) {
			f := m.Files["linux-test"]
			f.SHA256 = strings.Repeat("0", 64)
			m.Files["linux-test"] = f
		},
		"another size": func(_ *setup, m *Manifest) {
			f := m.Files["linux-test"]
			f.Size++
			m.Files["linux-test"] = f
		},
		"no signature": func(_ *setup, m *Manifest) {
			f := m.Files["linux-test"]
			f.Signature = ""
			m.Files["linux-test"] = f
		},
		"a signature that is not base64": func(_ *setup, m *Manifest) {
			f := m.Files["linux-test"]
			f.Signature = "!!!"
			m.Files["linux-test"] = f
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			s := newSetup(t)
			m := s.manifest()
			change(s, &m)
			if err := s.in.Install(context.Background(), m); !errors.Is(err, ErrSignature) {
				t.Fatalf("got %v", err)
			}
			if s.hits.Load() != 0 {
				t.Error("it downloaded before checking")
			}
			s.untouched(t)
		})
	}
}

func TestDownloadsThatMustBeRefused(t *testing.T) {
	for name, change := range map[string]func(*setup){
		"changed on the way": func(s *setup) { s.binary = script("v1.1.0-evil") },
		"cut short":          func(s *setup) { s.binary = s.binary[:5] },
		"with more at the end": func(s *setup) {
			s.binary = append(append([]byte{}, s.binary...), "\nrm -rf /\n"...)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSetup(t)
			m := s.manifest()
			change(s)
			if err := s.in.Install(context.Background(), m); err == nil {
				t.Fatal("installed")
			}
			s.untouched(t)
			if _, err := os.Stat(s.in.Exe + previousExt); err == nil {
				t.Error("it got as far as keeping the old binary")
			}
		})
	}
}

// The real attack: the same size, the right version when asked, and something else
// besides. Only the hash can tell, and it must tell before the file ever runs.
func TestAChangedBuildOfTheSameSizeIsNeverRun(t *testing.T) {
	s := newSetup(t)
	marker := filepath.Join(s.dir, "it-ran")
	good := fmt.Appendf(nil, "#!/bin/sh\necho 'kept v1.1.0 (abc, go1)'\n# %s\n", strings.Repeat("x", len(marker)+20))
	evil := fmt.Appendf(nil, "#!/bin/sh\necho 'kept v1.1.0 (abc, go1)'\ntouch %s\n", marker)
	evil = append(evil, []byte("#"+strings.Repeat("x", len(good)-len(evil)-2)+"\n")...)
	if len(evil) != len(good) {
		t.Fatalf("sizes differ: %d, %d", len(evil), len(good))
	}
	s.binary = good
	m := s.manifest()
	s.binary = evil
	if err := s.in.Install(context.Background(), m); err == nil {
		t.Fatal("installed")
	}
	s.untouched(t)
	if _, err := os.Stat(marker); err == nil {
		t.Error("the changed build was run")
	}
}

func TestABuildThatDoesNotRunIsNotInstalled(t *testing.T) {
	for name, binary := range map[string][]byte{
		"fails":               []byte("#!/bin/sh\nexit 1\n"),
		"not a program":       []byte("this is no program"),
		"says something else": script("v0.0.1"),
	} {
		t.Run(name, func(t *testing.T) {
			s := newSetup(t)
			s.binary = binary
			if err := s.in.Install(context.Background(), s.manifest()); err == nil {
				t.Fatal("installed")
			}
			s.untouched(t)
		})
	}
}

func TestNothingNewerIsNotInstalled(t *testing.T) {
	for _, v := range []string{"1.0.0", "0.9.0"} {
		s := newSetup(t)
		s.version = v
		if err := s.in.Install(context.Background(), s.manifest()); !errors.Is(err, ErrUpToDate) {
			t.Fatalf("%s: %v", v, err)
		}
		s.untouched(t)
	}
}

func TestABuildWithoutAVersionIsNotUpdated(t *testing.T) {
	s := newSetup(t)
	s.in.Current = "dev"
	if err := s.in.Install(context.Background(), s.manifest()); !errors.Is(err, ErrNoVersion) {
		t.Fatal(err)
	}
}

func TestAddressesMustBeHTTPS(t *testing.T) {
	s := newSetup(t)
	m := s.manifest()
	f := m.Files["linux-test"]
	f.URL = "http://example.test/kept"
	f.Signature = Sign(s.key, s.version, "linux-test", f)
	m.Files["linux-test"] = f
	if err := s.in.Install(context.Background(), m); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("got %v", err)
	}
	s.untouched(t)
	if _, err := Fetch(context.Background(), http.DefaultClient, "http://example.test/m.json"); err == nil {
		t.Fatal("read a manifest over http")
	}
}

func TestAFolderThatCannotBeWrittenChangesNothing(t *testing.T) {
	s := newSetup(t)
	if err := os.Chmod(s.dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(s.dir, 0o755)
	if err := s.in.Install(context.Background(), s.manifest()); err == nil {
		t.Fatal("installed")
	}
	s.untouched(t)
}

func TestKeys(t *testing.T) {
	if _, err := ParseKeys(""); !errors.Is(err, ErrNoKey) {
		t.Fatal(err)
	}
	if _, err := ParseKeys("bm90IGEga2V5"); err == nil {
		t.Fatal("a short key was accepted")
	}
	s := newSetup(t)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	s.in.Keys = append([]ed25519.PublicKey{other.Public().(ed25519.PublicKey)}, s.in.Keys...)
	if _, err := s.in.Check(s.manifest()); err != nil {
		t.Fatalf("the second key of two: %v", err)
	}
}

func TestRestoreGoesBackAndKeepsTheNewerOne(t *testing.T) {
	s := newSetup(t)
	if err := s.in.Install(context.Background(), s.manifest()); err != nil {
		t.Fatal(err)
	}
	r, err := Previous(s.in.Exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := Restore(context.Background(), s.in.Exe, r); err != nil {
		t.Fatal(err)
	}
	s.untouched(t)
	if got, _ := os.ReadFile(s.in.Exe + ".rolled-back"); string(got) != string(s.binary) {
		t.Error("the newer build was not kept")
	}
	if _, err := Previous(s.in.Exe); err == nil {
		t.Error("it can go back twice")
	}
}

func TestRestoreRefusesABrokenPreviousBuild(t *testing.T) {
	s := newSetup(t)
	if err := s.in.Install(context.Background(), s.manifest()); err != nil {
		t.Fatal(err)
	}
	r, _ := Previous(s.in.Exe)
	if err := os.Remove(s.in.Exe + previousExt); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.in.Exe+previousExt, []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Restore(context.Background(), s.in.Exe, r); err == nil {
		t.Fatal("went back to a build that does not run")
	}
	if got, _ := os.ReadFile(s.in.Exe); string(got) != string(s.binary) {
		t.Error("the working build was replaced")
	}
}

func TestNothingToGoBackTo(t *testing.T) {
	s := newSetup(t)
	if _, err := Previous(s.in.Exe); err == nil {
		t.Fatal("found something")
	}
}

// The desktop program has no database to go back with: nothing is left beside it.
func TestKeepNoneLeavesNothingBeside(t *testing.T) {
	s := newSetup(t)
	s.in.KeepNone = true
	if err := s.in.Install(context.Background(), s.manifest()); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(s.in.Exe)
	all, _ := os.ReadDir(s.dir)
	if string(got) != string(s.binary) || len(all) != 1 {
		t.Fatalf("%v", all)
	}
}

// 11.1.0 has 1.1.0 in it, and is another.
func TestABuildOfALongerVersionIsNotTheOne(t *testing.T) {
	s := newSetup(t)
	s.binary = script("v11.1.0")
	if err := s.in.Install(context.Background(), s.manifest()); err == nil {
		t.Fatal("installed")
	}
	s.untouched(t)
}

// Two at a time took each other's halves: the build before was the new one, and going back was gone.
func TestTwoUpdatesAtOnceDoNotMix(t *testing.T) {
	s := newSetup(t)
	inside, on := make(chan struct{}), make(chan struct{})
	slow := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(inside)
		<-on
		w.Write(s.binary)
	}))
	t.Cleanup(slow.Close)
	first, m := s.in, s.manifest()
	first.Client = slow.Client()
	f := m.Files["linux-test"]
	f.URL = slow.URL + "/kept"
	m.Files = map[string]File{"linux-test": f}
	done := make(chan error)
	go func() { done <- first.Install(context.Background(), m) }()
	<-inside
	if err := s.in.Install(context.Background(), s.manifest()); !errors.Is(err, ErrBusy) {
		t.Errorf("a second update beside the first: %v", err)
	}
	close(on)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if old, _ := os.ReadFile(s.in.Exe + previousExt); string(old) != string(s.oldExe) {
		t.Errorf("the build before is %q", old)
	}
	s.in.Current, s.version, s.binary = "1.1.0", "1.2.0", script("v1.2.0")
	if err := s.in.Install(context.Background(), s.manifest()); err != nil {
		t.Errorf("the lock stayed: %v", err)
	}
}

func TestACopyNeverEmptiesItsOwnSource(t *testing.T) {
	dir := t.TempDir()
	one, two := filepath.Join(dir, "one"), filepath.Join(dir, "two")
	if err := os.WriteFile(one, []byte("the program"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(one, two); err != nil {
		t.Skip(err)
	}
	if err := copyFile(one, two); err == nil {
		t.Error("copied over a file that is there")
	}
	if raw, _ := os.ReadFile(one); string(raw) != "the program" {
		t.Errorf("the program is %q now", raw)
	}
}

func TestNoRedirectLeadsToPlainHTTP(t *testing.T) {
	s := newSetup(t)
	var asked atomic.Int64
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.Write(s.binary)
	}))
	t.Cleanup(plain.Close)
	turn := httptest.NewTLSServer(http.RedirectHandler(plain.URL, http.StatusFound))
	t.Cleanup(turn.Close)
	in, m := s.in, s.manifest()
	in.Client = turn.Client()
	f := m.Files["linux-test"]
	f.URL = turn.URL
	m.Files = map[string]File{"linux-test": f}
	if err := in.Install(context.Background(), m); err == nil || asked.Load() != 0 {
		t.Errorf("followed to plain http: %v, asked %d times", err, asked.Load())
	}
	s.untouched(t)
}

// A server that says nothing more ends the update; one that is only slow does not.
func TestASilentServerIsNotWaitedForWithoutEnd(t *testing.T) {
	defer func(was time.Duration) { silence = was }(silence)
	silence = time.Second
	quiet := make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/never":
			<-quiet
		case "/half":
			w.Write([]byte("half"))
			w.(http.Flusher).Flush()
			<-quiet
		default:
			for range 5 {
				w.Write([]byte("slow "))
				w.(http.Flusher).Flush()
				time.Sleep(300 * time.Millisecond)
			}
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(quiet) })
	for path, want := range map[string]string{"/never": "", "/half": "half", "/slow": "slow slow slow slow slow "} {
		var got []byte
		b, err := get(context.Background(), srv.Client(), srv.URL+path)
		if err == nil {
			got, err = io.ReadAll(b)
			b.Close()
		}
		if string(got) != want || (path == "/slow") != (err == nil) || (err != nil && !errors.Is(err, errSilent)) {
			t.Errorf("%s: %q, %v", path, got, err)
		}
	}
}

// What is there to go back to is on the disk before it has its name, whole or not at all: a power cut right after an update left it empty.
func TestWhatToGoBackToIsOnTheDisk(t *testing.T) {
	was := toDisk
	defer func() { toDisk = was }()
	dir := t.TempDir()
	record, from, to := filepath.Join(dir, "kept"+recordExt), filepath.Join(dir, "kept"), filepath.Join(dir, "kept"+previousExt)
	if err := os.WriteFile(from, script("1.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	var asked []string
	fail := false
	toDisk = func(f *os.File) error {
		if fail {
			return errors.New("the disk is gone")
		}
		b, err := os.ReadFile(f.Name())
		if err != nil {
			return err
		}
		if _, err := os.Stat(record); err == nil && filepath.Base(f.Name()) != "kept"+previousExt {
			t.Error("it had its name before the disk had it")
		}
		asked = append(asked, string(b))
		return nil
	}
	if err := writeAtomic(record, []byte("the record"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(from, to); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 2 || asked[0] != "the record" || asked[1] != string(script("1.0.0")) {
		t.Fatalf("%q", asked)
	}
	fail = true
	os.Remove(to)
	if writeAtomic(record, []byte("another"), 0o640) == nil || copyFile(from, to) == nil {
		t.Fatal("said yes to what the disk did not take")
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*"))
	if b, _ := os.ReadFile(record); string(b) != "the record" || len(left) != 2 {
		t.Fatalf("%q, %v", b, left)
	}
}
