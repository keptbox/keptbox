package backup

import (
	"context"
	"errors"
	"fmt"
	"hash"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A place that loses, spoils or refuses single objects, or goes away.
type badPlace struct {
	Target
	get  func(name string) error                 // before an object is given
	list func(prefix string, l map[string]int64) // after a listing
	gets int
}

func (b *badPlace) Get(ctx context.Context, name string) (io.ReadCloser, error) {
	b.gets++
	if b.get != nil {
		if err := b.get(name); err != nil {
			return nil, err
		}
	}
	return b.Target.Get(ctx, name)
}

func (b *badPlace) List(ctx context.Context, prefix string) (map[string]int64, error) {
	out, err := b.Target.List(ctx, prefix)
	if err == nil && b.list != nil {
		b.list(prefix, out)
	}
	return out, err
}

func manyFiles(n int) map[string]string {
	files := map[string]string{}
	for i := range n {
		files[fmt.Sprintf("photos/%03d.jpg", i)] = fmt.Sprintf("photo number %d", i)
	}
	return files
}

func blobOf(t *testing.T, e *Engine, content string) string {
	t.Helper()
	name, err := e.Keys.blobName(sum(content))
	if err != nil {
		t.Fatal(err)
	}
	return e.blobPath(name)
}

func filesIn(dir string) map[string]string {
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

// One file the place spoilt, one it lost and one it refuses must not cost the person all the others.
func TestARestoreBringsBackAllThatIsWhole(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	base := &Folder{Dir: dir}
	e := newRepo(t, base)
	files := manyFiles(40)
	if _, err := e.Run(ctx, &memSource{files: files}); err != nil {
		t.Fatal(err)
	}
	spoilt := filepath.Join(dir, filepath.FromSlash(blobOf(t, e, files["photos/003.jpg"])))
	b, _ := os.ReadFile(spoilt)
	b[len(b)-1] ^= 1
	os.WriteFile(spoilt, b, 0o640)
	os.Remove(filepath.Join(dir, filepath.FromSlash(blobOf(t, e, files["photos/011.jpg"]))))
	refused := blobOf(t, e, files["photos/020.jpg"])
	e.Target = &badPlace{Target: base, get: func(name string) error {
		if name == refused {
			return errors.New("internal error, ask later")
		}
		return nil
	}}
	dest := t.TempDir()
	s, err := e.Restore(ctx, "", dest)
	var missed *Missed
	if !errors.As(err, &missed) {
		t.Fatalf("what is missing must be said: %v", err)
	}
	slices.Sort(missed.Files) // the source of this test names them in any order
	if want := []string{"photos/003.jpg", "photos/011.jpg", "photos/020.jpg"}; !slices.Equal(missed.Files, want) {
		t.Fatalf("missing: %v", missed.Files)
	}
	if len(s.Entries) != 41 {
		t.Fatalf("the snapshot: %d entries", len(s.Entries))
	}
	got := filesIn(dest)
	for p, want := range files {
		if slices.Contains(missed.Files, p) {
			if _, there := got[p]; there {
				t.Errorf("%s is there, though it did not come whole", p)
			}
		} else if got[p] != want {
			t.Errorf("%s: %q", p, got[p])
		}
	}
	if e.progress.Files != 37 || e.progress.FilesTotal != 40 {
		t.Errorf("progress %+v", e.progress)
	}
}

// A disk pulled out halfway is one problem, and not hundreds of lost files.
func TestARestoreStopsWhenThePlaceIsGone(t *testing.T) {
	ctx := context.Background()
	base := &Folder{Dir: t.TempDir()}
	e := newRepo(t, base)
	if _, err := e.Run(ctx, &memSource{files: manyFiles(300)}); err != nil {
		t.Fatal(err)
	}
	place := &badPlace{Target: base}
	place.get = func(string) error {
		if place.gets > 50 {
			return os.ErrNotExist
		}
		return nil
	}
	e.Target = place
	_, err := e.Restore(ctx, "", t.TempDir())
	var missed *Missed
	if err == nil || errors.As(err, &missed) {
		t.Fatalf("a place that went away: %v", err)
	}
	if place.gets > 60 {
		t.Fatalf("asked %d times", place.gets)
	}
}

// A download cut short once is asked for again.
func TestAFileCutShortOnceComesBack(t *testing.T) {
	ctx := context.Background()
	base := &Folder{Dir: t.TempDir()}
	e := newRepo(t, base)
	files := manyFiles(5)
	if _, err := e.Run(ctx, &memSource{files: files}); err != nil {
		t.Fatal(err)
	}
	asked := map[string]int{}
	e.Target = &badPlace{Target: base, get: func(name string) error {
		if asked[name]++; asked[name] == 1 && strings.Contains(name, "/blobs/") {
			return errors.New("the connection broke")
		}
		return nil
	}}
	if got := restored(t, e, ""); len(got) != 5 {
		t.Fatalf("%v", got)
	}
}

// A place that says nothing useful for everything it holds, its snapshot apart, does not send the server round for days.
func TestARestoreOfNothingButLostFilesEnds(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	e := newRepo(t, &Folder{Dir: dir})
	if _, err := e.Run(ctx, &memSource{files: manyFiles(30)}); err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(filepath.Join(dir, "repo1", "blobs"))
	dest := t.TempDir()
	_, err := e.Restore(ctx, "", dest)
	var missed *Missed
	if !errors.As(err, &missed) || len(missed.Files) != 30 || len(filesIn(dest)) != 0 {
		t.Fatalf("%v", err)
	}
}

// The disk written to is full: that is said, and not that each file is lost.
func TestARestoreStopsWhenThereIsNoRoomHere(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	ctx := context.Background()
	e := newRepo(t, &Folder{Dir: t.TempDir()})
	if _, err := e.Run(ctx, &memSource{files: manyFiles(5)}); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	os.Chmod(dest, 0o500)
	defer os.Chmod(dest, 0o700)
	_, err := e.Restore(ctx, "", dest)
	var missed *Missed
	if err == nil || errors.As(err, &missed) {
		t.Fatalf("a folder that takes nothing: %v", err)
	}
}

// The same for a plain copy: an old disk with one bad spot still gives the rest.
func TestAPlainCopyComesBackAroundABadFile(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	from, to := t.TempDir(), t.TempDir()
	for p, c := range manyFiles(10) {
		os.MkdirAll(filepath.Dir(filepath.Join(from, p)), 0o750)
		os.WriteFile(filepath.Join(from, p), []byte(c), 0o640)
	}
	os.MkdirAll(filepath.Join(from, "closed"), 0o750)
	os.WriteFile(filepath.Join(from, "closed", "in.txt"), []byte("x"), 0o640)
	os.Chmod(filepath.Join(from, "closed"), 0)
	defer os.Chmod(filepath.Join(from, "closed"), 0o700)
	os.Chmod(filepath.Join(from, "photos/004.jpg"), 0)
	err := copyPlain(context.Background(), from, to, func(int64) error { return nil }, func(Progress) {})
	var missed *Missed
	if !errors.As(err, &missed) || !slices.Equal(missed.Files, []string{"closed", "photos/004.jpg"}) {
		t.Fatalf("%v", err)
	}
	if got := filesIn(to); len(got) != 9 || got["photos/009.jpg"] != "photo number 9" {
		t.Fatalf("%v", got)
	}
}

// What was just backed up stays, whatever the names of the others say: a server whose clock was years ahead for
// two weeks would otherwise throw away each new snapshot the moment it is made, and call the backup done.
func TestWhatWasJustBackedUpStays(t *testing.T) {
	ctx := context.Background()
	e := newRepo(t, &Folder{Dir: t.TempDir()})
	right := e.Now
	ahead := &clock{time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
	e.Now = ahead.now
	for i := range Keep + 1 {
		if _, err := e.Run(ctx, &memSource{files: map[string]string{"a.txt": fmt.Sprint("then ", i)}}); err != nil {
			t.Fatal(err)
		}
	}
	e.Now = right
	for i := range 3 {
		now := fmt.Sprint("now ", i)
		if _, err := e.Run(ctx, &memSource{files: map[string]string{"a.txt": now}}); err != nil {
			t.Fatal(err)
		}
		names, _ := e.Snapshots(ctx)
		if got := restored(t, e, names[0]); got["a.txt"] != now {
			t.Fatalf("just backed up %q, and there is %v of %d", now, got, len(names))
		}
		if got := restored(t, e, ""); got["a.txt"] != now { // and it is what comes back when nobody chooses
			t.Fatalf("just backed up %q, and what comes back is %v", now, got)
		}
	}
}

// A listing that does not know the newest snapshot yet must not decide what nobody needs.
func TestAListingThatLagsBehindDeletesNothing(t *testing.T) {
	ctx := context.Background()
	base := &Folder{Dir: t.TempDir()}
	e := newRepo(t, base)
	for i := range Keep {
		if _, err := e.Run(ctx, &memSource{files: map[string]string{"a.txt": fmt.Sprint("version ", i)}}); err != nil {
			t.Fatal(err)
		}
	}
	late := &badPlace{Target: base}
	late.list = func(prefix string, l map[string]int64) {
		if strings.HasSuffix(prefix, "/snapshots") {
			var newest string
			for n := range l {
				newest = max(newest, n)
			}
			delete(l, newest)
			l["repo1/snapshots/20000101T000000.000Z"] = 1 // one more, so that there is something to take away
		}
	}
	e.Target = late
	if _, err := e.Run(ctx, &memSource{files: map[string]string{"a.txt": "the newest"}}); err != nil {
		t.Fatal(err)
	}
	e.Target = base
	if got := restored(t, e, ""); got["a.txt"] != "the newest" {
		t.Fatalf("%v", got)
	}
	names, _ := e.Snapshots(ctx)
	if len(names) != Keep+1 {
		t.Fatalf("%d snapshots", len(names))
	}
}

// A name longer than anything a place may hold ends the listing with an error: it used to wait for ever, with the backup "running".
func TestAListingWithAnEndlessNameEnds(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "rclone")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '1\\t'; while :; do printf '%0100000d' 0; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := &Rclone{Binary: bin, Remote: "x:y", Staging: filepath.Join(t.TempDir(), "s")}
	for what, do := range map[string]func(context.Context) error{
		"list":               func(ctx context.Context) error { _, err := c.List(ctx, "repo1/blobs"); return err },
		"find by passphrase": func(ctx context.Context) error { _, _, err := FindRepo(ctx, c, "a long passphrase"); return err },
	} {
		done := make(chan error, 1)
		ctx, cancel := context.WithCancel(context.Background())
		go func() { done <- do(ctx) }()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s: took it", what)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s: waits for ever", what)
		}
		cancel()
	}
}

// What rclone says when it could not read an object is not lost: a line that broke is not a damaged backup.
func TestABrokenLineIsNotADamagedBackup(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "rclone")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf 'KBB1'; echo 'Failed to cat: dial tcp: network is unreachable' >&2; exit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := &Rclone{Binary: bin, Remote: "x:y"}
	r, err := c.Get(context.Background(), "repo1/blobs/aa/aa")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if string(b) != "KBB1" || err == nil || !strings.Contains(err.Error(), "network is unreachable") {
		t.Fatalf("%q %v", b, err)
	}
	r.Close() // twice does no harm
	_, keys, _ := NewConfig("a long passphrase")
	if r, err = c.Get(context.Background(), "repo1/blobs/aa/aa"); err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := keys.open(io.Discard, r, "repo1/blobs/aa/aa"); err == nil || errors.Is(err, ErrDamaged) {
		t.Fatalf("taken for damaged: %v", err)
	}
}

// Nor does sending wait for ever because of what rclone says on its way.
func TestSendingIsNotStoppedByAnEndlessLine(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "rclone")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%03000000d' 0 >&2; printf '%0100000d\\n' 0 >&2; exit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := &Rclone{Binary: bin, Remote: "x:y", Staging: filepath.Join(t.TempDir(), "s")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Flush(ctx, nil); err != nil {
		t.Fatal(err)
	}
}

// With real rclone, in batches: what one batch cannot bring down does not cost the others.
func TestRcloneBringsBackAllThatIsWhole(t *testing.T) {
	bin := os.Getenv("KEPT_TEST_RCLONE")
	if bin == "" {
		t.Skip("KEPT_TEST_RCLONE not set")
	}
	ctx := context.Background()
	for name, staging := range map[string]string{"batches": filepath.Join(t.TempDir(), "staging"), "one by one": ""} {
		dir := t.TempDir()
		e := newRepo(t, &Rclone{Remote: ":local:" + dir, Binary: bin, Staging: staging})
		files := manyFiles(12)
		if _, err := e.Run(ctx, &memSource{files: files}); err != nil {
			t.Fatal(err)
		}
		at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(blobOf(t, e, files[p]))) }
		os.Remove(at("photos/002.jpg"))
		os.Truncate(at("photos/005.jpg"), 40)
		os.Chmod(at("photos/007.jpg"), 0)
		dest := t.TempDir()
		_, err := e.Restore(ctx, "", dest)
		var missed *Missed
		if !errors.As(err, &missed) {
			t.Fatalf("%s: %v", name, err)
		}
		slices.Sort(missed.Files)
		if want := []string{"photos/002.jpg", "photos/005.jpg", "photos/007.jpg"}; os.Getuid() != 0 && !slices.Equal(missed.Files, want) {
			t.Errorf("%s: missing %v", name, missed.Files)
		}
		if got := filesIn(dest); len(got) != 12-len(missed.Files) || got["photos/011.jpg"] != "photo number 11" {
			t.Errorf("%s: %v", name, got)
		}
		list, err := missed.WriteList(dest)
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(filepath.Join(dest, list)); !strings.Contains(string(b), "\nphotos/005.jpg\n") {
			t.Errorf("%s: the list says %q", name, b)
		}
		if again, err := missed.WriteList(dest); err != nil || again == list {
			t.Errorf("%s: a second list took the place of %q: %q %v", name, list, again, err)
		}
		// The next run notices: what is cut short has another size and is sent anyway, what is spoilt or refused shows when it is read.
		b, _ := os.ReadFile(at("photos/009.jpg"))
		b[len(b)-1] ^= 1
		os.WriteFile(at("photos/009.jpg"), b, 0o640)
		res, err := e.Run(ctx, &memSource{files: files})
		if err != nil || res.Uploaded != 3 || res.Damaged != 1 || os.Getuid() != 0 && res.Refused != 1 {
			t.Errorf("%s: %+v %v", name, res, err)
		}
		os.Chmod(at("photos/007.jpg"), 0o600)
		if got := restored(t, e, ""); len(got) != 12 || got["photos/009.jpg"] != "photo number 9" || got["photos/002.jpg"] != "photo number 2" {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A place that sends far more than was asked for does not fill the server's own disk on the way to being refused.
func TestRcloneDoesNotTakeWithoutEnd(t *testing.T) {
	bin := os.Getenv("KEPT_TEST_RCLONE")
	if bin == "" {
		t.Skip("KEPT_TEST_RCLONE not set")
	}
	ctx := context.Background()
	dir, staging := t.TempDir(), filepath.Join(t.TempDir(), "staging")
	e := newRepo(t, &Rclone{Remote: ":local:" + dir, Binary: bin, Staging: staging})
	files := manyFiles(3)
	if _, err := e.Run(ctx, &memSource{files: files}); err != nil {
		t.Fatal(err)
	}
	huge := filepath.Join(dir, filepath.FromSlash(blobOf(t, e, files["photos/001.jpg"])))
	if err := os.Truncate(huge, 600<<20); err != nil { // with nothing in it, so that it takes no room
		t.Fatal(err)
	}
	var most int64
	stop := make(chan struct{})
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		for {
			var size int64
			filepath.WalkDir(staging, func(_ string, d os.DirEntry, err error) error {
				if err == nil && d.Type().IsRegular() {
					if fi, err := d.Info(); err == nil {
						size += fi.Size()
					}
				}
				return nil
			})
			most = max(most, size)
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()
	dest := t.TempDir()
	_, err := e.Restore(ctx, "", dest)
	close(stop)
	<-watched
	var missed *Missed
	if !errors.As(err, &missed) || !slices.Equal(missed.Files, []string{"photos/001.jpg"}) || len(filesIn(dest)) != 2 {
		t.Errorf("%v", err)
	}
	if most > 200<<20 {
		t.Errorf("%d MB on the server's own disk", most>>20)
	}
}

// A place whose batches bring down spoilt what is whole there, once.
type badBatch struct {
	*Folder
	down map[string]string
}

func (b *badBatch) CanStage() bool     { return true }
func (b *badBatch) Drop()              { clear(b.down) }
func (b *badBatch) Forget(name string) { delete(b.down, name) }
func (b *badBatch) Fetch(_ context.Context, names []string, _ int64) error {
	for _, n := range names {
		b.down[n] = "spoilt on the way"
	}
	return errors.New("not all of it came")
}

func (b *badBatch) Get(ctx context.Context, name string) (io.ReadCloser, error) {
	if s, ok := b.down[name]; ok {
		return io.NopCloser(strings.NewReader(s)), nil
	}
	return b.Folder.Get(ctx, name)
}

func TestWhatABatchSpoiltIsAskedForAgain(t *testing.T) {
	ctx := context.Background()
	base := &Folder{Dir: t.TempDir()}
	e := newRepo(t, base)
	if _, err := e.Run(ctx, &memSource{files: manyFiles(5)}); err != nil {
		t.Fatal(err)
	}
	e.Target = &badBatch{base, map[string]string{}}
	if got := restored(t, e, ""); len(got) != 5 || got["photos/004.jpg"] != "photo number 4" {
		t.Fatalf("%v", got)
	}
}

// A place that says it has everything, and lost or spoilt some of it: a run finds that out and sends it again.
func TestARunFindsWhatThePlaceLost(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	base := &Folder{Dir: dir}
	e := newRepo(t, base)
	files := manyFiles(60)
	files["long.bin"] = strings.Repeat("0123456789abcdef", (lookBytes+3*chunkSize)/16)
	if _, err := e.Run(ctx, &memSource{files: files}); err != nil {
		t.Fatal(err)
	}
	// It lists what it had, whatever became of it.
	says, err := base.List(ctx, "repo1/blobs")
	if err != nil {
		t.Fatal(err)
	}
	spoil := func(p string, how func(at string)) {
		how(filepath.Join(dir, filepath.FromSlash(blobOf(t, e, files[p]))))
	}
	gone := func(at string) { os.Remove(at) }
	flipped := func(at string) {
		b, _ := os.ReadFile(at)
		b[len(b)-1] ^= 1
		os.WriteFile(at, b, 0o640)
	}
	for i := range 20 {
		spoil(fmt.Sprintf("photos/%03d.jpg", i), gone)
		spoil(fmt.Sprintf("photos/%03d.jpg", i+20), flipped)
	}
	lying := &badPlace{Target: base, list: func(prefix string, l map[string]int64) {
		for n, size := range says {
			if strings.HasPrefix(n, prefix) {
				l[n] = size
			}
		}
	}}
	e.Target = lying
	res, err := e.Run(ctx, &memSource{files: files})
	if err != nil || res.Damaged != 40 || res.Uploaded != 40 || res.Refused != 0 || res.Files != 61 {
		t.Fatalf("%+v %v", res, err)
	}
	e.Target = base
	if got := restored(t, e, ""); len(got) != 61 || got["photos/000.jpg"] != files["photos/000.jpg"] || got["photos/039.jpg"] != files["photos/039.jpg"] {
		t.Fatalf("%d came back", len(got))
	}
	// All is well now: only a few are read.
	count := &badPlace{Target: base}
	e.Target = count
	if res, err := e.Run(ctx, &memSource{files: files}); err != nil || res.Damaged+res.Refused+res.Uploaded != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if count.gets <= 1 || count.gets > lookFiles+1 { // and one that is not there: the name of the new snapshot is free
		t.Fatalf("%d read", count.gets)
	}
}

// What is only out of reach is not damaged: nothing is deleted, and the backup of the other files goes on.
func TestARunLeavesWhatItCannotReach(t *testing.T) {
	ctx := context.Background()
	base := &Folder{Dir: t.TempDir()}
	e := newRepo(t, base)
	files := manyFiles(10)
	if _, err := e.Run(ctx, &memSource{files: files}); err != nil {
		t.Fatal(err)
	}
	before, _ := base.List(ctx, "repo1/blobs")
	for name, c := range map[string]struct {
		blobs, config error
		refused       int
		fails         bool
	}{
		"refused":      {errors.New("internal error"), nil, 10, false},
		"too fast":     {errors.New("too many requests"), nil, 0, false},
		"disk is gone": {os.ErrNotExist, os.ErrNotExist, 0, true},
		"line is down": {errors.New("no route to host"), errors.New("no route to host"), 0, true},
	} {
		e.Target = &badPlace{Target: base, get: func(n string) error {
			if strings.HasSuffix(n, "/config") {
				return c.config
			}
			return c.blobs
		}}
		more := maps.Clone(files)
		more["new-"+name] = "a new file, " + name
		res, err := e.Run(ctx, &memSource{files: more})
		if (err != nil) != c.fails || res.Refused != c.refused || res.Damaged != 0 {
			t.Errorf("%s: %+v %v", name, res, err)
		}
		if !c.fails && (res.Uploaded != 1 || res.Files != 11) {
			t.Errorf("%s: the new file waits: %+v", name, res)
		}
		after, _ := base.List(ctx, "repo1/blobs")
		for n := range before {
			if _, still := after[n]; !still {
				t.Errorf("%s: %s was deleted", name, n)
			}
		}
	}
}

// What a run that was killed left in the staging folder is not taken for what the place has.
func TestRcloneIsAskedAndNotTheStagingFolder(t *testing.T) {
	bin := os.Getenv("KEPT_TEST_RCLONE")
	if bin == "" {
		t.Skip("KEPT_TEST_RCLONE not set")
	}
	ctx := context.Background()
	dir, staging := t.TempDir(), filepath.Join(t.TempDir(), "staging")
	e := newRepo(t, &Rclone{Remote: ":local:" + dir, Binary: bin, Staging: staging})
	files := manyFiles(3)
	if _, err := e.Run(ctx, &memSource{files: files}); err != nil {
		t.Fatal(err)
	}
	for _, c := range files {
		name := filepath.FromSlash(blobOf(t, e, c))
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Dir(filepath.Join(staging, name)), 0o750)
		os.WriteFile(filepath.Join(staging, name), b, 0o640)
		b[len(b)-1] ^= 1
		os.WriteFile(filepath.Join(dir, name), b, 0o640)
	}
	if res, err := e.Run(ctx, &memSource{files: files}); err != nil || res.Damaged != 3 || res.Uploaded != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	if got := restored(t, e, ""); len(got) != 3 {
		t.Fatalf("%v", got)
	}
}

// A plain copy on a disk that wears out: size and date still fit, and the content does not.
func TestAPlainCopyFindsWhatTheDiskSpoilt(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := PrepareMirror(dir, "alice"); err != nil {
		t.Fatal(err)
	}
	src := &memSource{files: manyFiles(60)}
	now := time.Unix(1_800_000_000, 0)
	if _, err := Mirror(ctx, dir, "alice", src, newSHA, now); err != nil {
		t.Fatal(err)
	}
	at := func(i int) string {
		return filepath.Join(dir, "alice", mirrorFiles, "photos", fmt.Sprintf("%03d.jpg", i))
	}
	for i := range 40 {
		fi, err := os.Stat(at(i))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(at(i))
		b[0] ^= 1
		os.WriteFile(at(i), b, 0o640)
		os.Chtimes(at(i), fi.ModTime(), fi.ModTime())
	}
	if os.Getuid() != 0 {
		os.Chmod(at(50), 0) // as one in a place of the disk that cannot be read any more
		defer os.Chmod(at(50), 0o600)
	}
	found := 0
	for i := range 30 { // each run looks into some, and a bad one is not likely to be alone
		res, err := Mirror(ctx, dir, "alice", src, newSHA, now.Add(time.Duration(i+1)*time.Hour))
		if err != nil || res.Files != 60 || res.Uploaded != res.Damaged {
			t.Fatalf("%+v %v", res, err)
		}
		if i == 0 && res.Damaged < 30 {
			t.Fatalf("the first look found %d of 40", res.Damaged)
		}
		found += res.Damaged
	}
	if want := 41; os.Getuid() != 0 && found != want {
		t.Fatalf("found %d of %d", found, want)
	}
	for p, c := range src.files {
		if b, _ := os.ReadFile(filepath.Join(dir, "alice", mirrorFiles, p)); string(b) != c {
			t.Errorf("%s: %q", p, b)
		}
	}
}

// A disk that goes away while the copy is looked at has not spoilt anything.
func TestADiskPulledOutHasSpoiltNothing(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	ctx := context.Background()
	dir := t.TempDir()
	if err := PrepareMirror(dir, "alice"); err != nil {
		t.Fatal(err)
	}
	src := &memSource{files: manyFiles(10)}
	if _, err := Mirror(ctx, dir, "alice", src, newSHA, time.Unix(1_800_000_000, 0)); err != nil {
		t.Fatal(err)
	}
	files := filepath.Join(dir, "alice", mirrorFiles, "photos")
	pulled := func() hash.Hash {
		os.Remove(filepath.Join(dir, "alice", mirrorMark))
		for i := range 10 {
			os.Chmod(filepath.Join(files, fmt.Sprintf("%03d.jpg", i)), 0)
		}
		return newSHA()
	}
	res, err := Mirror(ctx, dir, "alice", src, pulled, time.Unix(1_800_000_100, 0))
	if !errors.Is(err, ErrTargetGone) || res.Damaged != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}

// A snapshot that was seen once and is left out of a listing later keeps its files; one that is really gone holds nothing up.
func TestASnapshotLeftOutOfAListingKeepsItsFiles(t *testing.T) {
	ctx := context.Background()
	base := &Folder{Dir: t.TempDir()}
	e := newRepo(t, base)
	version := func(i int) string { return fmt.Sprintf("version %02d", i) }
	run := func(i int) {
		t.Helper()
		if _, err := e.Run(ctx, &memSource{files: map[string]string{"a.txt": version(i)}}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range Keep {
		run(i)
	}
	names, _ := e.Snapshots(ctx)
	hidden := names[Keep-2] // version Keep-2; the one after it knows of it
	e.Target = &badPlace{Target: base, list: func(prefix string, l map[string]int64) { delete(l, hidden) }}
	for i := Keep; i < Keep+4; i++ {
		run(i)
	}
	e.Target = base
	if got := restored(t, e, hidden); got["a.txt"] != version(Keep-2) {
		t.Fatalf("%v", got)
	}
	// Taken away by somebody: asked for, not there, and the old ones go as ever.
	if err := base.Delete(ctx, hidden); err != nil {
		t.Fatal(err)
	}
	for i := Keep + 4; i < Keep+8; i++ {
		run(i)
	}
	if names, _ = e.Snapshots(ctx); len(names) != Keep {
		t.Fatalf("%d snapshots", len(names))
	}
	if _, err := base.Get(ctx, blobOf(t, e, version(Keep-2))); err == nil {
		t.Fatal("what only the lost snapshot needed stays for ever")
	}
}

// What was put aside while the clock was years back has its 30 days from when it is right again.
func TestWhatWasPutAsideWithAWrongClockStays(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := PrepareMirror(dir, "alice"); err != nil {
		t.Fatal(err)
	}
	src := &memSource{files: map[string]string{"a.txt": "before"}}
	run := func(at time.Time, sure bool) {
		t.Helper()
		if _, err := mirrorTo(ctx, dir, "alice", src, newSHA, at, sure); err != nil {
			t.Fatal(err)
		}
	}
	aside := func() int {
		found, _ := filepath.Glob(filepath.Join(dir, "alice", mirrorDeleted, "*", "a.txt"))
		return len(found)
	}
	wrong, right := time.Date(2020, 1, 1, 3, 0, 0, 0, time.UTC), time.Date(2026, 12, 29, 4, 0, 0, 0, time.UTC)
	run(wrong, false)
	src.files["a.txt"] = "after"
	run(wrong.Add(time.Minute), false)
	for _, c := range []struct {
		days, left int
	}{{0, 1}, {29, 1}, {31, 0}} {
		run(right.AddDate(0, 0, c.days), true)
		if n := aside(); n != c.left {
			t.Fatalf("after %d days: %d", c.days, n)
		}
	}
}

// Files that are all gone do not lead a run past what it may read in a night.
func TestLookingBackHasAnEnd(t *testing.T) {
	ctx := context.Background()
	base := &Folder{Dir: t.TempDir()}
	e := newRepo(t, base)
	var entries []Entry
	stored := map[string]int64{}
	for i := range 1000 {
		h := sum(fmt.Sprint("file ", i))
		blob, err := e.Keys.blobName(h)
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, Entry{Path: fmt.Sprint(i), Hash: h, Size: lookBytes})
		stored[e.blobPath(blob)] = SealedSize(lookBytes)
	}
	var res Result
	if err := e.lookInto(ctx, entries, stored, &res); err != nil || res.Damaged != lookAllBytes/lookBytes {
		t.Fatalf("%+v %v", res, err)
	}
}
