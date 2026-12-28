package drive_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// Somebody sends a big file while the administrator makes their quota smaller (the owner asked, 2026-12-27): what no longer fits stops,
// is not kept as a half, and says why. Until then it went on to its end, and they had twice what they were given.

// slowly gives its bytes in pieces, and does then once a few of them are out.
type slowly struct {
	left  int
	pause time.Duration
	then  func()
	given int
}

func (s *slowly) Read(p []byte) (int, error) {
	if s.left == 0 {
		return 0, io.EOF
	}
	time.Sleep(s.pause)
	n := min(len(p), s.left, 100)
	for i := range p[:n] {
		p[i] = 'x'
	}
	s.left -= n
	if s.given += n; s.given >= 500 && s.then != nil {
		s.then()
		s.then = nil
	}
	return n, nil
}

func (e *env) sessions() (n int) {
	e.t.Helper()
	if err := e.db.QueryRow(`SELECT count(*) FROM upload_sessions`).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestAnUploadStopsWhenTheQuotaIsMadeSmaller(t *testing.T) {
	e := setup(t)
	drive.FitsEvery(t, 5*time.Millisecond)
	e.quota(15000)
	u, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "film.mp4", 10000, "")
	if err != nil {
		t.Fatal(err)
	}
	src := &slowly{left: 10000, pause: 2 * time.Millisecond, then: func() { e.quota(5000) }}
	_, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, src)
	mustErr(t, err, drive.ErrQuotaExceeded)
	if n != nil {
		t.Fatalf("it was put in place: %+v", n)
	}
	if e.sessions() != 0 {
		t.Error("the upload is still there, and its room with it")
	}
	if left, _ := os.ReadDir(e.uploadsDir()); len(left) != 0 {
		t.Errorf("a half file stays: %v", left)
	}
	if got := e.namesIn(e.root.ID); len(got) != 0 {
		t.Errorf("in My files: %v", got)
	}
	// What fits in the smaller quota goes at once: the stopped one takes no room from it.
	e.upload(e.root, "small.txt", strings.Repeat("s", 4000), "")
}

// A phone sends in parts, and may come back days later with the last one, or with none missing.
func TestAnUploadGoingOnAsksTheQuotaAgain(t *testing.T) {
	drive.FitsEvery(t, 0)
	for _, first := range []int{4000, 9999} {
		e := setup(t)
		e.quota(15000)
		u, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "film.mp4", 10000, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader(strings.Repeat("x", first))); err != nil {
			t.Fatal(err)
		}
		e.quota(5000)
		_, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, int64(first), strings.NewReader(strings.Repeat("x", 10000-first)))
		mustErr(t, err, drive.ErrQuotaExceeded)
		if n != nil || e.sessions() != 0 {
			t.Errorf("after %d: put in place %v, sessions %d", first, n, e.sessions())
		}
	}
}

const none = -1 // no quota

// A quota made smaller that still has room for it, one made larger, and none any more, stop nothing.
func TestAnUploadThatStillFitsGoesOn(t *testing.T) {
	for _, quota := range []int64{10000, 90000, none} {
		e := setup(t)
		drive.FitsEvery(t, 5*time.Millisecond)
		e.quota(15000)
		u, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "film.mp4", 10000, "")
		if err != nil {
			t.Fatal(err)
		}
		change := func() {
			if e.quota(quota); quota == none {
				e.db.Exec(`UPDATE users SET quota_bytes = NULL`)
			}
		}
		_, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, &slowly{left: 10000, pause: time.Millisecond, then: change})
		if err != nil || n == nil || n.Size != 10000 {
			t.Errorf("quota %v: %v %+v", quota, err, n)
		}
	}
}

// Of several on their way as many get there as fit, whoever ends first.
func TestOfSeveralUploadsThoseThatFitGetThere(t *testing.T) {
	drive.FitsEvery(t, 0)
	e := setup(t)
	e.quota(15000)
	var ups []drive.Upload
	for _, name := range []string{"a.mp4", "b.mp4", "c.mp4"} {
		u, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, name, 4000, "")
		if err != nil {
			t.Fatal(err)
		}
		ups = append(ups, u)
	}
	e.quota(9000)
	var there int
	for _, u := range ups {
		_, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader(strings.Repeat("x", 4000)))
		if n != nil {
			there++
		} else if !errors.Is(err, drive.ErrQuotaExceeded) {
			t.Fatal(err)
		}
	}
	if there != 2 {
		t.Fatalf("%d of 3 got there, 2 fit", there)
	}
}

// The person's limit on an attached disk is the same.
func TestAnUploadStopsWhenTheDisksLimitIsMadeSmaller(t *testing.T) {
	drive.FitsEvery(t, 0)
	e, disk := setupRoots(t)
	at := e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, Limit: i64(15000), People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
	top := e.child(e.root.ID, "Big")
	u, err := e.d.CreateUpload(e.ctx, e.user.ID, top.ID, "film.mp4", 10000, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader(strings.Repeat("x", 4000))); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`UPDATE disks SET limit_bytes = 5000 WHERE id = ?`, at.ID); err != nil {
		t.Fatal(err)
	}
	_, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 4000, strings.NewReader(strings.Repeat("x", 6000)))
	mustErr(t, err, drive.ErrDiskLimit)
	if n != nil || e.sessions() != 0 {
		t.Fatalf("put in place %v, sessions %d", n, e.sessions())
	}
}

// Other ways in keep room for the whole of it at the start: WebDAV, a copy, a zip unpacked, a file from another service.
func TestOtherWaysInStopToo(t *testing.T) {
	e := setup(t)
	drive.FitsEvery(t, 5*time.Millisecond)
	e.quota(15000)
	_, err := e.d.BringIn(e.ctx, e.user.ID, e.root.ID, "film.mp4", &slowly{left: 10000, pause: 2 * time.Millisecond, then: func() { e.quota(5000) }}, 10000, 0)
	mustErr(t, err, drive.ErrQuotaExceeded)
	if got := e.namesIn(e.root.ID); len(got) != 0 {
		t.Fatalf("in My files: %v", got)
	}
	if left, _ := os.ReadDir(e.uploadsDir()); len(left) != 0 {
		t.Errorf("a half file stays: %v", left)
	}
}

func (e *env) uploadsDir() string { return filepath.Join(e.cfg.DataDir, "uploads") }

// One that is over within the five seconds is asked as it is put in its place.
func TestAShortUploadAfterTheQuotaWasMadeSmallerIsNotTaken(t *testing.T) {
	e := setup(t)
	e.quota(15000)
	u, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "film.mp4", 10000, "")
	if err != nil {
		t.Fatal(err)
	}
	e.quota(5000)
	if _, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader(strings.Repeat("x", 10000))); !errors.Is(err, drive.ErrQuotaExceeded) || n != nil {
		t.Errorf("it was taken: %v %v", n, err)
	}
	if n := e.sessions(); n != 0 {
		t.Errorf("%d uploads are still kept", n)
	}
}

// Of several on their way as many get there as fit, also when they end at the same moment.
func TestSeveralUploadsDoNotTogetherPassAQuotaMadeSmaller(t *testing.T) {
	e := setup(t)
	e.quota(40000)
	const all = 6
	var here, done sync.WaitGroup
	here.Add(all)
	went := make(chan error, all)
	lowered := make(chan struct{})
	for i := range all {
		u, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, string(rune('a'+i))+".mp4", 6000, "")
		if err != nil {
			t.Fatal(err)
		}
		src := &slowly{left: 6000, then: func() { here.Done(); <-lowered }}
		done.Go(func() {
			_, _, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, src)
			went <- err
		})
	}
	here.Wait()
	e.quota(13000)
	close(lowered)
	done.Wait()
	close(went)
	fit := 0
	for err := range went {
		if err == nil {
			fit++
		} else if !errors.Is(err, drive.ErrQuotaExceeded) {
			t.Errorf("another reason: %v", err)
		}
	}
	if used, err := e.d.Usage(e.ctx, e.user.ID); err != nil || used != 12000 || fit != 2 {
		t.Errorf("%d of them went in, %d bytes in 13000 (%v)", fit, used, err)
	}
}

// What comes with room kept for it and not as an upload, as from an import, is asked the same.
func TestWhatIsBroughtInQuicklyIsNotTakenAfterTheQuotaWasMadeSmaller(t *testing.T) {
	e := setup(t)
	e.quota(15000)
	src := &slowly{left: 10000, then: func() { e.quota(5000) }}
	if _, err := e.d.BringIn(e.ctx, e.user.ID, e.root.ID, "film.mp4", src, 10000, 0); !errors.Is(err, drive.ErrQuotaExceeded) {
		t.Errorf("it was taken: %v", err)
	}
	if used, err := e.d.Usage(e.ctx, e.user.ID); err != nil || used != 0 {
		t.Errorf("%d bytes are there (%v)", used, err)
	}
}

// Raised and made smaller again: what began while there was more has to be asked, though the limit is what it once was.
func TestAQuotaThatWasBiggerForAWhileHolds(t *testing.T) {
	e := setup(t)
	send := func(name string) (drive.Upload, func() error) {
		u, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, name, 4000, "")
		if err != nil {
			t.Fatal(err)
		}
		return u, func() error {
			_, _, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader(strings.Repeat("x", 4000)))
			return err
		}
	}
	e.quota(5000)
	if _, go1 := send("a.mp4"); go1() != nil {
		t.Fatal("one that fits is refused")
	}
	time.Sleep(3 * time.Millisecond)
	e.quota(20000)
	_, go2 := send("b.mp4")
	e.quota(5000)
	time.Sleep(3 * time.Millisecond)
	if err := go2(); !errors.Is(err, drive.ErrQuotaExceeded) {
		t.Errorf("it was taken: %v", err)
	}
}

// A disk's own limit, too, for one that is over before it was asked the first time.
func TestAShortUploadAfterTheDisksLimitWasMadeSmallerIsNotTaken(t *testing.T) {
	e, disk := setupRoots(t)
	at := e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, Limit: i64(15000), People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
	top := e.child(e.root.ID, "Big")
	u, err := e.d.CreateUpload(e.ctx, e.user.ID, top.ID, "film.mp4", 10000, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`UPDATE disks SET limit_bytes = 5000 WHERE id = ?`, at.ID); err != nil {
		t.Fatal(err)
	}
	_, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader(strings.Repeat("x", 10000)))
	mustErr(t, err, drive.ErrDiskLimit)
	if n != nil || e.sessions() != 0 {
		t.Fatalf("put in place %v, sessions %d", n, e.sessions())
	}
}
