package drive_test

import (
	"math"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func (e *env) arrivals() *drive.Arrivals {
	e.t.Helper()
	a, err := e.d.Arrivals(e.ctx, e.user.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

func (e *env) arrivalsSeen(to int64) {
	e.t.Helper()
	if err := e.d.ArrivalsSeen(e.ctx, e.user.ID, to); err != nil {
		e.t.Fatal(err)
	}
}

func TestArrivalsAreWhatCameThroughALink(t *testing.T) {
	e, now := alarmEnv(t)
	box, other := e.mkdir(e.root, "Wedding"), e.mkdir(e.root, "Other")
	e.upload(box, "mine.jpg", "mine", "fail")
	e.through("desktop:laptop", func() { e.upload(box, "laptop.jpg", "laptop", "fail") })
	e.through("webdav", func() { e.upload(box, "dav.jpg", "dav", "fail") })
	if a := e.arrivals(); a != nil {
		t.Fatalf("one's own are none: %+v", a)
	}

	e.through("link", func() {
		e.upload(box, "a.jpg", "a", "fail")
		e.mkdir(box, "A folder is not a file")
		*now = now.Add(time.Minute)
		e.upload(box, "b.jpg", "b", "fail")
		e.upload(other, "c.jpg", "c", "fail")
	})
	a := e.arrivals()
	if a == nil || a.Files != 3 || a.At != now.UnixMilli() || len(a.Folders) != 2 {
		t.Fatalf("%+v", a)
	}
	if a.Folders[0] != (drive.ArrivalFolder{ID: other.ID, Name: "Other", Files: 1}) || a.Folders[1] != (drive.ArrivalFolder{ID: box.ID, Name: "Wedding", Files: 2}) {
		t.Fatalf("%+v", a.Folders)
	}

	// One that comes while the person reads is still new after it.
	e.through("link", func() { e.upload(box, "late.jpg", "late", "fail") })
	e.arrivalsSeen(a.To)
	if b := e.arrivals(); b == nil || b.Files != 1 || b.Folders[0].Name != "Wedding" {
		t.Fatalf("%+v", b)
	}
	e.arrivalsSeen(a.To) // said again by another device: goes back to nothing
	if b := e.arrivals(); b == nil || b.Files != 1 {
		t.Fatalf("%+v", b)
	}
	e.arrivalsSeen(e.arrivals().To)
	if b := e.arrivals(); b != nil {
		t.Fatalf("all seen: %+v", b)
	}
}

func TestArrivalsLeaveOutTheTrashAndTheOld(t *testing.T) {
	e, now := alarmEnv(t)
	box := e.mkdir(e.root, "Box")
	e.through("link", func() { e.upload(box, "a.jpg", "a", "fail") })
	n := e.child(box.ID, "a.jpg")
	e.trashAll([]drive.TrashItem{{ID: n.ID, Rev: n.Rev}})
	if a := e.arrivals(); a != nil {
		t.Fatalf("in the trash: %+v", a)
	}
	e.through("link", func() { e.upload(box, "b.jpg", "b", "fail") })
	*now = now.Add(8 * 24 * time.Hour)
	if a := e.arrivals(); a != nil {
		t.Fatalf("a week old: %+v", a)
	}
}

// A number from outside cannot silence what is still to come.
func TestArrivalsSeenNeverGoesAhead(t *testing.T) {
	e, _ := alarmEnv(t)
	box := e.mkdir(e.root, "Box")
	e.through("link", func() { e.upload(box, "a.jpg", "a", "fail") })
	e.arrivalsSeen(math.MaxInt64)
	if a := e.arrivals(); a != nil {
		t.Fatalf("%+v", a)
	}
	e.through("link", func() { e.upload(box, "b.jpg", "b", "fail") })
	if a := e.arrivals(); a == nil || a.Files != 1 {
		t.Fatalf("%+v", a)
	}
}
