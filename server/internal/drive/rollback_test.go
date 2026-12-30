package drive_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/drive"
)

func (e *env) body(n drive.Node) string {
	e.t.Helper()
	f, _, err := e.d.Open(e.ctx, e.user.ID, n.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	return string(b)
}

func mark() int64 {
	const tick = 12 * time.Millisecond // a file's date can be behind the clock by a tick of the kernel, 4 ms on Debian and up to 10
	time.Sleep(tick)
	at := time.Now().UnixMilli()
	time.Sleep(tick)
	return at
}

// After "ransomware": everything changed, some deleted, new files added.
func TestGoingBackToADate(t *testing.T) {
	e := setup(t)
	docs := e.mkdir(e.root, "Docs")
	other := e.mkdir(e.root, "Other")
	report := e.upload(docs, "report.txt", "good report", "")
	notes := e.upload(docs, "notes.txt", "good notes", "")
	same := e.upload(docs, "same.txt", "never touched", "")
	outside := e.upload(other, "outside.txt", "before", "")
	at := mark()

	e.upload(docs, "report.txt", "encrypted!", "replace")
	if err := e.d.Trash(e.ctx, e.user.ID, notes.ID, notes.Rev); err != nil {
		t.Fatal(err)
	}
	ransom := e.upload(docs, "READ-ME.txt", "pay up", "")
	e.upload(other, "outside.txt", "after", "replace")

	// Asking changes nothing.
	plan, err := e.d.PlanRollback(e.ctx, e.user.ID, docs.ID, at)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Items) != 3 || len(plan.Unknown) != 0 {
		t.Fatalf("plan: %+v", plan)
	}
	if got := e.body(e.mustFind("Docs/report.txt")); got != "encrypted!" {
		t.Fatalf("a plan changed the file: %q", got)
	}

	done, err := e.d.ApplyRollback(e.ctx, e.user.ID, docs.ID, at)
	if err != nil || done.Failed != 0 {
		t.Fatalf("%v %+v", err, done)
	}
	if got := e.body(e.mustFind("Docs/report.txt")); got != "good report" {
		t.Fatalf("report: %q", got)
	}
	if got := e.body(e.mustFind("Docs/notes.txt")); got != "good notes" {
		t.Fatalf("notes: %q", got)
	}
	if _, ok := e.find("Docs/READ-ME.txt"); ok {
		t.Fatal("the new file is still there")
	}
	if got := e.body(e.mustFind("Docs/same.txt")); got != "never touched" {
		t.Fatalf("same: %q", got)
	}
	if got := e.body(e.mustFind("Other/outside.txt")); got != "after" {
		t.Fatalf("outside the folder: %q", got)
	}
	_ = same
	_ = report
	_ = outside

	// Nothing was lost: what it replaced is a version, what it removed is in the trash.
	versions, err := e.d.Versions(e.ctx, e.user.ID, e.mustFind("Docs/report.txt").ID)
	if err != nil {
		t.Fatal(err)
	}
	kept := false
	for _, v := range versions {
		f, _, _, err := e.d.OpenVersion(e.ctx, e.user.ID, e.mustFind("Docs/report.txt").ID, v.ID)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(f)
		f.Close()
		kept = kept || string(b) == "encrypted!"
	}
	if !kept {
		t.Fatal("what was replaced is gone")
	}
	trash, _ := e.d.ListTrash(e.ctx, e.user.ID)
	if len(trash) != 1 || trash[0].ID != ransom.ID {
		t.Fatalf("trash: %+v", trash)
	}

	// Doing it again finds nothing left to do.
	again, err := e.d.PlanRollback(e.ctx, e.user.ID, docs.ID, at)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range again.Items {
		if i.Action == "version" {
			t.Fatalf("again: %+v", again)
		}
	}
}

func TestTheWholeAccountGoesBackToo(t *testing.T) {
	e := setup(t)
	f := e.mkdir(e.root, "F")
	e.upload(f, "a.txt", "old", "")
	at := mark()
	e.upload(f, "a.txt", "new", "replace")
	e.mkdir(e.root, "Later")
	if _, err := e.d.ApplyRollback(e.ctx, e.user.ID, e.root.ID, at); err != nil {
		t.Fatal(err)
	}
	if got := e.body(e.mustFind("F/a.txt")); got != "old" {
		t.Fatal(got)
	}
	if _, ok := e.find("Later"); ok {
		t.Fatal("a folder newer than the date stayed")
	}
}

// Changed on the disk itself: there is no version, so it must be said, not guessed.
func TestChangesOnDiskAreReportedNotTouched(t *testing.T) {
	e := setup(t)
	e.upload(e.root, "a.txt", "old", "")
	at := mark()
	if err := os.WriteFile(e.disk("a.txt"), []byte("changed outside"), 0o640); err != nil {
		t.Fatal(err)
	}
	e.scan()
	plan, err := e.d.PlanRollback(e.ctx, e.user.ID, e.root.ID, at)
	if err != nil || len(plan.Items) != 0 || len(plan.Unknown) != 1 {
		t.Fatalf("%v %+v", err, plan)
	}
	if _, err := e.d.ApplyRollback(e.ctx, e.user.ID, e.root.ID, at); err != nil {
		t.Fatal(err)
	}
	if got := e.body(e.mustFind("a.txt")); got != "changed outside" {
		t.Fatal(got)
	}
}

func TestRollbackIsForTheOwner(t *testing.T) {
	e := setup(t)
	f := e.mkdir(e.root, "F")
	if _, err := e.d.PlanRollback(e.ctx, "someone-else", f.ID, time.Now().UnixMilli()); err == nil {
		t.Fatal("another user's folder")
	}
}

func TestAttachedDiskIsLeftOutOfGoingBack(t *testing.T) {
	e, _ := attachedDisk(t)
	plan, err := e.d.PlanRollback(e.ctx, e.user.ID, e.root.ID, 1)
	if err != nil || len(plan.Items) != 0 || len(plan.Unknown) != 0 {
		t.Fatalf("%v %+v", err, plan)
	}
}

// Going back is asked of a folder now, also from the phone (the owner, 2026-12-24), so a folder on a disk KeptBox
// writes to goes back too: it keeps no versions, what was replaced or deleted lies in that disk's own trash.
func TestAFolderOnAWritableDiskGoesBack(t *testing.T) {
	e, disk, top := writableDisk(t)
	films := e.child(top.ID, "Films")
	e.upload(films, "mine.txt", "first", "")
	gone := e.upload(films, "gone.txt", "was here", "")
	at := mark()
	e.upload(films, "mine.txt", "second", "replace")
	e.upload(films, "mine.txt", "third", "replace")
	if err := e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}
	e.upload(films, "later.txt", "came after", "")
	newer := e.mkdir(films, "Newer")
	e.upload(newer, "in it.txt", "came after", "")
	// Found on the disk only now, but older than the date: it was there, only not known. It stays.
	old := time.Now().Add(-48 * time.Hour)
	if err := os.MkdirAll(filepath.Join(disk, "Films", "Found"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"found.mkv", "Found/deep.mkv"} {
		p = filepath.Join(disk, "Films", p)
		if err := os.WriteFile(p, []byte("a film"), 0o640); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	e.scan()

	done, err := e.d.ApplyRollback(e.ctx, e.user.ID, films.ID, at)
	if err != nil || done.Failed != 0 {
		t.Fatalf("%v %+v", err, done)
	}
	got := e.namesIn(films.ID)
	slices.Sort(got)
	if want := []string{"Found", "found.mkv", "gone.txt", "mine.txt", "old.mkv"}; !slices.Equal(got, want) {
		t.Fatalf("the folder holds %v, want %v", got, want)
	}
	if got := readFile(t, filepath.Join(disk, "Films", "mine.txt")); got != "first" {
		t.Fatalf("mine.txt: %q", got)
	}
	if !e.exists(filepath.Join(disk, "Films", "Found", "deep.mkv")) {
		t.Fatal("a file found in a found folder went")
	}
	// What was replaced meanwhile is in the trash still, nothing is lost.
	var kept int
	e.db.QueryRow(`SELECT count(*) FROM nodes WHERE name = 'mine.txt' AND trashed_at IS NOT NULL`).Scan(&kept)
	if kept != 2 {
		t.Fatalf("%d other states of mine.txt are kept, not 2", kept)
	}
}

// The whole account going back leaves the disks as they are: one attached since would go to the trash whole.
func TestTheAccountGoingBackLeavesItsDisksAlone(t *testing.T) {
	at := mark()
	e, _, top := writableDisk(t)
	films := e.child(top.ID, "Films")
	gone := e.upload(films, "gone.txt", "x", "")
	between := mark()
	if err := e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}
	for _, when := range []int64{at, between} {
		plan, err := e.d.PlanRollback(e.ctx, e.user.ID, e.root.ID, when)
		if err != nil || len(plan.Items) != 0 || len(plan.Unknown) != 0 {
			t.Fatalf("%v %+v", err, plan)
		}
	}
}

// Rewind does not show the vault, so going back must not touch it: one made after the date would go to the trash whole.
func TestGoingBackLeavesTheVaultAlone(t *testing.T) {
	e := setup(t)
	e.vault()
	e.upload(e.root, "a.txt", "a", "")
	at := mark()
	vault := e.mkdir(e.root, drive.VaultFolder)
	sealed := e.upload(vault, "sealed", "secret", "")
	if err := e.d.SetVaultItem(e.ctx, e.user.ID, sealed.ID, "meta", 0); err != nil {
		t.Fatal(err)
	}
	later := mark()
	thrown := e.upload(vault, "thrown", "secret 2", "")
	if err := e.d.SetVaultItem(e.ctx, e.user.ID, thrown.ID, "meta", 0); err != nil {
		t.Fatal(err)
	}
	between := mark()
	if err := e.d.Trash(e.ctx, e.user.ID, thrown.ID, thrown.Rev); err != nil {
		t.Fatal(err)
	}
	for _, when := range []int64{at, later, between} {
		plan, err := e.d.PlanRollback(e.ctx, e.user.ID, e.root.ID, when)
		if err != nil || len(plan.Items) != 0 || len(plan.Unknown) != 0 {
			t.Fatalf("%v %+v", err, plan)
		}
	}
}

// The phone asks and its connection goes: half a folder gone back would be worse than either.
func TestGoingBackIsFinishedWhenWhoeverAskedLeaves(t *testing.T) {
	e := setup(t)
	docs := e.mkdir(e.root, "Docs")
	const many = 60
	for i := range many {
		e.upload(docs, fmt.Sprintf("%02d.txt", i), "first", "")
	}
	at := mark()
	for i := range many {
		e.upload(docs, fmt.Sprintf("%02d.txt", i), "second", "replace")
	}
	ctx, leave := context.WithCancel(e.ctx)
	go func() {
		for range 2000 {
			var back int
			e.db.QueryRow(`SELECT count(*) FROM change_log WHERE op = 'update'`).Scan(&back)
			if back > many {
				break
			}
			time.Sleep(time.Millisecond)
		}
		leave()
	}()
	done, err := e.d.ApplyRollback(ctx, e.user.ID, docs.ID, at)
	if err != nil || done.Failed != 0 {
		t.Fatalf("%v, %d of %d failed", err, done.Failed, len(done.Items))
	}
}

// The days marked for a folder are those something changed in it, not anywhere.
func TestAFolderSaysItsOwnDays(t *testing.T) {
	e := setup(t)
	docs := e.mkdir(e.root, "Docs")
	deep := e.mkdir(docs, "Deep")
	in := e.upload(deep, "in.txt", "in", "")
	out := e.upload(e.root, "out.txt", "out", "")
	day := 24 * time.Hour.Milliseconds()
	now := time.Now().UnixMilli()
	for id, at := range map[string]int64{docs.ID: now - 9*day, deep.ID: now - 9*day, in.ID: now - 3*day, out.ID: now - 5*day} {
		e.db.Exec(`UPDATE change_log SET at = ? WHERE node_id = ?`, at, id)
		e.db.Exec(`UPDATE nodes SET created_at = ? WHERE id = ?`, at, id)
	}
	got, err := e.d.RewindRange(e.ctx, e.user.ID, docs.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.From != now-9*day {
		t.Errorf("from %d days ago, not 9", (now-got.From)/day)
	}
	if len(got.Changes) != 2 || now-got.Changes[1].At < 3*day-1 || now-got.Changes[1].At > 4*day {
		t.Errorf("the hours: %+v", got.Changes)
	}
	if _, err := e.d.RewindRange(e.ctx, "someone-else", docs.ID, 0); !errors.Is(err, drive.ErrNotFound) {
		t.Errorf("another user's folder: %v", err)
	}
}

// A disk's replaced file lies in its trash: looked at as it was, the folder shows the one it held then, once.
func TestAFolderOnADiskIsShownAsItWas(t *testing.T) {
	e, _, top := writableDisk(t)
	films := e.child(top.ID, "Films")
	e.upload(films, "mine.txt", "first!", "")
	at := mark()
	e.upload(films, "mine.txt", "second", "replace")
	middle := mark()
	e.upload(films, "mine.txt", "the third", "replace")
	for when, size := range map[int64]int64{at: 6, middle: 6, mark(): 9} {
		items, err := e.d.ListAt(e.ctx, e.user.ID, films.ID, when)
		if err != nil {
			t.Fatal(err)
		}
		var found []drive.RewindItem
		for _, it := range items {
			if it.Node.Name == "mine.txt" {
				found = append(found, it)
			}
		}
		if len(found) != 1 || found[0].Size != size || found[0].Trashed != (size == 6) {
			t.Errorf("shown %d times: %+v", len(found), found)
		}
	}
}

// On a full disk nothing can be put back. That is said, not answered as so many files that failed.
func TestGoingBackOnAFullDisk(t *testing.T) {
	if dbtest.OnPostgres() {
		t.Skip("the disk is made full with a trigger of SQLite's")
	}
	e := setup(t)
	docs := e.mkdir(e.root, "Docs")
	e.upload(docs, "a.txt", "a", "")
	at := mark()
	for _, name := range []string{"b.txt", "c.txt"} {
		e.upload(docs, name, name, "")
	}
	if _, err := e.db.Exec(`CREATE TRIGGER full BEFORE UPDATE ON nodes BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END`); err != nil {
		t.Fatal(err)
	}
	if plan, err := e.d.ApplyRollback(e.ctx, e.user.ID, docs.ID, at); err == nil || !errors.Is(drive.StorageError(err), drive.ErrDiskFull) {
		t.Fatalf("answered %+v, %v", plan, err)
	}
	if _, err := e.db.Exec(`DROP TRIGGER full`); err != nil {
		t.Fatal(err)
	}
	if plan, err := e.d.ApplyRollback(e.ctx, e.user.ID, docs.ID, at); err != nil || plan.Failed != 0 {
		t.Fatalf("with room again: %+v, %v", plan, err)
	}
}
