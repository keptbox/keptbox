package drive_test

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// Each person says whether faces are looked for and text is read in their own photos (ADR 0082). Off, none of theirs is
// waiting, what was found is gone, and nobody else's is touched.
func TestOnesOwnPhotosAreReadOnlyWhileOneWantsIt(t *testing.T) {
	e, yes, no := setup(t), true, false
	bob := addUser(t, e, "bob")
	bobRoot, err := e.d.Root(e.ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	mine := e.shot("mine.jpg", "2026:05:01 10:00:00", 1, 700)
	theirs := e.uploadAs(bob, bobRoot, "theirs.jpg", drive.PhotoTaken("2026:06:01 10:00:00"))
	e.upload(e.root, "notes.txt", "swordfish in a document", "")
	e.readPhotos()
	if err := e.d.MarkPrepared(e.ctx, theirs, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.IndexPending(e.ctx); err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(1, 2))
	for i, n := range []drive.Node{mine, theirs} {
		e.saw(n, "swordfish")
		if err := e.d.SaveFaces(e.ctx, n, found(faceOf(uint64(7+i), 0.2, r))); err != nil {
			t.Fatal(err)
		}
	}
	rows := func(table, owner string) (many int) {
		t.Helper()
		if err := e.db.QueryRowContext(e.ctx, `SELECT count(*) FROM `+table+` WHERE owner_id = ?`, owner).Scan(&many); err != nil {
			t.Fatal(err)
		}
		return many
	}
	wants := func(user string, people, texts bool) {
		t.Helper()
		if p, x, err := e.d.PhotoReading(e.ctx, user); err != nil || p != people || x != texts {
			t.Fatalf("people %v, texts %v, %v", p, x, err)
		}
	}
	wants(e.user.ID, true, true)

	// The text: gone from the search and the photo, the document's stays, and so do the faces.
	if err := e.d.SetPhotoReading(e.ctx, e.user.ID, nil, &no); err != nil {
		t.Fatal(err)
	}
	wants(e.user.ID, true, false)
	wants(bob.ID, true, true)
	if got := e.foundInside(e.user.ID, "swordfish"); !slices.Equal(got, []string{"notes.txt"}) {
		t.Fatalf("found: %v", got)
	}
	if got := e.foundInside(bob.ID, "swordfish"); !slices.Equal(got, []string{"theirs.jpg"}) {
		t.Fatalf("bob finds: %v", got)
	}
	if e.textIn(mine) != "" || rows("faces", e.user.ID) != 1 {
		t.Fatal("the text stayed, or the faces went")
	}
	if got := e.toRead(); len(got) != 0 {
		t.Fatalf("waiting: %v", got)
	}
	if done, total, err := e.d.PhotosRead(e.ctx); err != nil || done != 1 || total != 1 {
		t.Fatal(done, total, err)
	}
	// One that was being read when it was turned off is not kept.
	e.saw(mine, "swordfish")
	if e.textIn(mine) != "" {
		t.Fatal("read after it was turned off")
	}

	// The faces and the people they made.
	if err := e.d.SetPhotoReading(e.ctx, e.user.ID, &no, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.d.SaveFaces(e.ctx, mine, found(faceOf(7, 0.2, r))); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"faces", "people"} {
		if rows(table, e.user.ID) != 0 || rows(table, bob.ID) != 1 {
			t.Errorf("%s: %d mine, %d bob's", table, rows(table, e.user.ID), rows(table, bob.ID))
		}
	}
	if todo, err := e.d.PhotosToScan(e.ctx, 100); err != nil || len(todo) != 0 {
		t.Fatal(todo, err)
	}
	if done, total, err := e.d.FacesScannedAll(e.ctx); err != nil || done != 1 || total != 1 {
		t.Fatal(done, total, err)
	}

	// On again: both are read again, theirs are not.
	if err := e.d.SetPhotoReading(e.ctx, e.user.ID, &yes, &yes); err != nil {
		t.Fatal(err)
	}
	if got := e.toRead(); !slices.Equal(got, []string{"mine.jpg"}) {
		t.Fatalf("on again, to read: %v", got)
	}
	if todo, err := e.d.PhotosToScan(e.ctx, 100); err != nil || len(todo) != 1 || todo[0].ID != mine.ID {
		t.Fatal(todo, err)
	}
	// Said again, nothing is thrown away.
	if err := e.d.SetPhotoReading(e.ctx, bob.ID, &yes, &yes); err != nil || rows("faces", bob.ID) != 1 {
		t.Fatal(err)
	}
}
