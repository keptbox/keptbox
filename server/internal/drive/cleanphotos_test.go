package drive_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

var cleanLimits = drive.CleanLimits{Same: 10, Blurred: 450}

// shot uploads a photo taken at a time (EXIF's words), with what was seen in it.
func (e *env) shot(name, taken string, hash uint64, sharp int) drive.Node {
	e.t.Helper()
	n := e.upload(e.root, name, drive.PhotoTaken(taken)+name, "")
	e.readPhotos()
	if err := e.d.MarkPrepared(e.ctx, n, nil); err != nil {
		e.t.Fatal(err)
	}
	if err := e.d.SaveLooks(e.ctx, []drive.Node{n}, []*drive.PhotoLook{{Hash: hash, Sharp: sharp}}); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) toClean() drive.CleanPhotos {
	e.t.Helper()
	got, err := e.d.CleanPhotos(e.ctx, e.user.ID, cleanLimits)
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

func TestSimilarPhotosAreAGroupWithTheBestOne(t *testing.T) {
	e := setup(t)
	a := e.shot("a.jpg", "2026:05:01 10:00:00", 0xff00ff00ff00ff00, 700)
	b := e.shot("b.jpg", "2026:05:01 10:00:01", 0xff00ff00ff00ff07, 900)
	c := e.shot("c.jpg", "2026:05:01 10:01:30", 0xff00ff00ff00ff00, 800)
	e.shot("later.jpg", "2026:05:01 10:20:00", 0xff00ff00ff00ff00, 800) // alike, but another time
	e.shot("other.jpg", "2026:05:01 10:00:02", 0x00ff00ff00ff00ff, 800) // the same time, but another picture
	got := e.toClean()
	if len(got.Similar) != 1 || got.Similar[0].Best != b.ID || !slices.Equal(got.Similar[0].IDs, []string{a.ID, b.ID, c.ID}) || got.Bytes.Similar != a.Size+c.Size {
		t.Fatalf("%+v", got)
	}
	// A favorite is the one to keep, whatever its sharpness.
	if err := e.d.SetFavorite(e.ctx, e.user.ID, a.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := e.toClean(); got.Similar[0].Best != a.ID {
		t.Fatalf("the favorite is not kept: %+v", got.Similar)
	}
	// Told to stay, they are not offered again; one that comes to them is, with them.
	if n, err := e.d.KeepPhotos(e.ctx, e.user.ID, []string{a.ID, b.ID, c.ID}); err != nil || n != 3 {
		t.Fatal(n, err)
	}
	if got := e.toClean(); len(got.Similar) != 0 {
		t.Fatalf("offered again: %+v", got.Similar)
	}
	d := e.shot("d.jpg", "2026:05:01 10:01:31", 0xff00ff00ff00ff00, 950)
	got = e.toClean()
	if len(got.Similar) != 1 || len(got.Similar[0].IDs) != 4 {
		t.Fatalf("%+v", got.Similar)
	}
	// And it is said which were to stay: the one that came is all there is to clean up.
	if kept := got.Similar[0].Kept; len(kept) != 3 || got.Bytes.Similar != d.Size {
		t.Fatalf("kept %v, %d bytes to free, want %d", kept, got.Bytes.Similar, d.Size)
	}
	e.d.SetFavorite(e.ctx, e.user.ID, a.ID, false)
	if got := e.toClean(); got.Similar[0].Best != b.ID {
		t.Fatalf("of those that stay the sharpest is the best, not the one that came: %+v", got.Similar)
	}
}

// A list is read in parts of one finding, and a first part finds anew.
func TestPartsOfTheCleanUpListAreOfOneFinding(t *testing.T) {
	e := setup(t)
	limits := drive.CleanLimits{Same: 10, Blurred: 400}
	part := func(first bool) int {
		got, err := e.d.CleanPhotosPart(e.ctx, e.user.ID, limits, first)
		if err != nil {
			t.Fatal(err)
		}
		return len(got.Blurred)
	}
	e.shot("one.jpg", "2026:05:01 10:00:00", 1, 100)
	if n := part(true); n != 1 {
		t.Fatal(n)
	}
	e.shot("two.jpg", "2026:05:02 10:00:00", 1<<40-1, 90)
	if n := part(false); n != 1 {
		t.Fatalf("a later part is of another finding: %d", n)
	}
	if n := part(true); n != 2 {
		t.Fatalf("a first part is an old one: %d", n)
	}
	bob := addUser(t, e, "bob")
	if got, err := e.d.CleanPhotosPart(e.ctx, bob.ID, limits, false); err != nil || len(got.Blurred) != 0 {
		t.Fatalf("another's: %+v %v", got, err)
	}
}

func TestABurstMayDifferMoreAndTheSameFileIsNoSeries(t *testing.T) {
	e := setup(t)
	e.shot("a.jpg", "2026:05:01 10:00:00", 0, 700)
	e.shot("b.jpg", "2026:05:01 10:00:01", 1<<14-1, 700) // 14 bits
	e.shot("c.jpg", "2026:06:01 10:00:00", 0, 700)
	e.shot("d.jpg", "2026:06:01 10:00:30", 1<<14-1, 700)
	if got := e.toClean(); len(got.Similar) != 1 || len(got.Similar[0].IDs) != 2 {
		t.Fatalf("%+v", got.Similar)
	}
	e = setup(t)
	same := drive.PhotoTaken("2026:05:01 10:00:00")
	for _, name := range []string{"x.jpg", "x copy.jpg"} {
		n := e.upload(e.root, name, same, "")
		e.readPhotos()
		e.d.MarkPrepared(e.ctx, n, nil)
		e.d.SaveLooks(e.ctx, []drive.Node{n}, []*drive.PhotoLook{{Hash: 1, Sharp: 700}})
	}
	if got := e.toClean(); len(got.Similar) != 0 {
		t.Fatalf("a duplicate is no series: %+v", got.Similar)
	}
}

func TestBlurredPhotosAndScreenshots(t *testing.T) {
	e := setup(t)
	worst := e.shot("worst.jpg", "2026:05:01 10:00:00", 1, 100)
	soft := e.shot("soft.jpg", "2026:05:02 10:00:00", 1<<40-1, 300)
	e.shot("good.jpg", "2026:05:03 10:00:00", 5, 800)
	e.shot("sky.jpg", "2026:05:04 10:00:00", 5, -1) // nothing in it could tell
	loved := e.shot("loved.jpg", "2026:05:05 10:00:00", 5, 90)
	e.d.SetFavorite(e.ctx, e.user.ID, loved.ID, true)
	old := e.shot("Screenshot_2026-04-01-10-00-00-1_com.app.jpg", "2026:04:01 10:00:00", 5, 90)
	recent := e.shot("Ekran görüntüsü 2026-04-02.png", "2026:04:02 10:00:00", 5, 900)
	got := e.toClean()
	if !slices.Equal(got.Blurred, []string{worst.ID, soft.ID}) || got.Bytes.Blurred != worst.Size+soft.Size {
		t.Fatalf("blurred: %+v", got)
	}
	if len(got.Screenshots) != 2 || !slices.Contains(got.Screenshots, old.ID) || !slices.Contains(got.Screenshots, recent.ID) {
		t.Fatalf("screenshots: %+v", got)
	}
	e.d.KeepPhotos(e.ctx, e.user.ID, []string{worst.ID, old.ID})
	if got := e.toClean(); !slices.Equal(got.Blurred, []string{soft.ID}) || !slices.Equal(got.Screenshots, []string{recent.ID}) {
		t.Fatalf("told to stay: %+v", got)
	}
}

func TestOnlyOnesOwnPhotosThatAreThere(t *testing.T) {
	e := setup(t)
	gone := e.shot("gone.jpg", "2026:05:01 10:00:00", 1, 100)
	locked := e.shot("locked.jpg", "2026:05:02 10:00:00", 1, 100)
	changed := e.shot("changed.jpg", "2026:05:03 10:00:00", 1, 100)
	if err := e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.d.LockMany(e.ctx, e.user.ID, []string{locked.ID}); err != nil {
		t.Fatal(err)
	}
	// Replaced by another picture: what was seen in the old one says nothing of it.
	e.upload(e.root, changed.Name, drive.PhotoTaken("2026:05:03 10:00:00")+"new", "replace")
	e.readPhotos()
	got := e.toClean()
	if len(got.Blurred) != 0 || got.Waiting != 1 {
		t.Fatalf("%+v", got)
	}
	if others, err := e.d.CleanPhotos(e.ctx, "someone-else", cleanLimits); err != nil || len(others.Blurred)+others.Waiting != 0 {
		t.Fatalf("%+v %v", others, err)
	}
	if n, err := e.d.KeepPhotos(e.ctx, "someone-else", []string{changed.ID}); err != nil || n != 0 {
		t.Fatalf("somebody else kept it: %d %v", n, err)
	}
}

func TestPhotosAreLookedAtOnce(t *testing.T) {
	e := setup(t)
	n := e.upload(e.root, "a.jpg", drive.PhotoTaken("2026:05:01 10:00:00"), "")
	e.readPhotos()
	waiting := func(want int) {
		t.Helper()
		if got, err := e.d.PhotosToLook(e.ctx, 10); err != nil || len(got) != want {
			t.Fatalf("%d wait, not %d (%v)", len(got), want, err)
		}
	}
	waiting(0) // no preview yet
	e.d.MarkPrepared(e.ctx, n, nil)
	waiting(1)
	if err := e.d.SaveLooks(e.ctx, []drive.Node{n}, []*drive.PhotoLook{nil}); err != nil {
		t.Fatal(err)
	}
	waiting(0)
}

func TestSeriesOfPhotosWithNoHour(t *testing.T) {
	e := setup(t)
	for i := range 6 {
		e.shot(fmt.Sprintf("p%d.jpg", i), "2026:05:01 00:00:00", uint64(0xff<<(8*(i%2))), 700)
	}
	if got := e.toClean(); len(got.Similar) != 2 || len(got.Similar[0].IDs) != 3 {
		t.Fatalf("two kinds, one after the other: %+v", got.Similar)
	}
}
