package drive_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// Deleting for good in the background (ADR 0053): gone for everyone at once, then row by row and file by file.

func (e *env) rows(query string, args ...any) (n int) {
	e.t.Helper()
	if err := e.db.QueryRow(query, args...).Scan(&n); err != nil {
		e.t.Fatal(query, err)
	}
	return n
}

func (e *env) trash(n drive.Node) {
	e.t.Helper()
	n, err := e.d.Get(e.ctx, e.user.ID, n.ID)
	if err == nil {
		err = e.d.Trash(e.ctx, e.user.ID, n.ID, n.Rev)
	}
	if err != nil {
		e.t.Fatal(n.Name, err)
	}
}

func (e *env) inTrash(id string) string { return filepath.Join(e.cfg.StateDir(), "trash", id) }

// From the moment it is asked for, nothing reaches what is being deleted, though its rows and files are there
// until the background work comes to them.
func TestDeletedForGoodIsGoneAtOnce(t *testing.T) {
	e := setup(t)
	keep := e.upload(e.root, "keep.txt", "keep", "")
	box := e.mkdir(e.root, "Box")
	deep := e.mkdir(box, "Deep")
	secret := e.upload(deep, "secret.txt", "0123456789", "")
	alone := e.upload(e.root, "alone.txt", "alone", "")
	e.trash(box)
	e.trash(alone)
	before, _ := e.d.Usage(e.ctx, e.user.ID)
	_, cursor, _, _ := e.d.Changes(e.ctx, e.user.ID, 0, 1000)

	if n, err := e.d.EmptyTrash(e.ctx, e.user.ID); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if !e.exists(e.inTrash(box.ID)) || e.rows(`SELECT count(*) FROM nodes WHERE id = ?`, secret.ID) != 1 {
		t.Fatal("deleted within the request: the test shows nothing")
	}
	if list, err := e.d.ListTrash(e.ctx, e.user.ID); err != nil || len(list) != 0 {
		t.Errorf("still in the trash: %+v %v", list, err)
	}
	if found, err := e.d.SearchTrash(e.ctx, e.user.ID, "secret", 10); err != nil || len(found) != 0 {
		t.Errorf("found in the trash: %+v %v", found, err)
	}
	gone := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, drive.ErrNotFound) {
			t.Errorf("%s: %v", what, err)
		}
	}
	for _, n := range []drive.Node{box, deep, secret, alone} {
		_, err := e.d.Get(e.ctx, e.user.ID, n.ID)
		gone("get "+n.Name, err)
		_, err = e.d.Restore(e.ctx, e.user.ID, n.ID)
		gone("bring back "+n.Name, err)
		_, err = e.d.Trashed(e.ctx, e.user.ID, n.ID)
		gone("picture of "+n.Name, err)
		_, _, err = e.d.OpenTrashed(e.ctx, e.user.ID, n.ID)
		gone("open "+n.Name, err)
		_, err = e.d.ListInTrash(e.ctx, e.user.ID, n.ID)
		gone("look into "+n.Name, err)
		gone("delete again "+n.Name, e.d.Purge(e.ctx, e.user.ID, n.ID))
	}
	if back, refused, err := e.d.RestoreMany(e.ctx, e.user.ID, []string{box.ID, secret.ID}); err != nil || len(back) != 0 || len(refused) != 2 {
		t.Errorf("many brought back: %v %v %v", back, refused, err)
	}
	changes, _, _, err := e.d.Changes(e.ctx, e.user.ID, cursor, 1000)
	if err != nil || len(changes) != 2 {
		t.Fatalf("%+v %v", changes, err)
	}
	for _, c := range changes {
		if c.Op != "purge" || c.Node != nil {
			t.Errorf("the apps are told %+v", c)
		}
	}
	// The room is the person's again at once.
	if after, err := e.d.Usage(e.ctx, e.user.ID); err != nil || after != before-15 || after != 4 {
		t.Errorf("used %d, then %d %v", before, after, err)
	}
	if r, err := e.d.Summary(e.ctx, e.user.ID); err != nil || r.TrashBytes != 0 {
		t.Errorf("the trash holds %d %v", r.TrashBytes, err)
	}
	if p, err := e.d.Deleting(e.ctx, e.user.ID); err != nil || p.Items != 2 {
		t.Errorf("%+v %v", p, err)
	}
	if p, err := e.d.Deleting(e.ctx, "someone-else"); err != nil || p.Items != 0 {
		t.Errorf("someone else sees %+v %v", p, err)
	}
	e.mkdir(e.root, "Box") // the name is free

	var told []string
	e.d.OnDeleted = func(ids []string) { told = append(told, ids...) }
	e.settle()
	slices.Sort(told)
	want := []string{secret.ID, alone.ID}
	slices.Sort(want)
	if !slices.Equal(told, want) {
		t.Errorf("previews of %v forgotten, want %v", told, want)
	}
	if e.exists(e.inTrash(box.ID)) || e.exists(e.inTrash(alone.ID)) {
		t.Error("files left")
	}
	if n := e.rows(`SELECT count(*) FROM nodes`); n != 3 { // the root, keep.txt and the new Box
		t.Errorf("%d rows left", n)
	}
	if n := e.rows(`SELECT count(*) FROM deletions`); n != 0 {
		t.Errorf("%d still to delete", n)
	}
	if p, err := e.d.Deleting(e.ctx, e.user.ID); err != nil || p != (drive.DeletingProgress{}) {
		t.Errorf("%+v %v", p, err)
	}
	if e.read(keep.ID) != "keep" {
		t.Error("what was not in the trash was touched")
	}
}

// What was moved to the trash by itself before its folder was is an item of its own: deleting the folder for
// good leaves it, before the background work came to it and after.
func TestWhatWasTrashedByItselfOutlivesItsFolder(t *testing.T) {
	for _, when := range []string{"before", "after"} {
		t.Run(when, func(t *testing.T) {
			e := setup(t)
			box := e.mkdir(e.root, "Box")
			deep := e.mkdir(box, "Deep")
			e.upload(deep, "goes.txt", "goes", "")
			own := e.mkdir(deep, "Own")
			inner := e.upload(own, "inner.txt", "inner", "")
			e.trash(own)
			e.trash(box)
			if err := e.d.Purge(e.ctx, e.user.ID, box.ID); err != nil {
				t.Fatal(err)
			}
			if when == "after" {
				e.settle()
				// The folder itself is gone, though what is kept was in it.
				if n := e.rows(`SELECT count(*) FROM nodes`) + e.rows(`SELECT count(*) FROM deletions`); n != 3 {
					t.Fatalf("%d rows", n)
				}
			}
			if list, _ := e.d.ListTrash(e.ctx, e.user.ID); len(list) != 1 || list[0].ID != own.ID {
				t.Fatalf("in the trash: %+v", list)
			}
			if in, err := e.d.ListInTrash(e.ctx, e.user.ID, own.ID); err != nil || len(in) != 1 {
				t.Fatalf("%+v %v", in, err)
			}
			if _, err := e.d.Restore(e.ctx, e.user.ID, own.ID); err != nil {
				t.Fatal(err)
			}
			e.settle()
			if got := e.read(inner.ID); got != "inner" {
				t.Fatalf("%q", got)
			}
			if n := e.rows(`SELECT count(*) FROM nodes`); n != 3 { // the root, Own and inner.txt
				t.Fatalf("%d rows", n)
			}
		})
	}
}

// On a disk its own trash holds it: kept, it stays on that disk, where its files are. It used to be put at the
// top of My files, and could not be brought back.
func TestWhatWasTrashedByItselfStaysOnItsDisk(t *testing.T) {
	e, disk, top := writableDisk(t)
	films := e.child(top.ID, "Films")
	old := e.child(films.ID, "old.mkv")
	e.upload(top, "stays.txt", "stays", "") // a disk with nothing on it counts as away
	e.trash(old)
	e.trash(films)
	if err := e.purge(films.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.Restore(e.ctx, e.user.ID, old.ID); err != nil {
		t.Fatalf("back: %v", err)
	}
	if got := readFile(t, filepath.Join(disk, "old.mkv")); got != "a film put there by Windows" {
		t.Fatalf("%q", got)
	}
}

// A server stopped in the middle goes on where it was: the next one finishes, with nothing else touched.
func TestDeletingGoesOnAfterARestart(t *testing.T) {
	e := setup(t)
	box := e.mkdir(e.root, "Box")
	sub := e.mkdir(box, "Sub")
	e.many(120, sub, "f")
	_, own := e.many(40, e.root, "g")
	keep := e.upload(e.root, "keep.txt", "keep", "")
	e.trash(box)
	if _, _, err := e.d.TrashMany(e.ctx, e.user.ID, own); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.EmptyTrash(e.ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	// Some rows gone, as a stop in the middle leaves it.
	for _, name := range []string{"f000.txt", "f001.txt", "g000.txt"} {
		if _, err := e.db.Exec(`DELETE FROM nodes WHERE name = ?`, name); err != nil {
			t.Fatal(err)
		}
	}
	stopped, stop := context.WithCancel(e.ctx)
	stop()
	if err := e.d.FinishDeleting(stopped); err == nil {
		t.Fatal("a stopped server finished")
	}
	if n := e.rows(`SELECT count(*) FROM deletions`); n != 41 {
		t.Fatalf("%d left to delete", n)
	}

	next := drive.New(e.db, e.cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(e.ctx)
	var done sync.WaitGroup
	done.Go(func() { next.DeleteLoop(ctx) }) // by itself, without being told
	for until := time.Now().Add(20 * time.Second); e.rows(`SELECT count(*) FROM deletions`) > 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("not finished")
		}
	}
	cancel()
	done.Wait()
	if left, _ := os.ReadDir(filepath.Join(e.cfg.StateDir(), "trash")); len(left) != 0 {
		t.Fatalf("%d left in the trash folder", len(left))
	}
	if n := e.rows(`SELECT count(*) FROM nodes`); n != 2 {
		t.Fatalf("%d rows", n)
	}
	if e.read(keep.ID) != "keep" {
		t.Fatal("what was not deleted was touched")
	}
}

// A disk that is away when its trash is emptied: its files go once it is back, not never.
func TestDeletingWaitsForADiskThatIsAway(t *testing.T) {
	e, disk, top := writableDisk(t)
	films := e.child(top.ID, "Films")
	e.trash(films)
	if err := e.d.Purge(e.ctx, e.user.ID, films.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(disk, disk+"-away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(disk, 0o750); err != nil { // the empty folder it is mounted on
		t.Fatal(err)
	}
	e.settle()
	if n := e.rows(`SELECT count(*) FROM deletions`); n != 1 {
		t.Fatal("forgotten though its files are on the disk")
	}
	if p, err := e.d.Deleting(e.ctx, e.user.ID); err != nil || p.Items != 0 {
		t.Fatalf("said to be under way: %+v %v", p, err)
	}
	if err := os.Remove(disk); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(disk+"-away", disk); err != nil {
		t.Fatal(err)
	}
	e.settle()
	if e.exists(filepath.Join(disk, ".keptbox", "trash", films.ID)) || e.rows(`SELECT count(*) FROM deletions`) != 0 {
		t.Fatal("back, and its files are still there")
	}
}

// A link in a deleted folder goes itself; what it points at is not touched.
func TestDeletingDoesNotFollowLinks(t *testing.T) {
	e := setup(t)
	box := e.mkdir(e.root, "Box")
	e.upload(box, "a.txt", "a", "")
	e.trash(box)
	outside := t.TempDir()
	precious := filepath.Join(outside, "precious.txt")
	os.WriteFile(precious, []byte("x"), 0o640)
	if err := os.Symlink(outside, filepath.Join(e.inTrash(box.ID), "way-out")); err != nil {
		t.Skip(err)
	}
	if err := e.purge(box.ID); err != nil {
		t.Fatal(err)
	}
	if !e.exists(precious) {
		t.Fatal("a file outside was deleted")
	}
	if e.exists(e.inTrash(box.ID)) {
		t.Fatal("the folder is still there")
	}
}

// The words of an older text go from the search index too, with the file that had them.
func TestEditedAwayWordsAreForgotten(t *testing.T) {
	if dbtest.OnPostgres() {
		t.Skip("PostgreSQL's pages are its own to reuse (ADR 0040)")
	}
	e := setup(t)
	for i := range 300 {
		e.upload(e.root, fmt.Sprintf("other-%d.txt", i), fmt.Sprintf("some other words %d", i), "")
	}
	e.upload(e.root, "note.txt", "the word is swordfishmarlin", "")
	e.index()
	n := e.upload(e.root, "note.txt", strings.Repeat("plain ", 3), "replace")
	e.index()
	e.trash(n)
	if err := e.purge(n.ID); err != nil {
		t.Fatal(err)
	}
	if e.holds("swordfishmarlin") {
		t.Fatal("an older text's word is still in the data folder")
	}
	if got := len(e.searchInside("other")); got != 50 {
		t.Fatalf("the others are found %d times", got)
	}
	if due := e.rows(`SELECT due FROM content_fts_due`); due != 0 {
		t.Fatalf("%d still to forget", due)
	}
}

// The background work holds the line of writes for a moment at a time: someone else's write gets in between.
func TestTheBackgroundWorkLetsOthersIn(t *testing.T) {
	e := setup(t)
	var at []time.Time
	var mu sync.Mutex
	began := make(chan struct{})
	var once sync.Once
	done := make(chan error)
	go func() {
		done <- e.d.InTurns(e.ctx, 40, func(int) error {
			once.Do(func() { close(began) })
			time.Sleep(30 * time.Millisecond)
			mu.Lock()
			at = append(at, time.Now())
			mu.Unlock()
			return nil
		})
	}()
	<-began
	e.mkdir(e.root, "Meanwhile")
	in := time.Now()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	after := 0
	for _, x := range at {
		if x.After(in) {
			after++
		}
	}
	if len(at) != 40 || after < 10 {
		t.Fatalf("%d steps, %d of them after the other write got in", len(at), after)
	}
}

// However often a list is asked for while files change, the sizes of its folders are worked out by one walk at
// a time, with one more waiting at most.
func TestFolderSizesAreWorkedOutOnceAtATime(t *testing.T) {
	e := setup(t)
	box := e.mkdir(e.root, "Box")
	e.upload(box, "a.txt", "12345", "")
	for i := range 60 {
		list, err := e.d.List(e.ctx, e.user.ID, e.root.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.d.WithFolderSizesIn(e.ctx, e.user.ID, list, time.Nanosecond); err != nil {
			t.Fatal(err)
		}
		if n := e.d.SizeWalks(e.user.ID); n > 2 {
			t.Fatalf("%d walks", n)
		}
		if i%10 == 0 {
			e.upload(box, fmt.Sprintf("b%d.txt", i), "1", "")
		}
	}
	sizes, err := e.d.FolderSizes(e.ctx, e.user.ID, []string{box.ID})
	if err != nil || sizes[box.ID] != 11 {
		t.Fatalf("%v %v", sizes, err)
	}
	e.d.WaitSizes()
	if n := e.d.SizeWalks(e.user.ID); n != 0 {
		t.Fatalf("%d walks left", n)
	}
}

// A folder removed on the disk itself goes from the database the same way, without showing as a deletion.
func TestRowsOfAFolderGoneFromTheDiskGoInTheBackground(t *testing.T) {
	e := setup(t)
	box := e.mkdir(e.root, "Box")
	f := e.upload(box, "a.txt", "a", "")
	for i := range 5 {
		e.upload(e.root, fmt.Sprintf("stays-%d.txt", i), "x", "")
	}
	if err := os.RemoveAll(e.disk("Box")); err != nil {
		t.Fatal(err)
	}
	e.scan()
	if _, err := e.d.Get(e.ctx, e.user.ID, f.ID); !errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("still there: %v", err)
	}
	if list, _ := e.d.ListTrash(e.ctx, e.user.ID); len(list) != 0 {
		t.Fatalf("in the trash: %+v", list)
	}
	if p, _ := e.d.Deleting(e.ctx, e.user.ID); p.Items != 0 {
		t.Fatalf("%+v", p)
	}
	e.settle()
	if n := e.rows(`SELECT count(*) FROM nodes`); n != 6 {
		t.Fatalf("%d rows", n)
	}
}

// With nobody else there, the background work does not rest for as long as it works: what was deleted for good
// is gone in half the time. Someone asking for something gets their turn as before.
func TestTheBackgroundWorkHurriesWhileNobodyIsThere(t *testing.T) {
	e := setup(t)
	run := func() time.Duration {
		began := time.Now()
		if err := e.d.InTurns(e.ctx, 12, func(int) error { time.Sleep(50 * time.Millisecond); return nil }); err != nil {
			t.Fatal(err)
		}
		return time.Since(began) - 12*50*time.Millisecond // what it rested
	}
	over := e.d.Asking()
	busy := run()
	over()
	if busy < 400*time.Millisecond {
		t.Fatalf("rested %v with someone there", busy)
	}
	time.Sleep(400 * time.Millisecond) // whoever asked for something often asks for more right after
	if alone := run(); alone > 250*time.Millisecond {
		t.Fatalf("rested %v with nobody there", alone)
	}
}

// Rows go many at a time, and still each only after what is in it, however deep, and never with what was
// trashed by itself before.
func TestManyRowsGoTogether(t *testing.T) {
	e := setup(t)
	top := e.mkdir(e.root, "Top")
	at := top
	for i := range 6 {
		for j := range 7 {
			box := e.mkdir(at, fmt.Sprintf("Box %d", j))
			e.upload(box, "in.txt", fmt.Sprint(i, j), "")
			e.upload(at, fmt.Sprintf("%d.txt", j), fmt.Sprint(i, j, "x"), "")
		}
		at = e.mkdir(at, "Deeper")
	}
	own := e.upload(at, "own.txt", "own", "")
	e.trash(own)
	e.upload(e.root, "stays.txt", "stays", "")
	e.trash(top)
	if err := e.d.Purge(e.ctx, e.user.ID, top.ID); err != nil {
		t.Fatal(err)
	}
	e.settle()
	if n := e.rows(`SELECT count(*) FROM nodes`); n != 3 { // the root, what stays and what was trashed by itself
		t.Fatalf("%d rows", n)
	}
	if n := e.rows(`SELECT count(*) FROM deletions`); n != 0 {
		t.Fatalf("%d still to delete", n)
	}
	if _, err := os.Stat(e.inTrash(top.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("its files: %v", err)
	}
	if _, err := os.Stat(e.inTrash(own.ID)); err != nil {
		t.Fatalf("trashed by itself: %v", err)
	}
}

// The size of one folder asked for after a change says nothing of the others: what is known of them is from before it.
func TestAFoldersSizeIsNotTheOneFromBefore(t *testing.T) {
	e := setup(t)
	a, b := e.mkdir(e.root, "A"), e.mkdir(e.root, "B")
	e.upload(a, "1.txt", strings.Repeat("a", 100), "")
	e.upload(b, "2.txt", strings.Repeat("b", 200), "")
	sizes := func(ids ...string) map[string]int64 {
		t.Helper()
		m, err := e.d.FolderSizes(e.ctx, e.user.ID, ids)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	sizes(a.ID, b.ID)
	e.upload(a, "3.txt", strings.Repeat("c", 500), "")
	if got := sizes(b.ID)[b.ID]; got != 200 {
		t.Errorf("B: %d", got)
	}
	if got := sizes(a.ID)[a.ID]; got != 600 {
		t.Errorf("A: %d, not 600", got)
	}
}

// What was deleted for good is gone from the disk before it is forgotten that it was to go.
func TestDeletedForGoodIsOnTheDiskBeforeItIsForgotten(t *testing.T) {
	e := setup(t)
	box := e.mkdir(e.root, "Box")
	e.upload(box, "a.txt", "a", "")
	one := e.upload(e.root, "b.txt", "b", "")
	e.trash(box)
	e.trash(one)
	if _, err := e.d.EmptyTrash(e.ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	trash, asked := filepath.Join(e.cfg.StateDir(), "trash"), 0
	e.d.SetSyncDir(func(dir string) {
		if dir != trash {
			return
		}
		asked++
		if left, err := os.ReadDir(trash); err != nil || len(left) != 0 {
			t.Errorf("written out with %d still in it (%v)", len(left), err)
		}
		if n := e.rows(`SELECT count(*) FROM deletions`); n != 2 {
			t.Errorf("%d noted as to go, not 2", n)
		}
	})
	e.settle()
	if asked != 1 { // once for all, not once for each
		t.Fatalf("written out %d times", asked)
	}
	if n := e.rows(`SELECT count(*) FROM deletions`); n != 0 {
		t.Fatalf("%d still to go", n)
	}
}
