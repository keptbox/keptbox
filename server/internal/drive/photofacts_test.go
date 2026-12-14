package drive_test

import (
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func (e *env) memories(month, day, year int) []string {
	e.t.Helper()
	found, err := e.d.OnThisDay(e.ctx, e.user.ID, month, day, year, 50)
	if err != nil {
		e.t.Fatal(err)
	}
	out := []string{}
	for _, m := range found {
		out = append(out, m.Node.Name)
	}
	return out
}

func (e *env) readPhotos() int {
	e.t.Helper()
	n, err := e.d.IndexPhotos(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestOnThisDay(t *testing.T) {
	e := setup(t)
	e.upload(e.root, "two-years.jpg", drive.PhotoTaken("2024:11:07 10:00:00"), "")
	e.upload(e.root, "five-years.jpg", drive.PhotoTaken("2021:11:07 10:00:00"), "")
	e.upload(e.root, "other-day.jpg", drive.PhotoTaken("2024:11:08 10:00:00"), "")
	e.upload(e.root, "this-year.jpg", drive.PhotoTaken("2026:11:07 10:00:00"), "")
	gone := e.upload(e.root, "trashed.jpg", drive.PhotoTaken("2023:11:07 10:00:00"), "")
	e.upload(e.root, "not-a-photo.txt", drive.PhotoTaken("2023:11:07 10:00:00"), "")
	if n := e.readPhotos(); n != 5 {
		t.Fatalf("read %d", n)
	}
	if n := e.readPhotos(); n != 0 {
		t.Fatalf("read %d again", n)
	}
	if err := e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}
	got := e.memories(11, 7, 2026)
	if len(got) != 2 || got[0] != "two-years.jpg" || got[1] != "five-years.jpg" {
		t.Fatalf("%v", got)
	}
	if got := e.memories(12, 25, 2026); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	if others, err := e.d.OnThisDay(e.ctx, "someone-else", 11, 7, 2026, 50); err != nil || len(others) != 0 {
		t.Fatalf("another user: %v %v", others, err)
	}
}

func TestPhotoPlaces(t *testing.T) {
	e := setup(t)
	n := e.upload(e.root, "a.jpg", drive.PhotoTaken("2024:11:07 10:00:00"), "")
	e.upload(e.root, "plain.jpg", "not really a jpeg", "")
	e.readPhotos()
	places, err := e.d.PhotoPlaces(e.ctx, e.user.ID, 10)
	if err != nil || len(places) != 1 || places[0].ID != n.ID || places[0].Lat < 41 {
		t.Fatalf("%+v %v", places, err)
	}
	if others, _ := e.d.PhotoPlaces(e.ctx, "someone-else", 10); len(others) != 0 {
		t.Fatalf("another user: %+v", others)
	}
	// The newest first, whatever the order they came in (K914).
	old := e.upload(e.root, "old.jpg", drive.PhotoTaken("2019:01:02 10:00:00"), "")
	recent := e.upload(e.root, "recent.jpg", drive.PhotoTaken("2026:03:04 10:00:00"), "")
	e.readPhotos()
	places, err = e.d.PhotoPlaces(e.ctx, e.user.ID, 10)
	if err != nil || len(places) != 3 || places[0].ID != recent.ID || places[1].ID != n.ID || places[2].ID != old.ID {
		t.Fatalf("not newest first: %+v %v", places, err)
	}
}

// Lists say how long a video runs once it has been read, and say nothing for anything else.
func TestVideoDurationsInLists(t *testing.T) {
	e := setup(t)
	v := e.upload(e.root, "clip.mp4", drive.VideoOf(83500), "")
	mov := e.upload(e.root, "Clip.MOV", drive.VideoOf(2000), "")
	broken := e.upload(e.root, "broken.mp4", "not a video", "")
	photo := e.upload(e.root, "a.jpg", drive.PhotoTaken("2024:11:07 10:00:00"), "")
	before, _ := e.d.WithDurations(e.ctx, []drive.Node{v})
	if before[0].DurationMs != nil {
		t.Fatal("a duration before the video was read")
	}
	if n := e.readPhotos(); n != 4 {
		t.Fatalf("read %d", n)
	}
	got, err := e.d.WithDurations(e.ctx, []drive.Node{photo, v, broken, mov})
	if err != nil {
		t.Fatal(err)
	}
	ms := func(n drive.Node) int64 {
		if n.DurationMs == nil {
			return -1
		}
		return *n.DurationMs
	}
	if ms(got[0]) != -1 || ms(got[1]) != 83500 || ms(got[2]) != -1 || ms(got[3]) != 2000 {
		t.Fatalf("%d %d %d %d", ms(got[0]), ms(got[1]), ms(got[2]), ms(got[3]))
	}
	// A new revision is not the old one's length.
	nv := e.upload(e.root, "clip.mp4", drive.VideoOf(1000), "replace")
	if nv.ID != v.ID {
		t.Fatal("not the same file")
	}
	if again, _ := e.d.WithDurations(e.ctx, []drive.Node{nv}); ms(again[0]) != -1 {
		t.Fatalf("stale duration %d", ms(again[0]))
	}
	e.readPhotos()
	if again, _ := e.d.WithDurations(e.ctx, []drive.Node{nv}); ms(again[0]) != 1000 {
		t.Fatalf("after reading again: %d", ms(again[0]))
	}
}

// Photos and videos in the order they were taken, whenever they arrived; a file that says nothing
// goes by its own date. On this day shows both.
func TestBrowseByDateTaken(t *testing.T) {
	e := setup(t)
	e.upload(e.root, "old.jpg", drive.PhotoTaken("2021:03:01 10:00:00"), "")
	e.upload(e.root, "newer.jpg", drive.PhotoTaken("2024:03:01 10:00:00"), "")
	e.upload(e.root, "clip.mp4", drive.VideoMade(1672531200), "") // 2023
	e.upload(e.root, "plain.txt", "says nothing", "")
	e.readPhotos()
	list, err := e.d.Browse(e.ctx, e.user.ID, drive.BrowseQuery{Sort: "taken", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range list {
		got = append(got, n.Name)
	}
	if strings.Join(got, " ") != "plain.txt newer.jpg clip.mp4 old.jpg" {
		t.Fatalf("%v", got)
	}
	filled, _ := e.d.WithDurations(e.ctx, list)
	if filled[0].TakenAt != nil || filled[1].TakenAt == nil || filled[2].TakenAt == nil || *filled[2].TakenAt != 1672531200000 {
		t.Fatalf("%+v", filled)
	}
	// On this day shows videos too (2026-11-12): the clip was made on 1 January 2023.
	if got := e.memories(1, 1, 2026); len(got) != 1 || got[0] != "clip.mp4" {
		t.Fatalf("the video is not among the memories: %v", got)
	}
	if got := e.memories(1, 2, 2026); len(got) != 0 {
		t.Fatalf("on another day: %v", got)
	}
}

// A date in the name counts when the file itself has none, and only then.
func TestNameDatesOrderThePhotos(t *testing.T) {
	e := setup(t)
	e.write("IMG-20190305-WA0001.jpg", "a jpeg that WhatsApp stripped of everything")
	e.write("Screenshot_20200102-101500.png", "a screenshot")
	e.write("no-date-at-all.jpg", "nothing to go by")
	e.scan()
	if _, err := e.d.IndexPhotos(e.ctx); err != nil {
		t.Fatal(err)
	}
	items, _, err := e.d.BrowsePage(e.ctx, e.user.ID, drive.BrowseQuery{Sort: "taken", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	items, err = e.d.WithDurations(e.ctx, items)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*int64{}
	var order []string
	for _, n := range items {
		got[n.Name] = n.TakenAt
		order = append(order, n.Name)
	}
	wants := map[string]time.Time{
		"IMG-20190305-WA0001.jpg":        time.Date(2019, 3, 5, 12, 0, 0, 0, time.UTC),
		"Screenshot_20200102-101500.png": time.Date(2020, 1, 2, 10, 15, 0, 0, time.UTC),
	}
	for name, want := range wants {
		if got[name] == nil || *got[name] != want.UnixMilli() {
			t.Errorf("%s: %v, want %v", name, got[name], want)
		}
	}
	if got["no-date-at-all.jpg"] != nil {
		t.Errorf("a date out of nothing: %v", *got["no-date-at-all.jpg"])
	}
	if len(order) != 3 || order[0] != "no-date-at-all.jpg" || order[1] != "Screenshot_20200102-101500.png" || order[2] != "IMG-20190305-WA0001.jpg" {
		t.Errorf("order: %v", order)
	}
}

// One list for the Photos page (K1704): a folder left out of it is out of Photos, Videos, the map and On
// this day; the files stay where they are.
func TestPhotosPageLeavesOutAFolder(t *testing.T) {
	e := setup(t)
	chats := e.mkdir(e.root, "WhatsApp")
	e.upload(e.root, "mine.jpg", drive.PhotoTaken("2024:11:07 10:00:00"), "")
	e.upload(e.mkdir(chats, "Images"), "sticker.jpg", drive.PhotoTaken("2023:11:07 10:00:00"), "")
	e.upload(chats, "clip.mp4", drive.VideoOf(2000), "")
	e.readPhotos()
	browse := func(category string) []string {
		t.Helper()
		list, err := e.d.Browse(e.ctx, e.user.ID, drive.BrowseQuery{Category: category, Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, n := range list {
			out = append(out, n.Name)
		}
		return out
	}
	places := func() int {
		p, err := e.d.PhotoPlaces(e.ctx, e.user.ID, 10)
		if err != nil {
			t.Fatal(err)
		}
		return len(p)
	}
	if len(browse(drive.CategoryImages)) != 2 || len(browse(drive.CategoryVideos)) != 1 || len(e.memories(11, 7, 2026)) != 2 || places() != 2 {
		t.Fatalf("before: %v %v %v %d", browse(drive.CategoryImages), browse(drive.CategoryVideos), e.memories(11, 7, 2026), places())
	}

	got, err := e.d.SetTypeExclusions(e.ctx, e.user.ID, drive.CategoryMedia, []string{chats.ID})
	if err != nil || len(got) != 1 || got[0].ID != chats.ID {
		t.Fatalf("set: %+v %v", got, err)
	}
	if got := browse(drive.CategoryImages); len(got) != 1 || got[0] != "mine.jpg" {
		t.Fatalf("Photos, with what is inside it too: %v", got)
	}
	if got := browse(drive.CategoryVideos); len(got) != 0 {
		t.Fatalf("Videos: %v", got)
	}
	if got := e.memories(11, 7, 2026); len(got) != 1 || got[0] != "mine.jpg" {
		t.Fatalf("On this day: %v", got)
	}
	if n := places(); n != 1 {
		t.Fatalf("the map: %d", n)
	}
	if got := browse(""); len(got) != 3 {
		t.Fatalf("the files stay for the rest: %v", got)
	}
	for _, c := range []string{drive.CategoryImages, drive.CategoryVideos, drive.CategoryMedia} {
		if list, err := e.d.TypeExclusions(e.ctx, e.user.ID, c); err != nil || len(list) != 1 {
			t.Fatalf("%s says: %+v %v", c, list, err)
		}
	}
	// One left out of Photos alone, as the web's tab did before: the page's list says it too.
	other := e.mkdir(e.root, "Screenshots")
	if _, err := e.d.SetTypeExclusions(e.ctx, e.user.ID, drive.CategoryImages, []string{chats.ID, other.ID}); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.d.TypeExclusions(e.ctx, e.user.ID, drive.CategoryMedia); len(list) != 2 {
		t.Fatalf("either: %+v", list)
	}
	if _, err := e.d.SetTypeExclusions(e.ctx, e.user.ID, drive.CategoryMedia, nil); err != nil {
		t.Fatal(err)
	}
	if len(browse(drive.CategoryImages)) != 2 || len(browse(drive.CategoryVideos)) != 1 || places() != 2 {
		t.Fatal("taken back: all of it again")
	}
}
