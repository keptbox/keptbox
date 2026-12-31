package drive_test

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// Faces grouped into people (K1711, ADR 0039), with made-up numbers in place of the model's: two people,
// each a direction, each photo of them that direction and a little noise.

func faceOf(seed uint64, noise float64, r *rand.Rand) []float32 {
	base := rand.New(rand.NewPCG(seed, seed))
	v := make([]float32, drive.FaceSize)
	for i := range v {
		v[i] = float32(base.NormFloat64() + noise*r.NormFloat64())
	}
	return v
}

func found(emb ...[]float32) []drive.FoundFace {
	out := []drive.FoundFace{}
	for i, e := range emb {
		out = append(out, drive.FoundFace{Box: [4]float64{0.1 * float64(i), 0.1, 0.2, 0.3}, Score: 0.9, Embedding: e})
	}
	return out
}

func TestFacesAreGroupedIntoPeople(t *testing.T) {
	e := setup(t)
	r := rand.New(rand.NewPCG(1, 2))
	photos := []drive.Node{}
	for i, name := range []string{"a1.jpg", "a2.jpg", "a3.jpg", "b1.jpg", "trip.jpg"} {
		photos = append(photos, e.upload(e.root, name, drive.PhotoTaken("2024:11:0"+string(rune('1'+i))+" 10:00:00"), ""))
	}
	clip := e.upload(e.root, "clip.mp4", drive.VideoOf(2000), "")
	e.readPhotos()

	todo, err := e.d.PhotosToScan(e.ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(todo) != 5 {
		t.Fatalf("to scan: %d", len(todo))
	}
	for _, n := range todo {
		if n.ID == clip.ID {
			t.Fatal("a video is not read for faces")
		}
	}

	alice, bob := uint64(7), uint64(99)
	for _, n := range photos[:3] {
		if err := e.d.SaveFaces(e.ctx, n, found(faceOf(alice, 0.25, r))); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.d.SaveFaces(e.ctx, photos[3], found(faceOf(bob, 0.25, r))); err != nil {
		t.Fatal(err)
	}
	// Both in one photo.
	if err := e.d.SaveFaces(e.ctx, photos[4], found(faceOf(alice, 0.25, r), faceOf(bob, 0.25, r))); err != nil {
		t.Fatal(err)
	}
	if todo, _ := e.d.PhotosToScan(e.ctx, 100); len(todo) != 0 {
		t.Fatalf("read again: %d", len(todo))
	}
	if done, total, _ := e.d.FacesScanned(e.ctx, e.user.ID); done != 5 || total != 5 {
		t.Fatalf("scanned %d of %d", done, total)
	}

	people, err := e.d.People(e.ctx, e.user.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(people) != 1 || people[0].Faces != 4 || people[0].Photos != 4 {
		t.Fatalf("one person shown, in four photos: %+v", people)
	}
	a := people[0].ID
	got, err := e.d.PersonPhotos(e.ctx, e.user.ID, a)
	if err != nil || len(got) != 4 {
		t.Fatalf("their photos: %d %v", len(got), err)
	}
	for _, n := range got {
		if n.ID == photos[3].ID {
			t.Fatal("bob's photo is not alice's")
		}
	}

	// Bob gets to three faces, and shows; named; merged into alice by mistake and nothing is lost.
	for range 2 {
		n := e.upload(e.root, "b-more.jpg", drive.PhotoTaken("2024:10:01 10:00:00"), "")
		if err := e.d.SaveFaces(e.ctx, n, found(faceOf(bob, 0.25, r))); err != nil {
			t.Fatal(err)
		}
	}
	people, _ = e.d.People(e.ctx, e.user.ID, false)
	if len(people) != 2 {
		t.Fatalf("bob shows now: %+v", people)
	}
	b := people[1].ID
	if people[0].ID != a {
		b = people[0].ID
	}
	if err := e.d.NamePerson(e.ctx, e.user.ID, b, "Bob"); err != nil {
		t.Fatal(err)
	}
	people, _ = e.d.People(e.ctx, e.user.ID, false)
	if people[0].Name != "Bob" {
		t.Fatalf("named first: %+v", people)
	}
	if err := e.d.NamePerson(e.ctx, e.user.ID, b, "two\nlines"); !errors.Is(err, drive.ErrPersonName) {
		t.Fatalf("a name of two lines: %v", err)
	}

	// Someone else's person is not there.
	other := addUser(t, e, "mallory")
	if err := e.d.NamePerson(e.ctx, other.ID, b, "x"); !errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("another's: %v", err)
	}
	if _, err := e.d.PersonPhotos(e.ctx, other.ID, b); !errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("another's photos: %v", err)
	}
	if list, _ := e.d.People(e.ctx, other.ID, false); len(list) != 0 {
		t.Fatalf("another sees: %+v", list)
	}

	// A photo wrongly in Bob comes out of him, and stays out.
	if err := e.d.RemovePhotoFromPerson(e.ctx, e.user.ID, b, photos[3].ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.d.PersonPhotos(e.ctx, e.user.ID, b); len(got) != 3 {
		t.Fatalf("bob after one out: %d", len(got))
	}

	// Into themself: nothing to do.
	if err := e.d.MergePeople(e.ctx, e.user.ID, a, a); err != nil {
		t.Fatal(err)
	}

	// Merged: one person, the name kept.
	if err := e.d.MergePeople(e.ctx, e.user.ID, a, b); err != nil {
		t.Fatal(err)
	}
	people, _ = e.d.People(e.ctx, e.user.ID, false)
	if len(people) != 1 || people[0].Name != "Bob" || people[0].Faces != 7 {
		t.Fatalf("merged: %+v", people)
	}

	// Hidden: off the list, back when asked.
	if err := e.d.HidePerson(e.ctx, e.user.ID, b, true); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.d.People(e.ctx, e.user.ID, false); len(list) != 0 {
		t.Fatalf("hidden still listed: %+v", list)
	}
	if list, _ := e.d.People(e.ctx, e.user.ID, true); len(list) != 1 {
		t.Fatalf("hidden, asked for: %+v", list)
	}
}

func TestANewRevisionIsReadAgainAndReplacesItsFaces(t *testing.T) {
	e := setup(t)
	r := rand.New(rand.NewPCG(3, 4))
	n := e.upload(e.root, "p.jpg", drive.PhotoTaken("2024:11:07 10:00:00"), "")
	e.readPhotos()
	for range 3 {
		if err := e.d.SaveFaces(e.ctx, n, found(faceOf(5, 0.2, r))); err != nil {
			t.Fatal(err)
		}
	}
	// Saved three times over the same photo: one face, not three.
	var count int
	if err := e.db.QueryRowContext(e.ctx, `SELECT count(*) FROM faces WHERE node_id = ?`, n.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("faces: %d %v", count, err)
	}
	if err := e.db.QueryRowContext(e.ctx, `SELECT faces FROM people`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("the person counts it once: %d %v", count, err)
	}
	newer := e.upload(e.root, "p.jpg", drive.PhotoTaken("2024:11:08 10:00:00"), "replace")
	e.readPhotos()
	todo, _ := e.d.PhotosToScan(e.ctx, 10)
	if len(todo) != 1 || todo[0].ID != newer.ID || todo[0].Rev == n.Rev {
		t.Fatalf("the new revision: %+v", todo)
	}
	if err := e.d.SaveFaces(e.ctx, todo[0], nil); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QueryRowContext(e.ctx, `SELECT count(*) FROM people`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("no face now, no person: %d %v", count, err)
	}
	if err := e.d.SaveFaces(e.ctx, n, []drive.FoundFace{{Embedding: []float32{1, 2}}}); !errors.Is(err, drive.ErrBadFace) {
		t.Fatalf("numbers of the wrong length: %v", err)
	}
}

// Other models than before: the photos read without a face are read again, those with faces stay, names
// and all (K1715: a model that could not run took every photo for one without faces).
func TestOtherModelsReadThePhotosWithoutFacesAgain(t *testing.T) {
	e := setup(t)
	r := rand.New(rand.NewPCG(3, 4))
	with := e.upload(e.root, "with.jpg", drive.PhotoTaken("2024:11:01 10:00:00"), "")
	without := e.upload(e.root, "without.jpg", drive.PhotoTaken("2024:11:02 10:00:00"), "")
	e.readPhotos()
	if again, err := e.d.FacesEngine(e.ctx, "a b"); err != nil || again != 0 {
		t.Fatalf("first: %d %v", again, err)
	}
	if err := e.d.SaveFaces(e.ctx, with, found(faceOf(5, 0.1, r))); err != nil {
		t.Fatal(err)
	}
	if err := e.d.SaveFaces(e.ctx, without, nil); err != nil {
		t.Fatal(err)
	}
	if todo, _ := e.d.PhotosToScan(e.ctx, 10); len(todo) != 0 {
		t.Fatalf("both read: %d left", len(todo))
	}
	if again, err := e.d.FacesEngine(e.ctx, "a b"); err != nil || again != 0 {
		t.Fatalf("the same models: %d %v", again, err)
	}
	again, err := e.d.FacesEngine(e.ctx, "c b")
	if err != nil || again != 1 {
		t.Fatalf("other models: %d %v", again, err)
	}
	todo, _ := e.d.PhotosToScan(e.ctx, 10)
	if len(todo) != 1 || todo[0].ID != without.ID {
		t.Fatalf("to read again: %v", todo)
	}
	if again, _ := e.d.FacesEngine(e.ctx, "c b"); again != 0 {
		t.Fatal("asked once only")
	}
}

// With the older detector (OpenCV before 4.8) a face must be closer to join someone (K1715): at 0.44 it
// joins with the newer one and starts a person of its own with the older.
func TestTheOlderDetectorJoinsLess(t *testing.T) {
	for _, c := range []struct {
		engine string
		people int
	}{
		{"face_detection_yunet_2023mar.onnx face_recognition_sface_2021dec.onnx", 1},
		{"face_detection_yunet_2022mar.onnx face_recognition_sface_2021dec.onnx", 2},
	} {
		e := setup(t)
		first := e.upload(e.root, "first.jpg", drive.PhotoTaken("2024:11:01 10:00:00"), "")
		second := e.upload(e.root, "second.jpg", drive.PhotoTaken("2024:11:02 10:00:00"), "")
		e.readPhotos()
		if _, err := e.d.FacesEngine(e.ctx, c.engine); err != nil {
			t.Fatal(err)
		}
		a, b := make([]float32, drive.FaceSize), make([]float32, drive.FaceSize)
		a[0] = 1
		b[0], b[1] = 0.44, float32(math.Sqrt(1-0.44*0.44)) // cosine 0.44 with a
		if err := e.d.SaveFaces(e.ctx, first, found(a)); err != nil {
			t.Fatal(err)
		}
		if err := e.d.SaveFaces(e.ctx, second, found(b)); err != nil {
			t.Fatal(err)
		}
		var people int
		e.db.QueryRow(`SELECT count(DISTINCT person_id) FROM faces`).Scan(&people)
		if people != c.people {
			t.Errorf("%s: %d people, want %d", c.engine, people, c.people)
		}
	}
}

// Another recognizer (ArcFace, K1716): every photo is read again, its numbers are another size, and the
// name given goes to the new person found in the same place; the old person goes.
func TestASwitchOfModelReadsAllAgainAndKeepsTheNames(t *testing.T) {
	e := setup(t)
	r := rand.New(rand.NewPCG(5, 6))
	var photos []drive.Node
	for i := range 3 {
		photos = append(photos, e.upload(e.root, "p"+string(rune('1'+i))+".jpg", drive.PhotoTaken("2024:11:0"+string(rune('1'+i))+" 10:00:00"), ""))
	}
	e.readPhotos()
	light := "face_detection_yunet_2023mar.onnx face_recognition_sface_2021dec.onnx"
	arcface := "face_detection_yunet_2023mar.onnx arcface_w600k_r50.onnx"
	if _, err := e.d.FacesEngine(e.ctx, light); err != nil {
		t.Fatal(err)
	}
	for _, n := range photos {
		if err := e.d.SaveFaces(e.ctx, n, found(faceOf(11, 0.1, r))); err != nil {
			t.Fatal(err)
		}
	}
	people, err := e.d.People(e.ctx, e.user.ID, false)
	if err != nil || len(people) != 1 {
		t.Fatalf("people: %v %v", people, err)
	}
	if err := e.d.NamePerson(e.ctx, e.user.ID, people[0].ID, "Esra"); err != nil {
		t.Fatal(err)
	}

	again, err := e.d.FacesEngine(e.ctx, arcface)
	if err != nil || again != 3 {
		t.Fatalf("read again: %d %v", again, err)
	}
	// The old size is refused now.
	if err := e.d.SaveFaces(e.ctx, photos[0], found(faceOf(11, 0.1, r))); !errors.Is(err, drive.ErrBadFace) {
		t.Fatalf("128 numbers with ArcFace: %v", err)
	}
	wide := func(seed uint64) []float32 {
		v := make([]float32, drive.FaceSizeArcFace)
		base := rand.New(rand.NewPCG(seed, seed))
		for i := range v {
			v[i] = float32(base.NormFloat64() + 0.1*r.NormFloat64())
		}
		return v
	}
	for _, n := range photos {
		if err := e.d.SaveFaces(e.ctx, n, found(wide(11))); err != nil {
			t.Fatal(err)
		}
	}
	people, err = e.d.People(e.ctx, e.user.ID, false)
	if err != nil || len(people) != 1 || people[0].Name != "Esra" || people[0].Faces != 3 {
		t.Fatalf("after the switch: %+v %v", people, err)
	}
	var all int
	e.db.QueryRow(`SELECT count(*) FROM people`).Scan(&all)
	if all != 1 {
		t.Fatalf("%d people kept: the old one stays", all)
	}
}

func TestTheFaceModelIsOneOfTwo(t *testing.T) {
	e := setup(t)
	if m, err := e.d.FacesModel(e.ctx); err != nil || m != "light" {
		t.Fatalf("default: %q %v", m, err)
	}
	if err := e.d.SetFacesModel(e.ctx, "arcface"); err != nil {
		t.Fatal(err)
	}
	if m, _ := e.d.FacesModel(e.ctx); m != "arcface" {
		t.Fatalf("chosen: %q", m)
	}
	// Or off: none looked for (the owner, 2026-12-09).
	if err := e.d.SetFacesModel(e.ctx, "off"); err != nil {
		t.Fatal(err)
	}
	if m, _ := e.d.FacesModel(e.ctx); m != "off" {
		t.Fatalf("off: %q", m)
	}
	if err := e.d.SetFacesModel(e.ctx, "arcface"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "ArcFace", "big", "Off", "none", "light; DROP TABLE people"} {
		if err := e.d.SetFacesModel(e.ctx, bad); !errors.Is(err, drive.ErrFacesModel) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if m, _ := e.d.FacesModel(e.ctx); m != "arcface" {
		t.Fatalf("a refused one changed it: %q", m)
	}
	// What an earlier build stored for the larger model, under another word, is the larger one (K1723).
	e.db.Exec(`UPDATE server_settings SET value = 'an-older-word' WHERE key = 'faces_model'`)
	if m, _ := e.d.FacesModel(e.ctx); m != "arcface" {
		t.Fatalf("an older word: %q", m)
	}
}

// A person deleted goes with their faces, which are not grouped again; with photos, those go to the
// trash, where they can be brought back from (K1727). Someone else's person is not theirs to delete.
func TestAPersonIsDeletedAloneOrWithTheirPhotos(t *testing.T) {
	for _, withPhotos := range []bool{false, true} {
		e := setup(t)
		r := rand.New(rand.NewPCG(9, 10))
		var photos []drive.Node
		for i := range 3 {
			photos = append(photos, e.upload(e.root, fmt.Sprintf("p%d.jpg", i), drive.PhotoTaken(fmt.Sprintf("2024:11:0%d 10:00:00", i+1)), ""))
		}
		e.readPhotos()
		for _, n := range photos {
			if err := e.d.SaveFaces(e.ctx, n, found(faceOf(21, 0.1, r))); err != nil {
				t.Fatal(err)
			}
		}
		people, _ := e.d.People(e.ctx, e.user.ID, false)
		if len(people) != 1 {
			t.Fatalf("people: %v", people)
		}
		if _, err := e.d.DeletePerson(e.ctx, "someone else", people[0].ID, withPhotos); err == nil {
			t.Fatal("deleted by someone else")
		}
		trashed, err := e.d.DeletePerson(e.ctx, e.user.ID, people[0].ID, withPhotos)
		if err != nil {
			t.Fatal(err)
		}
		left, _ := e.d.People(e.ctx, e.user.ID, true)
		var faces int
		e.db.QueryRow(`SELECT count(*) FROM faces`).Scan(&faces)
		if len(left) != 0 || faces != 0 {
			t.Fatalf("with photos %v: %d people, %d faces left", withPhotos, len(left), faces)
		}
		if todo, _ := e.d.PhotosToScan(e.ctx, 10); len(todo) != 0 {
			t.Fatalf("read again: %d", len(todo))
		}
		inTrash, _ := e.d.ListTrash(e.ctx, e.user.ID)
		if withPhotos && (trashed != 3 || len(inTrash) != 3) || !withPhotos && (trashed != 0 || len(inTrash) != 0) {
			t.Fatalf("with photos %v: %d trashed, %d in the trash", withPhotos, trashed, len(inTrash))
		}
	}
}

// A folder left out of Photos is left out of albums and people too (K1726): one's own photos in it are
// not in an album as one sees it, nor among a person's; someone else's view of the album is theirs.
func TestFoldersLeftOutOfPhotosStayOutOfAlbumsAndPeople(t *testing.T) {
	e := setup(t)
	r := rand.New(rand.NewPCG(31, 32))
	hidden := e.mkdir(e.root, "Screenshots")
	var shown, away []drive.Node
	for i := range 3 {
		shown = append(shown, e.upload(e.root, fmt.Sprintf("shown%d.jpg", i), drive.PhotoTaken(fmt.Sprintf("2024:11:0%d 10:00:00", i+1)), ""))
		away = append(away, e.upload(hidden, fmt.Sprintf("away%d.jpg", i), drive.PhotoTaken(fmt.Sprintf("2024:12:0%d 10:00:00", i+1)), ""))
	}
	e.readPhotos()
	for _, n := range append(append([]drive.Node{}, shown...), away...) {
		if err := e.d.SaveFaces(e.ctx, n, found(faceOf(41, 0.1, r))); err != nil {
			t.Fatal(err)
		}
	}
	// A second person seen only in the folder left out.
	if err := e.d.SaveFaces(e.ctx, away[0], found(faceOf(41, 0.1, r), faceOf(77, 0.1, r))); err != nil {
		t.Fatal(err)
	}
	for _, n := range away[1:] {
		e.d.SaveFaces(e.ctx, n, found(faceOf(41, 0.1, r), faceOf(77, 0.1, r)))
	}
	album, err := e.d.CreateAlbum(e.ctx, e.user.ID, "Trip", []string{shown[0].ID, away[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	bob := addUser(t, e, "bob")
	if err := e.d.ShareAlbum(e.ctx, e.user.ID, album.ID, bob.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.SetTypeExclusions(e.ctx, e.user.ID, drive.CategoryMedia, []string{hidden.ID}); err != nil {
		t.Fatal(err)
	}

	mine, err := e.d.AlbumItems(e.ctx, e.user.ID, album.ID)
	if err != nil || len(mine) != 1 || mine[0].ID != shown[0].ID {
		t.Fatalf("the album, as its owner sees it: %v %v", mine, err)
	}
	if info, _ := e.d.AlbumInfo(e.ctx, e.user.ID, album.ID); info.Count != 1 {
		t.Fatalf("its count: %d", info.Count)
	}
	theirs, err := e.d.AlbumItems(e.ctx, bob.ID, album.ID)
	if err != nil || len(theirs) != 2 {
		t.Fatalf("as a member sees it: %v %v", theirs, err)
	}
	people, _ := e.d.People(e.ctx, e.user.ID, false)
	if len(people) != 1 || people[0].Photos != 3 {
		t.Fatalf("people: %+v (the one only in the folder left out goes, the other counts the photos shown)", people)
	}
	photos, _ := e.d.PersonPhotos(e.ctx, e.user.ID, people[0].ID)
	for _, n := range photos {
		if n.ParentID != nil && *n.ParentID == hidden.ID {
			t.Fatalf("a photo from the folder left out: %s", n.Name)
		}
	}
	if len(photos) != 3 {
		t.Fatalf("photos: %d", len(photos))
	}
}

// K1747: in a group photo two faces went to one person, and the other showed with their name. One person
// is at most once in a photo: the surer face keeps them, the other goes elsewhere, and a name is not
// copied to it.
func TestAPersonIsOnceInAPhoto(t *testing.T) {
	e := setup(t)
	r := rand.New(rand.NewPCG(7, 8))
	var photos []drive.Node
	for i := range 4 {
		photos = append(photos, e.upload(e.root, fmt.Sprintf("g%d.jpg", i), drive.PhotoTaken(fmt.Sprintf("2024:11:0%d 10:00:00", i+1)), ""))
	}
	e.readPhotos()
	for _, n := range photos[:3] {
		if err := e.d.SaveFaces(e.ctx, n, found(faceOf(21, 0.1, r))); err != nil {
			t.Fatal(err)
		}
	}
	people, err := e.d.People(e.ctx, e.user.ID, false)
	if err != nil || len(people) != 1 {
		t.Fatalf("people: %v %v", people, err)
	}
	if err := e.d.NamePerson(e.ctx, e.user.ID, people[0].ID, "Esra"); err != nil {
		t.Fatal(err)
	}
	// Two faces, both near enough to Esra: the second is someone else.
	if err := e.d.SaveFaces(e.ctx, photos[3], found(faceOf(21, 0.1, r), faceOf(21, 0.35, r))); err != nil {
		t.Fatal(err)
	}
	var twice int
	e.db.QueryRow(`SELECT count(*) FROM (SELECT node_id, person_id FROM faces GROUP BY node_id, person_id HAVING count(*) > 1) x`).Scan(&twice)
	if twice != 0 {
		t.Fatal("one person twice in a photo")
	}
	var esras int
	e.db.QueryRow(`SELECT count(*) FROM people WHERE name = 'Esra'`).Scan(&esras)
	if esras != 1 {
		t.Fatalf("%d people named Esra", esras)
	}
	var inLast int
	e.db.QueryRow(`SELECT count(DISTINCT person_id) FROM faces WHERE node_id = ?`, photos[3].ID).Scan(&inLast)
	if inLast != 2 {
		t.Fatalf("%d people in the group photo", inLast)
	}
	// As an older server left it, both faces Esra's; read again, the name stays with one of them only.
	e.db.Exec(`UPDATE faces SET person_id = (SELECT id FROM people WHERE name = 'Esra') WHERE node_id = ?`, photos[3].ID)
	if err := e.d.SaveFaces(e.ctx, photos[3], found(faceOf(21, 0.1, r), faceOf(21, 0.35, r))); err != nil {
		t.Fatal(err)
	}
	e.db.QueryRow(`SELECT count(*) FROM people WHERE name = 'Esra'`).Scan(&esras)
	if esras != 1 {
		t.Fatalf("%d people named Esra after reading it again", esras)
	}
}

// Photos from before, with one person twice, are read again once (K1747); the next start reads nothing.
func TestPhotosWithAPersonTwiceAreReadAgainOnce(t *testing.T) {
	e := setup(t)
	r := rand.New(rand.NewPCG(9, 10))
	n := e.upload(e.root, "twice.jpg", drive.PhotoTaken("2024:11:01 10:00:00"), "")
	e.readPhotos()
	engine := "face_detection_yunet_2023mar.onnx face_recognition_sface_2021dec.onnx"
	if _, err := e.d.FacesEngine(e.ctx, engine); err != nil {
		t.Fatal(err)
	}
	if err := e.d.SaveFaces(e.ctx, n, found(faceOf(31, 0.1, r), faceOf(41, 0.1, r))); err != nil {
		t.Fatal(err)
	}
	// As an older server left it: both faces one person.
	e.db.Exec(`UPDATE faces SET person_id = (SELECT person_id FROM faces WHERE node_id = ? LIMIT 1) WHERE node_id = ?`, n.ID, n.ID)
	e.db.Exec(`DELETE FROM server_settings WHERE key = 'faces_grouping'`)
	again, err := e.d.FacesEngine(e.ctx, engine)
	if err != nil || again != 1 {
		t.Fatalf("read again: %d %v", again, err)
	}
	if again, _ := e.d.FacesEngine(e.ctx, engine); again != 0 {
		t.Fatalf("read again at every start: %d", again)
	}
}

// Someone hidden stays hidden when another model reads every photo again (K1747): only the name went along.
func TestASwitchOfModelKeepsTheHidden(t *testing.T) {
	e := setup(t)
	r := rand.New(rand.NewPCG(11, 12))
	var photos []drive.Node
	for i := range 3 {
		photos = append(photos, e.upload(e.root, fmt.Sprintf("h%d.jpg", i), drive.PhotoTaken(fmt.Sprintf("2024:11:0%d 10:00:00", i+1)), ""))
	}
	e.readPhotos()
	light := "face_detection_yunet_2023mar.onnx face_recognition_sface_2021dec.onnx"
	arcface := "face_detection_yunet_2023mar.onnx arcface_w600k_r50.onnx"
	if _, err := e.d.FacesEngine(e.ctx, light); err != nil {
		t.Fatal(err)
	}
	for _, n := range photos {
		if err := e.d.SaveFaces(e.ctx, n, found(faceOf(51, 0.1, r))); err != nil {
			t.Fatal(err)
		}
	}
	people, _ := e.d.People(e.ctx, e.user.ID, false)
	if len(people) != 1 {
		t.Fatalf("people: %v", people)
	}
	if err := e.d.HidePerson(e.ctx, e.user.ID, people[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.FacesEngine(e.ctx, arcface); err != nil {
		t.Fatal(err)
	}
	wide := make([]float32, drive.FaceSizeArcFace)
	base := rand.New(rand.NewPCG(51, 51))
	for i := range wide {
		wide[i] = float32(base.NormFloat64())
	}
	for _, n := range photos {
		if err := e.d.SaveFaces(e.ctx, n, found(wide)); err != nil {
			t.Fatal(err)
		}
	}
	if shown, _ := e.d.People(e.ctx, e.user.ID, false); len(shown) != 0 {
		t.Fatalf("shown after the switch: %+v", shown)
	}
	if all, _ := e.d.People(e.ctx, e.user.ID, true); len(all) != 1 || !all[0].Hidden {
		t.Fatalf("hidden after the switch: %+v", all)
	}
}
