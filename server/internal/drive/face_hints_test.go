package drive_test

import (
	"errors"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// Names brought with photos from Immich (ADR 0057): a face takes the name given in its place, when the photo
// is read or at once; one person of Immich is one person here; a name given here stays.

func at(x, y, w, h float64) *[4]float64 { return &[4]float64{x, y, w, h} }

// Two faces apart: one on the left, one on the right.
func faceAt(left bool, emb []float32) drive.FoundFace {
	box := [4]float64{0.6, 0.1, 0.2, 0.3}
	if left {
		box = [4]float64{0.1, 0.1, 0.2, 0.3}
	}
	return drive.FoundFace{Box: box, Score: 0.9, Embedding: emb}
}

func peopleNamed(t *testing.T, e *env) map[string]int {
	t.Helper()
	people, err := e.d.People(e.ctx, e.user.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, p := range people {
		out[p.Name] += p.Faces
	}
	return out
}

func TestNamesBroughtInGoToTheFacesInTheirPlace(t *testing.T) {
	e := setup(t)
	r := rand.New(rand.NewPCG(3, 4))
	alice, bob, carol, dave := uint64(7), uint64(99), uint64(1234), uint64(555)
	photo := func(name string) drive.Node {
		return e.upload(e.root, name, drive.PhotoTaken("2024:11:01 10:00:00"), "")
	}

	// Before the photo is read: the names wait, and go to the faces when it is, each to the one in its
	// place (the boxes drawn a little differently, as two programs do). Named, they show with one photo.
	both := photo("both.jpg")
	if err := e.d.HintFaces(e.ctx, e.user.ID, both.ID, []drive.FaceHint{
		{Name: "Bob", Box: at(0.62, 0.05, 0.15, 0.35)},
		{Name: " Alice ", Box: at(0.08, 0.12, 0.25, 0.25)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.d.SaveFaces(e.ctx, both, []drive.FoundFace{faceAt(true, faceOf(alice, 0.25, r)), faceAt(false, faceOf(bob, 0.25, r))}); err != nil {
		t.Fatal(err)
	}
	if got := peopleNamed(t, e); got["Alice"] != 1 || got["Bob"] != 1 || len(got) != 2 {
		t.Fatalf("named when read: %v", got)
	}

	// Immich says it is Alice where the faces here took someone new (another light, another age): the face is
	// Alice's, and nobody new is left.
	other := photo("other.jpg")
	if err := e.d.HintFaces(e.ctx, e.user.ID, other.ID, []drive.FaceHint{{Name: "Alice", Box: at(0.1, 0.1, 0.2, 0.3)}}); err != nil {
		t.Fatal(err)
	}
	if err := e.d.SaveFaces(e.ctx, other, []drive.FoundFace{faceAt(true, faceOf(carol, 0.25, r))}); err != nil {
		t.Fatal(err)
	}
	if got := peopleNamed(t, e); got["Alice"] != 2 || len(got) != 2 {
		t.Fatalf("one person of Immich is one here: %v", got)
	}

	// Read before the names came: they are given at once.
	read := photo("read.jpg")
	if err := e.d.SaveFaces(e.ctx, read, []drive.FoundFace{faceAt(false, faceOf(dave, 0.25, r))}); err != nil {
		t.Fatal(err)
	}
	if err := e.d.HintFaces(e.ctx, e.user.ID, read.ID, []drive.FaceHint{{Name: "Dave", Box: at(0.55, 0.15, 0.25, 0.25)}}); err != nil {
		t.Fatal(err)
	}
	if got := peopleNamed(t, e); got["Dave"] != 1 {
		t.Fatalf("named at once: %v", got)
	}

	// A name given here stays, whatever Immich says.
	people, _ := e.d.People(e.ctx, e.user.ID, true)
	i := slices.IndexFunc(people, func(p drive.Person) bool { return p.Name == "Dave" })
	if err := e.d.NamePerson(e.ctx, e.user.ID, people[i].ID, "David"); err != nil {
		t.Fatal(err)
	}
	again := photo("again.jpg")
	if err := e.d.HintFaces(e.ctx, e.user.ID, again.ID, []drive.FaceHint{{Name: "Dave", Box: at(0.6, 0.1, 0.2, 0.3)}}); err != nil {
		t.Fatal(err)
	}
	if err := e.d.SaveFaces(e.ctx, again, []drive.FoundFace{faceAt(false, faceOf(dave, 0.25, r))}); err != nil {
		t.Fatal(err)
	}
	if got := peopleNamed(t, e); got["David"] != 2 || got["Dave"] != 0 {
		t.Fatalf("our own name stays: %v", got)
	}

	// Out of place, nobody takes it; without a place, only the one face of a photo with one name.
	away := photo("away.jpg")
	if err := e.d.HintFaces(e.ctx, e.user.ID, away.ID, []drive.FaceHint{{Name: "Eve", Box: at(0.1, 0.6, 0.2, 0.3)}}); err != nil {
		t.Fatal(err)
	}
	if err := e.d.SaveFaces(e.ctx, away, []drive.FoundFace{faceAt(true, faceOf(9001, 0.25, r))}); err != nil {
		t.Fatal(err)
	}
	two := photo("two.jpg")
	if err := e.d.HintFaces(e.ctx, e.user.ID, two.ID, []drive.FaceHint{{Name: "Frank"}}); err != nil {
		t.Fatal(err)
	}
	if err := e.d.SaveFaces(e.ctx, two, []drive.FoundFace{faceAt(true, faceOf(9002, 0.25, r)), faceAt(false, faceOf(9003, 0.25, r))}); err != nil {
		t.Fatal(err)
	}
	one := photo("one.jpg")
	if err := e.d.HintFaces(e.ctx, e.user.ID, one.ID, []drive.FaceHint{{Name: "Grace"}}); err != nil {
		t.Fatal(err)
	}
	if err := e.d.SaveFaces(e.ctx, one, []drive.FoundFace{faceAt(true, faceOf(9004, 0.25, r))}); err != nil {
		t.Fatal(err)
	}
	if got := peopleNamed(t, e); got["Eve"] != 0 || got["Frank"] != 0 || got["Grace"] != 1 {
		t.Fatalf("places: %v", got)
	}
}

// Only the owner's own photo takes names, and only names as one could give them here.
func TestNamesBroughtInAreTheOwnersAndLikeOurs(t *testing.T) {
	e := setup(t)
	r := rand.New(rand.NewPCG(5, 6))
	n := e.upload(e.root, "p.jpg", drive.PhotoTaken("2024:11:01 10:00:00"), "")
	mallory := addUser(t, e, "mallory")
	if err := e.d.HintFaces(e.ctx, mallory.ID, n.ID, []drive.FaceHint{{Name: "Mallory"}}); !errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("another's photo: %v", err)
	}
	folder := e.mkdir(e.root, "F")
	if err := e.d.HintFaces(e.ctx, e.user.ID, folder.ID, []drive.FaceHint{{Name: "X"}}); !errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("a folder: %v", err)
	}
	long := string(make([]rune, 101))
	if err := e.d.HintFaces(e.ctx, e.user.ID, n.ID, []drive.FaceHint{
		{Name: "two\nlines", Box: at(0.1, 0.1, 0.2, 0.3)},
		{Name: long, Box: at(0.1, 0.1, 0.2, 0.3)},
		{Name: "   ", Box: at(0.1, 0.1, 0.2, 0.3)},
		{Name: "Outside", Box: at(0.9, 0.9, 0.5, 0.5)}, // not a place in the picture: taken as none
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.d.SaveFaces(e.ctx, n, []drive.FoundFace{faceAt(true, faceOf(42, 0.25, r))}); err != nil {
		t.Fatal(err)
	}
	if got := peopleNamed(t, e); len(got) != 1 || got["Outside"] != 1 {
		t.Fatalf("only the one fit to be a name, placed nowhere, for the only face: %v", got)
	}
	// The names went with the photo's own data: a new set takes the place of the old.
	if err := e.d.HintFaces(e.ctx, e.user.ID, n.ID, nil); err != nil {
		t.Fatal(err)
	}
}
