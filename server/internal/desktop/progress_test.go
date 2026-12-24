package desktop_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// A long first pass says how far it is, keeps what it has done as it goes, and, stopped (the laptop shut,
// the program quit), the next pass goes on from there: nothing sent twice.
func TestALongPassSaysHowFarAndGoesOnWhereItStopped(t *testing.T) {
	w := newWorld(t)
	for i := 0; i < 120; i++ {
		w.write(fmt.Sprintf("f%03d.txt", i), fmt.Sprintf("file %d", i))
	}
	ctx, cancel := context.WithCancel(w.ctx)
	var last, total int
	w.e.Progress = func(done, all int) {
		if done < last {
			t.Errorf("went back: %d after %d", done, last)
		}
		last, total = done, all
		if done == 60 {
			cancel()
		}
	}
	if _, err := w.e.Sync(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	if total != 120 || last != 60 {
		t.Fatalf("said %d of %d", last, total)
	}
	w.engine() // started again from what was kept
	if n := w.e.Known(); n < 55 || n > 65 {
		t.Fatalf("kept %d done", n)
	}
	last = 0
	w.e.Progress = func(done, all int) { last, total = done, all }
	w.sync()
	if last != total || total != 120 {
		t.Fatalf("ended at %d of %d", last, total)
	}
	there := w.there()
	if len(there) != 120 {
		for name := range there {
			if len(name) != 8 {
				t.Errorf("one too many: %q", name)
			}
		}
		t.Fatalf("%d there", len(there))
	}
	for name := range there {
		if strings.Contains(name, "(") {
			t.Fatalf("sent twice: %s", name)
		}
	}
	// Deletions are done last, and the count does not go back for them.
	for i := 0; i < 10; i++ {
		os.Remove(filepath.Join(w.local, fmt.Sprintf("f%03d.txt", i)))
	}
	last = 0
	w.e.Progress = func(done, all int) {
		if done < last {
			t.Errorf("went back: %d after %d", done, last)
		}
		last = done
	}
	w.sync()
	if len(w.there()) != 110 {
		t.Fatalf("%d there", len(w.there()))
	}
}

// What a pass has done is kept every so often, not only at its end.
func TestAPassKeepsWhatItDidAsItGoes(t *testing.T) {
	w := newWorld(t)
	for i := 0; i < 40; i++ {
		w.write(fmt.Sprintf("f%03d.txt", i), "x")
	}
	w.e.SetSaveEvery(0)
	seen := -1
	w.e.Progress = func(done, all int) {
		if done == 30 {
			e, err := desktop.NewEngine(w.e.F, w.r) // the state as a start now would read it
			if err != nil {
				t.Fatal(err)
			}
			seen = e.Known()
		}
	}
	w.sync()
	if seen < 25 {
		t.Fatalf("kept %d of the 30 done", seen)
	}
}
