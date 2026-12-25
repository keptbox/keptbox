//go:build windows

package onwindows

import (
	"os"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// A folder that is only backed up, with names, identities and times as this system has them.
func TestABackupOnWindows(t *testing.T) {
	w := begin(t)
	w.e.F.UpOnly = true
	w.write("Belgeler/ağustos.txt", "from here")
	w.write("Belgeler/eylül.txt", "stays")
	w.write("Report.txt", "one")
	w.write("gone.txt", "deleted here")
	w.clean()
	file, dir := w.node("Report.txt").ID, w.node("Belgeler").ID

	w.put("theirs.txt", "from there")
	for _, rel := range []string{"gone.txt", "Belgeler/eylül.txt"} {
		if err := os.Remove(w.abs(rel)); err != nil {
			t.Fatal(err)
		}
	}
	// By a name between, as in TestRenamesAreFollowed.
	for _, r := range [][2]string{{"Belgeler", "Evrak"}, {"Report.txt", "between.txt"}, {"between.txt", "report.txt"}} {
		if err := os.Rename(w.abs(r[0]), w.abs(r[1])); err != nil {
			t.Fatal(err)
		}
	}
	w.write("Evrak/ekim.txt", "new")
	if rep := w.clean(); rep.Moved != 2 || rep.Downloaded+rep.TrashedThere+rep.TrashedHere+rep.Conflicts != 0 {
		t.Fatalf("%+v", rep)
	}
	w.goneHere("theirs.txt")
	w.goneHere("gone.txt")
	w.there("gone.txt", "deleted here")
	w.there("Evrak/eylül.txt", "stays")
	w.there("Evrak/ağustos.txt", "from here")
	w.there("Evrak/ekim.txt", "new")
	if w.node("report.txt").ID != file || w.node("Evrak").ID != dir {
		t.Fatal("renamed here, and sent as new")
	}
	w.write("report.txt", "one, and more")
	w.clean()
	w.there("report.txt", "one, and more")
	if rep := w.clean(); rep.Uploaded+rep.Moved != 0 {
		t.Fatalf("not at rest: %+v", rep)
	}
	if got := w.e.Mark("report.txt"); got != desktop.MarkKept {
		t.Fatalf("its mark: %q", got)
	}

	// Both ways again: nothing is lost on either side.
	st := w.e.F
	st.UpOnly = false
	e, err := desktop.NewEngine(st, w.r)
	if err != nil {
		t.Fatal(err)
	}
	w.e = e
	w.clean()
	w.here("theirs.txt", "from there")
	w.here("gone.txt", "deleted here")
	w.here("Evrak/eylül.txt", "stays")
	w.there("report.txt", "one, and more")
}
