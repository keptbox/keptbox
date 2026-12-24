package drive_test

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestATakeoutZipKeepsWhenPhotosWereTakenAndLeavesItsSidecarsOut(t *testing.T) {
	e := setup(t)
	z := e.upload(e.root, "takeout-20261116T000000Z-001.zip", makeZip(t,
		zipFile{name: "Takeout/Google Photos/Holiday/IMG_1.jpg", body: "photo one"},
		zipFile{name: "Takeout/Google Photos/Holiday/IMG_1.jpg.supplemental-metadata.json", body: `{"title":"IMG_1.jpg","photoTakenTime":{"timestamp":"1600000000"}}`},
		zipFile{name: "Takeout/Google Photos/Holiday/metadata.json", body: `{"title":"Holiday"}`},
		zipFile{name: "Takeout/Google Photos/Holiday/evil.json", body: `{"title":"../../x","photoTakenTime":{"timestamp":"1"}}`},
		zipFile{name: "Takeout/Drive/notes/settings.json", body: `{"mine":true}`},
	), "")
	var files int
	folder, err := e.d.ExtractTakeout(e.ctx, e.user.ID, z.ID, func(n int, _ int64) { files += n })
	if err != nil {
		t.Fatal(err)
	}
	if folder.Name != "Google Takeout" {
		t.Fatalf("%+v", folder)
	}
	if top := e.namesIn(folder.ID); !slices.Equal(top, []string{"Drive", "Google Photos"}) {
		t.Fatalf("the Takeout folder is left out: %v", top)
	}
	holiday := e.childOf(e.childOf(folder.ID, "Google Photos").ID, "Holiday")
	if got := e.namesIn(holiday.ID); !slices.Equal(got, []string{"IMG_1.jpg"}) {
		t.Fatalf("sidecars stay out: %v", got)
	}
	if img := e.childOf(holiday.ID, "IMG_1.jpg"); img.Mtime != 1600000000*1000 {
		t.Fatalf("taken %d, want the sidecar's", img.Mtime)
	}
	// A .json of one's own in Drive is a file like any other.
	if got := e.read(e.childOf(e.childOf(e.childOf(folder.ID, "Drive").ID, "notes").ID, "settings.json").ID); !strings.Contains(got, "mine") {
		t.Fatalf("%q", got)
	}
	if files != 2 {
		t.Fatalf("progress heard of %d files", files)
	}
}

// Takeout sidecar timestamps must be checked against int64 overflow and believable()
// just like every other date read from a file: year 9999, pre-1990, and overflowing
// timestamps are ignored rather than stored on the photo.
func TestTakeoutSidecarRejectsUnbelievableAndOverflowingDates(t *testing.T) {
	e := setup(t)
	before := time.Now().Add(-time.Minute).UnixMilli()
	z := e.upload(e.root, "takeout-dates.zip", makeZip(t,
		zipFile{name: "Takeout/Google Photos/Trip/future.jpg", body: "a"},
		zipFile{name: "Takeout/Google Photos/Trip/future.jpg.json", body: `{"title":"future.jpg","photoTakenTime":{"timestamp":"253402300799"}}`},
		zipFile{name: "Takeout/Google Photos/Trip/overflow.jpg", body: "b"},
		zipFile{name: "Takeout/Google Photos/Trip/overflow.jpg.json", body: `{"title":"overflow.jpg","photoTakenTime":{"timestamp":"18446744073709562"}}`},
		zipFile{name: "Takeout/Google Photos/Trip/old.jpg", body: "c"},
		zipFile{name: "Takeout/Google Photos/Trip/old.jpg.json", body: `{"title":"old.jpg","photoTakenTime":{"timestamp":"100000000"}}`},
		zipFile{name: "Takeout/Google Photos/Trip/good.jpg", body: "d"},
		zipFile{name: "Takeout/Google Photos/Trip/good.jpg.json", body: `{"title":"good.jpg","photoTakenTime":{"timestamp":"1700000000"}}`},
	), "")
	folder, err := e.d.ExtractTakeout(e.ctx, e.user.ID, z.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	after := time.Now().Add(time.Minute).UnixMilli()
	trip := e.childOf(e.childOf(folder.ID, "Google Photos").ID, "Trip")
	if got := e.childOf(trip.ID, "good.jpg").Mtime; got != 1700000000*1000 {
		t.Fatalf("good.jpg mtime = %d, want %d", got, 1700000000*1000)
	}
	for _, name := range []string{"future.jpg", "overflow.jpg", "old.jpg"} {
		got := e.childOf(trip.ID, name).Mtime
		if got < before || got > after {
			t.Errorf("%s got unbelievable mtime %d (want current time between %d and %d)", name, got, before, after)
		}
	}
}
