//go:build unix

package drive_test

import (
	"os"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// A second name of the same file (a hard link, made outside KeptBox) is in the way like any other file: the disk takes the one for the
// other, does nothing, and says that it worked.
func TestASecondNameOfTheFileIsInTheWay(t *testing.T) {
	e := setup(t)
	from, into := e.mkdir(e.root, "from"), e.mkdir(e.root, "into")
	f := e.upload(from, "a.txt", "content", "")
	for _, at := range [][]string{{"from", "b.txt"}, {"into", "a.txt"}} {
		if err := os.Link(e.disk("from", "a.txt"), e.disk(at...)); err != nil {
			t.Fatal(err)
		}
	}
	for what, c := range map[string]drive.Change{"another name": {Name: ptr("b.txt")}, "another folder": {ParentID: &into.ID}} {
		if _, err := e.d.Update(e.ctx, e.user.ID, f.ID, f.Rev, c); err == nil {
			t.Errorf("%s: it worked", what)
		}
	}
	if got, err := e.d.Get(e.ctx, e.user.ID, f.ID); err != nil || got.ParentID == nil || *got.ParentID != from.ID || got.Name != "a.txt" || e.read(f.ID) != "content" {
		t.Errorf("%+v %v", got, err)
	}
}
