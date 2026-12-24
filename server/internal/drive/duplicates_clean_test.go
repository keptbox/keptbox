package drive_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func TestSameGroupReadsOnceAndRefusesChanged(t *testing.T) {
	e := setup(t)
	dir := e.mkdir(e.root, "Docs")
	body := "identical content across copies"
	keep := e.upload(dir, "keep.txt", body, "")
	ok1 := e.upload(dir, "ok1.txt", body, "")
	ok2 := e.upload(dir, "ok2.txt", body, "")
	changed := e.upload(dir, "changed.txt", body, "")
	grown := e.upload(dir, "grown.txt", body, "")

	// Mutate two copies on disk behind KeptBox's back.
	if err := os.WriteFile(e.disk("Docs", "changed.txt"), []byte("IDENTICAL content across copies"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.disk("Docs", "grown.txt"), []byte(body+" extra"), 0o600); err != nil {
		t.Fatal(err)
	}

	group, refused, err := e.d.SameGroup(e.ctx, e.user.ID, keep.ID, []string{ok1.ID, ok2.ID, changed.ID, grown.ID, keep.ID, dir.ID, ok1.ID})
	if err != nil {
		t.Fatalf("SameGroup: %v", err)
	}
	matched := group.Items
	if len(matched) != 2 {
		t.Fatalf("matched %d copies, want 2: %+v", len(matched), matched)
	}
	gotMatched := map[string]bool{matched[0].Node.ID: true, matched[1].Node.ID: true}
	if !gotMatched[ok1.ID] || !gotMatched[ok2.ID] {
		t.Fatalf("unexpected matched set: %+v", gotMatched)
	}
	gotRefused := map[string]error{}
	for _, r := range refused {
		gotRefused[r.ID] = r.Err
	}
	for _, id := range []string{changed.ID, grown.ID, keep.ID, dir.ID} {
		if !errors.Is(gotRefused[id], drive.ErrNotSame) {
			t.Errorf("refused[%s] = %v, want ErrNotSame", id, gotRefused[id])
		}
	}

	// Cancelled context stops cleanly.
	cancelled, cancel := context.WithCancel(e.ctx)
	cancel()
	if _, _, err := e.d.SameGroup(cancelled, e.user.ID, keep.ID, []string{ok1.ID}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context: %v", err)
	}

	// Another user cannot verify or read this user's copies.
	bob := addUser(t, e, "bob")
	g2, r2, err := e.d.SameGroup(e.ctx, bob.ID, keep.ID, []string{ok1.ID})
	m2 := g2.Items
	if err != nil || len(m2) != 0 || len(r2) != 1 || !errors.Is(r2[0].Err, drive.ErrNotFound) {
		t.Fatalf("other user: matched=%v refused=%v err=%v", m2, r2, err)
	}
}

func TestTrashDuplicateGroupsNeverDeletesLastCopy(t *testing.T) {
	e := setup(t)
	dir := e.mkdir(e.root, "Photos")
	a := e.upload(dir, "a.jpg", "same bytes", "")
	b := e.upload(dir, "b.jpg", "same bytes", "")
	same := func(keep, other drive.Node) drive.DuplicateTrashGroup {
		t.Helper()
		g, refused, err := e.d.SameGroup(e.ctx, e.user.ID, keep.ID, []string{other.ID})
		if err != nil || len(refused) != 0 || len(g.Items) != 1 {
			t.Fatalf("compare %s with %s: %v %v", keep.Name, other.Name, refused, err)
		}
		return g
	}

	// Adversarial cross-group swap: {keep: A, remove: [B]} and {keep: B, remove: [A]} must leave both alive.
	trashed, refused, err := e.d.TrashDuplicateGroups(e.ctx, e.user.ID, []drive.DuplicateTrashGroup{
		same(a, b), same(b, a),
	})
	if err != nil {
		t.Fatalf("swap: %v", err)
	}
	if len(trashed) != 0 || len(refused) != 2 {
		t.Fatalf("swap should refuse both: trashed=%v refused=%v", trashed, refused)
	}

	// Keep trashed concurrently before TrashDuplicateGroups runs -> copy must NOT be trashed.
	c1 := e.upload(dir, "c1.jpg", "other bytes", "")
	c2 := e.upload(dir, "c2.jpg", "other bytes", "")
	gc := same(c1, c2)
	if err := e.d.Trash(e.ctx, e.user.ID, c1.ID, c1.Rev); err != nil {
		t.Fatal(err)
	}
	trashed, refused, err = e.d.TrashDuplicateGroups(e.ctx, e.user.ID, []drive.DuplicateTrashGroup{
		gc,
	})
	if err != nil {
		t.Fatalf("keep trashed: %v", err)
	}
	if len(trashed) != 0 || len(refused) != 1 || !errors.Is(refused[0].Err, drive.ErrNotFound) {
		t.Fatalf("keep trashed should refuse copy: trashed=%v refused=%v", trashed, refused)
	}
	if _, err := e.d.Get(e.ctx, e.user.ID, c2.ID); err != nil {
		t.Fatalf("last copy c2 should still be live: %v", err)
	}

	// Keep removed from disk behind KeptBox's back -> copy must NOT be trashed.
	d1 := e.upload(dir, "d1.jpg", "third bytes", "")
	d2 := e.upload(dir, "d2.jpg", "third bytes", "")
	gd := same(d1, d2)
	if err := os.Remove(e.disk("Photos", "d1.jpg")); err != nil {
		t.Fatal(err)
	}
	trashed, refused, err = e.d.TrashDuplicateGroups(e.ctx, e.user.ID, []drive.DuplicateTrashGroup{
		gd,
	})
	if err != nil {
		t.Fatalf("keep gone from disk: %v", err)
	}
	if len(trashed) != 0 || len(refused) != 1 || !errors.Is(refused[0].Err, drive.ErrNotSame) {
		t.Fatalf("keep gone from disk should refuse copy: trashed=%v refused=%v", trashed, refused)
	}

	// Valid group moves extra copy to trash and keeps the original live.
	trashed, refused, err = e.d.TrashDuplicateGroups(e.ctx, e.user.ID, []drive.DuplicateTrashGroup{
		same(a, b),
	})
	if err != nil || len(trashed) != 1 || trashed[0].ID != b.ID || len(refused) != 0 {
		t.Fatalf("valid trash: trashed=%v refused=%v err=%v", trashed, refused, err)
	}
	if _, err := e.d.Get(e.ctx, e.user.ID, a.ID); err != nil {
		t.Fatalf("kept copy a missing: %v", err)
	}
	inTrash, err := e.d.ListTrash(e.ctx, e.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundB := false
	for _, n := range inTrash {
		if n.ID == b.ID {
			foundB = true
		}
	}
	if !foundB {
		t.Fatalf("expected b in trash, got %+v", inTrash)
	}
}

func TestAllDuplicateGroupsAndPagingOver200(t *testing.T) {
	e := setup(t)
	dir := e.mkdir(e.root, "Many")
	const total = 205
	for i := 0; i < total; i++ {
		body := fmt.Sprintf("group-%04d-payload", i)
		e.upload(dir, fmt.Sprintf("g%03d-a.txt", i), body, "")
		e.upload(dir, fmt.Sprintf("g%03d-b.txt", i), body, "")
	}
	all, wasted, err := e.d.AllDuplicateGroups(e.ctx, e.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != total {
		t.Fatalf("AllDuplicateGroups = %d, want %d", len(all), total)
	}
	if wasted != int64(total*len("group-0000-payload")) {
		t.Fatalf("wasted = %d", wasted)
	}
	page1, err := e.d.DuplicatesPage(e.ctx, e.user.ID, 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	if page1.TotalGroups != total || len(page1.Groups) != 200 {
		t.Fatalf("page1: total=%d len=%d", page1.TotalGroups, len(page1.Groups))
	}
	page2, err := e.d.DuplicatesPage(e.ctx, e.user.ID, 200, 200)
	if err != nil {
		t.Fatal(err)
	}
	if page2.TotalGroups != total || len(page2.Groups) != 5 {
		t.Fatalf("page2: total=%d len=%d", page2.TotalGroups, len(page2.Groups))
	}
}

// Cleaned up, an album that only had the copy still has the photo, its cover and its heart (2026-12-22).
func TestTheKeptCopyStandsInAlbums(t *testing.T) {
	e := setup(t)
	dir := e.mkdir(e.root, "Photos")
	keep := e.upload(dir, "keep.jpg", "same bytes", "")
	copied := e.upload(dir, "copy.jpg", "same bytes", "")
	only, err := e.d.CreateAlbum(e.ctx, e.user.ID, "Camera", []string{copied.ID})
	if err != nil {
		t.Fatal(err)
	}
	both, err := e.d.CreateAlbum(e.ctx, e.user.ID, "Trip", []string{keep.ID, copied.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.d.UpdateAlbum(e.ctx, e.user.ID, only.ID, nil, &copied.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.d.SetFavorite(e.ctx, e.user.ID, copied.ID, true); err != nil {
		t.Fatal(err)
	}
	g, refused, err := e.d.SameGroup(e.ctx, e.user.ID, keep.ID, []string{copied.ID})
	if err != nil || len(refused) != 0 {
		t.Fatal(refused, err)
	}
	if trashed, refused, err := e.d.TrashDuplicateGroups(e.ctx, e.user.ID, []drive.DuplicateTrashGroup{g}); err != nil || len(trashed) != 1 || len(refused) != 0 {
		t.Fatal(trashed, refused, err)
	}
	for _, id := range []string{only.ID, both.ID} {
		items, err := e.d.AlbumItems(e.ctx, e.user.ID, id)
		if err != nil || len(items) != 1 || items[0].ID != keep.ID {
			t.Fatalf("the kept one, once: %+v %v", items, err)
		}
	}
	var cover string
	var hearts int
	if err := e.db.QueryRow(`SELECT cover_id FROM albums WHERE id = ?`, only.ID).Scan(&cover); err != nil || cover != keep.ID {
		t.Fatalf("cover %q %v", cover, err)
	}
	if err := e.db.QueryRow(`SELECT count(*) FROM favorites WHERE user_id = ? AND node_id = ?`, e.user.ID, keep.ID).Scan(&hearts); err != nil || hearts != 1 {
		t.Fatalf("hearts %d %v", hearts, err)
	}
}

// A copy the disk does not let go (another program made its folder as another user) is refused, with the
// reason; the other groups' copies go all the same.
func TestTrashDuplicateGroupsGoesOnPastWhatTheDiskDoesNotAllow(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may move everything")
	}
	e := setup(t)
	mine, theirs := e.mkdir(e.root, "Mine"), e.mkdir(e.root, "Theirs")
	a1 := e.upload(mine, "a.jpg", "one", "")
	a2 := e.upload(theirs, "a.jpg", "one", "")
	b1 := e.upload(mine, "b.jpg", "two", "")
	b2 := e.upload(mine, "b2.jpg", "two", "")
	var groups []drive.DuplicateTrashGroup
	for _, p := range [][2]string{{a1.ID, a2.ID}, {b1.ID, b2.ID}} {
		g, refused, err := e.d.SameGroup(e.ctx, e.user.ID, p[0], []string{p[1]})
		if err != nil || len(refused) != 0 {
			t.Fatal(refused, err)
		}
		groups = append(groups, g)
	}
	if err := os.Chmod(e.disk("Theirs"), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(e.disk("Theirs"), 0o755) })
	trashed, refused, err := e.d.TrashDuplicateGroups(e.ctx, e.user.ID, groups)
	if err != nil {
		t.Fatal(err)
	}
	if len(trashed) != 1 || trashed[0].ID != b2.ID {
		t.Fatalf("went: %v", trashed)
	}
	if len(refused) != 1 || refused[0].ID != a2.ID || !errors.Is(drive.StorageError(refused[0].Err), drive.ErrDiskPermission) {
		t.Fatalf("refused: %v", refused)
	}
	if e.child(theirs.ID, "a.jpg").ID != a2.ID || readFile(t, e.disk("Theirs", "a.jpg")) != "one" {
		t.Fatal("the refused copy is not as it was")
	}
}
