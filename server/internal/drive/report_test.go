package drive_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func TestCategory(t *testing.T) {
	for _, c := range []struct{ mime, name, want string }{
		{"image/png", "a.png", drive.CategoryImages},
		{"", "photo.JPG", drive.CategoryImages},
		{"video/mp4", "a.mp4", drive.CategoryVideos},
		{"", "film.mkv", drive.CategoryVideos},
		{"audio/mpeg", "a.mp3", drive.CategoryAudio},
		{"application/pdf", "a.pdf", drive.CategoryDocuments},
		{"text/plain; charset=utf-8", "notes.txt", drive.CategoryDocuments},
		{"application/zip", "report.docx", drive.CategoryDocuments}, // an Office file is a zip inside
		{"application/zip", "a.zip", drive.CategoryArchives},
		{"application/octet-stream", "a.rar", drive.CategoryArchives},
		{"application/octet-stream", "app.apk", drive.CategoryOther},
		{"", "no-extension", drive.CategoryOther},
	} {
		if got := drive.Category(c.mime, c.name); got != c.want {
			t.Errorf("Category(%q, %q) = %q, want %q", c.mime, c.name, got, c.want)
		}
	}
}

// Files in the trash, and files inside a trashed folder, are neither listed
// nor counted as live; they are counted as the trash.
func TestBrowseAndReportLeaveOutTheTrash(t *testing.T) {
	e := setup(t)
	photos := e.mkdir(e.root, "Photos")
	sub := e.mkdir(photos, "2026")
	e.upload(photos, "a.png", strings.Repeat("a", 100), "")
	e.upload(sub, "b.png", strings.Repeat("b", 300), "")
	e.upload(e.root, "notes.txt", strings.Repeat("n", 50), "")
	gone := e.upload(e.root, "gone.png", strings.Repeat("g", 1000), "")
	old := e.mkdir(e.root, "Old")
	e.upload(old, "inside.png", strings.Repeat("i", 2000), "")
	if err := e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}
	if err := e.d.Trash(e.ctx, e.user.ID, old.ID, old.Rev); err != nil {
		t.Fatal(err)
	}

	images, err := e.d.Browse(e.ctx, e.user.ID, drive.BrowseQuery{Category: drive.CategoryImages, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 2 {
		t.Fatalf("images: %+v", images)
	}
	if limited, _ := e.d.Browse(e.ctx, e.user.ID, drive.BrowseQuery{Category: drive.CategoryImages, Limit: 1}); len(limited) != 1 {
		t.Fatalf("limit: %d", len(limited))
	}

	r, err := e.d.Report(e.ctx, e.user.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]drive.CategoryUsage{}
	for _, c := range r.Categories {
		by[c.Category] = c
	}
	if c := by[drive.CategoryImages]; c.Files != 2 || c.Bytes != 400 {
		t.Fatalf("images: %+v", c)
	}
	if c := by[drive.CategoryDocuments]; c.Files != 1 || c.Bytes != 50 {
		t.Fatalf("documents: %+v", c)
	}
	if r.TrashBytes != 3000 {
		t.Fatalf("trash: %d", r.TrashBytes)
	}
	if len(r.LargestFiles) != 2 || r.LargestFiles[0].Name != "b.png" || r.LargestFiles[1].Name != "a.png" {
		t.Fatalf("largest: %+v", r.LargestFiles)
	}
	// A folder counts what is below it, at any depth.
	if len(r.LargestFolders) != 2 || r.LargestFolders[0].Node.ID != photos.ID || r.LargestFolders[0].Bytes != 400 || r.LargestFolders[1].Node.ID != sub.ID {
		t.Fatalf("folders: %+v", r.LargestFolders)
	}
}

func TestActivityIsNewestFirstAndKeepsPurgedItems(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "a.txt", "x", "")
	if err := e.d.Trash(e.ctx, e.user.ID, f.ID, f.Rev); err != nil {
		t.Fatal(err)
	}
	if err := e.purge(f.ID); err != nil {
		t.Fatal(err)
	}
	k := e.upload(e.root, "kept.txt", "y", "")
	items, err := e.d.Activity(e.ctx, e.user.ID, 0, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("items: %+v", items)
	}
	if items[0].Op != "create" || items[0].Node == nil || items[0].Node.ID != k.ID {
		t.Fatalf("newest: %+v", items[0])
	}
	if items[1].Op != "purge" || items[1].Node != nil {
		t.Fatalf("purged: %+v", items[1])
	}
	if items[0].At == 0 {
		t.Fatal("no time")
	}
}

// A page at a time: the next starts where the last ended, with nothing twice and nothing left out.
func TestActivityComesAPageAtATime(t *testing.T) {
	e := setup(t)
	for i := range 7 {
		e.upload(e.root, fmt.Sprintf("f%d.txt", i), "x", "")
	}
	all, err := e.d.Activity(e.ctx, e.user.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var paged []drive.ActivityEntry
	before := int64(0)
	for {
		page, err := e.d.Activity(e.ctx, e.user.ID, before, 3)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		paged = append(paged, page...)
		before = page[len(page)-1].Seq
	}
	if len(paged) != len(all) || len(all) < 7 {
		t.Fatalf("paged %d, all %d", len(paged), len(all))
	}
	for i := range all {
		if paged[i].Seq != all[i].Seq {
			t.Fatalf("entry %d: %d, want %d", i, paged[i].Seq, all[i].Seq)
		}
	}
}

// The clean-up list: every file, or some of them, largest or oldest first.
func TestBrowseFiltersAndSorts(t *testing.T) {
	e := setup(t)
	sub := e.mkdir(e.root, "Sub")
	small := e.upload(e.root, "small.png", strings.Repeat("s", 10), "")
	big := e.upload(sub, "big.zip", strings.Repeat("b", 1000), "")
	mid := e.upload(sub, "mid.png", strings.Repeat("m", 100), "")
	for _, c := range []struct {
		name string
		q    drive.BrowseQuery
		want []string
	}{
		{"all, largest first", drive.BrowseQuery{Sort: "size"}, []string{big.ID, mid.ID, small.ID}},
		{"minimum size is inclusive", drive.BrowseQuery{Sort: "size", MinSize: 100}, []string{big.ID, mid.ID}},
		{"one type", drive.BrowseQuery{Sort: "size", Category: drive.CategoryImages}, []string{mid.ID, small.ID}},
		{"type and size", drive.BrowseQuery{Sort: "size", Category: drive.CategoryImages, MinSize: 50}, []string{mid.ID}},
		{"not changed since long ago", drive.BrowseQuery{Sort: "size", ModifiedUntil: 1}, []string{}},
		{"not changed since now", drive.BrowseQuery{Sort: "size", ModifiedUntil: big.Mtime + 1000}, []string{big.ID, mid.ID, small.ID}},
		{"the limit counts what matches", drive.BrowseQuery{Sort: "size", Category: drive.CategoryImages, Limit: 1}, []string{mid.ID}},
	} {
		if c.q.Limit == 0 {
			c.q.Limit = 100
		}
		got, err := e.d.Browse(e.ctx, e.user.ID, c.q)
		if err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, n := range got {
			ids = append(ids, n.ID)
		}
		if !slices.Equal(ids, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, ids, c.want)
		}
	}
	if _, err := e.d.Browse(e.ctx, e.user.ID, drive.BrowseQuery{Sort: "x; DROP TABLE nodes", Limit: 1}); err == nil {
		t.Error("an unknown sort order must be refused")
	}
}

// A kind's list comes in parts in the order shown (the owner, 2026-12-06): by name as people read them
// (numbers by value, big and small letters alike), by type, smallest first, either way, each page cut after.
func TestBrowseByNameInParts(t *testing.T) {
	e := setup(t)
	sub := e.mkdir(e.root, "Sub")
	f10 := e.upload(e.root, "file 10.pdf", "aaaaaaaaaa", "")
	f2 := e.upload(sub, "file 2.txt", "aa", "")
	big := e.upload(e.root, "B notes.docx", "aaaaa", "")
	small := e.upload(sub, "a list.md", "a", "")
	e.upload(e.root, "song.mp3", "aaaa", "") // another kind: never in the list
	ids := func(q drive.BrowseQuery) ([]string, bool) {
		t.Helper()
		q.Category = drive.CategoryDocuments
		got, more, err := e.d.BrowsePage(e.ctx, e.user.ID, q)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, n := range got {
			out = append(out, n.ID)
		}
		return out, more
	}
	for _, c := range []struct {
		sort string
		want []string
	}{
		{"name", []string{small.ID, big.ID, f2.ID, f10.ID}},
		{"name-desc", []string{f10.ID, f2.ID, big.ID, small.ID}},
		{"type", []string{big.ID, small.ID, f10.ID, f2.ID}},
		{"type-desc", []string{f2.ID, f10.ID, small.ID, big.ID}},
		{"smallest", []string{small.ID, f2.ID, big.ID, f10.ID}},
	} {
		if got, more := ids(drive.BrowseQuery{Sort: c.sort, Limit: 10}); !slices.Equal(got, c.want) || more {
			t.Errorf("%s: got %v (more %v), want %v", c.sort, got, more, c.want)
		}
		// In parts of two: the same order, cut, and more after the first.
		first, more := ids(drive.BrowseQuery{Sort: c.sort, Limit: 2})
		second, after := ids(drive.BrowseQuery{Sort: c.sort, Limit: 2, Offset: 2})
		if !slices.Equal(append(first, second...), c.want) || !more || after {
			t.Errorf("%s in parts: %v (more %v) then %v (more %v)", c.sort, first, more, second, after)
		}
	}
	// Numbers by their value, zero first: the collator's own numeric order put "file-00" last (2026-12-06).
	var zeros []string
	for _, name := range []string{"file-03.txt", "file-00.txt", "file-02.txt", "file-01.txt", "file-010.txt"} {
		e.upload(sub, name, "z", "")
	}
	got, _, err := e.d.BrowsePage(e.ctx, e.user.ID, drive.BrowseQuery{Category: drive.CategoryDocuments, Sort: "name", Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range got {
		if strings.HasPrefix(n.Name, "file-") {
			zeros = append(zeros, n.Name)
		}
	}
	if want := []string{"file-00.txt", "file-01.txt", "file-02.txt", "file-03.txt", "file-010.txt"}; !slices.Equal(zeros, want) {
		t.Errorf("numbers: %v, want %v", zeros, want)
	}
	if got, more := ids(drive.BrowseQuery{Sort: "name", Limit: 2, Offset: 10}); len(got) != 0 || more {
		t.Errorf("past the end: %v %v", got, more)
	}
}

// Files of the same date or size (a folder uploaded at once) come in one order every time, by name the way
// the list goes, as the web and the app break such ties; in parts, none twice and none missed (2026-12-06:
// a selection of the rows shown took others than those seen).
func TestBrowseTiesByName(t *testing.T) {
	e := setup(t)
	for _, name := range []string{"c.pdf", "a.pdf", "d.pdf", "b.pdf"} {
		e.upload(e.root, name, "same", "")
	}
	if _, err := e.db.Exec(`UPDATE nodes SET mtime = 1700000000 WHERE kind = 'file'`); err != nil {
		t.Fatal(err)
	}
	names := func(sort string, offset int) []string {
		t.Helper()
		got, _, err := e.d.BrowsePage(e.ctx, e.user.ID, drive.BrowseQuery{Category: drive.CategoryDocuments, Sort: sort, Limit: 2, Offset: offset})
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, n := range got {
			out = append(out, n.Name)
		}
		return out
	}
	down, up := []string{"d.pdf", "c.pdf", "b.pdf", "a.pdf"}, []string{"a.pdf", "b.pdf", "c.pdf", "d.pdf"}
	for sort, want := range map[string][]string{"date": down, "": down, "size": down, "oldest": up, "smallest": up} {
		if got := append(names(sort, 0), names(sort, 2)...); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", sort, got, want)
		}
	}
}

// Only what the person can reach and could clean: the same content in the trash, in the vault or
// with someone else is no copy of theirs. Each copy says where it is, and the worst comes first.
func TestDuplicates(t *testing.T) {
	e := setup(t)
	photos := e.mkdir(e.root, "Photos")
	sub := e.mkdir(photos, "2026")
	first := e.upload(e.root, "a.jpg", strings.Repeat("a", 100), "")
	e.upload(sub, "a copy.jpg", strings.Repeat("a", 100), "")
	third := e.upload(photos, "a.jpg", strings.Repeat("a", 100), "")
	e.upload(photos, "big.bin", strings.Repeat("b", 1000), "")
	e.upload(sub, "big.bin", strings.Repeat("b", 1000), "")
	e.upload(photos, "alone.txt", strings.Repeat("c", 5000), "")
	// Empty files are all alike.
	e.upload(e.root, "empty1", "", "")
	e.upload(photos, "empty2", "", "")

	got, err := e.d.Duplicates(e.ctx, e.user.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got.TotalGroups != 2 || len(got.Groups) != 2 || got.WastedBytes != 1000+200 {
		t.Fatalf("totals: %+v", got)
	}
	big, small := got.Groups[0], got.Groups[1]
	if big.WastedBytes != 1000 || big.Size != 1000 || len(big.Copies) != 2 {
		t.Fatalf("worst first: %+v", got.Groups)
	}
	if small.WastedBytes != 200 || len(small.Copies) != 3 || small.Copies[0].Node.ID != first.ID {
		t.Fatalf("oldest first: %+v", small)
	}
	folders := []string{small.Copies[0].Folder, small.Copies[1].Folder, small.Copies[2].Folder}
	if !slices.Equal(folders, []string{"", "Photos/2026", "Photos"}) {
		t.Fatalf("folders: %q", folders)
	}

	// The limit cuts the list, not the totals.
	if cut, err := e.d.Duplicates(e.ctx, e.user.ID, 1); err != nil || len(cut.Groups) != 1 || cut.Groups[0].Size != 1000 || cut.TotalGroups != 2 || cut.WastedBytes != 1200 {
		t.Fatalf("limit: %+v %v", cut, err)
	}

	// What is in the trash is not a copy any more, also inside a trashed folder.
	if err := e.d.Trash(e.ctx, e.user.ID, third.ID, third.Rev); err != nil {
		t.Fatal(err)
	}
	subNow, err := e.d.Get(e.ctx, e.user.ID, sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.d.Trash(e.ctx, e.user.ID, sub.ID, subNow.Rev); err != nil {
		t.Fatal(err)
	}
	if got, err := e.d.Duplicates(e.ctx, e.user.ID, 10); err != nil || got.TotalGroups != 0 || len(got.Groups) != 0 || got.WastedBytes != 0 {
		t.Fatalf("after the trash: %+v %v", got, err)
	}
}

// Previews made ahead, of what is alive and not yet done, and of a new revision again.
func TestPhotosToPrepare(t *testing.T) {
	e := setup(t)
	a := e.upload(e.root, "a.png", strings.Repeat("a", 100), "")
	gone := e.upload(e.root, "gone.png", strings.Repeat("g", 100), "")
	if _, err := e.d.IndexPhotos(e.ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}
	todo, err := e.d.PhotosToPrepare(e.ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(todo) != 1 || todo[0].ID != a.ID {
		t.Fatalf("todo: %+v", todo)
	}
	if err := e.d.MarkPrepared(e.ctx, a, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if todo, _ = e.d.PhotosToPrepare(e.ctx, 10); len(todo) != 0 {
		t.Fatalf("done, but still: %+v", todo)
	}
	listed, err := e.d.WithDurations(e.ctx, []drive.Node{a})
	if err != nil {
		t.Fatal(err)
	}
	if listed[0].Thumbhash == nil || *listed[0].Thumbhash != "AQID" {
		t.Fatalf("thumbhash in lists: %v", listed[0].Thumbhash)
	}
	// A client sending a picture has it looked at again.
	if err := e.d.PreviewArrived(e.ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-e.d.PreparingWakes():
	default:
		t.Fatal("nothing woke the job")
	}
	if todo, _ = e.d.PhotosToPrepare(e.ctx, 10); len(todo) != 1 {
		t.Fatalf("after a picture arrived: %+v", todo)
	}
	if err := e.d.MarkPrepared(e.ctx, a, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	// A new revision: the old small picture is not shown for it, and it is made again.
	b := e.upload(e.root, "a.png", strings.Repeat("b", 120), "replace")
	if _, err := e.d.IndexPhotos(e.ctx); err != nil {
		t.Fatal(err)
	}
	listed, err = e.d.WithDurations(e.ctx, []drive.Node{b})
	if err != nil {
		t.Fatal(err)
	}
	if listed[0].Thumbhash != nil {
		t.Fatalf("the old revision's: %v", *listed[0].Thumbhash)
	}
	if todo, _ = e.d.PhotosToPrepare(e.ctx, 10); len(todo) != 1 || todo[0].Rev != b.Rev {
		t.Fatalf("the new revision: %+v", todo)
	}
}

// One kind or a few can be asked for.
func TestActivityFilters(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "report.txt", "x", "")
	if err := e.d.Trash(e.ctx, e.user.ID, f.ID, f.Rev); err != nil {
		t.Fatal(err)
	}
	if err := e.purge(f.ID); err != nil {
		t.Fatal(err)
	}
	e.upload(e.root, "kept.txt", "y", "")
	ops := func(only ...string) string {
		got, err := e.d.Activity(e.ctx, e.user.ID, 0, 100, only...)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, a := range got {
			out = append(out, a.Op)
		}
		return strings.Join(out, " ")
	}
	if got := ops(); got != "create purge trash create" {
		t.Fatalf("all: %s", got)
	}
	if got := ops("purge"); got != "purge" {
		t.Fatalf("purged: %s", got)
	}
	if got := ops("trash", "restore"); got != "trash" {
		t.Fatalf("trash: %s", got)
	}
	if got := ops("create", "update"); got != "create create" {
		t.Fatalf("added or changed: %s", got)
	}
}

// The summary is the report's kinds and trash, the same numbers (K1733).
func TestTheSummaryIsTheReportsTotals(t *testing.T) {
	e := setup(t)
	photos := e.mkdir(e.root, "Photos")
	e.upload(photos, "a.png", strings.Repeat("a", 100), "")
	e.upload(e.mkdir(photos, "2026"), "b.mp4", strings.Repeat("b", 300), "")
	e.upload(e.root, "notes.txt", strings.Repeat("n", 50), "")
	gone := e.upload(e.root, "gone.png", strings.Repeat("g", 1000), "")
	if err := e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}
	// Names that are hard to take the type from, and a folder in the trash with files in it at depth.
	e.upload(e.root, "Backup.TAR.GZ", strings.Repeat("z", 70), "")
	e.upload(e.root, "README", strings.Repeat("r", 9), "")
	e.upload(e.root, "IMG_1.JPG", strings.Repeat("j", 11), "")
	e.upload(e.root, ".hidden.mp3", strings.Repeat("h", 13), "")
	old := e.mkdir(e.root, "Old")
	e.upload(e.mkdir(old, "deep"), "inside.mp4", strings.Repeat("i", 2000), "")
	e.upload(old, "also.pdf", strings.Repeat("p", 17), "")
	if err := e.d.Trash(e.ctx, e.user.ID, old.ID, old.Rev); err != nil {
		t.Fatal(err)
	}
	full, err := e.d.Report(e.ctx, e.user.ID, 5)
	if err != nil {
		t.Fatal(err)
	}
	quick, err := e.d.Summary(e.ctx, e.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(full.Categories, quick.Categories) || full.TrashBytes != quick.TrashBytes || quick.TrashBytes != 3017 {
		t.Fatalf("summary %+v, report %+v", quick, full)
	}
	if len(quick.LargestFiles) != 0 || quick.LargestFolders == nil {
		t.Fatalf("summary lists: %+v", quick)
	}
}

// The totals are kept until the person's files change, and then are new (K1733).
func TestTheSummaryFollowsChanges(t *testing.T) {
	e := setup(t)
	e.upload(e.root, "a.png", strings.Repeat("a", 100), "")
	images := func() drive.CategoryUsage {
		r, err := e.d.Summary(e.ctx, e.user.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range r.Categories {
			if c.Category == drive.CategoryImages {
				return c
			}
		}
		return drive.CategoryUsage{}
	}
	if c := images(); c.Files != 1 || c.Bytes != 100 {
		t.Fatalf("first: %+v", c)
	}
	b := e.upload(e.root, "b.png", strings.Repeat("b", 50), "")
	if c := images(); c.Files != 2 || c.Bytes != 150 {
		t.Fatalf("after an upload: %+v", c)
	}
	if err := e.d.Trash(e.ctx, e.user.ID, b.ID, b.Rev); err != nil {
		t.Fatal(err)
	}
	if c := images(); c.Files != 1 || c.Bytes != 100 {
		t.Fatalf("after the trash: %+v", c)
	}
}

// The storage page's sums are kept too, and never outlive a change: a file more, one renamed or in the trash, the trash
// emptied, one into the locked folder.
func TestTheReportFollowsChanges(t *testing.T) {
	e := setup(t)
	dir := e.mkdir(e.root, "Trip")
	e.upload(dir, "a.png", strings.Repeat("a", 100), "")
	said := func() string {
		t.Helper()
		r, err := e.d.Report(e.ctx, e.user.ID, 5)
		if err != nil {
			t.Fatal(err)
		}
		again, err := e.d.Report(e.ctx, e.user.ID, 5)
		if err != nil || !reflect.DeepEqual(r, again) {
			t.Fatalf("asked twice: %+v, then %+v (%v)", r, again, err)
		}
		out := fmt.Sprintf("images %d trash %d", r.Categories[0].Bytes, r.TrashBytes)
		for _, f := range r.LargestFolders {
			out += fmt.Sprintf(" %s=%d", f.Node.Name, f.Bytes)
		}
		return out
	}
	want := func(when, w string) {
		t.Helper()
		if got := said(); got != w {
			t.Errorf("%s: %s, not %s", when, got, w)
		}
	}
	want("first", "images 100 trash 0 Trip=100")
	b := e.upload(dir, "b.png", strings.Repeat("b", 50), "")
	want("an upload", "images 150 trash 0 Trip=150")
	name := "Holiday"
	if _, err := e.d.Update(e.ctx, e.user.ID, dir.ID, dir.Rev, drive.Change{Name: &name}); err != nil {
		t.Fatal(err)
	}
	want("a rename", "images 150 trash 0 Holiday=150")
	if err := e.d.Trash(e.ctx, e.user.ID, b.ID, b.Rev); err != nil {
		t.Fatal(err)
	}
	want("the trash", "images 100 trash 50 Holiday=100")
	c := e.upload(dir, "c.png", strings.Repeat("c", 7), "")
	want("one more", "images 107 trash 50 Holiday=107")
	if _, _, err := e.d.LockMany(e.ctx, e.user.ID, []string{c.ID}); err != nil {
		t.Fatal(err)
	}
	want("into the locked folder", "images 100 trash 50 Holiday=100")
	if r, err := e.d.Report(e.ctx, e.user.ID, 5); err != nil || r.LockedBytes != 7 {
		t.Fatalf("locked: %d, %v", r.LockedBytes, err)
	}
	if _, err := e.d.EmptyTrash(e.ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	want("the trash emptied", "images 100 trash 0 Holiday=100")
}

// A list that does not show hidden files leaves out those whose names begin with a dot and everything in a
// folder whose name does, however deep (the owner, 2026-12-09: Added to KeptBox and the kinds' lists as a
// folder does); asked without, they are all there, as search finds them.
func TestBrowseLeavesOutHiddenFilesWhenAsked(t *testing.T) {
	e := setup(t)
	git := e.mkdir(e.root, ".git")
	deep := e.mkdir(e.mkdir(git, "objects"), "ab")
	photos := e.mkdir(e.root, "Photos")
	dotted := e.mkdir(photos, "has.dot")
	shown := e.upload(photos, "a.png", "aaaa", "")
	inDotted := e.upload(dotted, "b.png", "bbb", "")
	env := e.upload(e.root, ".env", "x=1", "")
	thumb := e.upload(photos, ".thumb.png", "tt", "")
	obj := e.upload(deep, "c.png", "c", "")
	for _, sort := range []string{"date", "name", "size"} {
		for _, c := range []struct {
			name string
			q    drive.BrowseQuery
			want []string
		}{
			{"all, hidden left out", drive.BrowseQuery{NoHidden: true}, []string{shown.ID, inDotted.ID}},
			{"one kind, hidden left out", drive.BrowseQuery{Category: drive.CategoryImages, NoHidden: true}, []string{shown.ID, inDotted.ID}},
			{"all, hidden too", drive.BrowseQuery{}, []string{shown.ID, inDotted.ID, env.ID, thumb.ID, obj.ID}},
			{"one kind, hidden too", drive.BrowseQuery{Category: drive.CategoryImages}, []string{shown.ID, inDotted.ID, thumb.ID, obj.ID}},
		} {
			c.q.Sort, c.q.Limit = sort, 100
			got, err := e.d.Browse(e.ctx, e.user.ID, c.q)
			if err != nil {
				t.Fatal(err)
			}
			ids := []string{}
			for _, n := range got {
				ids = append(ids, n.ID)
			}
			slices.Sort(ids)
			want := slices.Clone(c.want)
			slices.Sort(want)
			if !slices.Equal(ids, want) {
				t.Errorf("%s by %s: got %v, want %v", c.name, sort, ids, want)
			}
		}
	}
}
