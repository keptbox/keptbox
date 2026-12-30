package drive_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func (e *env) trashed() []drive.Node {
	e.t.Helper()
	all, err := e.d.ListTrash(e.ctx, e.user.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return all
}

// A copy that was stopped: what was made of the folder is gone for good, not in the trash, and the folder itself is whole. Where the
// person put something into the half copy meanwhile, or changed what is in it, all of it is in the trash.
func TestAStoppedCopyIsTakenBack(t *testing.T) {
	for name, c := range map[string]struct {
		meanwhile func(e *env, half drive.Node)
		kept      bool
	}{
		"nothing else in it":           {func(*env, drive.Node) {}, false},
		"a file of the person's own":   {func(e *env, half drive.Node) { e.upload(half, "mine.txt", "mine", "") }, true},
		"a folder of the person's own": {func(e *env, half drive.Node) { e.mkdir(half, "Mine") }, true},
		"a file changed in it":         {func(e *env, half drive.Node) { e.upload(e.child(half.ID, "b"), "a.txt", "written anew", "replace") }, true},
		"a file put there from outside": {func(e *env, half drive.Node) {
			if err := os.WriteFile(e.disk("Copies", "Trip", "outside.txt"), []byte("outside"), 0o644); err != nil {
				e.t.Fatal(err)
			}
		}, true},
		"another in the place of one": {func(e *env, half drive.Node) {
			if err := os.Rename(e.disk("Copies", "Trip", "b", "a.txt"), e.disk("Copies", "Trip", "b", "other.txt")); err != nil {
				e.t.Fatal(err)
			}
		}, true},
		"what a computer puts everywhere": {func(e *env, half drive.Node) {
			if err := os.WriteFile(e.disk("Copies", "Trip", ".DS_Store"), []byte("x"), 0o644); err != nil {
				e.t.Fatal(err)
			}
		}, false},
		"a file taken out of it": {func(e *env, half drive.Node) {
			f := e.child(e.child(half.ID, "b").ID, "a.txt")
			if _, refused, err := e.d.MoveMany(e.ctx, e.user.ID, []drive.TrashItem{{ID: f.ID, Rev: f.Rev}}, e.root.ID); err != nil || len(refused) > 0 {
				e.t.Fatal(refused, err)
			}
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			trip, to := e.mkdir(e.root, "Trip"), e.mkdir(e.root, "Copies")
			e.upload(e.mkdir(trip, "b"), "a.txt", "aaa", "")
			e.upload(e.mkdir(trip, "c"), "last.txt", "last", "")
			ctx, stop := context.WithCancel(e.ctx)
			defer stop()
			lists := 0
			e.d.SetBeforeCopyList(func() {
				if lists++; lists == 3 { // b is there whole, c was just made
					c.meanwhile(e, e.child(to.ID, "Trip"))
					stop()
				}
			})
			n, err := e.d.Copy(ctx, e.user.ID, trip.ID, to.ID)
			if !errors.Is(err, context.Canceled) || n.ID != "" {
				t.Fatal(n, err)
			}
			if left, err := e.d.List(e.ctx, e.user.ID, to.ID); err != nil || len(left) != 0 {
				t.Fatalf("left behind: %v %v", left, err)
			}
			trash := e.trashed()
			if (len(trash) == 1) != c.kept {
				t.Fatalf("in the trash: %v", trash)
			}
			if err := e.d.FinishDeleting(e.ctx); err != nil {
				t.Fatal(err)
			}
			for _, p := range [][]string{{"Trip", "b", "a.txt"}, {"Trip", "c", "last.txt"}} {
				if !e.exists(e.disk(p...)) {
					t.Errorf("%s is gone from the folder that was copied", filepath.Join(p...))
				}
			}
			if name == "a file taken out of it" && readFile(t, e.disk("a.txt")) != "aaa" {
				t.Error("the file that was taken out is gone")
			}
			if c.kept {
				if _, err := e.d.Restore(e.ctx, e.user.ID, trash[0].ID); err != nil {
					t.Fatal(err)
				}
				if name == "a file of the person's own" && readFile(t, e.disk("Copies", "Trip", "mine.txt")) != "mine" || name == "a file put there from outside" && readFile(t, e.disk("Copies", "Trip", "outside.txt")) != "outside" {
					t.Error("it does not come back whole")
				}
			}
		})
	}
}

// Whether a copy may go on is asked before each item, and once more when a file's bytes are there.
func TestACopyAsksAsItGoes(t *testing.T) {
	no := errors.New("not any more")
	for _, last := range []int{0, 1, 2, 3, 4, 5, 99} {
		e := setup(t)
		trip, to := e.mkdir(e.root, "Trip"), e.mkdir(e.root, "Copies")
		e.upload(e.mkdir(trip, "b"), "a.txt", "aaa", "")
		e.upload(trip, "last.txt", "last", "")
		asked := 0
		ctx := drive.CopyWhile(e.ctx, func(context.Context) error {
			if asked++; asked > last {
				return no
			}
			return nil
		})
		_, err := e.d.Copy(ctx, e.user.ID, trip.ID, to.ID)
		if last == 99 {
			if err != nil || asked != 6 { // two folders, and two files twice
				t.Errorf("%v, asked %d times", err, asked)
			}
			continue
		}
		if !errors.Is(err, no) || asked != last+1 {
			t.Errorf("%d: %v, asked %d times", last, err, asked)
		}
		if left, err := e.d.List(e.ctx, e.user.ID, to.ID); err != nil || len(left) != 0 || len(e.trashed()) != 0 {
			t.Errorf("%d: left behind: %v %v %v", last, left, e.trashed(), err)
		}
	}
}

// A file copied over another that changed meanwhile: the copy is not made, and nothing of it stays in the trash either.
func TestACopyOverThatDoesNotGoLeavesNothing(t *testing.T) {
	e := setup(t)
	is, was := e.upload(e.root, "a.txt", "a", ""), e.upload(e.root, "b.txt", "b", "")
	if _, err := e.d.CopyOver(e.ctx, e.user.ID, is.ID, e.root.ID, "b.txt", &drive.TrashItem{ID: was.ID, Rev: was.Rev + 1}, false); !errors.Is(err, drive.ErrStale) {
		t.Fatalf("%v", err)
	}
	e.settle()
	e.expect("in the files", e.inFiles(e.root.ID, ""), "a.txt=a", "b.txt=b")
	if left, err := e.d.ListTrash(e.ctx, e.user.ID); err != nil || len(left) != 0 {
		t.Errorf("in the trash: %+v %v", left, err)
	}
	if left, err := os.ReadDir(filepath.Join(e.cfg.StateDir(), "trash")); err != nil || len(left) != 0 {
		t.Errorf("on the disk: %v %v", left, err)
	}
}
