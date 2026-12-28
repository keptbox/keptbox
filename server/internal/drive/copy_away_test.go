package drive_test

import (
	"context"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// Bob copies a folder that Alice shares with him into his own files. While that goes on she takes a folder out of it, and puts something
// private into that one. The copy knew it from its list, and went after it.
func TestACopyDoesNotFollowWhatIsTakenAway(t *testing.T) {
	e := setup(t)
	bob := addUser(t, e, "bob")
	home, err := e.d.Root(e.ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	shared, private := e.mkdir(e.root, "Shared"), e.mkdir(e.root, "Private")
	e.upload(e.mkdir(shared, "A"), "a.txt", "shared", "")
	between := e.mkdir(shared, "B")
	in := e.mkdir(between, "In")
	e.upload(in, "b.txt", "shared", "")
	asked := 0
	ctx := drive.CopyWhile(e.ctx, func(context.Context) error {
		if asked++; asked == 2 { // Shared is made and its list read; A is next
			if _, err := e.d.Update(e.ctx, e.user.ID, between.ID, between.Rev, drive.Change{ParentID: &private.ID}); err != nil {
				t.Fatal(err)
			}
			e.upload(in, "secret.txt", "PRIVATE", "")
		}
		return nil
	})
	n, err := e.d.CopyAcross(ctx, e.user.ID, bob.ID, shared.ID, home.ID)
	if asked < 2 {
		t.Fatal("nothing happened meanwhile")
	}
	mustErr(t, err, drive.ErrNotFound)
	if n.ID != "" {
		t.Fatal("a copy came of it")
	}
	e.settle()
	var left int
	if err := e.db.QueryRow(`SELECT count(*) FROM nodes WHERE owner_id = ? AND parent_id IS NOT NULL`, bob.ID).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("%d items are left of it", left)
	}
	// Left alone, it is copied.
	if _, err := e.d.CopyAcross(e.ctx, e.user.ID, bob.ID, shared.ID, home.ID); err != nil {
		t.Fatal(err)
	}
}
