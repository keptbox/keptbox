package drive_test

import (
	"math/rand/v2"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// A folder in the trash is marked alone, not what is in it. What is in it is not there for anyone until the folder comes back, and
// the work in the background must not take it for looked at meanwhile (2026-12-29).

func TestAPhotoInATrashedFolderWaitsForItToComeBack(t *testing.T) {
	e := setup(t)
	yes := true
	if err := e.d.SetPhotoReading(e.ctx, e.user.ID, &yes, &yes); err != nil {
		t.Fatal(err)
	}
	if err := e.d.SetPhotoText(e.ctx, true); err != nil {
		t.Fatal(err)
	}
	box := e.mkdir(e.root, "Box")
	e.upload(e.mkdir(box, "Inside"), "receipt.jpg", drive.PhotoTaken("2024:11:07 10:00:00"), "")
	e.upload(e.root, "here.jpg", drive.PhotoTaken("2024:11:08 10:00:00"), "")
	e.readPhotos()
	count := func(when, what string, want int, list func() (int, error)) {
		t.Helper()
		if n, err := list(); err != nil || n != want {
			t.Errorf("%s: %s: %d, %v; want %d", when, what, n, err, want)
		}
	}
	waiting := func(when string, prepare, rest int) {
		t.Helper()
		count(when, "for a preview", prepare, func() (int, error) { l, err := e.d.PhotosToPrepare(e.ctx, 10); return len(l), err })
		count(when, "to be read", rest-prepare, func() (int, error) { l, err := e.d.PhotosToRead(e.ctx, 10); return len(l), err })
		count(when, "to be compared", rest-prepare, func() (int, error) { l, err := e.d.PhotosToLook(e.ctx, 10); return len(l), err })
		count(when, "for faces", rest, func() (int, error) { l, err := e.d.PhotosToScan(e.ctx, 10); return len(l), err })
		// How far it is: what cannot be reached now is not counted, or it would never be done.
		count(when, "all to read", rest, func() (int, error) { _, n, err := e.d.PhotosRead(e.ctx); return n, err })
		count(when, "all for faces", rest, func() (int, error) { _, n, err := e.d.FacesScannedAll(e.ctx); return n, err })
		count(when, "one's own for faces", rest, func() (int, error) { _, n, err := e.d.FacesScanned(e.ctx, e.user.ID); return n, err })
	}
	trash := func() {
		t.Helper()
		now, err := e.d.Get(e.ctx, e.user.ID, box.ID)
		if err != nil {
			t.Fatal(err)
		}
		e.trashAll([]drive.TrashItem{{ID: box.ID, Rev: now.Rev}})
	}
	back := func() {
		t.Helper()
		if _, err := e.d.Restore(e.ctx, e.user.ID, box.ID); err != nil {
			t.Fatal(err)
		}
	}
	waiting("new", 2, 2)
	trash()
	waiting("new, in the trash", 1, 1)
	back()
	waiting("new, back", 2, 2)
	all, err := e.d.PhotosToPrepare(e.ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range all {
		if err := e.d.MarkPrepared(e.ctx, n, nil); err != nil {
			t.Fatal(err)
		}
	}
	waiting("prepared", 0, 2)
	trash()
	waiting("prepared, in the trash", 0, 1)
	back()
	waiting("prepared, back", 0, 2)
}

func TestPeopleAndNewFilesLeaveOutWhatLiesInATrashedFolder(t *testing.T) {
	e, _ := alarmEnv(t)
	box := e.mkdir(e.root, "Box")
	inside := e.mkdir(box, "Inside")
	var n drive.Node
	e.through("link", func() { n = e.upload(inside, "person.jpg", drive.PhotoTaken("2024:11:07 10:00:00"), "fail") })
	e.readPhotos()
	if err := e.d.SaveFaces(e.ctx, n, found(faceOf(7, 0.1, rand.New(rand.NewPCG(1, 2))))); err != nil {
		t.Fatal(err)
	}
	var person string
	if err := e.db.QueryRow(`SELECT person_id FROM faces WHERE node_id = ?`, n.ID).Scan(&person); err != nil {
		t.Fatal(err)
	}
	if err := e.d.NamePerson(e.ctx, e.user.ID, person, "Alice"); err != nil {
		t.Fatal(err)
	}
	seen := func(when string, want int) {
		t.Helper()
		if got, err := e.d.People(e.ctx, e.user.ID, false); err != nil || len(got) != want {
			t.Errorf("%s: %d people, %v; want %d", when, len(got), err, want)
		}
		if got, err := e.d.PersonPhotos(e.ctx, e.user.ID, person); err != nil || len(got) != want {
			t.Errorf("%s: %d photos of them, %v; want %d", when, len(got), err, want)
		}
		if got := e.arrivals(); (got != nil) != (want == 1) {
			t.Errorf("%s: what came through a link: %+v", when, got)
		}
	}
	seen("before", 1)
	e.trashAll([]drive.TrashItem{{ID: box.ID, Rev: box.Rev}})
	seen("in the trash", 0)
	if _, err := e.d.Restore(e.ctx, e.user.ID, box.ID); err != nil {
		t.Fatal(err)
	}
	seen("back", 1)
}
