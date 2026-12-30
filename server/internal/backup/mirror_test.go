package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

var at = time.Date(2026, 11, 6, 3, 0, 0, 0, time.UTC)

func newSHA() hash.Hash { return sha256.New() }

func mirror(t *testing.T, dir string, src Source, when time.Time) Result {
	t.Helper()
	res, err := Mirror(context.Background(), dir, "alice", src, newSHA, when)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func read(t *testing.T, parts ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(parts...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPlainCopyIsOrdinaryFiles(t *testing.T) {
	dir := t.TempDir()
	if err := PrepareMirror(dir, "alice"); err != nil {
		t.Fatal(err)
	}
	src := &memSource{files: map[string]string{"docs/note.txt": "readable", "Türkçe ad.txt": "çalışıyor", "empty.txt": ""}}
	if res := mirror(t, dir, src, at); res.Uploaded != 3 || res.Files != 3 {
		t.Fatalf("%+v", res)
	}
	if got := read(t, dir, "alice", "files", "docs", "note.txt"); got != "readable" {
		t.Fatal(got)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "alice", "files", "docs", "note.txt")); fi.ModTime().UnixMilli() != 1700000000000 {
		t.Fatal("the date was not kept")
	}
	if res := mirror(t, dir, src, at.Add(time.Hour)); res.Uploaded != 0 || res.Files != 3 {
		t.Fatalf("second run sent again: %+v", res)
	}
}

// A mistake at the source must not take the copy with it.
func TestDeletedAndChangedFilesStayForAWhile(t *testing.T) {
	dir := t.TempDir()
	PrepareMirror(dir, "alice")
	src := &memSource{files: map[string]string{"a.txt": "first", "docs/gone.txt": "bye"}}
	mirror(t, dir, src, at)

	src.files = map[string]string{"a.txt": "encrypted by ransomware"}
	mirror(t, dir, src, at.Add(time.Hour))
	if got := read(t, dir, "alice", "files", "a.txt"); got != "encrypted by ransomware" {
		t.Fatal(got)
	}
	stamp := at.Add(time.Hour).UTC().Format(mirrorStamp)
	if got := read(t, dir, "alice", mirrorDeleted, stamp, "a.txt"); got != "first" {
		t.Fatalf("the old contents: %q", got)
	}
	if got := read(t, dir, "alice", mirrorDeleted, stamp, "docs", "gone.txt"); got != "bye" {
		t.Fatalf("the deleted file: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "alice", "files", "docs", "gone.txt")); err == nil {
		t.Fatal("the deleted file is still in the copy")
	}

	mirror(t, dir, src, at.AddDate(0, 0, MirrorKeepDays-1))
	if _, err := os.Stat(filepath.Join(dir, "alice", mirrorDeleted, stamp)); err != nil {
		t.Fatal("removed too early")
	}
	mirror(t, dir, src, at.AddDate(0, 0, MirrorKeepDays+1))
	if _, err := os.Stat(filepath.Join(dir, "alice", mirrorDeleted, stamp)); err == nil {
		t.Fatal("kept for ever")
	}
}

// The clock of the server jumps two months ahead, and the nightly backup is due at once. What was deleted yesterday is not old for that.
func TestAWrongClockEmptiesNothingOfTheCopy(t *testing.T) {
	dir := t.TempDir()
	deleted := filepath.Join(dir, "alice", mirrorDeleted, "20261201-030000")
	if err := os.MkdirAll(deleted, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := markMirror(dir, "alice", "u", true); err != nil {
		t.Fatal(err)
	}
	src := &memSource{files: map[string]string{"a.txt": "here"}}
	when := time.Date(2027, 2, 1, 3, 0, 0, 0, time.Local)
	m := &Manager{NewHash: newSHA, Now: func() time.Time { return when }, Source: func(string, []string) Source { return src }}
	for _, settled := range []bool{false, true} {
		m.Settled = func() bool { return settled }
		if _, err := m.mirror(context.Background(), dir, "alice", "u", nil); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(deleted); (err == nil) == settled {
			t.Fatalf("the clock is settled: %v, and what was set aside: %v", settled, err)
		}
	}
}

// An unmounted disk: nothing may be written into the empty folder it leaves.
func TestUnmountedCopyDiskWritesNothing(t *testing.T) {
	dir := t.TempDir()
	_, err := Mirror(context.Background(), dir, "alice", &memSource{files: map[string]string{"a.txt": "a"}}, newSHA, at)
	if !errors.Is(err, ErrTargetGone) {
		t.Fatal(err)
	}
	if list, _ := os.ReadDir(dir); len(list) != 0 {
		t.Fatalf("wrote into the mount point: %v", list)
	}
}

func TestEmptySourceLeavesTheCopyAlone(t *testing.T) {
	dir := t.TempDir()
	PrepareMirror(dir, "alice")
	mirror(t, dir, &memSource{files: map[string]string{"a.txt": "a"}}, at)
	if _, err := Mirror(context.Background(), dir, "alice", &emptySource{}, newSHA, at.Add(time.Hour)); err == nil {
		t.Fatal("an empty source must be reported")
	}
	if got := read(t, dir, "alice", "files", "a.txt"); got != "a" {
		t.Fatal(got)
	}
}

type emptySource struct{ memSource }

func (*emptySource) Entries(context.Context) ([]Entry, error) { return nil, nil }

// A file that cannot be read, or changes while read, keeps the good copy.
func TestBadFileKeepsTheCopyThatWasGood(t *testing.T) {
	dir := t.TempDir()
	PrepareMirror(dir, "alice")
	src := &memSource{files: map[string]string{"a.txt": "good", "b.txt": "fine"}}
	mirror(t, dir, src, at)
	src.files["a.txt"] = "half written"
	src.lie = map[string]bool{"a.txt": true}
	if res := mirror(t, dir, src, at.Add(time.Hour)); res.Skipped != 1 {
		t.Fatalf("%+v", res)
	}
	if got := read(t, dir, "alice", "files", "a.txt"); got != "good" {
		t.Fatalf("the copy was replaced: %q", got)
	}
	filepath.Walk(filepath.Join(dir, "alice"), func(p string, fi os.FileInfo, err error) error {
		if err == nil && (strings.HasSuffix(p, ".kept-partial") || strings.HasSuffix(p, ".old")) {
			t.Errorf("left behind: %s", p)
		}
		return nil
	})
}

func TestPlainCopyStaysInItsFolder(t *testing.T) {
	dir := t.TempDir()
	PrepareMirror(dir, "alice")
	mirror(t, dir, &memSource{files: map[string]string{"a.txt": "good"}}, at)
	for _, p := range []string{"../../outside.txt", ".", "", "a.txt/..", "/a.txt"} {
		if _, err := Mirror(context.Background(), dir, "alice", &memSource{files: map[string]string{p: "x"}}, newSHA, at.Add(time.Hour)); err == nil {
			t.Fatalf("%q was accepted", p)
		}
		if got := read(t, dir, "alice", "files", "a.txt"); got != "good" {
			t.Fatalf("%q: the copy holds %q", p, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "outside.txt")); err == nil {
		t.Fatal("wrote outside")
	}
}

func fullDisk(t *testing.T, free int64) {
	t.Helper()
	old := freeSpace
	freeSpace = func(string) (int64, bool) { return free, true }
	t.Cleanup(func() { freeSpace = old })
}

// A target too small is known before anything is written, and said plainly.
func TestFullDiskStopsBeforeStarting(t *testing.T) {
	dir := t.TempDir()
	PrepareMirror(dir, "alice")
	src := &memSource{files: map[string]string{"a.txt": "first", "b.txt": "second file"}}
	mirror(t, dir, src, at)
	src.files["c.txt"] = strings.Repeat("x", 2000)
	src.files["a.txt"] = "changed!"
	fullDisk(t, 1000)
	_, err := Mirror(context.Background(), dir, "alice", src, newSHA, at.Add(time.Hour))
	if !errors.Is(err, ErrTargetFull) || !strings.Contains(err.Error(), "Choose fewer folders") {
		t.Fatalf("%v", err)
	}
	if got := read(t, dir, "alice", "files", "a.txt"); got != "first" {
		t.Fatalf("started anyway: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "alice", "files", "c.txt")); err == nil {
		t.Fatal("started anyway")
	}
	// One that only its content tells apart needs room as well.
	fullDisk(t, 4)
	src.files = map[string]string{"a.txt": "other", "b.txt": "second file"}
	if _, err := Mirror(context.Background(), dir, "alice", src, newSHA, at.Add(time.Hour)); !errors.Is(err, ErrTargetFull) {
		t.Fatalf("%v", err)
	}
	src.files["c.txt"] = "x"
	// What is already there needs no room.
	fullDisk(t, 0)
	delete(src.files, "c.txt")
	src.files["a.txt"] = "first"
	if _, err := Mirror(context.Background(), dir, "alice", src, newSHA, at.Add(2*time.Hour)); err != nil {
		t.Fatalf("nothing to send: %v", err)
	}
}

func TestFullFolderStopsAnEncryptedBackup(t *testing.T) {
	e := newRepo(t, &Folder{Dir: t.TempDir()})
	fullDisk(t, 10)
	if _, err := e.Run(context.Background(), &memSource{files: map[string]string{"a.txt": strings.Repeat("x", 500)}}); !errors.Is(err, ErrTargetFull) {
		t.Fatal(err)
	}
	if names, _ := e.Snapshots(context.Background()); len(names) != 0 {
		t.Fatalf("a snapshot was stored: %v", names)
	}
}

type quotaTarget struct{ Target }

func (quotaTarget) Put(context.Context, string, io.Reader) error {
	return errors.New("rclone rcat: exit status 1: googleapi: Error 403: storageQuotaExceeded")
}

// A cloud runs out of room in its own words, during the run.
func TestFullCloudIsReportedAsFull(t *testing.T) {
	e := newRepo(t, &Folder{Dir: t.TempDir()})
	e.Target = quotaTarget{e.Target}
	_, err := e.Run(context.Background(), &memSource{files: map[string]string{"a.txt": "a"}})
	if !errors.Is(err, ErrTargetFull) {
		t.Fatal(err)
	}
	if !errors.Is(fullError(syscall.ENOSPC), ErrTargetFull) {
		t.Fatal("a disk that fills up during the run")
	}
	if errors.Is(fullError(errors.New("connection reset")), ErrTargetFull) {
		t.Fatal("any error is not a full disk")
	}
}

// There was asked for room for what the copy held then. What came into it since does not fill the disk.
func TestAPlainCopyThatGrowsMeanwhileIsNotBroughtBackPastItsRoom(t *testing.T) {
	big := strings.Repeat("x", 1<<20)
	for name, grow := range map[string]string{"a file grew": "a.txt", "another came": "b.txt"} {
		from, to := t.TempDir(), t.TempDir()
		if err := os.WriteFile(filepath.Join(from, "a.txt"), []byte("a"), 0o600); err != nil {
			t.Fatal(err)
		}
		err := copyPlain(t.Context(), from, to, func(int64) error { return os.WriteFile(filepath.Join(from, grow), []byte(big), 0o600) }, func(Progress) {})
		if !errors.Is(err, errChanged) {
			t.Errorf("%s: %v", name, err)
		}
		if fi, err := os.Stat(filepath.Join(to, grow)); err == nil && fi.Size() > 1 {
			t.Errorf("%s: %d bytes", name, fi.Size())
		}
	}
}

// Two runs can fall in one second, by hand or after the clock was set back. What the first put aside stays.
func TestWhatWasPutAsideInTheSameSecondStays(t *testing.T) {
	dir := t.TempDir()
	if err := PrepareMirror(dir, "alice"); err != nil {
		t.Fatal(err)
	}
	src := &memSource{files: map[string]string{"note.txt": "first"}}
	for _, next := range []string{"second", "third", "fourth"} {
		mirror(t, dir, src, at)
		src.files["note.txt"] = next
	}
	mirror(t, dir, src, at)
	kept := map[string]bool{}
	names, _ := filepath.Glob(filepath.Join(dir, "alice", mirrorDeleted, "*", "note.txt"))
	for _, n := range names {
		b, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		kept[string(b)] = true
	}
	for _, want := range []string{"first", "second", "third"} {
		if !kept[want] {
			t.Errorf("%q is gone; kept: %v", want, kept)
		}
	}
	// And all of them go when their time is over.
	mirror(t, dir, src, at.AddDate(0, 0, MirrorKeepDays+1))
	if left, _ := filepath.Glob(filepath.Join(dir, "alice", mirrorDeleted, "*")); len(left) != 0 {
		t.Errorf("still there after %d days: %v", MirrorKeepDays, left)
	}
}

// Two servers can have one disk for their backups, and an alice each: they do not know of each other but by what is on it.
func TestTwoServersDoNotTakeOneFolder(t *testing.T) {
	for range 30 {
		dir := t.TempDir()
		const all = 12
		type got struct{ account, name string }
		went, start := make(chan got, all), make(chan struct{})
		var wg sync.WaitGroup
		for i := range all {
			wg.Go(func() {
				<-start
				account := "account-" + string(rune('a'+i))
				name, err := claimMirror(dir, "alice", account, "", time.Time{})
				if err != nil {
					t.Error(err)
				}
				went <- got{account, name}
			})
		}
		close(start)
		wg.Wait()
		close(went)
		of := map[string]string{}
		for g := range went {
			if other := of[g.name]; other != "" {
				t.Fatalf("%s and %s have both %s", other, g.account, g.name)
			}
			of[g.name] = g.account
			if err := ownMirror(dir, g.name, g.account); err != nil {
				t.Errorf("%s has %s and may not use it: %v", g.account, g.name, err)
			}
		}
	}
}

// A mark cut off as it was written says nothing: whose folder that is only the account knows that has been using it.
func TestAFolderWithAnEmptyMarkIsNotTakenByAnother(t *testing.T) {
	dir := t.TempDir()
	if err := PrepareMirror(dir, "alice"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "alice", mirrorMark), nil, 0o640); err != nil {
		t.Fatal(err)
	}
	if name, err := claimMirror(dir, "alice", "another", "", time.Time{}); err != nil || name != "alice-2" {
		t.Errorf("another got %q (%v)", name, err)
	}
	if name, err := claimMirror(dir, "alice", "hers", "alice", time.Time{}); err != nil || name != "alice" {
		t.Errorf("she got %q (%v)", name, err)
	}
}

// Some programs put a file's date back after writing in it, and its size stays as well: an encrypted container, a photo whose facts were edited.
func TestNewContentOfTheSameSizeAndDateIsCopied(t *testing.T) {
	dir := t.TempDir()
	if err := PrepareMirror(dir, "alice"); err != nil {
		t.Fatal(err)
	}
	src := &memSource{files: map[string]string{"box.hc": "first", "other.txt": "stays"}}
	mirror(t, dir, src, at)
	src.files["box.hc"] = "again"
	if res := mirror(t, dir, src, at.Add(time.Hour)); res.Uploaded != 1 || res.Files != 2 {
		t.Fatalf("%+v", res)
	}
	if got := read(t, dir, "alice", mirrorFiles, "box.hc"); got != "again" {
		t.Fatalf("the copy has %q", got)
	}
	// What it was is among what was put aside, as after any change.
	if got := read(t, dir, "alice", mirrorDeleted, at.Add(time.Hour).UTC().Format(mirrorStamp), "box.hc"); got != "first" {
		t.Fatalf("put aside: %q", got)
	}
	if res := mirror(t, dir, src, at.Add(2*time.Hour)); res.Uploaded != 0 || res.Files != 2 {
		t.Fatalf("copied again without a change: %+v", res)
	}
}

// A copy from before 0.10.6 does not say what its files hold. They are read, once, and the one that is wrong is put right.
func TestACopyFromBeforeIsReadOnce(t *testing.T) {
	defer func(was int) { lookFiles = was }(lookFiles)
	lookFiles = 0 // what each run reads by chance (ADR 0125) would be counted too
	dir := t.TempDir()
	if err := PrepareMirror(dir, "alice"); err != nil {
		t.Fatal(err)
	}
	src := &memSource{files: map[string]string{"box.hc": "first", "other.txt": "stays"}}
	mirror(t, dir, src, at)
	if err := os.Remove(filepath.Join(dir, "alice", mirrorSums)); err != nil {
		t.Fatal(err)
	}
	src.files["box.hc"] = "again"
	reads := 0
	counted := func() hash.Hash { reads++; return newSHA() }
	run := func(when time.Time) Result {
		t.Helper()
		reads = 0
		res, err := Mirror(context.Background(), dir, "alice", src, counted, when)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := run(at.Add(time.Hour)); res.Uploaded != 1 || reads != 3 { // both looked at, one of them copied
		t.Fatalf("%+v, %d read", res, reads)
	}
	if got := read(t, dir, "alice", mirrorFiles, "box.hc"); got != "again" {
		t.Fatalf("the copy has %q", got)
	}
	if res := run(at.Add(2 * time.Hour)); res.Uploaded != 0 || reads != 0 {
		t.Fatalf("read once more: %+v, %d read", res, reads)
	}
}

// Reading a large old copy is spread over several runs: none of them takes hours for it. What is known to have changed does not wait.
func TestReadingAnOldCopyHasAnEnd(t *testing.T) {
	defer func(was time.Duration) { mirrorReading = was }(mirrorReading)
	mirrorReading = 0
	dir := t.TempDir()
	if err := PrepareMirror(dir, "alice"); err != nil {
		t.Fatal(err)
	}
	src := &memSource{files: map[string]string{"box.hc": "first"}}
	mirror(t, dir, src, at)
	src.files["box.hc"] = "again"
	if res := mirror(t, dir, src, at.Add(time.Hour)); res.Uploaded != 1 {
		t.Fatalf("a change that is known waited: %+v", res)
	}
	if err := os.Remove(filepath.Join(dir, "alice", mirrorSums)); err != nil {
		t.Fatal(err)
	}
	src.files["box.hc"] = "third"
	if res := mirror(t, dir, src, at.Add(2*time.Hour)); res.Uploaded != 0 || res.Files != 1 {
		t.Fatalf("no time was left to read: %+v", res)
	}
	mirrorReading = time.Minute
	if res := mirror(t, dir, src, at.Add(3*time.Hour)); res.Uploaded != 1 {
		t.Fatalf("the next run: %+v", res)
	}
}

// Whatever is in the list of sums, or in its place, the files come out right and nothing outside is touched.
func TestAListOfSumsThatIsBrokenDoesNoHarm(t *testing.T) {
	for name, put := range map[string]func(t *testing.T, p string){
		"cut off": func(t *testing.T, p string) { must(t, os.WriteFile(p, []byte(sum("again")+" \"box"), 0o600)) },
		"nonsense": func(t *testing.T, p string) {
			must(t, os.WriteFile(p, bytes.Repeat([]byte{0, 0xff, '\n', '"'}, 5000), 0o600))
		},
		"long line": func(t *testing.T, p string) { must(t, os.WriteFile(p, bytes.Repeat([]byte("a"), 3<<20), 0o600)) },
		"folder":    func(t *testing.T, p string) { must(t, os.Mkdir(p, 0o700)) },
		"folder of somebody": func(t *testing.T, p string) {
			must(t, os.Mkdir(p, 0o700))
			must(t, os.WriteFile(filepath.Join(p, "mine.txt"), []byte("mine"), 0o600))
			t.Cleanup(func() {
				if b, _ := os.ReadFile(filepath.Join(p, "mine.txt")); string(b) != "mine" {
					t.Error("what was in the folder is gone")
				}
			})
		},
		"link out": func(t *testing.T, p string) {
			out := filepath.Join(t.TempDir(), "mine.txt")
			must(t, os.WriteFile(out, []byte("mine"), 0o600))
			must(t, os.Symlink(out, p))
			t.Cleanup(func() {
				if b, _ := os.ReadFile(out); string(b) != "mine" {
					t.Errorf("written through the link: %q", b)
				}
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			must(t, PrepareMirror(dir, "alice"))
			src := &memSource{files: map[string]string{"box.hc": "first", "a \"b\"\nc.txt": "odd name"}}
			mirror(t, dir, src, at)
			p := filepath.Join(dir, "alice", mirrorSums)
			must(t, os.Remove(p))
			put(t, p)
			src.files["box.hc"] = "again"
			for i := range 3 {
				mirror(t, dir, src, at.Add(time.Duration(i+1)*time.Hour))
			}
			if got := read(t, dir, "alice", mirrorFiles, "box.hc"); got != "again" {
				t.Fatalf("the copy has %q", got)
			}
			if got := read(t, dir, "alice", mirrorFiles, "a \"b\"\nc.txt"); got != "odd name" {
				t.Fatalf("the copy has %q", got)
			}
		})
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// The list does not grow for ever: lines that no longer count go once they are most of it.
func TestTheListOfSumsIsWrittenAnew(t *testing.T) {
	dir := t.TempDir()
	must(t, PrepareMirror(dir, "alice"))
	src := &memSource{files: map[string]string{"box.hc": "first"}}
	mirror(t, dir, src, at)
	p := filepath.Join(dir, "alice", mirrorSums)
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	must(t, err)
	for i := range 1500 {
		fmt.Fprintf(f, "%s \"gone-%d.txt\"\n", sum("x"), i)
	}
	must(t, f.Close())
	if res := mirror(t, dir, src, at.Add(time.Hour)); res.Uploaded != 0 || res.Files != 1 {
		t.Fatalf("%+v", res)
	}
	if got := read(t, p); got != sum("first")+" \"box.hc\"\n" {
		t.Fatalf("the list is %d bytes: %.200q", len(got), got)
	}
}
