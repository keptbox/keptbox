package drive_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// What lies in the trash comes back into the folder it was in, wherever that has gone meanwhile: its own depth counts when that folder is moved.
func TestTheTrashIsNoWayAroundTheLongestPath(t *testing.T) {
	e := setup(t)
	long := strings.Repeat("x", 190)
	box := e.mkdir(e.root, "box")
	top := e.mkdir(box, "top")
	if _, _, err := e.chain(top, long, 12); err != nil {
		t.Fatal(err)
	}
	if err := e.d.Trash(e.ctx, e.user.ID, top.ID, top.Rev); err != nil {
		t.Fatal(err)
	}
	deep, _, err := e.chain(e.mkdir(e.root, "deep"), long, 12)
	if err != nil {
		t.Fatal(err)
	}
	box, err = e.d.Get(e.ctx, e.user.ID, box.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.Update(e.ctx, e.user.ID, box.ID, box.Rev, drive.Change{ParentID: &deep.ID}); !errors.Is(err, drive.ErrTooDeep) {
		t.Fatalf("a folder with a deep one in the trash went below another deep one: %v", err)
	}
	if _, err := e.d.Restore(e.ctx, e.user.ID, top.ID); err != nil {
		t.Fatalf("and it does not come back: %v", err)
	}
}
