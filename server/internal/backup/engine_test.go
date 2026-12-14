package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type memSource struct {
	files map[string]string
	bad   map[string]error
	lie   map[string]bool // the file differs from its recorded hash
	extra string
}

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func (m *memSource) Entries(context.Context) ([]Entry, error) {
	out := []Entry{{Path: "docs", Dir: true, Mtime: 1000}}
	for p, c := range m.files {
		e := Entry{Path: p, Size: int64(len(c)), Mtime: 1700000000000, Hash: sum(c)}
		if m.lie[p] {
			e.Hash = sum(c + "x")
		}
		out = append(out, e)
	}
	return out, nil
}

func (m *memSource) Open(_ context.Context, e Entry) (io.ReadCloser, error) {
	if err := m.bad[e.Path]; err != nil {
		return nil, err
	}
	return io.NopCloser(strings.NewReader(m.files[e.Path])), nil
}

func (m *memSource) Extra(context.Context) (json.RawMessage, error) {
	if m.extra == "" {
		return nil, nil
	}
	return json.RawMessage(m.extra), nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time {
	c.t = c.t.Add(time.Second)
	return c.t
}

func newRepo(t *testing.T, target Target) *Engine {
	t.Helper()
	c, keys, err := NewConfig("a long passphrase")
	if err != nil {
		t.Fatal(err)
	}
	if err := CreateRepo(context.Background(), target, "repo1", c); err != nil {
		t.Fatal(err)
	}
	ck := &clock{time.Unix(1_800_000_000, 0)}
	return &Engine{Target: target, Repo: "repo1", Keys: keys, NewHash: func() hash.Hash { return sha256.New() }, Now: ck.now}
}

func restored(t *testing.T, e *Engine, name string) map[string]string {
	t.Helper()
	dir := t.TempDir()
	if _, err := e.Restore(context.Background(), name, dir); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && fi.Mode().IsRegular() {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(dir, p)
			out[filepath.ToSlash(rel)] = string(b)
		}
		return nil
	})
	return out
}

var sample = map[string]string{
	"docs/secret-plans.txt": "the launch code is swordfish",
	"empty.txt":             "",
	"big.bin":               strings.Repeat("0123456789", 300_000), // three chunks
	"exact.bin":             strings.Repeat("x", chunkSize),
	"Türkçe ad.txt":         "çalışıyor",
}

func TestBackupAndRestore(t *testing.T) {
	target := &Folder{Dir: t.TempDir()}
	e := newRepo(t, target)
	res, err := e.Run(context.Background(), &memSource{files: sample})
	if err != nil || res.Files != len(sample) || res.Uploaded != len(sample) {
		t.Fatalf("%+v %v", res, err)
	}
	got := restored(t, e, "")
	if len(got) != len(sample) {
		t.Fatalf("restored %d", len(got))
	}
	for p, c := range sample {
		if got[p] != c {
			t.Errorf("%s differs", p)
		}
	}
}

func TestDatesAndEmptyFoldersComeBack(t *testing.T) {
	e := newRepo(t, &Folder{Dir: t.TempDir()})
	if _, err := e.Run(context.Background(), &memSource{files: map[string]string{"a.txt": "a"}}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := e.Restore(context.Background(), "", dir); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, "a.txt"))
	if err != nil || fi.ModTime().UnixMilli() != 1700000000000 {
		t.Fatalf("%v %v", err, fi.ModTime())
	}
	if fi, err := os.Stat(filepath.Join(dir, "docs")); err != nil || !fi.IsDir() {
		t.Fatalf("empty folder: %v", err)
	}
}

// Whoever holds the target learns nothing of names or contents.
func TestTargetSeesNothing(t *testing.T) {
	dir := t.TempDir()
	e := newRepo(t, &Folder{Dir: dir})
	if _, err := e.Run(context.Background(), &memSource{files: sample, extra: `{"vault":"needle-extra"}`}); err != nil {
		t.Fatal(err)
	}
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		for _, word := range []string{"secret-plans", "swordfish", "Türkçe", "0123456789", "needle-extra", sum(sample["empty.txt"])} {
			if strings.Contains(p, word) {
				t.Errorf("%s: name shows %q", p, word)
			}
			if fi.Mode().IsRegular() {
				b, _ := os.ReadFile(p)
				if bytes.Contains(b, []byte(word)) {
					t.Errorf("%s: contents show %q", p, word)
				}
			}
		}
		return nil
	})
}

func TestOnlyWhatChangedIsSent(t *testing.T) {
	e := newRepo(t, &Folder{Dir: t.TempDir()})
	src := &memSource{files: map[string]string{"a.txt": "one", "b.txt": "two", "copy.txt": "one"}}
	res, err := e.Run(context.Background(), src)
	if err != nil || res.Uploaded != 2 { // equal contents go once
		t.Fatalf("%+v %v", res, err)
	}
	res, err = e.Run(context.Background(), src)
	if err != nil || res.Uploaded != 0 || res.Files != 3 {
		t.Fatalf("second run: %+v %v", res, err)
	}
	src.files["b.txt"] = "changed"
	if res, err = e.Run(context.Background(), src); err != nil || res.Uploaded != 1 {
		t.Fatalf("third run: %+v %v", res, err)
	}
}

// An older snapshot still has what was deleted since: the point of keeping them.
func TestOldSnapshotsStayRestorable(t *testing.T) {
	e := newRepo(t, &Folder{Dir: t.TempDir()})
	ctx := context.Background()
	src := &memSource{files: map[string]string{"a.txt": "first", "gone.txt": "bye"}}
	if _, err := e.Run(ctx, src); err != nil {
		t.Fatal(err)
	}
	first, _ := e.Snapshots(ctx)
	src.files = map[string]string{"a.txt": "second"}
	if _, err := e.Run(ctx, src); err != nil {
		t.Fatal(err)
	}
	if got := restored(t, e, ""); got["a.txt"] != "second" || got["gone.txt"] != "" {
		t.Fatalf("newest: %v", got)
	}
	if got := restored(t, e, first[0]); got["a.txt"] != "first" || got["gone.txt"] != "bye" {
		t.Fatalf("first: %v", got)
	}
}

func TestPruneKeepsWhatIsNeeded(t *testing.T) {
	dir := t.TempDir()
	e := newRepo(t, &Folder{Dir: dir})
	ctx := context.Background()
	src := &memSource{files: map[string]string{"stays.txt": "forever"}}
	for i := range Keep + 3 {
		src.files["changing.txt"] = fmt.Sprint("version ", i)
		if _, err := e.Run(ctx, src); err != nil {
			t.Fatal(err)
		}
	}
	names, _ := e.Snapshots(ctx)
	if len(names) != Keep {
		t.Fatalf("%d snapshots", len(names))
	}
	blobs, _ := e.Target.List(ctx, "repo1/blobs")
	if len(blobs) != Keep+1 {
		t.Fatalf("%d blobs", len(blobs))
	}
	if got := restored(t, e, names[0]); got["stays.txt"] != "forever" || !strings.HasPrefix(got["changing.txt"], "version") {
		t.Fatalf("oldest kept: %v", got)
	}

	// A snapshot it cannot read: then nothing may be deleted.
	os.WriteFile(filepath.Join(dir, filepath.FromSlash(names[len(names)-1])), []byte("garbage"), 0o640)
	before, _ := e.Target.List(ctx, "repo1/blobs")
	src.files["changing.txt"] = "once more"
	if _, err := e.Run(ctx, src); err == nil {
		t.Fatal("a damaged snapshot must be reported")
	}
	after, _ := e.Target.List(ctx, "repo1/blobs")
	for name := range before {
		if _, ok := after[name]; !ok {
			t.Fatalf("%s was deleted", name)
		}
	}
}

// Any change on the target is noticed, and nothing wrong is left behind.
func TestDamageIsNoticed(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T) (*Engine, string, []string) {
		dir := t.TempDir()
		e := newRepo(t, &Folder{Dir: dir})
		if _, err := e.Run(ctx, &memSource{files: map[string]string{"big.bin": sample["big.bin"], "other.bin": strings.Repeat("y", 3*chunkSize)}}); err != nil {
			t.Fatal(err)
		}
		blobs, _ := e.Target.List(ctx, "repo1/blobs")
		names := []string{}
		for n := range blobs {
			names = append(names, filepath.Join(dir, filepath.FromSlash(n)))
		}
		return e, dir, names
	}
	for name, breakIt := range map[string]func(t *testing.T, blobs []string){
		"flipped bit": func(t *testing.T, blobs []string) {
			b, _ := os.ReadFile(blobs[0])
			b[len(b)/2] ^= 1
			os.WriteFile(blobs[0], b, 0o640)
		},
		"cut at a chunk": func(t *testing.T, blobs []string) {
			os.Truncate(blobs[0], int64(len(magic)+saltSize+chunkSize+tagSize))
		},
		"cut anywhere": func(t *testing.T, blobs []string) { os.Truncate(blobs[0], 5000) },
		"swapped blobs": func(t *testing.T, blobs []string) {
			a, _ := os.ReadFile(blobs[0])
			b, _ := os.ReadFile(blobs[1])
			os.WriteFile(blobs[0], b, 0o640)
			os.WriteFile(blobs[1], a, 0o640)
		},
		"gone": func(t *testing.T, blobs []string) { os.Remove(blobs[0]) },
	} {
		t.Run(name, func(t *testing.T) {
			e, _, blobs := setup(t)
			breakIt(t, blobs)
			dest := t.TempDir()
			if _, err := e.Restore(ctx, "", dest); err == nil {
				t.Fatal("restored without complaint")
			}
			filepath.Walk(dest, func(p string, fi os.FileInfo, err error) error {
				if err == nil && fi.Mode().IsRegular() {
					if b, _ := os.ReadFile(p); !bytes.Equal(b, []byte(sample["big.bin"])) && !bytes.Equal(b, bytes.Repeat([]byte("y"), 3*chunkSize)) {
						t.Errorf("%s holds damaged data", p)
					}
				}
				return nil
			})
		})
	}
}

func TestPassphrase(t *testing.T) {
	ctx := context.Background()
	target := &Folder{Dir: t.TempDir()}
	e := newRepo(t, target)
	if _, err := e.Run(ctx, &memSource{files: map[string]string{"a.txt": "a"}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := FindRepo(ctx, target, "the wrong passphrase"); !errors.Is(err, ErrWrongKey) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	repo, keys, err := FindRepo(ctx, target, "a long passphrase")
	if err != nil || repo != "repo1" {
		t.Fatalf("%q %v", repo, err)
	}
	// Nothing but the target and the passphrase.
	fresh := &Engine{Target: target, Repo: repo, Keys: keys, NewHash: e.NewHash, Now: e.Now}
	if got := restored(t, fresh, ""); got["a.txt"] != "a" {
		t.Fatalf("%v", got)
	}
	// Another repository's key does not open this one.
	_, other, _ := NewConfig("another passphrase")
	wrong := &Engine{Target: target, Repo: repo, Keys: other, NewHash: e.NewHash, Now: e.Now}
	if _, err := wrong.Restore(ctx, "", t.TempDir()); err == nil {
		t.Fatal("opened with the wrong key")
	}
}

func TestBadFilesDoNotStopARun(t *testing.T) {
	dir := t.TempDir()
	e := newRepo(t, &Folder{Dir: dir})
	ctx := context.Background()
	src := &memSource{
		files: map[string]string{"good.txt": "good", "locked.txt": "locked", "changing.txt": "changing"},
		bad:   map[string]error{"locked.txt": errors.New("permission denied")},
		lie:   map[string]bool{"changing.txt": true},
	}
	res, err := e.Run(ctx, src)
	if err != nil || res.Files != 1 || res.Skipped != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	blobs, _ := e.Target.List(ctx, "repo1/blobs")
	if len(blobs) != 1 {
		t.Fatalf("a file that changed while read was stored: %v", blobs)
	}
	if got := restored(t, e, ""); len(got) != 1 || got["good.txt"] != "good" {
		t.Fatalf("%v", got)
	}
}

// A target that fails partway: the run fails, and the next one goes on.
type flaky struct {
	Target
	failAfter int
	puts      int
}

func (f *flaky) Put(ctx context.Context, name string, r io.Reader) error {
	f.puts++
	if f.puts > f.failAfter {
		return errors.New("the connection broke")
	}
	return f.Target.Put(ctx, name, r)
}

func TestARunCutOffGoesOn(t *testing.T) {
	dir := t.TempDir()
	base := &Folder{Dir: dir}
	e := newRepo(t, base)
	ctx := context.Background()
	src := &memSource{files: map[string]string{"1": "one", "2": "two", "3": "three", "4": "four"}}
	e.Target = &flaky{Target: base, failAfter: 2}
	if _, err := e.Run(ctx, src); err == nil {
		t.Fatal("a broken target must fail the run")
	}
	if names, _ := e.Snapshots(ctx); len(names) != 0 {
		t.Fatalf("an incomplete snapshot was stored: %v", names)
	}
	e.Target = base
	res, err := e.Run(ctx, src)
	if err != nil || res.Uploaded != 2 || res.Files != 4 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestRestoreRefusesAFullFolder(t *testing.T) {
	e := newRepo(t, &Folder{Dir: t.TempDir()})
	e.Run(context.Background(), &memSource{files: map[string]string{"a.txt": "a"}})
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "mine.txt"), []byte("mine"), 0o640)
	if _, err := e.Restore(context.Background(), "", dir); err == nil {
		t.Fatal("restored over something")
	}
}

// Sealed by the right key, a path still must not leave the folder.
func TestRestoreStaysInsideTheFolder(t *testing.T) {
	ctx := context.Background()
	e := newRepo(t, &Folder{Dir: t.TempDir()})
	for _, bad := range []string{"../outside.txt", "/etc/outside.txt", "a/../../outside.txt"} {
		name := "repo1/snapshots/evil"
		data, err := e.Keys.sealJSON(Snapshot{Entries: []Entry{{Path: bad, Blob: "00"}}}, name)
		if err != nil {
			t.Fatal(err)
		}
		e.Target.Put(ctx, name, bytes.NewReader(data))
		if _, err := e.Restore(ctx, name, t.TempDir()); !errors.Is(err, ErrDamaged) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestNamesAreChecked(t *testing.T) {
	f := &Folder{Dir: t.TempDir()}
	for _, bad := range []string{"../x", "a/../../x", "/abs", "-flag", "a b", "a;b", ""} {
		if err := f.Put(context.Background(), bad, strings.NewReader("x")); err == nil {
			t.Errorf("%q accepted", bad)
		}
		c := &Rclone{Remote: "x:y", Binary: "/bin/false"}
		if err := c.Delete(context.Background(), bad); err == nil || !strings.Contains(err.Error(), "invalid object name") {
			t.Errorf("rclone %q: %v", bad, err)
		}
	}
}

// With real rclone, when the test is given one: KEPT_TEST_RCLONE=/path/to/rclone.
func TestRcloneTarget(t *testing.T) {
	bin := os.Getenv("KEPT_TEST_RCLONE")
	if bin == "" {
		t.Skip("KEPT_TEST_RCLONE not set")
	}
	dir := t.TempDir()
	target := &Rclone{Remote: ":local:" + dir, Binary: bin}
	e := newRepo(t, target)
	ctx := context.Background()
	if names, err := e.Snapshots(ctx); err != nil || len(names) != 0 {
		t.Fatalf("an empty target: %v %v", names, err)
	}
	res, err := e.Run(ctx, &memSource{files: sample})
	if err != nil || res.Uploaded != len(sample) {
		t.Fatalf("%+v %v", res, err)
	}
	if res, err := e.Run(ctx, &memSource{files: sample}); err != nil || res.Uploaded != 0 {
		t.Fatalf("second run: %+v %v", res, err)
	}
	got := restored(t, e, "")
	for p, c := range sample {
		if got[p] != c {
			t.Errorf("%s differs", p)
		}
	}
	if repo, _, err := FindRepo(ctx, target, "a long passphrase"); err != nil || repo != "repo1" {
		t.Fatalf("find: %q %v", repo, err)
	}
	// A failing source must not leave a part under the name.
	failing := &memSource{files: map[string]string{"x": "contents"}, lie: map[string]bool{"x": true}}
	if res, err := e.Run(ctx, failing); err != nil || res.Skipped != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	blobs, _ := target.List(ctx, "repo1/blobs")
	if len(blobs) != len(sample) {
		t.Fatalf("%d blobs, want %d", len(blobs), len(sample))
	}
}

// The same with real rclone in batches, up and down, as it runs against a cloud.
func TestRcloneInBatches(t *testing.T) {
	bin := os.Getenv("KEPT_TEST_RCLONE")
	if bin == "" {
		t.Skip("KEPT_TEST_RCLONE not set")
	}
	dir, staging := t.TempDir(), filepath.Join(t.TempDir(), "staging")
	target := &Rclone{Remote: ":local:" + dir, Binary: bin, Staging: staging}
	e := newRepo(t, target)
	ctx := context.Background()
	files := map[string]string{}
	for i := range 40 {
		files[fmt.Sprintf("docs/f%d.txt", i)] = strings.Repeat(fmt.Sprintf("content %d ", i), 500)
	}
	var last Progress
	e.Report = func(p Progress) { last = p }
	res, err := e.Run(ctx, &memSource{files: files})
	if err != nil || res.Uploaded != len(files) {
		t.Fatalf("%+v %v", res, err)
	}
	if last.Bytes != last.BytesTotal || last.Files != len(files) {
		t.Fatalf("%+v", last)
	}
	if _, err := os.Stat(staging); !os.IsNotExist(err) {
		t.Fatalf("staging left behind: %v", err)
	}
	blobs, err := target.List(ctx, "repo1/blobs")
	if err != nil || len(blobs) != len(files) {
		t.Fatalf("%d blobs: %v", len(blobs), err)
	}
	if res, err := e.Run(ctx, &memSource{files: files}); err != nil || res.Uploaded != 0 {
		t.Fatalf("second run: %+v %v", res, err)
	}
	got := restored(t, e, "")
	for p, c := range files {
		if got[p] != c {
			t.Errorf("%s differs", p)
		}
	}
	if _, err := os.Stat(staging); !os.IsNotExist(err) {
		t.Fatalf("staging left behind after a restore: %v", err)
	}
	if free, total, ok := target.Space(ctx); !ok || free <= 0 || total <= 0 {
		t.Fatalf("space: %d %d %v", free, total, ok)
	}
}
