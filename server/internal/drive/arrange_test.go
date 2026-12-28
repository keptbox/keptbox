package drive_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/drive"
	rules "github.com/keptbox/keptbox/server/internal/names"
)

func (e *env) at(parent drive.Node, name, content, when string) drive.Node {
	e.t.Helper()
	n := e.upload(parent, name, content, "")
	at, err := time.Parse("2006-01-02 15:04", when)
	if err != nil {
		e.t.Fatal(err)
	}
	if n, err = e.d.SetMtime(e.ctx, e.user.ID, n.ID, at); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// files are all of alice's files on the disk, with what is in them, and the empty folders ending in "/". What the database
// says is the same, or the test ends.
func (e *env) files() map[string]string {
	e.t.Helper()
	out := map[string]string{}
	top := e.disk()
	if err := filepath.WalkDir(top, func(p string, de fs.DirEntry, err error) error {
		if err != nil || p == top {
			return err
		}
		rel, _ := filepath.Rel(top, p)
		if de.IsDir() {
			if in, _ := os.ReadDir(p); len(in) == 0 {
				out[rel+"/"] = ""
			}
			return nil
		}
		b, err := os.ReadFile(p)
		out[rel] = string(b)
		return err
	}); err != nil {
		e.t.Fatal(err)
	}
	said := map[string]string{}
	var walk func(id, at string)
	walk = func(id, at string) {
		children, err := e.d.List(e.ctx, e.user.ID, id)
		if err != nil {
			e.t.Fatal(err)
		}
		if len(children) == 0 && at != "" {
			said[at+"/"] = ""
		}
		for _, n := range children {
			p := filepath.Join(at, n.Name)
			if n.IsDir() {
				walk(n.ID, p)
			} else {
				said[p] = out[p]
				if _, ok := out[p]; !ok {
					e.t.Fatalf("%s is in the database and not on the disk", p)
				}
			}
		}
	}
	walk(e.root.ID, "")
	for p := range out {
		if _, ok := said[p]; !ok {
			e.t.Fatalf("%s is on the disk and not in the database", p)
		}
	}
	return out
}

func (e *env) paths() string {
	var out []string
	for p := range e.files() {
		out = append(out, p)
	}
	slices.Sort(out)
	return strings.Join(out, "\n")
}

func (e *env) arrange(in drive.Arrangement) (went int) {
	e.t.Helper()
	plan, err := e.d.PlanArrange(e.ctx, e.user.ID, in)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, f := range plan.Folders {
		went += f.Files
	}
	nodes, refused, err := e.d.Arrange(e.ctx, e.user.ID, in)
	if err != nil || len(refused) > 0 || len(nodes) != went {
		e.t.Fatalf("%d of %d went, refused %v, %v", len(nodes), went, refused, err)
	}
	return went
}

func TestPhotosGoIntoFoldersByAlbumAndDate(t *testing.T) {
	e := setup(t)
	camera, whats, mine := e.mkdir(e.root, "Camera"), e.mkdir(e.root, "WhatsApp Images"), e.mkdir(e.root, "Wedding")
	photos := e.mkdir(e.root, "Photos")
	e.at(camera, "a.jpg", "a", "2026-12-25 10:00")
	e.at(camera, "b.HEIC", "b", "2026-11-02 10:00")
	e.at(camera, "B.mov", "the film of b", "2026-12-02 10:00") // goes with its photo
	e.at(camera, "b.HEIC.xmp", "about b", "2026-12-24 10:00")
	e.at(camera, "night.mp4", "night", "2025-12-31 23:30") // the first of January where the person is
	e.at(camera, "notes.txt", "notes", "2026-12-25 10:00")
	e.at(whats, "a.jpg", "another a", "2026-12-01 10:00")
	e.at(mine, "w.jpg", "w", "2026-12-01 10:00")
	hand := e.mkdir(camera, "Birthday")
	e.at(hand, "c.jpg", "c", "2026-12-25 10:00")
	from := []drive.ArrangeFrom{{ID: camera.ID, Album: "Camera", Into: photos.ID}, {ID: whats.ID, Album: "WhatsApp Images", Into: photos.ID}}
	albums := []string{"Camera", "WhatsApp Images"}

	plan, err := e.d.PlanArrange(e.ctx, e.user.ID, drive.Arrangement{From: from, Date: "yyyy/MM", Offset: 180})
	if err != nil || len(plan.Folders) != 2 || plan.Folders[0].Files != 5 || plan.Folders[1].Files != 1 || len(plan.Examples) != 2 ||
		plan.Examples[0] != (drive.ArrangeExample{From: "Camera/a.jpg", To: "2026/12/a.jpg"}) {
		t.Fatalf("%+v, %v", plan, err)
	}
	if got := e.arrange(drive.Arrangement{From: from, Date: "yyyy/MM", Offset: 180}); got != 6 {
		t.Fatalf("%d went", got)
	}
	want := `Camera/Birthday/c.jpg
Camera/notes.txt
Photos/2026/01/night.mp4
Photos/2026/11/B.mov
Photos/2026/11/b.HEIC
Photos/2026/11/b.HEIC.xmp
Photos/2026/12/a (2).jpg
Photos/2026/12/a.jpg
Wedding/w.jpg`
	if got := e.paths(); got != want { // the emptied album is in the trash; what else lies there keeps the other
		t.Fatalf("got\n%s", got)
	}
	trash, err := e.d.ListTrash(e.ctx, e.user.ID)
	if err != nil || len(trash) != 1 || trash[0].ID != whats.ID {
		t.Fatalf("in the trash: %+v, %v", trash, err)
	}

	// Back into albums: which one each is of is still known, though its folder is gone.
	all := func() (out []drive.ArrangeFrom) {
		list, err := e.d.List(e.ctx, e.user.ID, photos.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range list {
			f := drive.ArrangeFrom{ID: n.ID, Into: photos.ID}
			if slices.Contains(albums, n.Name) {
				f.Album = n.Name
			}
			out = append(out, f)
		}
		return out
	}
	for _, step := range []struct {
		how  drive.Arrangement
		want string
	}{
		{drive.Arrangement{Album: true}, "Camera/B.mov Camera/a.jpg Camera/b.HEIC Camera/b.HEIC.xmp Camera/night.mp4 WhatsApp Images/a (2).jpg"},
		{drive.Arrangement{Album: true, Date: "yyyy/yyyy-MM-dd", DateFirst: true},
			"2026/2026-01-01/Camera/night.mp4 2026/2026-11-02/Camera/B.mov 2026/2026-11-02/Camera/b.HEIC 2026/2026-11-02/Camera/b.HEIC.xmp 2026/2026-12-01/WhatsApp Images/a (2).jpg 2026/2026-12-25/Camera/a.jpg"},
		{drive.Arrangement{Album: true, Date: "yyyy"}, "Camera/2026/B.mov Camera/2026/a.jpg Camera/2026/b.HEIC Camera/2026/b.HEIC.xmp Camera/2026/night.mp4 WhatsApp Images/2026/a (2).jpg"},
		{drive.Arrangement{Date: "yyyy-MM"}, "2026-01/night.mp4 2026-11/B.mov 2026-11/b.HEIC 2026-11/b.HEIC.xmp 2026-12/a (2).jpg 2026-12/a.jpg"},
		{drive.Arrangement{}, "B.mov a (2).jpg a.jpg b.HEIC b.HEIC.xmp night.mp4"},
	} {
		in := step.how
		in.From, in.Albums, in.Offset = all(), albums, 180
		if e.arrange(in) == 0 {
			t.Fatalf("%+v: nothing went", step.how)
		}
		var got []string
		for p := range e.files() {
			if rest, ok := strings.CutPrefix(p, "Photos/"); ok {
				got = append(got, rest)
			}
		}
		slices.Sort(got)
		if strings.Join(got, " ") != step.want {
			t.Fatalf("%+v: got\n%s", step.how, strings.Join(got, " "))
		}
		in.From = all()
		if len(in.From) > 0 && len(step.how.Date) > 0 && e.arrange(in) != 0 {
			t.Fatalf("%+v: something went once more", step.how)
		}
	}
	// Those lying in the folder itself, on their own.
	if got := e.arrange(drive.Arrangement{From: []drive.ArrangeFrom{{ID: photos.ID, Into: photos.ID, Flat: true}}, Album: true, Date: "yyyy", Offset: 180}); got != 6 {
		t.Fatalf("%d went from the main folder", got)
	}
}

// The albums of whoever never had folders by date are asked for without what lies below them. Emptied they go to the trash all the
// same, but one with a folder in it that nobody looked into stays, empty as that is.
// One folder named two thousand times kept the server reading the same photos for minutes. That skipping it changes nothing else was tried
// once with 260 random trees, each put in order with and without.
func TestAFolderNamedAgainIsGoneThroughOnce(t *testing.T) {
	e := setup(t)
	camera := e.mkdir(e.root, "Camera")
	year := e.mkdir(camera, "2024")
	trip := e.mkdir(camera, "Trip")
	for i, in := range []drive.Node{camera, year, trip} {
		e.at(in, fmt.Sprintf("IMG_%d.jpg", i), fmt.Sprint(i), "2024-05-17 10:00")
	}
	to := e.mkdir(e.root, "Photos")
	looks := func(from ...drive.ArrangeFrom) int {
		t.Helper()
		n, err := e.d.ArrangeLooks(e.ctx, e.user.ID, drive.Arrangement{From: from, Albums: []string{"Trip"}, Date: "yyyy"})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	all, flat, album := drive.ArrangeFrom{ID: camera.ID, Into: to.ID}, drive.ArrangeFrom{ID: camera.ID, Into: to.ID, Flat: true}, drive.ArrangeFrom{ID: camera.ID, Into: to.ID, Album: "Camera"}
	for _, c := range []struct {
		what string
		want int
		from []drive.ArrangeFrom
	}{
		{"once", 3, []drive.ArrangeFrom{all}},
		{"again and again", 3, slices.Repeat([]drive.ArrangeFrom{all}, 2000)},
		{"with what lies in it", 3, []drive.ArrangeFrom{all, {ID: year.ID, Into: to.ID, Flat: true}}},
		{"its own files first, then those by date, then everything: each goes further", 1 + 2 + 3, []drive.ArrangeFrom{flat, album, all}},
		{"the other way round", 3, []drive.ArrangeFrom{all, album, flat}},
	} {
		if got := looks(c.from...); got != c.want {
			t.Errorf("%s: %d folders gone through, want %d", c.what, got, c.want)
		}
	}
	if went := e.arrange(drive.Arrangement{From: []drive.ArrangeFrom{all, all, flat}, Albums: []string{"Trip"}, Date: "yyyy"}); went != 3 {
		t.Errorf("%d went", went)
	}
	if got := e.paths(); got != "Photos/2024/IMG_0.jpg\nPhotos/2024/IMG_1.jpg\nPhotos/2024/IMG_2.jpg" {
		t.Error(got)
	}
}

func TestAnEmptiedFlatFolderGoes(t *testing.T) {
	e := setup(t)
	photos, trip, camera := e.mkdir(e.root, "Photos"), e.mkdir(e.root, "Trip"), e.mkdir(e.root, "Camera")
	e.at(trip, "a.jpg", "a", "2026-12-25 10:00")
	e.at(camera, "b.jpg", "b", "2026-12-25 10:00")
	e.at(photos, "c.jpg", "c", "2026-12-25 10:00")
	e.mkdir(camera, "Mine")
	if got := e.arrange(drive.Arrangement{Album: true, Date: "yyyy", DateFirst: true, From: []drive.ArrangeFrom{
		{ID: trip.ID, Into: photos.ID, Album: "Trip", Flat: true}, {ID: camera.ID, Into: photos.ID, Album: "Camera", Flat: true}, {ID: photos.ID, Into: photos.ID, Album: "Own", Flat: true},
	}}); got != 3 {
		t.Fatalf("%d went", got)
	}
	trash, err := e.d.ListTrash(e.ctx, e.user.ID)
	if err != nil || len(trash) != 1 || trash[0].ID != trip.ID {
		t.Fatalf("in the trash: %+v, %v\n%s", trash, err, e.paths())
	}
}

// Two albums of a phone have the same names. A film stays with its own photo, and what is written about a photo beside it.
func TestWhatBelongsTogetherStaysTogether(t *testing.T) {
	e := setup(t)
	photos := e.mkdir(e.root, "Photos")
	var from []drive.ArrangeFrom
	for _, dir := range []struct {
		name  string
		files []string
	}{
		{"1", []string{"IMG_1.HEIC", "IMG_1.MOV", "IMG_1.AAE"}},
		{"2", []string{"img_1.jpg", "IMG_1.mov", "img_1.jpg.json"}},
		{"3", []string{"IMG_1.MP4"}}, // of no photo
		{"4", []string{"IMG_1.CR3", "IMG_1.JPG", "IMG_1.xmp", "IMG_1.CR3.xmp"}},
		{"5", []string{"IMG_2.png"}},
	} {
		in := e.mkdir(e.root, dir.name)
		for _, name := range dir.files {
			e.at(in, name, dir.name+" "+name, "2026-12-25 10:00")
		}
		from = append(from, drive.ArrangeFrom{ID: in.ID, Album: dir.name, Into: photos.ID})
	}
	e.arrange(drive.Arrangement{From: from, Date: "yyyy"})
	want := map[string]string{
		"IMG_1.HEIC": "1 IMG_1.HEIC", "IMG_1.MOV": "1 IMG_1.MOV", "IMG_1.AAE": "1 IMG_1.AAE",
		"img_1 (2).jpg": "2 img_1.jpg", "IMG_1 (2).mov": "2 IMG_1.mov", "img_1 (2).jpg.json": "2 img_1.jpg.json",
		"IMG_1 (3).MP4": "3 IMG_1.MP4",
		"IMG_1 (4).CR3": "4 IMG_1.CR3", "IMG_1 (4).JPG": "4 IMG_1.JPG", "IMG_1 (4).xmp": "4 IMG_1.xmp", "IMG_1 (4).CR3.xmp": "4 IMG_1.CR3.xmp",
		"IMG_2.png": "5 IMG_2.png",
	}
	got := e.files()
	for name, body := range want {
		if got["Photos/2026/"+name] != body {
			t.Errorf("%s has %q", name, got["Photos/2026/"+name])
		}
	}
	if len(got) != len(want) || t.Failed() {
		t.Fatalf("got\n%s", e.paths())
	}
}

// A photo's own clock counts, not the date of its file.
func TestAPhotoGoesByItsOwnClock(t *testing.T) {
	e := setup(t)
	camera := e.mkdir(e.root, "Camera")
	n := e.at(camera, "a.jpg", "a", "2026-12-25 10:00")
	if _, err := e.db.Exec(`INSERT INTO photo_facts (node_id, rev, taken_at) VALUES (?, ?, ?)`, n.ID, n.Rev, time.Date(2019, 7, 31, 23, 59, 0, 0, time.UTC).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	e.arrange(drive.Arrangement{From: []drive.ArrangeFrom{{ID: camera.ID, Album: "Camera", Into: camera.ID, Own: true}}, Album: true, Date: "yyyy/MM", Offset: 180})
	if got := e.paths(); got != "Camera/2019/07/a.jpg" {
		t.Fatal(got)
	}
}

// The owner, 2026-12-26: of 1,903 photos brought over from Immich 392 were to go once more, and then again. A move made the server
// read the pictures anew, and until it had, a photo went by the date of its file: to a wrong folder, and back the next time.
func TestAPhotoIsWhereItBelongsRightAfterItWent(t *testing.T) {
	taken := time.Date(2019, 7, 31, 12, 0, 0, 0, time.UTC).UnixMilli()
	for _, far := range []bool{false, true} {
		t.Run(map[bool]string{false: "same disk", true: "another disk"}[far], func(t *testing.T) {
			var e *env
			var from drive.Node
			if far {
				e, _, from = writableDisk(t)
			} else {
				e = setup(t)
				from = e.root
			}
			old, photos := e.mkdir(from, "Old"), e.mkdir(e.root, "Photos")
			n := e.at(old, "a.jpg", "a", "2026-12-25 10:00")
			if _, err := e.db.Exec(`INSERT INTO photo_facts (node_id, rev, taken_at, taken_day) VALUES (?, ?, ?, 731)`, n.ID, n.Rev, taken); err != nil {
				t.Fatal(err)
			}
			if _, err := e.db.Exec(`UPDATE nodes SET facts_rev = rev, taken_at = ? WHERE id = ?`, taken, n.ID); err != nil {
				t.Fatal(err)
			}
			for _, q := range []string{`INSERT INTO face_scans (node_id, rev) SELECT id, rev FROM nodes WHERE id = ?`, `INSERT INTO content_index (node_id, rev, looked_rev) SELECT id, rev, rev FROM nodes WHERE id = ?`} {
				if _, err := e.db.Exec(q, n.ID); err != nil {
					t.Fatal(err)
				}
			}
			how := func(date string) drive.Arrangement {
				return drive.Arrangement{From: []drive.ArrangeFrom{{ID: old.ID, Into: photos.ID}, {ID: photos.ID, Into: photos.ID}}, Date: date}
			}
			lies := func() string {
				var month, year string
				if err := e.db.QueryRow(`SELECT m.name, y.name FROM nodes n JOIN nodes m ON m.id = n.parent_id JOIN nodes y ON y.id = m.parent_id WHERE n.name = 'a.jpg' AND n.trashed_at IS NULL`).Scan(&month, &year); err != nil {
					t.Fatal(err)
				}
				return year + "/" + month
			}
			if e.arrange(how("yyyy/MM")) != 1 {
				t.Fatal("it did not go")
			}
			in := how("yyyy/MM")
			in.From = in.From[1:]
			if n := e.arrange(in); n != 0 {
				t.Fatalf("%d went again, to %s", n, lies())
			}
			if e.rows(`SELECT count(*) FROM nodes WHERE name = 'a.jpg' AND trashed_at IS NULL AND shown_at = ?`, taken) != 1 {
				t.Fatal("Photos shows it under the date of its file")
			}
			if !far && e.rows(`SELECT count(*) FROM nodes n JOIN face_scans s ON s.node_id = n.id AND s.rev = n.rev JOIN content_index c ON c.node_id = n.id AND c.rev = n.rev AND c.looked_rev = n.rev WHERE n.name = 'a.jpg'`) != 1 {
				t.Fatal("its faces and its text are looked for once more")
			}
			// Moved by hand, or by another program, just before.
			var id string
			if err := e.db.QueryRow(`SELECT id FROM nodes WHERE name = 'a.jpg' AND trashed_at IS NULL`).Scan(&id); err != nil {
				t.Fatal(err)
			}
			now, err := e.d.Get(e.ctx, e.user.ID, id)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.d.Update(e.ctx, e.user.ID, id, now.Rev, drive.Change{ParentID: &photos.ID}); err != nil {
				t.Fatal(err)
			}
			e.arrange(in)
			if got := lies(); got != "2019/07" {
				t.Fatal(got)
			}
		})
	}
}

// One that was not read yet has its date in its name, as it will have when it is.
func TestAPhotoNotReadYetGoesByItsName(t *testing.T) {
	e := setup(t)
	camera := e.mkdir(e.root, "Camera")
	e.at(camera, "IMG_20190731_120000.jpg", "a", "2026-12-25 10:00")
	in := drive.Arrangement{From: []drive.ArrangeFrom{{ID: camera.ID, Album: "Camera", Into: camera.ID, Own: true}}, Date: "yyyy/MM"}
	e.arrange(in)
	if _, err := e.d.IndexPhotos(e.ctx); err != nil {
		t.Fatal(err)
	}
	if n, got := e.arrange(in), e.paths(); n != 0 || got != "Camera/2019/07/IMG_20190731_120000.jpg" {
		t.Fatal(n, got)
	}
}

// "+120 → 1,903" (the owner, 2026-12-26): how many lie in a folder now, beside how many will.
func TestThePlanSaysWhatIsInAFolderNow(t *testing.T) {
	e := setup(t)
	photos, old := e.mkdir(e.root, "Photos"), e.mkdir(e.root, "Old")
	camera := e.mkdir(photos, "Camera")
	e.at(e.mkdir(camera, "2025"), "there.jpg", "a", "2025-05-01 10:00")
	e.at(camera, "within.jpg", "b", "2025-05-02 10:00")
	e.at(old, "new.jpg", "c", "2025-05-03 10:00")
	e.at(old, "other.jpg", "d", "2024-05-03 10:00")
	in := drive.Arrangement{From: []drive.ArrangeFrom{{ID: old.ID, Album: "Camera", Into: photos.ID}, {ID: camera.ID, Album: "Camera", Into: photos.ID}}, Albums: []string{"Camera"}, Album: true, Date: "yyyy"}
	want := []drive.ArrangeThen{{Into: photos.ID, Path: "Camera", Now: 1}, {Into: photos.ID, Path: "Camera/2024", Files: 1}, {Into: photos.ID, Path: "Camera/2025", Files: 3, Now: 1}}
	said := func() []drive.ArrangeThen {
		plan, err := e.d.PlanArrange(e.ctx, e.user.ID, in)
		if err != nil {
			t.Fatal(err)
		}
		slices.SortFunc(plan.Then, func(a, b drive.ArrangeThen) int { return strings.Compare(a.Path, b.Path) })
		return plan.Then
	}
	if got := said(); !slices.Equal(got, want) {
		t.Fatalf("%+v", got)
	}
	in.From = []drive.ArrangeFrom{{ID: old.ID, Album: "Camera", Into: photos.ID}, {ID: photos.ID, Into: photos.ID}} // from the main folder itself
	if got := said(); !slices.Equal(got, want) {
		t.Fatalf("%+v", got)
	}
	e.arrange(in)
	in.From = in.From[1:]
	if got := said(); !slices.Equal(got, []drive.ArrangeThen{{Into: photos.ID, Path: "Camera/2024", Files: 1, Now: 1}, {Into: photos.ID, Path: "Camera/2025", Files: 3, Now: 3}}) {
		t.Fatalf("%+v", got)
	}
}

func TestWhatPuttingPhotosInOrderLeavesAlone(t *testing.T) {
	e := setup(t)
	bob := addUser(t, e, "bob")
	bobs, _ := e.d.Root(e.ctx, bob.ID)
	camera, photos := e.mkdir(e.root, "Camera"), e.mkdir(e.root, "Photos")
	e.at(camera, "a.jpg", "a", "2026-12-25 10:00")
	e.at(photos, "2026", "a file, not a folder", "2026-12-25 10:00")
	in := func(f drive.ArrangeFrom, date string) drive.Arrangement {
		return drive.Arrangement{From: []drive.ArrangeFrom{f}, Date: date}
	}
	ok := drive.ArrangeFrom{ID: camera.ID, Album: "Camera", Into: photos.ID}
	for name, c := range map[string]struct {
		in   drive.Arrangement
		want error
	}{
		"somebody else's folder": {in(drive.ArrangeFrom{ID: bobs.ID, Into: photos.ID}, ""), drive.ErrNotFound},
		"into somebody else's":   {in(drive.ArrangeFrom{ID: camera.ID, Into: bobs.ID}, ""), drive.ErrNotFound},
		"a strange date":         {in(ok, "../../bob/yyyy"), drive.ErrArrangeDate},
	} {
		if _, err := e.d.PlanArrange(e.ctx, e.user.ID, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: planned, %v", name, err)
		}
		if _, _, err := e.d.Arrange(e.ctx, e.user.ID, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: done, %v", name, err)
		}
	}
	bad := in(ok, "")
	bad.From = []drive.ArrangeFrom{{ID: camera.ID, Album: "../bob", Into: photos.ID}}
	bad.Album = true
	if _, _, err := e.d.Arrange(e.ctx, e.user.ID, bad); err == nil {
		t.Error("an album's name led out of the folder")
	}
	if went, refused, err := e.d.Arrange(e.ctx, e.user.ID, in(ok, "yyyy/MM")); err != nil || len(went) != 0 || len(refused) != 1 || !errors.Is(refused[0].Err, drive.ErrConflict) {
		t.Fatalf("a file has the name of the year's folder: %v %v %v", went, refused, err)
	}
	if got := e.paths(); got != "Camera/a.jpg\nPhotos/2026" {
		t.Fatal(got)
	}
	// A folder somebody else reaches stays, empty as it is.
	if _, err := e.db.Exec(`INSERT INTO shared_folders (node_id, user_id, created_at) VALUES (?, ?, 1)`, camera.ID, bob.ID); err != nil {
		t.Fatal(err)
	}
	if plan, err := e.d.PlanArrange(e.ctx, e.user.ID, in(ok, "yyyy-MM")); err != nil || !plan.Folders[0].Shared {
		t.Fatalf("not said to be shared: %+v %v", plan, err)
	}
	e.arrange(in(ok, "yyyy-MM"))
	if got := e.paths(); got != "Camera/\nPhotos/2026\nPhotos/2026-12/a.jpg" {
		t.Fatal(got)
	}
}

// Whatever lies where, in whatever order one changes one's mind: every file is there with what is in it, what is no photo
// has not moved, the plan says what goes, and a second time nothing goes.
func TestPhotosPutInOrderAgainAndAgain(t *testing.T) {
	seeds := 12
	if n, err := strconv.Atoi(os.Getenv("KEPT_SEEDS")); err == nil {
		seeds = n
	}
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			r, e := rand.New(rand.NewSource(int64(seed))), setup(t)
			albums := []string{"Camera", "WhatsApp Images", "2024", "Ekran görüntüleri"}
			main := []drive.Node{e.root, e.mkdir(e.root, "Photos")}
			dates := []string{"", "yyyy", "yyyy/MM", "yyyy/yyyy-MM", "yyyy-MM", "yyyy/yyyy-MM-dd", "yyyy/MM/dd", "yyyy-MM-dd"}
			others := map[string]string{}
			for _, a := range albums {
				dir := e.mkdir(main[r.Intn(2)], a)
				for i := range 12 {
					when := time.Date(2024+r.Intn(3), time.Month(1+r.Intn(12)), 1+r.Intn(28), r.Intn(24), 0, 0, 0, time.UTC).Format("2006-01-02 15:04")
					name := fmt.Sprintf("%d%s", r.Intn(9), []string{".jpg", ".JPG", ".heic", ".mp4", ".mov", ".xmp", ".jpg.json", ".txt"}[r.Intn(8)])
					e.at(dir, name, fmt.Sprint(a, i), when)
				}
				by := e.mkdir(dir, "By hand")
				e.at(by, "x.jpg", a+" by hand", "2026-01-01 00:00")
			}
			count := func() map[string]int {
				out := map[string]int{}
				for p, b := range e.files() {
					if !strings.HasSuffix(p, "/") {
						out[b]++
					}
				}
				return out
			}
			before := count()
			for p, b := range e.files() {
				if strings.HasSuffix(p, ".txt") || strings.Contains(p, "By hand") {
					others[b] = p
				}
			}
			for step := range 6 {
				if _, err := e.d.List(e.ctx, e.user.ID, main[1].ID); errors.Is(err, drive.ErrNotFound) {
					main[1] = e.mkdir(e.root, "Photos") // emptied the last time, and so in the trash: made anew, as the app does
				}
				into := main[r.Intn(2)]
				in := drive.Arrangement{Albums: albums, Album: r.Intn(2) == 0, Date: dates[r.Intn(len(dates))], DateFirst: r.Intn(2) == 0, Offset: r.Intn(1500) - 750}
				from := func() {
					in.From = nil
					for _, m := range main {
						list, err := e.d.List(e.ctx, e.user.ID, m.ID)
						if errors.Is(err, drive.ErrNotFound) && m.ID != into.ID {
							continue
						}
						if err != nil {
							t.Fatal(err)
						}
						in.From = append(in.From, drive.ArrangeFrom{ID: m.ID, Into: into.ID, Flat: true})
						for _, n := range list {
							if !n.IsDir() || n.ID == main[1].ID {
								continue
							}
							f := drive.ArrangeFrom{ID: n.ID, Into: into.ID}
							if slices.Contains(albums, n.Name) && n.Name != "2024" {
								f.Album = n.Name
							}
							in.From = append(in.From, f)
						}
					}
				}
				from()
				e.arrange(in)
				now := count()
				for b, n := range before {
					if now[b] != n {
						t.Fatalf("step %d, %+v: %q is there %d times, was %d", step, in, b, now[b], n)
					}
				}
				files := e.files()
				for b, p := range others {
					if files[p] != b {
						t.Fatalf("step %d, %+v: %s was moved", step, in, p)
					}
				}
				from()
				if n := e.arrange(in); n != 0 {
					t.Fatalf("step %d, %+v: %d went once more\n%s", step, in, n, e.paths())
				}
			}
		})
	}
}

// The server stops at any statement of it: every photo is where it was or where it goes, once, and asked again it all ends
// the same.
func TestPuttingInOrderIsStoppedAnywhere(t *testing.T) {
	if testing.Short() || dbtest.OnPostgres() {
		t.Skip("long")
	}
	done := false
	for at := 1; !done; at += 7 {
		e := setup(t)
		camera, photos := e.mkdir(e.root, "Camera"), e.mkdir(e.root, "Photos")
		for i, name := range []string{"a.jpg", "b.heic", "b.mov", "c.jpg"} {
			e.at(camera, name, name, fmt.Sprintf("2026-1%d-25 10:00", i%3))
		}
		in := drive.Arrangement{From: []drive.ArrangeFrom{{ID: camera.ID, Album: "Camera", Into: photos.ID}}, Date: "yyyy/MM"}
		ctx, stop := context.WithCancel(e.ctx)
		var said atomic.Int64
		quiet := db.Hear(func(string) {
			if said.Add(1) == int64(at) {
				stop()
			}
		})
		_, _, err := e.d.Arrange(ctx, e.user.ID, in)
		quiet()
		done = ctx.Err() == nil
		stop()
		if !done && err == nil && e.paths() == "" {
			t.Fatal("nothing is left")
		}
		var got []string
		for p, b := range e.files() {
			if !strings.HasSuffix(p, "/") {
				got = append(got, b)
			}
		}
		slices.Sort(got)
		if strings.Join(got, " ") != "a.jpg b.heic b.mov c.jpg" {
			t.Fatalf("stopped at statement %d: %v", at, got)
		}
		if _, err := e.d.Get(e.ctx, e.user.ID, camera.ID); err == nil {
			e.arrange(in)
		}
		if got := e.paths(); got != "Photos/2026/10/a.jpg\nPhotos/2026/10/c.jpg\nPhotos/2026/11/b.heic\nPhotos/2026/11/b.mov" {
			t.Fatalf("stopped at statement %d and asked again:\n%s", at, got)
		}
	}
}

func TestPuttingInOrderOnAFullDisk(t *testing.T) {
	if dbtest.OnPostgres() {
		t.Skip("the disk is made full with a trigger of SQLite's")
	}
	e := setup(t)
	camera := e.mkdir(e.root, "Camera")
	e.at(camera, "a.jpg", "a", "2026-12-25 10:00")
	if _, err := e.db.Exec(`CREATE TRIGGER full BEFORE INSERT ON nodes BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END`); err != nil {
		t.Fatal(err)
	}
	in := drive.Arrangement{From: []drive.ArrangeFrom{{ID: camera.ID, Album: "Camera", Into: camera.ID, Own: true}}, Date: "yyyy"}
	if _, _, err := e.d.Arrange(e.ctx, e.user.ID, in); err == nil || !errors.Is(drive.StorageError(err), drive.ErrDiskFull) {
		t.Fatalf("answered %v", err)
	}
	if got := e.paths(); got != "Camera/a.jpg" {
		t.Fatal(got)
	}
}

// To another disk a photo is a new file there. Its hearts and albums have that one then, and so does what is known of it.
func TestPhotosOnAnotherDiskKeepTheirHeartsAndAlbums(t *testing.T) {
	e, _, big := writableDisk(t)
	camera := e.mkdir(big, "Camera")
	a := e.at(camera, "a.jpg", "a", "2026-12-25 10:00")
	e.at(camera, "b.jpg", "b", "2026-11-25 10:00")
	photos := e.mkdir(e.root, "Photos")
	al, err := e.d.CreateAlbum(e.ctx, e.user.ID, "Best", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.d.AddToAlbum(e.ctx, e.user.ID, al.ID, []string{a.ID}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.d.SetFavorites(e.ctx, e.user.ID, []string{a.ID}, true); err != nil {
		t.Fatal(err)
	}
	in := drive.Arrangement{From: []drive.ArrangeFrom{{ID: camera.ID, Album: "Camera", Into: photos.ID}}, Date: "yyyy/MM"}
	plan, err := e.d.PlanArrange(e.ctx, e.user.ID, in)
	if err != nil || plan.Folders[0].Across != 2 {
		t.Fatalf("%+v %v", plan, err)
	}
	e.arrange(in)
	items, err := e.d.AlbumItems(e.ctx, e.user.ID, al.ID)
	if err != nil || len(items) != 1 || items[0].ID == a.ID || items[0].Name != "a.jpg" {
		t.Fatalf("the album has %+v, %v", items, err)
	}
	if e.rows(`SELECT count(*) FROM favorites WHERE node_id = ?`, items[0].ID) != 1 || e.rows(`SELECT count(*) FROM photo_albums WHERE album = 'Camera' AND node_id = ?`, items[0].ID) != 1 {
		t.Fatal("the heart or its album was left behind")
	}
	if got := readFile(t, e.disk("Photos", "2026", "12", "a.jpg")); got != "a" {
		t.Fatal(got)
	}
}

// A library brought over from Immich lies by year, and no phone sent it. Which album one is of is what the phone says that has
// it too, or else the album here that it is in; what is in none stays where it is, and that is said before anything goes.
func TestPhotosNoPhoneSentGoIntoTheirAlbums(t *testing.T) {
	e := setup(t)
	photos := e.mkdir(e.root, "Photos")
	year := e.mkdir(photos, "2026")
	node := map[string]drive.Node{}
	for _, name := range []string{"phone.jpg", "both.jpg", "trip.jpg", "trip.mov", "two.jpg", "none.jpg"} {
		node[name] = e.at(year, name, name, "2026-05-01 10:00")
	}
	hand := e.mkdir(photos, "Printed")
	e.at(hand, "h.jpg", "h", "2026-05-01 10:00")
	album := func(name string, files ...string) {
		var in []string
		for _, f := range files {
			in = append(in, node[f].ID)
		}
		if _, err := e.d.CreateAlbum(e.ctx, e.user.ID, name, in); err != nil {
			t.Fatal(err)
		}
	}
	album("Everything / all", "both.jpg", "two.jpg", "trip.jpg")
	album("Trip: Rome", "trip.jpg", "two.jpg")
	bob := addUser(t, e, "bob")
	if n, err := e.d.PhoneAlbums(e.ctx, bob.ID, map[string][]string{"Camera": {node["none.jpg"].ID}}); err != nil || n != 0 {
		t.Fatalf("somebody else said what album one is of: %d %v", n, err)
	}
	in := drive.Arrangement{From: []drive.ArrangeFrom{{ID: photos.ID, Into: photos.ID}}, Albums: []string{"Camera"}, Album: true}
	plan, err := e.d.PlanArrange(e.ctx, e.user.ID, in)
	if err != nil || plan.Folders[0].Files != 4 || plan.Folders[0].Unsaid != 6 || plan.Folders[0].Unknown != 2 {
		t.Fatalf("before the phone said anything: %+v %v", plan, err)
	}
	if n, err := e.d.PhoneAlbums(e.ctx, e.user.ID, map[string][]string{"Camera": {node["phone.jpg"].ID, node["both.jpg"].ID, hand.ID, "nothing"}}); err != nil || n != 2 {
		t.Fatalf("the phone said it of %d, %v", n, err)
	}
	if n, err := e.d.PhoneAlbums(e.ctx, e.user.ID, map[string][]string{"Else": {node["phone.jpg"].ID}}); err != nil || n != 0 {
		t.Fatalf("what was said first stays: %d %v", n, err)
	}
	if _, err := e.d.PhoneAlbums(e.ctx, e.user.ID, map[string][]string{"../bob": {node["none.jpg"].ID}}); !errors.Is(err, rules.ErrInvalid) {
		t.Fatalf("a name that is no folder's: %v", err)
	}
	plan, err = e.d.PlanArrange(e.ctx, e.user.ID, in)
	want := []drive.ArrangeThen{{Into: photos.ID, Path: "2026", Files: 1, Now: 6, Stay: 1}, {Into: photos.ID, Path: "Camera", Files: 2}, {Into: photos.ID, Path: "Trip： Rome", Files: 3}}
	slices.SortFunc(plan.Then, func(a, b drive.ArrangeThen) int { return strings.Compare(a.Path, b.Path) })
	if err != nil || !slices.Equal(plan.Then, want) || plan.Folders[0].Unknown != 1 || plan.Folders[0].Unsaid != 4 {
		t.Fatalf("%+v %v", plan, err)
	}
	if got := e.arrange(in); got != 5 {
		t.Fatalf("%d went", got)
	}
	if got := e.paths(); got != "Photos/2026/none.jpg\nPhotos/Camera/both.jpg\nPhotos/Camera/phone.jpg\nPhotos/Printed/h.jpg\nPhotos/Trip： Rome/trip.jpg\nPhotos/Trip： Rome/trip.mov\nPhotos/Trip： Rome/two.jpg" {
		t.Fatalf("got\n%s", got)
	}
	if e.arrange(in) != 0 {
		t.Fatal("something went once more")
	}

	// And back by year: out of the folder of an album no phone has too, but for what somebody put into it by hand.
	trip, err := e.d.List(e.ctx, e.user.ID, photos.ID)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(trip, func(n drive.Node) bool { return n.Name == "Trip： Rome" })
	e.at(trip[at], "mine.jpg", "mine", "2026-05-01 10:00")
	e.mkdir(photos, "Empty")
	in.Album, in.Date = false, "yyyy"
	if got := e.arrange(in); got != 5 {
		t.Fatalf("%d went back", got)
	}
	if got := e.paths(); got != "Photos/2026/both.jpg\nPhotos/2026/none.jpg\nPhotos/2026/phone.jpg\nPhotos/2026/trip.jpg\nPhotos/2026/trip.mov\nPhotos/2026/two.jpg\nPhotos/Empty/\nPhotos/Printed/h.jpg\nPhotos/Trip： Rome/mine.jpg" {
		t.Fatalf("back\n%s", got)
	}
	trash, err := e.d.ListTrash(e.ctx, e.user.ID)
	if err != nil || len(trash) != 1 || trash[0].Name != "Camera" {
		t.Fatalf("in the trash: %+v, %v", trash, err)
	}
}

// An album with a folder of its own has its photos there, wherever they are found.
func TestAnAlbumWithItsOwnFolderHasItsPhotosThere(t *testing.T) {
	e := setup(t)
	photos, chat := e.mkdir(e.root, "Photos"), e.mkdir(e.root, "Chat")
	year := e.mkdir(photos, "2026")
	a, b := e.at(year, "a.jpg", "a", "2026-05-01 10:00"), e.at(year, "b.jpg", "b", "2026-05-01 10:00")
	if n, err := e.d.PhoneAlbums(e.ctx, e.user.ID, map[string][]string{"Camera": {a.ID}, "WhatsApp Images": {b.ID}}); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	in := drive.Arrangement{From: []drive.ArrangeFrom{{ID: photos.ID, Into: photos.ID}}, Albums: []string{"Camera", "WhatsApp Images"}, Album: true, Apart: map[string]string{"WhatsApp Images": chat.ID}}
	if got := e.arrange(in); got != 2 {
		t.Fatalf("%d went", got)
	}
	if got := e.paths(); got != "Chat/b.jpg\nPhotos/Camera/a.jpg" {
		t.Fatalf("got\n%s", got)
	}
	bobs, _ := e.d.Root(e.ctx, addUser(t, e, "bob").ID)
	in.Apart["Camera"] = bobs.ID
	if _, err := e.d.PlanArrange(e.ctx, e.user.ID, in); !errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("into somebody else's folder: %v", err)
	}
}
