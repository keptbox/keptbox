package drive_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/keptbox/keptbox/server/internal/dav"
	"github.com/keptbox/keptbox/server/internal/drive"
	keptnames "github.com/keptbox/keptbox/server/internal/names"
)

// The review before the release (docs/reviews/2026-12-before-release.md), report 03: the room people have, and
// the data folder on a disk.

func (e *env) quota(n int64) {
	e.t.Helper()
	if _, err := e.db.Exec(`UPDATE users SET quota_bytes = ? WHERE id = ?`, n, e.user.ID); err != nil {
		e.t.Fatal(err)
	}
}

func limitedDisk(t *testing.T, limit int64) (*env, string, drive.Node) {
	t.Helper()
	e, disk := setupRoots(t)
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, Limit: i64(limit),
		People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
	return e, disk, e.child(e.root.ID, "Big")
}

// What an upload already received is in no file yet and still takes its room.
func TestAnUploadUnderWayHoldsAllItsRoom(t *testing.T) {
	e := setup(t)
	e.quota(1000)
	u, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "a.bin", 999, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader(strings.Repeat("a", 998))); err != nil {
		t.Fatal(err)
	}
	_, err = e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "b.bin", 999, "")
	mustErr(t, err, drive.ErrQuotaExceeded)
}

func TestAnUploadUnderWayHoldsAllItsRoomOnADisk(t *testing.T) {
	e, _, top := limitedDisk(t, 1000)
	e.quota(500) // the disk is not in it, nor is what is on its way there
	u, err := e.d.CreateUpload(e.ctx, e.user.ID, top.ID, "a.bin", 999, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader(strings.Repeat("a", 998))); err != nil {
		t.Fatal(err)
	}
	_, err = e.d.CreateUpload(e.ctx, e.user.ID, top.ID, "b.bin", 999, "")
	mustErr(t, err, drive.ErrDiskLimit)
	if _, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "own.bin", 400, ""); err != nil {
		t.Fatalf("the one on its way to the disk took the quota's room: %v", err)
	}
	// And the one on its way to the person's own files takes none of the disk's.
	if _, err := e.d.CreateUpload(e.ctx, e.user.ID, top.ID, "c.bin", 1, ""); err != nil {
		t.Fatalf("the disk has room for one more byte: %v", err)
	}
}

// slow hands out its content only when everyone who asks has come: what they checked before, they checked
// at the same moment.
type slow struct {
	io.Reader
	once sync.Once
	meet *sync.WaitGroup
}

func (s *slow) Read(p []byte) (int, error) {
	s.once.Do(func() { s.meet.Done(); s.meet.Wait() })
	return s.Reader.Read(p)
}

// together runs do n times at once and says how many went well; the others must have been refused for room.
func together(t *testing.T, n int, want error, do func(i int) error) int {
	t.Helper()
	var wg sync.WaitGroup
	errs := make([]error, n)
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; errs[i] = do(i) }()
	}
	close(start)
	wg.Wait()
	went := 0
	for _, err := range errs {
		switch {
		case err == nil:
			went++
		case !errors.Is(err, want):
			t.Errorf("refused for something else: %v", err)
		}
	}
	return went
}

func (e *env) withinQuota(limit int64) {
	e.t.Helper()
	used, err := e.d.Usage(e.ctx, e.user.ID)
	if err != nil || used > limit {
		e.t.Fatalf("%d bytes with a limit of %d (%v)", used, limit, err)
	}
}

func TestCopiesAtOnceKeepTheQuota(t *testing.T) {
	e := setup(t)
	src := e.upload(e.root, "src.bin", strings.Repeat("s", 400), "")
	e.quota(1000)
	went := together(t, 20, drive.ErrQuotaExceeded, func(int) error {
		_, err := e.d.Copy(e.ctx, e.user.ID, src.ID, e.root.ID)
		return err
	})
	e.withinQuota(1000)
	if went != 1 {
		t.Fatalf("%d copies went, one fits", went)
	}
	// Nothing stays held: what is left is free for the next.
	if _, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "rest.bin", 200, ""); err != nil {
		t.Fatalf("the room left: %v", err)
	}
}

func TestExtractionsAtOnceKeepTheQuota(t *testing.T) {
	e := setup(t)
	z := e.upload(e.root, "a.zip", makeZip(t, zipFile{name: "a.txt", body: strings.Repeat("z", 5000)}, zipFile{name: "b.txt", body: strings.Repeat("y", 5000)}), "")
	limit := z.Size + 15000
	e.quota(limit)
	went := together(t, 8, drive.ErrQuotaExceeded, func(int) error {
		_, err := e.d.Extract(e.ctx, e.user.ID, z.ID, e.root.ID)
		return err
	})
	e.withinQuota(limit)
	if went != 1 {
		t.Fatalf("%d went, one fits", went)
	}
}

func TestFilesBroughtInAtOnceKeepTheRoom(t *testing.T) {
	for _, size := range []int64{600, -1} {
		e := setup(t)
		e.quota(1000)
		var meet sync.WaitGroup
		if size < 0 { // each begins to write before any is done
			meet.Add(4)
		}
		went := together(t, 4, drive.ErrQuotaExceeded, func(int) error {
			var r io.Reader = strings.NewReader(strings.Repeat("b", 600))
			if size < 0 {
				r = &slow{Reader: r, meet: &meet}
			}
			_, err := e.d.BringIn(e.ctx, e.user.ID, e.root.ID, "b.bin", r, size, 0)
			return err
		})
		e.withinQuota(1000)
		if went != 1 {
			t.Fatalf("size %d: %d went, one fits", size, went)
		}
	}
}

func TestFilesPutInPlaceAtOnceKeepTheQuota(t *testing.T) {
	e := setup(t)
	e.quota(1000)
	dir := t.TempDir()
	went := together(t, 8, drive.ErrQuotaExceeded, func(i int) error {
		tmp := filepath.Join(dir, string(rune('a'+i)))
		if err := os.WriteFile(tmp, []byte(strings.Repeat("w", 600)), 0o600); err != nil {
			return err
		}
		_, err := e.d.ImportFile(e.ctx, e.user.ID, e.root.ID, filepath.Base(tmp)+".bin", tmp)
		return err
	})
	e.withinQuota(1000)
	if went != 1 {
		t.Fatalf("%d went, one fits", went)
	}
}

// endless is a file whose other side never stops sending, and never says how much there is.
type endless struct{ sent int64 }

func (r *endless) Read(p []byte) (int, error) {
	if r.sent > 64<<20 {
		return 0, io.EOF // enough to show it
	}
	for i := range p {
		p[i] = 'e'
	}
	r.sent += int64(len(p))
	return len(p), nil
}

func TestAFileThatNeverEndsStopsAtTheRoom(t *testing.T) {
	stops := func(t *testing.T, e *env, parent string, want error) {
		t.Helper()
		r := &endless{}
		_, err := e.d.BringIn(e.ctx, e.user.ID, parent, "big.bin", r, -1, 0)
		mustErr(t, err, want)
		if r.sent > 1<<20 {
			t.Fatalf("%d bytes came in before it was refused", r.sent)
		}
	}
	t.Run("quota", func(t *testing.T) {
		e := setup(t)
		e.quota(1000)
		stops(t, e, e.root.ID, drive.ErrQuotaExceeded)
	})
	t.Run("disk limit", func(t *testing.T) {
		e, _, top := limitedDisk(t, 1000)
		stops(t, e, top.ID, drive.ErrDiskLimit)
	})
	t.Run("the server's disk", func(t *testing.T) {
		e := setup(t)
		e.d.SetStatfs(func(string) (int64, int64, bool) { return drive.DiskReserve + 1000, 1 << 40, true })
		stops(t, e, e.root.ID, drive.ErrDiskFull)
	})
}

// Compressing into a disk, and copying into one, go by the disk's limit; the quota has no say there.
func TestCompressingIntoADiskKeepsItsLimit(t *testing.T) {
	e, _, top := limitedDisk(t, 10)
	src := e.upload(e.root, "src.txt", strings.Repeat("s", 500), "")
	_, err := e.d.Compress(e.ctx, e.user.ID, top.ID, "a.zip", []string{src.ID}, "")
	mustErr(t, err, drive.ErrDiskLimit)
	_, err = e.d.Copy(e.ctx, e.user.ID, src.ID, top.ID)
	mustErr(t, err, drive.ErrDiskLimit)
	if got := e.namesIn(top.ID); len(got) != 1 {
		t.Fatalf("something got in: %v", got)
	}

	roomy, _, big := limitedDisk(t, 10_000)
	from := roomy.upload(roomy.root, "src.txt", strings.Repeat("s", 500), "")
	roomy.quota(500) // full: no matter on the disk
	if _, err := roomy.d.Compress(roomy.ctx, roomy.user.ID, big.ID, "a.zip", []string{from.ID}, ""); err != nil {
		t.Fatalf("a full quota stopped a zip on a disk: %v", err)
	}
}

// A new account of a deleted one's name gets none of its disks.
func TestADeletedAccountsDisksGoWithIt(t *testing.T) {
	e, disk, _ := limitedDisk(t, 1000)
	anotherAdmin(t, e)
	if err := e.d.DeleteAccount(e.ctx, e.user.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	if e.d.OnDisk("alice", "/Big/Films") {
		t.Fatal("still attached for the name")
	}
	if _, err := os.Stat(filepath.Join(disk, "Films", "old.mkv")); err != nil {
		t.Fatalf("the disk's own file: %v", err)
	}
}

// A disk that holds the data folder: a link put on it from outside is a second name for KeptBox's own.
func TestALinkOnADiskDoesNotLeadIntoTheDataFolder(t *testing.T) {
	for _, way := range []string{"straight", "through a folder above"} {
		t.Run(way, func(t *testing.T) {
			e, disk := setupRootsData(t, "keptbox/data")
			if err := os.MkdirAll(filepath.Join(disk, "x"), 0o750); err != nil {
				t.Fatal(err)
			}
			in, to := "x", "keptbox/data/.kept"
			if way != "straight" {
				in, to = "x/deep", "../keptbox/data/.kept"
				if err := os.MkdirAll(filepath.Join(disk, in), 0o750); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(disk, in, "secret.txt"), []byte("nothing much"), 0o640); err != nil {
				t.Fatal(err)
			}
			secret := filepath.Join(disk, "keptbox/data/.kept/secret.txt")
			if err := os.WriteFile(secret, []byte("SECRET"), 0o600); err != nil {
				t.Fatal(err)
			}
			e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
			dir := e.child(e.child(e.root.ID, "Big").ID, "x")
			if way != "straight" {
				dir = e.child(dir.ID, "deep")
			}
			file := e.child(dir.ID, "secret.txt")
			if err := os.Rename(filepath.Join(disk, in), filepath.Join(disk, in+".real")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(to, filepath.Join(disk, in)); err != nil {
				t.Fatal(err)
			}
			if b, err := os.ReadFile(filepath.Join(disk, in, "secret.txt")); err != nil || string(b) != "SECRET" {
				t.Fatalf("the link does not lead there, the test is wrong: %q %v", b, err)
			}

			if f, _, err := e.d.Open(e.ctx, e.user.ID, file.ID); err == nil {
				b, _ := io.ReadAll(f)
				f.Close()
				t.Errorf("read through the link: %q", b)
			}
			if u, err := e.d.CreateUpload(e.ctx, e.user.ID, dir.ID, "planted.txt", 5, ""); err == nil {
				_, _, err = e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader("12345"))
				if err == nil {
					t.Error("an upload went through the link")
				}
			}
			if _, err := e.d.Mkdir(e.ctx, e.user.ID, dir.ID, "made", false); err == nil {
				t.Error("a folder was made through the link")
			}
			if err := e.d.Trash(e.ctx, e.user.ID, file.ID, file.Rev); err == nil {
				t.Error("trashed through the link")
			}
			for _, name := range []string{"planted.txt", "made"} {
				if _, err := os.Lstat(filepath.Join(disk, "keptbox/data/.kept", name)); err == nil {
					t.Errorf("%s is in the data folder", name)
				}
			}
			if b, err := os.ReadFile(secret); err != nil || string(b) != "SECRET" {
				t.Fatalf("the data folder's file: %q %v", b, err)
			}
			// The next scan sees a link and no folder.
			if _, err := e.d.ScanUser(e.ctx, e.user.ID); err != nil {
				t.Fatal(err)
			}
			if b, err := os.ReadFile(secret); err != nil || string(b) != "SECRET" {
				t.Fatalf("after the scan: %q %v", b, err)
			}
		})
	}
}

// KeptBox's own folder on a disk is as open to others as the disk: a link put in it leads nowhere.
func TestALinkInKeptBoxsOwnFolderOnADiskIsNotFollowed(t *testing.T) {
	plant := func(t *testing.T, p, to string) {
		t.Helper()
		if err := os.Rename(p, p+".real"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, p); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("an upload under way", func(t *testing.T) {
		e, disk, top := writableDisk(t)
		victim := filepath.Join(t.TempDir(), "victim")
		if err := os.WriteFile(victim, []byte("12345"), 0o600); err != nil {
			t.Fatal(err)
		}
		u, err := e.d.CreateUpload(e.ctx, e.user.ID, top.ID, "a.bin", 10, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader("abcde")); err != nil {
			t.Fatal(err)
		}
		plant(t, filepath.Join(disk, ".keptbox", "uploads", u.ID), victim)
		if _, _, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 5, strings.NewReader("fghij")); err == nil {
			t.Error("the upload went on through the link")
		}
		if b, _ := os.ReadFile(victim); string(b) != "12345" {
			t.Fatalf("written through the link: %q", b)
		}
	})
	t.Run("the folder uploads wait in", func(t *testing.T) {
		e, disk, top := writableDisk(t)
		elsewhere := t.TempDir()
		if err := os.MkdirAll(filepath.Join(disk, ".keptbox", "uploads"), 0o750); err != nil {
			t.Fatal(err)
		}
		plant(t, filepath.Join(disk, ".keptbox", "uploads"), elsewhere)
		if _, err := e.d.CreateUpload(e.ctx, e.user.ID, top.ID, "a.bin", 10, ""); err == nil {
			t.Error("an upload began through the link")
		}
		if got, _ := os.ReadDir(elsewhere); len(got) != 0 {
			t.Fatalf("a file was made there: %v", got)
		}
	})
	t.Run("the trash", func(t *testing.T) {
		e, disk, top := writableDisk(t)
		elsewhere := t.TempDir()
		f := e.upload(top, "a.txt", "mine", "")
		in := e.mkdir(top, "Folder")
		sub := e.upload(in, "b.txt", "mine too", "")
		for _, n := range []drive.Node{f, in} {
			now, err := e.d.Get(e.ctx, e.user.ID, n.ID)
			if err == nil {
				err = e.d.Trash(e.ctx, e.user.ID, n.ID, now.Rev)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		for p, b := range map[string]string{"secret": "SECRET", "b.txt": "SECRET"} {
			if err := os.WriteFile(filepath.Join(elsewhere, p), []byte(b), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		trash := filepath.Join(disk, ".keptbox", "trash")
		plant(t, filepath.Join(trash, f.ID), filepath.Join(elsewhere, "secret"))
		plant(t, filepath.Join(trash, in.ID), elsewhere)
		for _, id := range []string{f.ID, sub.ID} {
			file, _, err := e.d.OpenTrashed(e.ctx, e.user.ID, id)
			if err == nil {
				b, _ := io.ReadAll(file)
				file.Close()
				t.Errorf("read through the link: %q", b)
			}
		}
		if _, err := os.Stat(filepath.Join(elsewhere, "b.txt")); err != nil {
			t.Error(err)
		}
	})
}

// Two files are compared as any file is read: not through a link, and not from a pipe nobody writes to.
func TestSameAsFollowsNoLink(t *testing.T) {
	e := setup(t)
	keep, other := e.upload(e.root, "keep.txt", "the same", ""), e.upload(e.root, "copy.txt", "the same", "")
	if _, err := e.d.SameAs(e.ctx, e.user.ID, keep.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "o.txt")
	if err := os.WriteFile(outside, []byte("the same"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(e.disk("keep.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, e.disk("keep.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.SameAs(e.ctx, e.user.ID, keep.ID, other.ID); err == nil {
		t.Fatal("compared through the link")
	}
}

// The name of KeptBox's own folder on a disk is nobody else's.
func TestKeptBoxsOwnFolderOnADiskIsNotToBeMade(t *testing.T) {
	e, disk, top := writableDisk(t)
	for _, name := range []string{".keptbox", ".KeptBox"} {
		_, err := e.d.Mkdir(e.ctx, e.user.ID, top.ID, name, false)
		mustErr(t, err, keptnames.ErrInvalid)
		_, err = e.d.CreateUpload(e.ctx, e.user.ID, top.ID, name, 1, "")
		mustErr(t, err, keptnames.ErrInvalid)
	}
	films := e.child(top.ID, "Films")
	to := ".keptbox"
	if _, err := e.d.Update(e.ctx, e.user.ID, films.ID, films.Rev, drive.Change{Name: &to}); !errors.Is(err, keptnames.ErrInvalid) {
		t.Errorf("renamed to it: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(disk, "Films")); err != nil {
		t.Fatal(err)
	}
}

// WebDAV goes by the room where the file goes, and a copy made within it keeps to it as it is written.
func TestWebDAVKeepsTheRoomWhereTheFileGoes(t *testing.T) {
	e, _, top := limitedDisk(t, 1000)
	e.quota(500)
	e.upload(e.root, "own.bin", strings.Repeat("o", 400), "")
	put := func(name string, size int64, content string) (*dav.FS, error) {
		f := &dav.FS{D: e.d, UserID: e.user.ID, Size: size}
		w, err := f.OpenFile(e.ctx, name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0)
		if err != nil {
			return f, err
		}
		_, err = io.Copy(w, strings.NewReader(content))
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		return f, err
	}
	if _, err := put("/Big/a.bin", 900, strings.Repeat("a", 900)); err != nil {
		t.Fatalf("the quota stopped a file for a disk: %v", err)
	}
	for _, size := range []int64{900, -1} {
		f, err := put("/Big/b.bin", size, strings.Repeat("b", 900))
		mustErr(t, err, drive.ErrDiskLimit)
		mustErr(t, f.Full, drive.ErrDiskLimit)
		f, err = put("/b.bin", size, strings.Repeat("b", 900))
		mustErr(t, err, drive.ErrQuotaExceeded)
		mustErr(t, f.Full, drive.ErrQuotaExceeded)
	}
	// What did not fit leaves no part of itself, and holds nothing.
	if got := e.namesIn(top.ID); len(got) != 2 {
		t.Fatalf("on the disk: %v", got)
	}
	if _, err := put("/Big/c.bin", 100, strings.Repeat("c", 100)); err != nil {
		t.Fatalf("the rest of the room: %v", err)
	}
}

// The scan passes over what operating systems and office programs leave on a disk. A file of such a name that
// somebody put in KeptBox is theirs: passed over too, it counted as deleted and was gone from the list.
func TestScanKeepsFilesPutHereUnderSuchNames(t *testing.T) {
	e := setup(t)
	names := []string{"Thumbs.db", "desktop.ini", ".DS_Store", "~$report.docx", "._photo.jpg", ".~lock.sheet.ods#", "plan.kept-partial", "budget.kept-partial-2026.xlsx", "notes.kept-old-1.txt"}
	dir := e.mkdir(e.root, "Docs")
	for _, name := range names {
		e.upload(dir, name, "what "+name+" holds", "")
	}
	e.upload(dir, "other.txt", "x", "")
	for range 2 {
		if res := e.scan(); res.Changed() || res.Withheld != 0 {
			t.Errorf("%+v", res)
		}
	}
	for _, name := range names {
		if n, ok := e.find("Docs/" + name); !ok {
			t.Errorf("%s is gone", name)
		} else if got := e.body(n); got != "what "+name+" holds" {
			t.Errorf("%s: %q", name, got)
		}
	}
	// A name that only looks like one of KeptBox's own is no reason to pass a file over.
	e.write("Docs/copy.kept-partial.txt", "found")
	e.write("Docs/halfway.txt.kept-partial", "half")
	e.write("Docs/aside.txt.kept-old-01ARZ3NDEKTSV4RRFFQ69G5FAV", "aside")
	e.scan()
	if _, ok := e.find("Docs/copy.kept-partial.txt"); !ok {
		t.Error("passed over for its name")
	}
	for _, own := range []string{"Docs/halfway.txt.kept-partial", "Docs/aside.txt.kept-old-01ARZ3NDEKTSV4RRFFQ69G5FAV"} {
		if _, ok := e.find(own); ok {
			t.Errorf("%s is listed", own)
		}
	}
}
