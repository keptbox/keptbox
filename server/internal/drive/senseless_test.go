package drive_test

import (
	"os"
	"strings"
	"testing"
)

// A file of holes can say it is any size. Three of four exabytes added up to more than a number holds: nothing that says how much somebody has
// was answered any more, their own account first.
func TestAFileOfASenselessSizeIsLeftOut(t *testing.T) {
	e := setup(t)
	mine := e.upload(e.root, "mine.txt", "mine", "")
	for _, name := range []string{"a.bin", "b.bin", "c.bin"} {
		f, err := os.Create(e.disk(name))
		if err != nil {
			t.Fatal(err)
		}
		err = f.Truncate(1 << 62)
		f.Close()
		if err != nil {
			t.Skip("this file system does not take it:", err)
		}
	}
	big, err := os.Create(e.disk("a large film.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	big.Truncate(100 << 20)
	big.Close()
	res := e.scan()
	if len(res.Skipped) != 3 || !strings.Contains(strings.Join(res.Skipped, "\n"), "c.bin: ") {
		t.Fatalf("left out: %q", res.Skipped)
	}
	used, err := e.d.Usage(e.ctx, e.user.ID)
	if err != nil || used < 100<<20 {
		t.Fatalf("in use: %d %v", used, err)
	}
	e.child(e.root.ID, "a large film.mkv")
	if _, err := e.d.Get(e.ctx, e.user.ID, mine.ID); err != nil {
		t.Fatal(err)
	}
}
