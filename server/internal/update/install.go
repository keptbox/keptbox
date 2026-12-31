package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// `kept update` (ADR 0024). This runs a program someone else sent, so nothing about the
// address, the connection or the manifest is trusted: only a signature, made with a key
// whose public half was built into this binary.

// PublicKeys are the keys releases are signed with, in base64, separated by commas so a
// key can be replaced over two releases. Built in: the owner's key, made with kept update keygen
// on 2026-12-06 (its private half is theirs, kept off any server). Another can be set at build time:
//
//	-ldflags "-X github.com/keptbox/keptbox/server/internal/update.PublicKeys=..."
var PublicKeys = "SdIGhroUMKmi024VlYd/HIVbwo5pZkIRtMJafycVmQE="

// Official is where releases are published: the newest release's manifest on GitHub (ADR 0049).
const Official = "https://github.com/keptbox/keptbox/releases/latest/download/keptbox.json"

// File is one platform's build in a manifest.
type File struct {
	URL       string `json:"url"`
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}

// Manifest is what the update address gives. Its version and url are also what the
// update notice reads.
type Manifest struct {
	Version string          `json:"version"`
	URL     string          `json:"url"`
	Files   map[string]File `json:"files"`
	// Important marks a release that fixes a security flaw. It, the version and the url are signed
	// together (Signature, see Trusted), so nobody can tell an administrator of a false one.
	Important bool   `json:"important,omitempty"`
	Signature string `json:"signature,omitempty"`

	dir string // where it was read from, if from a local file
}

// Record says what a swap replaced, for going back.
type Record struct {
	Version    string `json:"version"`
	Schema     int    `json:"schema"`
	ReplacedAt int64  `json:"replaced_at"`
}

const (
	maxBinary   = 1 << 30
	tryTimeout  = 20 * time.Second
	previousExt = ".previous"
	recordExt   = ".previous.json"
)

var (
	ErrNoKey     = errors.New("this build has no update key: replace the binary by hand")
	ErrSignature = errors.New("the update's signature is not valid: nothing was changed")
	ErrUpToDate  = errors.New("already up to date")
	// ErrAnotherVersion: another update came first, or somebody put another build there by hand.
	ErrAnotherVersion = errors.New("another version has been put in place meanwhile: start the program again, then look for updates")
	ErrBusy           = errors.New("another update is being installed: nothing was changed")
	ErrNoVersion      = errors.New("this build has no version number, so it cannot tell what is newer")
)

// Platform names this build's entry in a manifest.
func Platform() string { return runtime.GOOS + "-" + runtime.GOARCH }

// ParseKeys reads PublicKeys.
func ParseKeys(s string) ([]ed25519.PublicKey, error) {
	var keys []ed25519.PublicKey
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(part)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			return nil, errors.New("a built-in update key is not valid")
		}
		keys = append(keys, raw)
	}
	if len(keys) == 0 {
		return nil, ErrNoKey
	}
	return keys, nil
}

// signed is what a signature covers. The version and platform are in it, or an old build
// with a known flaw could be offered as a new one, or one platform's as another's.
func signed(version, platform string, f File) []byte {
	return fmt.Appendf(nil, "KeptBox update 1\n%s\n%s\n%s\n%d\n", version, platform, strings.ToLower(f.SHA256), f.Size)
}

// releaseSigned is what a release's own signature covers: what the update notice shows.
func releaseSigned(version, notes string, important bool) []byte {
	return fmt.Appendf(nil, "KeptBox release 1\n%s\n%s\n%t\n", version, notes, important)
}

// SignRelease returns the signature of a manifest's version, url and importance.
func SignRelease(key ed25519.PrivateKey, m Manifest) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, releaseSigned(m.Version, m.URL, m.Important)))
}

// Trusted says whether one of the keys signed this release's version, url and importance.
func (m Manifest) Trusted(keys []ed25519.PublicKey) error {
	sig, err := base64.StdEncoding.DecodeString(m.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrSignature
	}
	for _, k := range keys {
		if ed25519.Verify(k, releaseSigned(m.Version, m.URL, m.Important), sig) {
			return nil
		}
	}
	return ErrSignature
}

// Sign returns the signature for a file.
func Sign(key ed25519.PrivateKey, version, platform string, f File) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, signed(version, platform, f)))
}

// Verified returns this platform's file if one of the keys signed it.
func (m Manifest) Verified(platform string, keys []ed25519.PublicKey) (File, error) {
	f, ok := m.Files[platform]
	if !ok {
		return File{}, fmt.Errorf("version %s has no build for %s", m.Version, platform)
	}
	sig, err := base64.StdEncoding.DecodeString(f.Signature)
	if err != nil {
		return File{}, ErrSignature
	}
	for _, k := range keys {
		if ed25519.Verify(k, signed(m.Version, platform, f), sig) {
			if f.Size <= 0 || f.Size > maxBinary {
				return File{}, ErrSignature
			}
			return f, nil
		}
	}
	return File{}, ErrSignature
}

func httpsOnly(address string) error {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("%s: an update address must be https", address)
	}
	return nil
}

// Fetch reads a manifest from an https address, or from a local file, for a server that
// is not on the internet. Then a file's url is a name next to the manifest.
func Fetch(ctx context.Context, client *http.Client, address string) (Manifest, error) {
	var m Manifest
	if !strings.Contains(address, "://") {
		raw, err := os.ReadFile(address)
		if err != nil {
			return m, err
		}
		m.dir = filepath.Dir(address)
		return m, json.Unmarshal(raw, &m)
	}
	body, err := get(ctx, client, address)
	if err != nil {
		return m, err
	}
	defer body.Close()
	return m, json.NewDecoder(io.LimitReader(body, maxBody)).Decode(&m)
}

func get(ctx context.Context, client *http.Client, address string) (io.ReadCloser, error) {
	if err := httpsOnly(address); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	b := &body{ctx: ctx, cancel: cancel, timer: time.AfterFunc(silence, func() { cancel(errSilent) })}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		b.Close()
		return nil, err
	}
	req.Header.Set("User-Agent", "KeptBox")
	safe := *client
	safe.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return httpsOnly(r.URL.String())
	}
	res, err := safe.Do(req)
	if err != nil {
		b.Close()
		return nil, b.why(err)
	}
	b.r = res.Body
	if res.StatusCode != http.StatusOK {
		b.Close()
		return nil, fmt.Errorf("%s: status %d", address, res.StatusCode)
	}
	return b, nil
}

// silence is how long a server may say nothing. The whole may take as long as it takes on a slow line. A variable for the tests.
var silence = time.Minute

var errSilent = errors.New("the server stopped answering")

// body is an answer that ends when nothing more of it comes.
type body struct {
	r      io.ReadCloser
	ctx    context.Context
	cancel context.CancelCauseFunc
	timer  *time.Timer
}

func (b *body) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if n > 0 {
		b.timer.Reset(silence)
	}
	return n, b.why(err)
}

func (b *body) why(err error) error {
	if err != nil && context.Cause(b.ctx) == errSilent {
		return errSilent
	}
	return err
}

func (b *body) Close() error {
	b.timer.Stop()
	defer b.cancel(nil)
	if b.r == nil {
		return nil
	}
	return b.r.Close()
}

// Installer puts a new build in place of the running one.
type Installer struct {
	Exe      string // the binary to replace
	Current  string // its version
	Schema   int    // the database schema it knows
	Keys     []ed25519.PublicKey
	Client   *http.Client
	Platform string
	// KeepNone: nothing is kept of the one replaced, for a program with no database to go back with.
	KeepNone bool
}

// Check says whether the manifest offers something newer that is signed.
func (in Installer) Check(m Manifest) (File, error) {
	if _, ok := parse(in.Current); !ok {
		return File{}, ErrNoVersion
	}
	if _, ok := parse(m.Version); !ok {
		return File{}, fmt.Errorf("%q is not a version number", m.Version)
	}
	f, err := m.Verified(in.Platform, in.Keys)
	if err != nil {
		return File{}, err
	}
	if !Newer(m.Version, in.Current) {
		return File{}, ErrUpToDate
	}
	return f, nil
}

// Install replaces the binary. Until the last step, which is one rename, the running
// binary is untouched; if anything fails, what was here stays as it was.
func (in Installer) Install(ctx context.Context, m Manifest) error {
	f, err := in.Check(m)
	if err != nil {
		return err
	}
	dir := filepath.Dir(in.Exe)
	unlock, err := alone(dir)
	if err != nil {
		return err
	}
	defer unlock()
	// Whoever asked did so for the build they run, and what is newer was judged by that one. It is what is replaced, and kept to go back to: is it there still?
	if err := runs(ctx, in.Exe, in.Current); err != nil {
		return fmt.Errorf("%w (%w)", ErrAnotherVersion, err)
	}
	// Next to the binary: the final rename must not cross file systems.
	tmp, err := os.CreateTemp(dir, ".kept-update-*")
	if err != nil {
		return fmt.Errorf("cannot write next to the binary: %w", err)
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	src, err := in.open(ctx, m, f)
	if err != nil {
		return err
	}
	defer src.Close()
	sum := sha256.New()
	// One byte over is enough to know it is too long.
	n, err := io.Copy(io.MultiWriter(tmp, sum), io.LimitReader(src, f.Size+1))
	if err != nil {
		return err
	}
	if n != f.Size || !strings.EqualFold(hex.EncodeToString(sum.Sum(nil)), f.SHA256) {
		return errors.New("the download does not match its signature: nothing was changed")
	}
	if err := tmp.Chmod(0o755); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := runs(ctx, tmp.Name(), m.Version); err != nil {
		return fmt.Errorf("the new build does not run here, nothing was changed: %w", err)
	}

	if !in.KeepNone {
		if err := in.keepPrevious(); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp.Name(), in.Exe); err != nil {
		return err
	}
	syncDir(dir)
	return nil
}

func (in Installer) open(ctx context.Context, m Manifest, f File) (io.ReadCloser, error) {
	if m.dir == "" {
		return get(ctx, in.Client, f.URL)
	}
	if strings.Contains(f.URL, "://") {
		return get(ctx, in.Client, f.URL)
	}
	return os.Open(filepath.Join(m.dir, filepath.Base(f.URL)))
}

// runs starts a binary and looks for its version in what it says.
func runs(ctx context.Context, path, version string) error {
	ctx, cancel := context.WithTimeout(ctx, tryTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version").Output()
	if err != nil {
		return err
	}
	for _, word := range strings.Fields(string(out)) { // whole: 11.1.0 is not 1.1.0
		if strings.TrimPrefix(word, "v") == strings.TrimPrefix(version, "v") {
			return nil
		}
	}
	return fmt.Errorf("it says it is %q", strings.TrimSpace(string(out)))
}

func (in Installer) keepPrevious() error {
	record, err := json.Marshal(Record{Version: in.Current, Schema: in.Schema, ReplacedAt: time.Now().UnixMilli()})
	if err != nil {
		return err
	}
	if err := writeAtomic(in.Exe+recordExt, record, 0o640); err != nil {
		return err
	}
	// A second name for the same file: nothing is copied, and it needs no room.
	link := in.Exe + previousExt + ".tmp"
	os.Remove(link)
	if err := os.Link(in.Exe, link); err != nil {
		if err := copyFile(in.Exe, link); err != nil {
			return err
		}
	}
	return os.Rename(link, in.Exe+previousExt)
}

// Previous says what going back would go back to.
func Previous(exe string) (Record, error) {
	var r Record
	raw, err := os.ReadFile(exe + recordExt)
	if errors.Is(err, os.ErrNotExist) {
		return r, errors.New("nothing to go back to: no update was installed here")
	}
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return r, err
	}
	if _, err := os.Stat(exe + previousExt); err != nil {
		return r, fmt.Errorf("the previous build is gone: %w", err)
	}
	return r, nil
}

// CanRestore says why the previous binary cannot be put back, before anything else goes back with it.
func CanRestore(ctx context.Context, exe string, r Record) error {
	if err := runs(ctx, exe+previousExt, r.Version); err != nil {
		return fmt.Errorf("the previous build does not run: %w", err)
	}
	probe, err := os.CreateTemp(filepath.Dir(exe), ".kept-update-*")
	if err != nil {
		return fmt.Errorf("cannot write next to the binary: %w", err)
	}
	probe.Close()
	return os.Remove(probe.Name())
}

// PreviousKnows says whether the server of the previous binary has this setting.
func PreviousKnows(ctx context.Context, exe, flag string) bool {
	ctx, cancel := context.WithTimeout(ctx, tryTimeout)
	defer cancel()
	said, _ := exec.CommandContext(ctx, exe+previousExt, "serve", "-h").CombinedOutput() // it ends with an error, having said it all
	return slices.Contains(strings.Fields(string(said)), "-"+flag)
}

// Restore puts the previous binary back, after trying that it runs. The newer one stays
// next to it, as .rolled-back.
func Restore(ctx context.Context, exe string, r Record) error {
	unlock, err := alone(filepath.Dir(exe))
	if err != nil {
		return err
	}
	defer unlock()
	if err := CanRestore(ctx, exe, r); err != nil {
		return err
	}
	newerOne := exe + ".rolled-back"
	os.Remove(newerOne)
	if err := os.Link(exe, newerOne); err != nil {
		if err := copyFile(exe, newerOne); err != nil {
			return err
		}
	}
	if err := os.Rename(exe+previousExt, exe); err != nil {
		return err
	}
	syncDir(filepath.Dir(exe))
	return os.Remove(exe + recordExt)
}

var toDisk = (*os.File).Sync // tests imagine a disk here

// writeAtomic has the disk write it down before it has its name: empty after a power cut, it said that there was nothing to go back to.
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = toDisk(f)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

func copyFile(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o755) // never over what is there: it may be another name of from
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if err == nil {
		err = toDisk(dst)
	}
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(to)
	}
	return err
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}
