package importer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// An Immich of its own, as its API is written (v1.1xx to 4.0): the key in x-api-key; the timeline in two
// pages by number, the archive by cursor as newer ones page; a live photo's moving part listed beside it;
// one trashed, one in the locked folder, one with a name that tries to climb, one with no date; an
// album with a trashed one in it, and an empty album.
type fakeImmich struct {
	*httptest.Server
	mu        sync.Mutex
	downloads []string
	elsewhere string // where an original is sent off to, another host's
	// faces: how often its faces were asked for; noFaces, a key that may not read them (ADR 0057).
	faces   int
	noFaces bool
	// Four at a time (the owner, 2026-12-09): how many originals were coming at once, and the most;
	// hold keeps IMG_1 coming after its first 3 bytes until closed; cut breaks it there; twin adds a
	// second IMG_1.jpg in 2023, of another size.
	coming, most int
	hold         chan struct{}
	cut, twin    bool
	// noSizes: Immich says no file's size (it can leave it out); its originals answer a range then.
	noSizes bool
	sized   int
	video   string // an asset's id that Immich says is a video
}

const immichKey = "good-key"

var immichFiles = map[string]string{"t3": "another one", "t1": "hello", "t2": "photo2", "m1": "moving", "up": "climber", "nd": "nodate", "a1": "archived", "tr": "trashed", "lk": "locked"}

func newFakeImmich(t *testing.T) *fakeImmich {
	f := &fakeImmich{}
	asset := func(id, name, created, local string, extra string) string {
		size := len(immichFiles[id])
		return `{"id":"` + id + `","originalFileName":"` + name + `","fileCreatedAt":"` + created + `","localDateTime":"` + local + `","type":"IMAGE","visibility":"timeline","exifInfo":{"fileSizeInByte":` + itoa(size) + `}` + extra + `}`
	}
	// Alice named in it, someone hidden in Immich and someone not named beside her (ADR 0057).
	t1 := asset("t1", "IMG_1.jpg", "2023-06-01T10:00:00.000Z", "2023-06-01T13:00:00.000Z", `,"isFavorite":true,"people":[`+
		`{"id":"p1","name":"Alice","isHidden":false},{"id":"p2","name":"Stranger","isHidden":true},{"id":"p3","name":"","isHidden":false}]`)
	// Taken on new year's night where it was: 2024 there, still 2023 in UTC.
	t2 := asset("t2", "IMG_2.heic", "2023-12-31T21:30:00.000Z", "2024-01-01T00:30:00.000Z", `,"livePhotoVideoId":"m1"`)
	m1 := strings.Replace(asset("m1", "IMG_2.mov", "2023-12-31T21:30:00.000Z", "2024-01-01T00:30:00.000Z", ""), `"IMAGE"`, `"VIDEO"`, 1)
	tr := asset("tr", "gone.jpg", "2022-01-01T10:00:00.000Z", "2022-01-01T10:00:00.000Z", `,"isTrashed":true`)
	lk := strings.Replace(asset("lk", "secret.jpg", "2022-01-01T10:00:00.000Z", "2022-01-01T10:00:00.000Z", ""), `"timeline"`, `"locked"`, 1)
	up := asset("up", `..\\..\\etc\\passwd.jpg`, "2023-02-02T10:00:00.000Z", "2023-02-02T10:00:00.000Z", `,"people":[{"id":"p4","name":"Bob","isHidden":false}]`)
	nd := asset("nd", "scan.png", "", "", "")
	a1 := strings.Replace(asset("a1", "OLD.jpg", "2019-05-05T10:00:00.000Z", "2019-05-05T10:00:00.000Z", ""), `"timeline"`, `"archive"`, 1)
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != immichKey {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"message":"Invalid API key","statusCode":401}`))
			return
		}
		switch {
		case r.URL.Path == "/api/users/me":
			w.Write([]byte(`{"id":"u1","email":"someone@example.com"}`))
		case r.URL.Path == "/api/albums" && r.Method == http.MethodGet:
			w.Write([]byte(`[{"id":"al1","albumName":"Trip","assetCount":3},{"id":"al2","albumName":"Empty","assetCount":0}]`))
		case r.URL.Path == "/api/search/metadata" && r.Method == http.MethodPost:
			var in map[string]any
			if json.NewDecoder(r.Body).Decode(&in) != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			page := func(items []string, next string) {
				body := `{"albums":{"total":0,"count":0,"items":[]},"assets":{"total":0,"count":` + itoa(len(items)) + `,"items":[` + strings.Join(items, ",") + `],` + next + `}}`
				f.mu.Lock()
				if f.noSizes {
					body = regexp.MustCompile(`"exifInfo":\{"fileSizeInByte":\d+\}`).ReplaceAllString(body, `"exifInfo":{}`)
				}
				if f.video != "" {
					body = strings.Replace(body, `"id":"`+f.video+`","originalFileName"`, `"id":"`+f.video+`","isVideo":true,"originalFileName"`, 1)
					body = regexp.MustCompile(`("isVideo":true,[^{}]*?)"type":"IMAGE"`).ReplaceAllString(body, `${1}"type":"VIDEO"`)
				}
				f.mu.Unlock()
				w.Write([]byte(body))
			}
			switch {
			case in["albumIds"] != nil:
				ids, _ := in["albumIds"].([]any)
				if len(ids) == 1 && ids[0] == "al1" {
					page([]string{t1, a1, tr}, `"nextPage":null`)
				} else {
					page(nil, `"nextPage":null`)
				}
			case in["visibility"] == "archive" && in["cursor"] == nil:
				if in["page"] != float64(1) {
					t.Errorf("the archive asked from page %v", in["page"])
				}
				page([]string{a1}, `"nextPage":null,"nextCursor":"c2"`)
			case in["visibility"] == "archive":
				if in["cursor"] != "c2" || in["page"] != nil {
					t.Errorf("the archive's second part: %v", in)
				}
				page([]string{t1}, `"nextPage":null,"nextCursor":null`) // one already seen: not twice
			case in["page"] == float64(1):
				if in["withExif"] != true || in["withPeople"] != true {
					t.Errorf("sizes and people asked for: %v", in)
				}
				f.mu.Lock()
				twin := f.twin
				f.mu.Unlock()
				if twin {
					page([]string{t1, m1, t2, tr, asset("t3", "IMG_1.jpg", "2023-07-01T10:00:00.000Z", "2023-07-01T10:00:00.000Z", "")}, `"nextPage":"2"`)
					return
				}
				page([]string{t1, m1, t2, tr}, `"nextPage":"2"`)
			case in["page"] == float64(2):
				page([]string{lk, up, nd}, `"nextPage":"2"`) // the same page again: the end, not a loop
			default:
				t.Errorf("asked %v", in)
				w.WriteHeader(http.StatusBadRequest)
			}
		case r.URL.Path == "/api/faces" && r.Method == http.MethodGet:
			f.mu.Lock()
			f.faces++
			no := f.noFaces
			f.mu.Unlock()
			if no {
				w.WriteHeader(http.StatusForbidden)
				w.Write([]byte(`{"message":"Missing required permission: face.read","statusCode":403}`))
				return
			}
			person := func(id, name string, hidden bool) string {
				return `{"id":"` + id + `","name":"` + name + `","isHidden":` + map[bool]string{true: "true", false: "false"}[hidden] + `}`
			}
			face := func(x1, y1, x2, y2 int, who string) string {
				return `{"id":"f","boundingBoxX1":` + itoa(x1) + `,"boundingBoxY1":` + itoa(y1) + `,"boundingBoxX2":` + itoa(x2) + `,"boundingBoxY2":` + itoa(y2) +
					`,"imageWidth":1000,"imageHeight":800,"person":` + who + `,"sourceType":"machine-learning"}`
			}
			switch r.URL.Query().Get("id") {
			case "t1": // Alice on the left, the hidden one on the right, the unnamed one below, someone nobody knows
				w.Write([]byte(`[` + face(100, 80, 300, 320, person("p1", "Alice", false)) + `,` + face(600, 80, 800, 320, person("p2", "Stranger", true)) + `,` +
					face(100, 500, 300, 740, person("p3", "", false)) + `,` + face(600, 500, 800, 740, "null") + `]`))
			case "up": // Bob on the right
				w.Write([]byte(`[` + face(600, 80, 800, 320, person("p4", "Bob", false)) + `]`))
			default:
				t.Errorf("faces asked of %q, with nobody named in it", r.URL.Query().Get("id"))
				w.Write([]byte(`[]`))
			}
		case strings.HasPrefix(r.URL.Path, "/api/assets/") && strings.HasSuffix(r.URL.Path, "/original"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/assets/"), "/original")
			f.mu.Lock()
			f.downloads = append(f.downloads, id)
			off := f.elsewhere
			f.mu.Unlock()
			if off != "" && id == "nd" {
				http.Redirect(w, r, off+"/steal", http.StatusFound)
				return
			}
			body, ok := immichFiles[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if r.Header.Get("Range") == "bytes=0-0" {
				f.mu.Lock()
				f.downloads = f.downloads[:len(f.downloads)-1] // a size asked for, not a download
				f.sized++
				f.mu.Unlock()
				w.Header().Set("Content-Range", "bytes 0-0/"+itoa(len(body)))
				w.WriteHeader(http.StatusPartialContent)
				w.Write([]byte(body[:1]))
				return
			}
			f.mu.Lock()
			f.coming++
			f.most = max(f.most, f.coming)
			hold, cut := f.hold, f.cut
			f.mu.Unlock()
			defer func() {
				f.mu.Lock()
				f.coming--
				f.mu.Unlock()
			}()
			time.Sleep(40 * time.Millisecond) // long enough for the others to start meanwhile
			if id == "t1" && (hold != nil || cut) {
				w.Header().Set("Content-Length", itoa(len(body)))
				w.Write([]byte(body[:3]))
				w.(http.Flusher).Flush()
				if cut {
					panic(http.ErrAbortHandler) // the connection broken halfway
				}
				<-hold
				w.Write([]byte(body[3:]))
				return
			}
			w.Write([]byte(body))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func (f *fakeImmich) took() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.downloads)
}

func TestImmichComesOverByYearWithAlbumsAndHeartsAndOnceOnly(t *testing.T) {
	f := newFakeImmich(t)
	m, d, user, root := setup(t)
	ctx := context.Background()
	if err := m.Immich(ctx, user, root, f.URL, "wrong-key", ImmichAll); !errors.Is(err, ErrImmichKey) {
		t.Fatalf("a wrong key is said at once: %v", err)
	}
	if err := m.Immich(ctx, user, root, f.URL, " ", ImmichAll); !errors.Is(err, ErrImmichNoKey) {
		t.Fatalf("no key: %v", err)
	}
	if m.Status(user) != nil {
		t.Fatal("nothing started")
	}
	// Pasted from a page of Immich's: it is found at the top of the host.
	if err := m.Immich(ctx, user, root, f.URL+"/photos/", immichKey, ImmichAll); err != nil {
		t.Fatal(err)
	}
	j := wait(t, m, user)
	if j.State != "done" || j.Kind != "immich" || j.Files != 6 || j.Had != 0 || j.Skipped != 0 || j.Folders != 4 || j.Total != 6 {
		t.Fatalf("%+v", j)
	}
	if j.Bytes != int64(len("hello")+len("photo2")+len("moving")+len("climber")+len("nodate")+len("archived")) {
		t.Fatalf("bytes: %d", j.Bytes)
	}
	got := f.took()
	slices.Sort(got)
	if strings.Join(got, " ") != "a1 m1 nd t1 t2 up" {
		t.Fatalf("live photo clip comes with its photo, not the trashed or the locked: %v", got)
	}
	top, _ := d.List(ctx, user, root)
	var from string
	for _, n := range top {
		if n.Name == "From Immich" {
			from = n.ID
		}
	}
	if from == "" || from != j.Folder {
		t.Fatalf("its folder: %v", top)
	}
	tree := map[string][]string{}
	years, _ := d.List(ctx, user, from)
	for _, y := range years {
		in, _ := d.List(ctx, user, y.ID)
		for _, n := range in {
			tree[y.Name] = append(tree[y.Name], n.Name)
			if n.Name == "IMG_1.jpg" && n.Mtime != time.Date(2023, 6, 1, 10, 0, 0, 0, time.UTC).UnixMilli() {
				t.Fatalf("its date: %d", n.Mtime)
			}
		}
	}
	want := map[string][]string{"2019": {"OLD.jpg"}, "2023": {"IMG_1.jpg", "passwd.jpg"}, "2024": {"IMG_2.heic", "IMG_2.mov"}, "No date": {"scan.png"}}
	for y := range tree {
		slices.Sort(tree[y])
	}
	if b, w := mustJSON(tree), mustJSON(want); b != w {
		t.Fatalf("by year, where it was taken:\n%s\nwant\n%s", b, w)
	}
	favs, _ := d.Favorites(ctx, user, 10)
	if len(favs) != 1 || favs[0].Name != "IMG_1.jpg" {
		t.Fatalf("the heart stays: %v", favs)
	}
	albums, _ := d.Albums(ctx, user)
	if len(albums) != 1 || albums[0].Name != "Trip" || albums[0].Count != 2 {
		t.Fatalf("Trip with what came of it, not the empty one: %+v", albums)
	}

	// Again: nothing brought twice, the album not made twice.
	if err := m.Immich(ctx, user, root, f.URL+"/api", immichKey, ImmichAll); err != nil {
		t.Fatal(err)
	}
	j = wait(t, m, user)
	if j.State != "done" || j.Files != 0 || j.Had != 6 || j.Folder != from {
		t.Fatalf("the second time: %+v", j)
	}
	if n := len(f.took()); n != 6 {
		t.Fatalf("downloaded again: %d", n)
	}
	albums, _ = d.Albums(ctx, user)
	if len(albums) != 1 || albums[0].Count != 2 {
		t.Fatalf("one Trip still: %+v", albums)
	}
	years, _ = d.List(ctx, user, from)
	for _, y := range years {
		in, _ := d.List(ctx, user, y.ID)
		for _, n := range in {
			if strings.Contains(n.Name, "(2)") {
				t.Fatalf("a copy: %s/%s", y.Name, n.Name)
			}
		}
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// Albums and the people's names are asked for at the start (the owner, 2026-12-09): left out, no album is
// made, Immich is not asked about faces and nobody is named. The photos come all the same.
func TestImmichLeavesOutTheAlbumsAndNamesNotWanted(t *testing.T) {
	f := newFakeImmich(t)
	m, d, user, root := setup(t)
	ctx := context.Background()
	if err := m.Immich(ctx, user, root, f.URL, immichKey, ImmichWhat{}); err != nil {
		t.Fatal(err)
	}
	j := wait(t, m, user)
	if j.State != "done" || j.Files != 6 || j.Named != 0 {
		t.Fatalf("%+v", j)
	}
	f.mu.Lock()
	asked := f.faces
	f.mu.Unlock()
	if asked != 0 {
		t.Fatalf("faces asked %d times", asked)
	}
	if albums, _ := d.Albums(ctx, user); len(albums) != 0 {
		t.Fatalf("no albums: %v", albums)
	}
	// Only the albums: they come, and still no names.
	f2 := newFakeImmich(t)
	m2, d2, user2, root2 := setup(t)
	if err := m2.Immich(ctx, user2, root2, f2.URL, immichKey, ImmichWhat{Albums: true}); err != nil {
		t.Fatal(err)
	}
	if j := wait(t, m2, user2); j.State != "done" || j.Named != 0 {
		t.Fatalf("%+v", j)
	}
	if albums, _ := d2.Albums(ctx, user2); len(albums) != 1 {
		t.Fatalf("the album: %v", albums)
	}
}

// The people named in Immich are named here (ADR 0057): each name goes to the face found in its place; with
// a key that may not read faces, a name goes to a photo's one face when it has one name. Not the ones hidden
// in Immich, nor those it has no name for.
func TestImmichsPeopleComeAlongByName(t *testing.T) {
	for _, noFaces := range []bool{false, true} {
		f := newFakeImmich(t)
		f.noFaces = noFaces
		m, d, user, root := setup(t)
		ctx := context.Background()
		if err := m.Immich(ctx, user, root, f.URL, immichKey, ImmichAll); err != nil {
			t.Fatal(err)
		}
		j := wait(t, m, user)
		if j.State != "done" || j.Named != 2 {
			t.Fatalf("faces readable %v: %+v", !noFaces, j)
		}
		f.mu.Lock()
		asked := f.faces
		f.mu.Unlock()
		// Readable, once a photo with someone named; not, it stops asking once refused (two may be on
		// their way at once by then).
		if (!noFaces && asked != 2) || (noFaces && (asked < 1 || asked > 2)) {
			t.Fatalf("faces asked %d times, readable %v", asked, !noFaces)
		}
		photos := map[string]drive.Node{}
		years, _ := d.List(ctx, user, j.Folder)
		for _, y := range years {
			in, _ := d.List(ctx, user, y.ID)
			for _, n := range in {
				photos[n.Name] = n
			}
		}
		face := func(seed uint64, box [4]float64) drive.FoundFace {
			v := make([]float32, drive.FaceSize)
			v[seed%drive.FaceSize] = 1
			return drive.FoundFace{Box: box, Score: 0.9, Embedding: v}
		}
		left, right, below := [4]float64{0.11, 0.1, 0.19, 0.3}, [4]float64{0.6, 0.12, 0.2, 0.28}, [4]float64{0.1, 0.62, 0.2, 0.3}
		// Three faces found here: Alice, the one Immich has no name for, and the one hidden in Immich. Alice's
		// name goes to hers by its place, the hidden one's to nobody; without places, to none of them, as it
		// cannot be told whose it is.
		if err := d.SaveFaces(ctx, photos["IMG_1.jpg"], []drive.FoundFace{face(3, below), face(1, left), face(4, right)}); err != nil {
			t.Fatal(err)
		}
		if err := d.SaveFaces(ctx, photos["passwd.jpg"], []drive.FoundFace{face(2, right)}); err != nil {
			t.Fatal(err)
		}
		people, err := d.People(ctx, user, true)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, p := range people {
			got = append(got, p.Name)
		}
		slices.Sort(got)
		if want := map[bool]string{false: "Alice,Bob", true: "Bob"}[noFaces]; strings.Join(got, ",") != want {
			t.Fatalf("faces readable %v: %v, want %s", !noFaces, got, want)
		}
		if !noFaces {
			alice := people[slices.IndexFunc(people, func(p drive.Person) bool { return p.Name == "Alice" })]
			n, box, err := d.Face(ctx, user, alice.CoverID)
			if err != nil || n.ID != photos["IMG_1.jpg"].ID || box != left {
				t.Fatalf("Alice's is the face on the left: %v %v %v", n.Name, box, err)
			}
		}
		// Again: the names kept, not doubled.
		if err := m.Immich(ctx, user, root, f.URL, immichKey, ImmichAll); err != nil {
			t.Fatal(err)
		}
		if j := wait(t, m, user); j.State != "done" || j.Had != 6 || j.Named != 2 {
			t.Fatalf("again: %+v", j)
		}
		if again, _ := d.People(ctx, user, true); len(again) != len(people) {
			t.Fatalf("again: %+v", again)
		}
	}
}

// It comes fast, and it is seen to come (the owner, 2026-12-09): four originals at a time; the bytes of one
// counted as they come, not only at its end; one broken halfway taken back and left out; those there already
// leave the total, so that how far goes by what comes. Two of one name in a year are each found again.
func TestImmichComesFourAtATimeAndIsSeenToCome(t *testing.T) {
	tellEvery = 1
	defer func() { tellEvery = 256 << 10 }()
	f := newFakeImmich(t)
	hold := make(chan struct{})
	f.hold, f.twin = hold, true
	release := sync.OnceFunc(func() { close(hold) })
	t.Cleanup(release) // before the server is closed, also when the test fails: it waits for IMG_1
	m, d, user, root := setup(t)
	ctx := context.Background()
	if err := m.Immich(ctx, user, root, f.URL, immichKey, ImmichAll); err != nil {
		t.Fatal(err)
	}
	others := int64(len("photo2") + len("moving") + len("climber") + len("nodate") + len("archived") + len("another one"))
	deadline := time.Now().Add(10 * time.Second)
	for {
		j := m.Status(user)
		if j.Files == 6 && j.Bytes == others+3 {
			break // the six others in, and IMG_1's first 3 bytes counted while it is still coming
		}
		if time.Now().After(deadline) {
			t.Fatalf("not seen coming: %+v", j)
		}
		time.Sleep(10 * time.Millisecond)
	}
	release()
	j := wait(t, m, user)
	if j.State != "done" || j.Files != 7 || j.Bytes != others+5 || j.TotalBytes != others+5 {
		t.Fatalf("%+v", j)
	}
	f.mu.Lock()
	most := f.most
	f.mu.Unlock()
	if most < 2 || most > atOnce {
		t.Fatalf("at most %d at a time, want 2 to %d", most, atOnce)
	}
	var in2023 []string
	years, _ := d.List(ctx, user, j.Folder)
	for _, y := range years {
		if y.Name == "2023" {
			for _, n := range func() []drive.Node { l, _ := d.List(ctx, user, y.ID); return l }() {
				in2023 = append(in2023, n.Name)
			}
		}
	}
	slices.Sort(in2023)
	if strings.Join(in2023, ",") != "IMG_1 (2).jpg,IMG_1.jpg,passwd.jpg" {
		t.Fatalf("2023: %v", in2023)
	}

	// Again: all there already, the twin too; nothing to come, so nothing in the total.
	f.mu.Lock()
	f.hold = nil
	f.mu.Unlock()
	if err := m.Immich(ctx, user, root, f.URL, immichKey, ImmichAll); err != nil {
		t.Fatal(err)
	}
	j = wait(t, m, user)
	if j.State != "done" || j.Files != 0 || j.Had != 7 || j.TotalBytes != 0 || j.Bytes != 0 {
		t.Fatalf("again: %+v", j)
	}
}

func TestImmichTakesBackTheBytesOfOneBrokenHalfway(t *testing.T) {
	tellEvery = 1
	defer func() { tellEvery = 256 << 10 }()
	f := newFakeImmich(t)
	f.cut = true
	m, d, user, root := setup(t)
	if err := m.Immich(context.Background(), user, root, f.URL, immichKey, ImmichAll); err != nil {
		t.Fatal(err)
	}
	j := wait(t, m, user)
	others := int64(len("photo2") + len("moving") + len("climber") + len("nodate") + len("archived"))
	if j.State != "done" || j.Files != 5 || j.Skipped != 1 || j.Bytes != others || j.TotalBytes != others {
		t.Fatalf("%+v", j)
	}
	if favs, _ := d.Favorites(context.Background(), user, 10); len(favs) != 0 {
		t.Fatalf("the broken one is not there: %v", favs)
	}
}

func TestUnnumbered(t *testing.T) {
	for in, want := range map[string]string{"IMG_1 (2).jpg": "IMG_1.jpg", "IMG_1.jpg": "IMG_1.jpg", "a (12)": "a", ".bashrc (2)": ".bashrc", "x (y).jpg": "x (y).jpg", "(2).jpg": "(2).jpg"} {
		if got := unnumbered(in); got != want {
			t.Errorf("unnumbered(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestImmichsKeyGoesNowhereElse(t *testing.T) {
	var stolen atomic.Int32
	thief := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stolen.Add(1)
		w.Write([]byte("x"))
	}))
	defer thief.Close()
	f := newFakeImmich(t)
	f.elsewhere = strings.Replace(thief.URL, "127.0.0.1", "localhost", 1) // another host, as a redirect would name it
	m, d, user, root := setup(t)
	if err := m.Immich(context.Background(), user, root, f.URL, immichKey, ImmichAll); err != nil {
		t.Fatal(err)
	}
	j := wait(t, m, user)
	if stolen.Load() != 0 {
		t.Fatal("followed a redirect to another host, with the key")
	}
	if j.State != "done" || j.Files != 5 || j.Skipped != 1 {
		t.Fatalf("the one sent elsewhere is skipped: %+v", j)
	}
	_ = d
	for _, s := range []string{j.Error, mustJSON(j)} {
		if strings.Contains(s, immichKey) {
			t.Fatal("the key is in what is shown")
		}
	}
}

func TestImmichReachesNeitherThisServerNorTheLinkLocalOnes(t *testing.T) {
	f := newFakeImmich(t)
	m, _, user, root := setup(t)
	m.AllowLocal = false
	ctx := context.Background()
	if err := m.Immich(ctx, user, root, f.URL, immichKey, ImmichAll); !errors.Is(err, ErrForbidden) {
		t.Fatalf("127.0.0.1 is this server: %v", err)
	}
	if err := m.Immich(ctx, user, root, "http://169.254.169.254/", immichKey, ImmichAll); !errors.Is(err, ErrForbidden) {
		t.Fatalf("link-local: %v", err)
	}
	if err := m.Immich(ctx, user, root, "http://[::1]:2283", immichKey, ImmichAll); !errors.Is(err, ErrForbidden) {
		t.Fatalf("::1: %v", err)
	}
	for _, bad := range []string{"ftp://x/", "photos", "http://user:pw@host/", ""} {
		if err := m.Immich(ctx, user, root, bad, immichKey, ImmichAll); !errors.Is(err, ErrBadAddress) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if m.Status(user) != nil {
		t.Fatal("nothing started")
	}
}

func TestNotImmichIsSaid(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html>a blog</html>"))
	}))
	defer other.Close()
	m, _, user, root := setup(t)
	if err := m.Immich(context.Background(), user, root, other.URL, immichKey, ImmichAll); !errors.Is(err, ErrNotImmich) {
		t.Fatalf("%v", err)
	}
}

// Stopped, it stays stopped, and nothing comes after (the owner, 2026-12-12: "I stopped it, and it brought
// them all in again from the start"). The file half come is not kept. Run again, only what is missing comes:
// none twice.
func TestImmichStoppedStaysStoppedAndAgainBringsOnlyWhatIsMissing(t *testing.T) {
	tellEvery = 1
	defer func() { tellEvery = 256 << 10 }()
	f := newFakeImmich(t)
	hold := make(chan struct{})
	f.hold = hold
	release := sync.OnceFunc(func() { close(hold) })
	t.Cleanup(release)
	m, d, user, root := setup(t)
	ctx := context.Background()
	if err := m.Immich(ctx, user, root, f.URL, immichKey, ImmichAll); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for j := m.Status(user); j.Files < 5 || j.Bytes < 3; j = m.Status(user) {
		if time.Now().After(deadline) {
			t.Fatalf("not coming: %+v", j)
		}
		time.Sleep(10 * time.Millisecond)
	}
	m.Stop(user)
	j := wait(t, m, user)
	release() // IMG_1 may go on now: it must not come in
	if j.State != "stopped" {
		t.Fatalf("%+v", j)
	}
	files := func() map[string]int {
		got := map[string]int{}
		years, _ := d.List(ctx, user, j.Folder)
		for _, y := range years {
			in, _ := d.List(ctx, user, y.ID)
			for _, n := range in {
				got[y.Name+"/"+n.Name]++
			}
		}
		return got
	}
	time.Sleep(200 * time.Millisecond)
	after := files()
	if len(after) != j.Files || after["2023/IMG_1.jpg"] != 0 {
		t.Fatalf("after the stop: %v, the job said %d", after, j.Files)
	}
	if s := m.Status(user); s.State != "stopped" || s.Files != j.Files {
		t.Fatalf("it went on: %+v", s)
	}
	// Again: what came stays, as there already; only what is missing comes.
	f.mu.Lock()
	f.hold = nil
	f.downloads = nil
	f.mu.Unlock()
	if err := m.Immich(ctx, user, root, f.URL, immichKey, ImmichAll); err != nil {
		t.Fatal(err)
	}
	again := wait(t, m, user)
	if again.State != "done" || again.Had != j.Files || again.Files != 6-j.Files {
		t.Fatalf("again: %+v (first %d)", again, j.Files)
	}
	for name, n := range files() {
		if n != 1 || strings.Contains(name, "(") {
			t.Fatalf("twice: %v", files())
		}
	}
	if got := len(f.took()); got != 6-j.Files {
		t.Fatalf("downloaded again: %v", f.took())
	}
}

// Immich can leave a file's size out. Run again, those there already are found by asking Immich for the
// size of the one of that name, not brought again as "name (2)" at every run.
func TestImmichWithoutSizesFindsWhatIsThereAlready(t *testing.T) {
	f := newFakeImmich(t)
	f.noSizes = true
	m, d, user, root := setup(t)
	ctx := context.Background()
	if err := m.Immich(ctx, user, root, f.URL, immichKey, ImmichAll); err != nil {
		t.Fatal(err)
	}
	if j := wait(t, m, user); j.State != "done" || j.Files != 6 {
		t.Fatalf("%+v", j)
	}
	f.mu.Lock()
	f.downloads, f.sized = nil, 0
	f.mu.Unlock()
	if err := m.Immich(ctx, user, root, f.URL, immichKey, ImmichAll); err != nil {
		t.Fatal(err)
	}
	j := wait(t, m, user)
	if j.State != "done" || j.Files != 0 || j.Had != 6 {
		t.Fatalf("again: %+v", j)
	}
	f.mu.Lock()
	sized := f.sized
	f.mu.Unlock()
	if got := f.took(); len(got) != 0 || sized != 6 {
		t.Fatalf("downloaded again %v, sizes asked %d", got, sized)
	}
	years, _ := d.List(ctx, user, j.Folder)
	for _, y := range years {
		in, _ := d.List(ctx, user, y.ID)
		for _, n := range in {
			if strings.Contains(n.Name, "(") {
				t.Fatalf("twice: %s/%s", y.Name, n.Name)
			}
		}
	}
}

// Photos and videos are asked for at the start too (the owner, 2026-12-12): only the photos, only the videos,
// and neither is said at once, before anything starts.
func TestImmichBringsOnlyThePhotosOrOnlyTheVideos(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		what  ImmichWhat
		files int
	}{{ImmichWhat{NoVideos: true}, 5}, {ImmichWhat{NoPhotos: true}, 1}, {ImmichWhat{}, 6}} {
		f := newFakeImmich(t)
		f.video = "nd"
		m, d, user, root := setup(t)
		if err := m.Immich(ctx, user, root, f.URL, immichKey, c.what); err != nil {
			t.Fatal(err)
		}
		j := wait(t, m, user)
		if j.State != "done" || j.Files != c.files || j.Total != c.files {
			t.Fatalf("%+v: %+v", c.what, j)
		}
		found, _ := d.Search(ctx, user, "scan", 10)
		if video := len(found) == 1; video == c.what.NoVideos {
			t.Fatalf("%+v: the video found %v", c.what, found)
		}
		clip, _ := d.Search(ctx, user, "IMG_2.mov", 10)
		if gotClip := len(clip) == 1; gotClip == c.what.NoPhotos {
			t.Fatalf("%+v: live photo clip found %v, want %v", c.what, gotClip, !c.what.NoPhotos)
		}
	}
	f := newFakeImmich(t)
	m, _, user, root := setup(t)
	if err := m.Immich(ctx, user, root, f.URL, immichKey, ImmichWhat{NoPhotos: true, NoVideos: true}); !errors.Is(err, ErrImmichNothing) {
		t.Fatalf("neither: %v", err)
	}
}
