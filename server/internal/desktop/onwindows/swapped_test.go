//go:build windows

package onwindows

import (
	"os"
	"testing"
	"time"
)

// A file in the place of another, as big and with the same date: a copy keeps its date, and many programs write files of one size.
// Only the disk's own note of the last change tells them apart, and Go's listing leaves it out on Windows.
func TestAFileOfTheSameSizeAndDateIsNoticed(t *testing.T) {
	for _, only := range []bool{false, true} {
		name := "both ways"
		if only {
			name = "only backed up"
		}
		t.Run(name, func(t *testing.T) {
			w := begin(t)
			w.e.F.UpOnly = only
			old := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
			put := func(rel, content string) {
				t.Helper()
				w.write(rel, content)
				if err := os.Chtimes(w.abs(rel), old, old); err != nil {
					t.Fatal(err)
				}
			}
			for _, rel := range []string{"written over.txt", "Klasör/another in its place.txt", "stays.txt"} {
				put(rel, "one")
			}
			w.clean()
			time.Sleep(50 * time.Millisecond)
			put("written over.txt", "two")
			put("Klasör/new.txt", "two")
			if err := os.Remove(w.abs("Klasör/another in its place.txt")); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(w.abs("Klasör/new.txt"), w.abs("Klasör/another in its place.txt")); err != nil {
				t.Fatal(err)
			}
			w.clean()
			w.there("written over.txt", "two")
			w.there("Klasör/another in its place.txt", "two")
			w.there("stays.txt", "one")
			if rep := w.clean(); rep.Uploaded+rep.Downloaded+rep.Moved+rep.Conflicts != 0 {
				t.Fatalf("not at rest: %+v", rep)
			}
		})
	}
}
