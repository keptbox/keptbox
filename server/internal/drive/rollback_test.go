package drive_test

import (
	"io"
	"os"
	"testing"
	"time"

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
	time.Sleep(3 * time.Millisecond)
	at := time.Now().UnixMilli()
	time.Sleep(3 * time.Millisecond)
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
