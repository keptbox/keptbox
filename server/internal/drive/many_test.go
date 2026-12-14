package drive_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// K1774: many at once, a few hundred in each transaction; one that cannot is said, and the rest go.

func (e *env) many(n int, folder drive.Node, prefix string) ([]drive.Node, []drive.TrashItem) {
	e.t.Helper()
	var nodes []drive.Node
	var items []drive.TrashItem
	for i := 0; i < n; i++ {
		f := e.upload(folder, fmt.Sprintf("%s%03d.txt", prefix, i), fmt.Sprintf("%s %d", prefix, i), "")
		nodes, items = append(nodes, f), append(items, drive.TrashItem{ID: f.ID, Rev: f.Rev})
	}
	return nodes, items
}

func ids(nodes []drive.Node) []string {
	out := make([]string, len(nodes))
	for i, n := range nodes {
		out[i] = n.ID
	}
	return out
}

func TestEmptyingABigTrashTakesAllAndLeavesTheRest(t *testing.T) {
	e := setup(t)
	box := e.mkdir(e.root, "Box")
	_, items := e.many(600, box, "f") // more than two parts
	keep := e.upload(e.root, "keep.txt", "keep", "")
	if _, _, err := e.d.TrashMany(e.ctx, e.user.ID, items); err != nil {
		t.Fatal(err)
	}
	n, err := e.d.EmptyTrash(e.ctx, e.user.ID)
	if err != nil || n != 600 {
		t.Fatalf("%d %v", n, err)
	}
	if list, _ := e.d.ListTrash(e.ctx, e.user.ID); len(list) != 0 {
		t.Fatalf("left in the trash: %d", len(list))
	}
	e.settle()
	if left, _ := os.ReadDir(filepath.Join(e.cfg.StateDir(), "trash")); len(left) != 0 {
		t.Fatalf("files left in the trash folder: %d", len(left))
	}
	if got := e.read(keep.ID); got != "keep" {
		t.Fatalf("what was not in the trash: %q", got)
	}
	for _, it := range items[:3] {
		if _, err := e.d.Get(e.ctx, e.user.ID, it.ID); !errors.Is(err, drive.ErrNotFound) {
			t.Fatalf("still there: %v", err)
		}
	}
}

func TestPurgeManySaysWhatIsNotInTheTrash(t *testing.T) {
	e := setup(t)
	box := e.mkdir(e.root, "Box")
	nodes, items := e.many(300, box, "f")
	if _, _, err := e.d.TrashMany(e.ctx, e.user.ID, items); err != nil {
		t.Fatal(err)
	}
	alive := e.upload(e.root, "alive.txt", "alive", "")
	asked := append(ids(nodes), alive.ID, "no-such-id")
	purged, refused, err := e.d.PurgeMany(e.ctx, e.user.ID, asked)
	if err != nil || len(purged) != 300 || len(refused) != 2 {
		t.Fatalf("%d %v %v", len(purged), refused, err)
	}
	if !errors.Is(refused[0].Err, drive.ErrNotInTrash) || refused[0].ID != alive.ID || !errors.Is(refused[1].Err, drive.ErrNotFound) {
		t.Fatalf("%v", refused)
	}
	if got := e.read(alive.ID); got != "alive" {
		t.Fatal("a live file was touched")
	}
}

func TestRestoreManyBringsBackAndNumbersClashes(t *testing.T) {
	e := setup(t)
	box := e.mkdir(e.root, "Box")
	nodes, items := e.many(300, box, "f")
	if _, _, err := e.d.TrashMany(e.ctx, e.user.ID, items); err != nil {
		t.Fatal(err)
	}
	e.upload(box, "f000.txt", "a new one of the same name", "")
	back, refused, err := e.d.RestoreMany(e.ctx, e.user.ID, append(ids(nodes), "no-such-id"))
	if err != nil || len(back) != 300 || len(refused) != 1 || refused[0].ID != "no-such-id" {
		t.Fatalf("%d %v %v", len(back), refused, err)
	}
	if back[0].Name == "f000.txt" || e.read(back[0].ID) != "f 0" {
		t.Fatalf("the clash: %+v", back[0])
	}
	if e.read(nodes[299].ID) != "f 299" {
		t.Fatal("the content did not come back")
	}
	if list, _ := e.d.ListTrash(e.ctx, e.user.ID); len(list) != 0 {
		t.Fatalf("left in the trash: %d", len(list))
	}
}

func TestMoveManyMovesWhatItMayAndSaysTheRest(t *testing.T) {
	e := setup(t)
	from, to := e.mkdir(e.root, "From"), e.mkdir(e.root, "To")
	nodes, items := e.many(300, from, "f")
	e.upload(to, "f001.txt", "already there", "")
	items[2].Rev += 9                                              // seen before someone changed it
	items = append(items, drive.TrashItem{ID: to.ID, Rev: to.Rev}) // into itself
	moved, refused, err := e.d.MoveMany(e.ctx, e.user.ID, items, to.ID)
	if err != nil || len(moved) != 298 || len(refused) != 3 {
		t.Fatalf("%d %v %v", len(moved), refused, err)
	}
	why := map[string]error{}
	for _, r := range refused {
		why[r.ID] = r.Err
	}
	if !errors.Is(why[nodes[1].ID], drive.ErrConflict) || !errors.Is(why[nodes[2].ID], drive.ErrStale) || !errors.Is(why[to.ID], drive.ErrCycle) {
		t.Fatalf("%v", why)
	}
	if got := e.childOf(to.ID, "f299.txt"); got.ID != nodes[299].ID || e.read(got.ID) != "f 299" {
		t.Fatalf("not moved: %+v", got)
	}
	if got := e.childOf(from.ID, "f001.txt"); got.ID != nodes[1].ID {
		t.Fatal("the refused one left its place")
	}
}

func TestFavoritesMany(t *testing.T) {
	e := setup(t)
	box := e.mkdir(e.root, "Box")
	nodes, _ := e.many(40, box, "f")
	done, refused, err := e.d.SetFavorites(e.ctx, e.user.ID, append(ids(nodes), e.root.ID), true)
	if err != nil || len(done) != 40 || len(refused) != 1 || !errors.Is(refused[0].Err, drive.ErrNotFavorable) {
		t.Fatalf("%d %v %v", len(done), refused, err)
	}
	if favs, _ := e.d.Favorites(e.ctx, e.user.ID, 100); len(favs) != 40 {
		t.Fatalf("%d marked", len(favs))
	}
	if _, _, err := e.d.SetFavorites(e.ctx, e.user.ID, ids(nodes[:10]), false); err != nil {
		t.Fatal(err)
	}
	if favs, _ := e.d.Favorites(e.ctx, e.user.ID, 100); len(favs) != 30 {
		t.Fatalf("%d marked after unmarking", len(favs))
	}
}

// One that fails after its row was changed (a file KeptBox does not know is in the way on the disk) is
// undone alone: its row as before, its file where it was, the others moved.
func TestMoveManyUndoesTheOneThatFailedHalfway(t *testing.T) {
	e := setup(t)
	from, to := e.mkdir(e.root, "From"), e.mkdir(e.root, "To")
	nodes, items := e.many(5, from, "f")
	if err := os.WriteFile(e.disk("To", "f002.txt"), []byte("not KeptBox's"), 0o600); err != nil {
		t.Fatal(err)
	}
	moved, refused, err := e.d.MoveMany(e.ctx, e.user.ID, items, to.ID)
	if err != nil || len(moved) != 4 || len(refused) != 1 || refused[0].ID != nodes[2].ID || !errors.Is(refused[0].Err, drive.ErrDiskConflict) {
		t.Fatalf("%d %v %v", len(moved), refused, err)
	}
	if got := e.childOf(from.ID, "f002.txt"); got.ID != nodes[2].ID || got.Rev != nodes[2].Rev || e.read(got.ID) != "f 2" {
		t.Fatalf("not as before: %+v", got)
	}
	if got := e.childOf(to.ID, "f004.txt"); got.ID != nodes[4].ID || e.read(got.ID) != "f 4" {
		t.Fatalf("the one after it: %+v", got)
	}
	if b, _ := os.ReadFile(e.disk("To", "f002.txt")); string(b) != "not KeptBox's" {
		t.Fatal("the stranger's file was touched")
	}
}
