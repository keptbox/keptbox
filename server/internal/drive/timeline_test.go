package drive_test

import (
	"slices"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func (e *env) timeline(user string) []drive.TimelineMonth {
	e.t.Helper()
	got, err := e.d.Timeline(e.ctx, user, drive.BrowseQuery{Category: "images", NoHidden: true})
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

func monthsOf(all []drive.TimelineMonth) (out []string) {
	for _, m := range all {
		out = append(out, m.Month)
	}
	return out
}

// The months together are the list Photos shows, in its order: a photo missing here would never be seen on the phone.
func TestTimelineIsTheWholeListByMonth(t *testing.T) {
	e := setup(t)
	for name, taken := range map[string]string{"a.jpg": "2026:05:31 23:59:59", "b.jpg": "2026:06:01 00:00:00", "c.jpg": "2026:06:20 10:00:00", "d.jpg": "2019:01:02 10:00:00"} {
		e.upload(e.root, name, drive.PhotoTaken(taken)+name, "")
	}
	e.upload(e.root, ".hidden.jpg", drive.PhotoTaken("2026:06:01 00:00:00")+"h", "")
	e.upload(e.root, "note.txt", "not a photo", "")
	gone := e.upload(e.root, "gone.jpg", drive.PhotoTaken("2026:06:02 00:00:00")+"g", "")
	e.readPhotos()
	if err := e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}
	got := e.timeline(e.user.ID)
	if !slices.Equal(monthsOf(got), []string{"2026-06", "2026-05", "2019-01"}) || got[0].Count != 2 {
		t.Fatalf("%+v", got)
	}
	var ids, listed []string
	for _, m := range got {
		files, err := e.d.TimelineFiles(e.ctx, m)
		if err != nil || len(files) != m.Count {
			t.Fatal(files, err)
		}
		for _, f := range files {
			ids = append(ids, f.ID)
		}
	}
	list, _, err := e.d.BrowsePage(e.ctx, e.user.ID, drive.BrowseQuery{Category: "images", Sort: "taken", NoHidden: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range list {
		listed = append(listed, f.ID)
	}
	if !slices.Equal(ids, listed) {
		t.Fatalf("the months have %v, the list %v", ids, listed)
	}
}

// A month's tag changes with anything a tile shows, and only that month's.
func TestTimelineTagSaysThatAMonthChanged(t *testing.T) {
	e := setup(t)
	a := e.upload(e.root, "a.jpg", drive.PhotoTaken("2026:05:10 10:00:00")+"a", "")
	b := e.upload(e.root, "b.jpg", drive.PhotoTaken("2026:06:10 10:00:00")+"b", "")
	e.readPhotos()
	tag := func(month string) string {
		t.Helper()
		all := e.timeline(e.user.ID)
		i := slices.IndexFunc(all, func(m drive.TimelineMonth) bool { return m.Month == month })
		if i < 0 {
			return ""
		}
		return all[i].Tag
	}
	may, june := tag("2026-05"), tag("2026-06")
	if may == "" || may != tag("2026-05") {
		t.Fatal("the same list has another tag")
	}
	changed := func(what string) {
		t.Helper()
		now := tag("2026-06")
		if now == june {
			t.Errorf("%s: the tag stayed", what)
		}
		june = now
		if tag("2026-05") != may {
			t.Errorf("%s: the tag of another month changed", what)
		}
	}
	if err := e.d.SetFavorite(e.ctx, e.user.ID, b.ID, true); err != nil {
		t.Fatal(err)
	}
	changed("a favorite")
	name := "other.jpg"
	_, err := e.d.Update(e.ctx, e.user.ID, b.ID, b.Rev, drive.Change{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	changed("a new name")
	e.readPhotos()
	june = tag("2026-06")
	c := e.upload(e.root, "c.jpg", drive.PhotoTaken("2026:06:11 10:00:00")+"c", "")
	e.readPhotos()
	changed("a photo more")
	if err := e.d.Trash(e.ctx, e.user.ID, c.ID, c.Rev); err != nil {
		t.Fatal(err)
	}
	changed("one in the trash")
	if err := e.d.Trash(e.ctx, e.user.ID, a.ID, a.Rev); err != nil {
		t.Fatal(err)
	}
	if tag("2026-05") != "" {
		t.Error("a month with nothing left is still there")
	}
}

// Nobody sees anyone else's.
func TestTimelineIsOnesOwn(t *testing.T) {
	e := setup(t)
	e.upload(e.root, "a.jpg", "a", "")
	if got := e.timeline(addUser(t, e, "bob").ID); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}
