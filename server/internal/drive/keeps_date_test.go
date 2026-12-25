package drive_test

import (
	"os"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// The date of a photo that says nothing of itself (one from WhatsApp, a screenshot) is only in the database: a phone sends it
// along. A new name or another folder is no new date, or the photo jumps to today on the Photos page, for good.
func TestAMoveOrANewNameKeepsTheDate(t *testing.T) {
	const when = "2019-07-31 12:00"
	for how, do := range map[string]func(e *env, n, to drive.Node) (drive.Node, error){
		"another folder": func(e *env, n, to drive.Node) (drive.Node, error) {
			return e.d.Update(e.ctx, e.user.ID, n.ID, n.Rev, drive.Change{ParentID: &to.ID})
		},
		"a new name": func(e *env, n, _ drive.Node) (drive.Node, error) {
			return e.d.Update(e.ctx, e.user.ID, n.ID, n.Rev, drive.Change{Name: ptr("b.jpg")})
		},
		"several at once": func(e *env, n, to drive.Node) (drive.Node, error) {
			moved, _, err := e.d.MoveMany(e.ctx, e.user.ID, []drive.TrashItem{{ID: n.ID, Rev: n.Rev}}, to.ID)
			if err != nil {
				return drive.Node{}, err
			}
			return moved[0], nil
		},
		"by another program": func(e *env, n, _ drive.Node) (drive.Node, error) {
			if err := os.Rename(e.disk("a.jpg"), e.disk("To", "c.jpg")); err != nil {
				return drive.Node{}, err
			}
			e.scan()
			return e.d.Get(e.ctx, e.user.ID, n.ID)
		},
	} {
		t.Run(how, func(t *testing.T) {
			e := setup(t)
			to := e.mkdir(e.root, "To")
			n := e.at(e.root, "a.jpg", "a", when)
			got, err := do(e, n, to)
			if err != nil {
				t.Fatal(err)
			}
			now, err := e.d.Get(e.ctx, e.user.ID, got.ID)
			if err != nil || now.Name == n.Name && *now.ParentID == *n.ParentID {
				t.Fatalf("it did not move: %+v %v", now, err)
			}
			if got.Mtime != n.Mtime || now.Mtime != n.Mtime {
				t.Fatalf("its date was %d, is said to be %d and is %d", n.Mtime, got.Mtime, now.Mtime)
			}
			if now.Rev != n.Rev+1 {
				t.Fatalf("the others are not told: revision %d after %d", now.Rev, n.Rev)
			}
		})
	}
}
