package backup

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// As a disk from Windows does (exFAT, FAT32): no colon in a name.
func noColons(t *testing.T) {
	t.Helper()
	mkdir, rename := mirrorMkdir, mirrorRename
	t.Cleanup(func() { mirrorMkdir, mirrorRename = mkdir, rename })
	odd := func(name string) error {
		if strings.ContainsAny(name, `:?*"<>|`) {
			return &os.PathError{Op: "open", Path: name, Err: syscall.EINVAL}
		}
		return nil
	}
	mirrorMkdir = func(root *os.Root, name string) error {
		if err := odd(name); err != nil {
			return err
		}
		return mkdir(root, name)
	}
	mirrorRename = func(root *os.Root, from, to string) error {
		if err := odd(to); err != nil {
			return err
		}
		return rename(root, from, to)
	}
}

type folderToo struct {
	*memSource
	folder string
}

func (f folderToo) Entries(ctx context.Context) ([]Entry, error) {
	all, err := f.memSource.Entries(ctx)
	return append([]Entry{{Path: f.folder, Dir: true}}, all...), err
}

// One name the disk does not take must not end every night's copy at that file.
func TestANameTheDiskDoesNotTakeStopsNothing(t *testing.T) {
	noColons(t)
	ctx := context.Background()
	dir := t.TempDir()
	if err := PrepareMirror(dir, "alice"); err != nil {
		t.Fatal(err)
	}
	src := &memSource{files: map[string]string{
		"docs/a.txt": "a", "docs/Screenshot 10:30.png": "taken at half past ten", "docs/z.txt": "z",
		"what is this?/in.txt": "inside",
	}}
	withFolder := folderToo{src, "what is this?"}
	for i := range 3 {
		res, err := Mirror(ctx, dir, "alice", withFolder, newSHA, time.Unix(1_800_000_000+int64(i)*86400, 0))
		if err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		if res.Files != 2 || res.Untaken != 3 || res.Skipped != 0 || i > 0 && res.Uploaded != 0 {
			t.Fatalf("run %d: %+v", i, res)
		}
		if got := filesIn(filepath.Join(dir, "alice", mirrorFiles)); len(got) != 2 || got["docs/a.txt"] != "a" || got["docs/z.txt"] != "z" {
			t.Fatalf("run %d: %v", i, got)
		}
	}
	text := inEnglish(whatWasFound(Result{Untaken: 2, First: "docs/{n} 10:30.png", Why: syscall.EINVAL}))
	if text != "Not backed up, because this place does not take them: 2. The first is “docs/{n} 10:30.png”. This disk does not take such a name." {
		t.Errorf("%q", text)
	}
}

// A place that refuses one file, too large for it or whatever it says, still gets all the others, and a snapshot of them.
func TestAFileThePlaceRefusesStopsNothing(t *testing.T) {
	ctx := context.Background()
	base := &Folder{Dir: t.TempDir()}
	e := newRepo(t, base)
	files := manyFiles(20)
	files["again.jpg"] = files["photos/007.jpg"] // the same content twice
	bad := blobOf(t, e, files["photos/007.jpg"])
	place := &refusing{Folder: base, refuse: map[string]bool{bad: true}}
	e.Target = place
	res, err := e.Run(ctx, &memSource{files: files})
	if err != nil || res.Files != 19 || res.Untaken != 2 || res.Uploaded != 19 || res.Skipped != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if got := restored(t, e, ""); len(got) != 19 || got["photos/019.jpg"] != "photo number 19" {
		t.Fatalf("%v", got)
	}
	// It takes it on another day.
	place.refuse = nil
	if res, err = e.Run(ctx, &memSource{files: files}); err != nil || res.Files != 21 || res.Uploaded != 1 || res.Untaken != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	// One that was only unlucky the first time is in at once.
	files["unlucky.jpg"] = "unlucky"
	place.refuse, place.once = map[string]bool{blobOf(t, e, "unlucky"): true}, true
	if res, err = e.Run(ctx, &memSource{files: files}); err != nil || res.Files != 22 || res.Uploaded != 1 || res.Untaken != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	// One that refuses everything is no backup.
	more := manyFiles(40)
	place.once, place.all = false, true
	names, _ := e.Snapshots(ctx)
	if res, err = e.Run(ctx, &memSource{files: more}); err == nil {
		t.Fatalf("%+v", res)
	}
	if now, _ := e.Snapshots(ctx); len(now) != len(names) {
		t.Fatalf("%d snapshots, there were %d", len(now), len(names))
	}
}

type refusing struct {
	*Folder
	refuse    map[string]bool
	all, once bool
}

func (r *refusing) Put(ctx context.Context, name string, from io.Reader) error {
	if r.all && strings.Contains(name, "/blobs/") || r.refuse[name] {
		if r.once {
			delete(r.refuse, name)
		}
		io.Copy(io.Discard, from)
		return errors.New("413 Request Entity Too Large")
	}
	return r.Folder.Put(ctx, name, from)
}

// With real rclone, in batches: one file of a batch that cannot be stored.
func TestRcloneTakesTheRestOfABatch(t *testing.T) {
	bin := os.Getenv("KEPT_TEST_RCLONE")
	if bin == "" || os.Getuid() == 0 {
		t.Skip("KEPT_TEST_RCLONE not set")
	}
	defer func(was []string) { polite = was }(polite)
	polite = []string{"--retries", "1", "--low-level-retries", "1"}
	ctx := context.Background()
	dir := t.TempDir()
	e := newRepo(t, &Rclone{Remote: ":local:" + dir, Binary: bin, Staging: filepath.Join(t.TempDir(), "staging")})
	files := manyFiles(12)
	closed := filepath.Dir(filepath.Join(dir, filepath.FromSlash(blobOf(t, e, files["photos/004.jpg"]))))
	if err := os.MkdirAll(closed, 0o700); err != nil {
		t.Fatal(err)
	}
	os.Chmod(closed, 0o500) // nothing can be stored in this one
	defer os.Chmod(closed, 0o700)
	res, err := e.Run(ctx, &memSource{files: files})
	if err != nil || res.Untaken == 0 || res.Files+res.Untaken != 12 || res.Uploaded != res.Files {
		t.Fatalf("%+v %v", res, err)
	}
	if got := restored(t, e, ""); len(got) != res.Files {
		t.Fatalf("%v", got)
	}
}

// FAT32 is known before gigabytes are written in vain.
func TestAFileTooLargeForTheDiskIsNotTried(t *testing.T) {
	was := mostOn
	defer func() { mostOn = was }()
	mostOn = func(string) int64 { return 100 }
	ctx := context.Background()
	src := &memSource{files: map[string]string{"small.txt": "small", "large.txt": strings.Repeat("x", 101)}}
	dir := t.TempDir()
	PrepareMirror(dir, "alice")
	res, err := Mirror(ctx, dir, "alice", src, newSHA, time.Unix(1_800_000_000, 0))
	if err != nil || res.Files != 1 || res.Untaken != 1 || !errors.Is(res.Why, syscall.EFBIG) {
		t.Errorf("%+v %v", res, err)
	}
	e := newRepo(t, &Folder{Dir: t.TempDir()})
	if res, err = e.Run(ctx, src); err != nil || res.Files != 1 || res.Untaken != 1 || !errors.Is(res.Why, syscall.EFBIG) {
		t.Errorf("%+v %v", res, err)
	}
}

// Each sentence is in the web app's list, or nobody translates it.
func TestTheSentencesAreTranslated(t *testing.T) {
	list, err := os.ReadFile("../../../web/src/lib/i18n/server.ts")
	if err != nil {
		t.Skip("no web app beside the server")
	}
	for _, text := range []string{saidBack, saidStopped, saidMissing, saidList, saidDamaged, saidRefused, saidUntaken, saidTooLarge, saidOddName} {
		if !strings.Contains(string(list), "message('"+text+"')") {
			t.Errorf("not in server.ts: %s", text)
		}
	}
}
