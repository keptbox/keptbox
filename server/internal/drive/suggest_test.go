package drive_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// The folders suggested for Photos (2026-12-05, the owner: "the album backups should show; the other folders
// added to Files sometimes hold pictures that are a program's"): those whose photos say when they were
// taken, the topmost such, the fullest first; not one with a program's pictures in it or below it, not one
// left out of Photos, not someone else's, nothing for another kind.
func TestSuggestedFoldersForPhotos(t *testing.T) {
	e := setup(t)
	dated := func(parent drive.Node, names ...string) {
		for _, n := range names {
			e.upload(parent, n, drive.PhotoTaken("2024:11:07 10:00:00"), "")
		}
	}
	icons := func(parent drive.Node, names ...string) {
		for _, n := range names {
			e.upload(parent, n, "\x89PNG\r\n\x1a\n not a camera's", "")
		}
	}

	// A phone's backup: its camera folder is, the downloads beside it with a program's icons are not, so
	// neither is the folder holding both.
	phone := e.mkdir(e.root, "Phone")
	camera := e.mkdir(phone, "Camera")
	dated(camera, "a.jpg", "b.jpg", "c.jpg", "d.jpg", "e.jpg")
	dated(e.mkdir(camera, "2024"), "f.jpg", "g.jpg")
	icons(e.mkdir(phone, "Downloads"), "i1.png", "i2.png", "i3.png", "i4.png")
	// A program's pictures, deep down.
	icons(e.mkdir(e.mkdir(e.root, "Program"), "assets"), "p1.png", "p2.png", "p3.png", "p4.png", "p5.png")
	// Years in folders, with one stray picture on top: the folder of years, once.
	pictures := e.mkdir(e.root, "Pictures")
	dated(e.mkdir(pictures, "2023"), "h.jpg", "i.jpg", "j.jpg")
	dated(e.mkdir(pictures, "2024"), "k.jpg", "l.jpg", "m.jpg")
	icons(pictures, "cover.png")
	// Dates in names only, as WhatsApp's.
	icons(e.mkdir(e.root, "WhatsApp Images"), "IMG-20240101-WA0001.jpg", "IMG-20240102-WA0002.jpg", "IMG-20240103-WA0003.jpg")
	// Too few to suggest.
	dated(e.mkdir(e.root, "Small"), "n.jpg", "o.jpg")
	// Left out of Photos.
	old := e.mkdir(e.root, "Old")
	dated(old, "q.jpg", "r.jpg", "s.jpg")
	if _, err := e.d.SetTypeExclusions(e.ctx, e.user.ID, drive.CategoryMedia, []string{old.ID}); err != nil {
		t.Fatal(err)
	}
	// Someone else's.
	bob := addUser(t, e, "bob")
	bobRoot, _ := e.d.Root(e.ctx, bob.ID)
	bobs, _ := e.d.Mkdir(e.ctx, bob.ID, bobRoot.ID, "Bob's camera", false)
	for _, n := range []string{"x.jpg", "y.jpg", "z.jpg"} {
		e.uploadAs(bob, bobs, n, drive.PhotoTaken("2024:11:07 12:00:00"))
	}
	e.readPhotos()

	got, err := e.d.SuggestedFolders(e.ctx, e.user.ID, drive.CategoryMedia)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range got {
		names = append(names, s.Node.Name)
	}
	if want := []string{"Camera", "Pictures", "WhatsApp Images"}; !slices.Equal(names, want) {
		t.Fatalf("suggested %v, want %v", names, want)
	}
	if c := got[0]; c.Node.ID != camera.ID || c.Items != 7 || c.Dated != 7 || !slices.Equal(c.Path, []string{"Phone"}) || !slices.Equal(c.Above, []string{phone.ID}) {
		t.Fatalf("Camera: %+v", c)
	}
	if p := got[1]; p.Items != 7 || p.Dated != 6 || len(p.Path) != 0 || len(p.Above) != 0 {
		t.Fatalf("Pictures: %+v", p)
	}

	// Bob is suggested his own, not the user's.
	if b, err := e.d.SuggestedFolders(e.ctx, bob.ID, drive.CategoryMedia); err != nil || len(b) != 1 || b[0].Node.ID != bobs.ID {
		t.Fatalf("bob's: %+v %v", b, err)
	}
	// Another kind: nothing to go by.
	if d, err := e.d.SuggestedFolders(e.ctx, e.user.ID, drive.CategoryDocuments); err != nil || len(d) != 0 {
		t.Fatalf("documents: %+v %v", d, err)
	}
	if _, err := e.d.SuggestedFolders(e.ctx, e.user.ID, "nonsense"); !errors.Is(err, drive.ErrUnknownCategory) {
		t.Fatalf("unknown kind: %v", err)
	}

	// A program's pictures put into the camera folder: it is no longer mostly a camera's, so it is not
	// suggested (and its year below has too few to be on its own).
	icons(camera, "x1.png", "x2.png", "x3.png", "x4.png", "x5.png", "x6.png")
	e.readPhotos()
	got, _ = e.d.SuggestedFolders(e.ctx, e.user.ID, drive.CategoryMedia)
	for _, s := range got {
		if s.Node.ID == camera.ID {
			t.Fatalf("camera folder with a program's pictures still suggested: %+v", s)
		}
	}
}
