package desktop

import (
	"testing"
	"time"
)

// What is told while files go is taken back once, after the last of them, and the speed is of these seconds.
func TestWhatIsGoingIsTakenBackAtTheEnd(t *testing.T) {
	var g going
	at := time.Now()
	if _, _, _, changed := g.look(at); changed {
		t.Fatal("something to tell before anything went")
	}
	g.work(Work{Files: 1, Bytes: 100_000_000})
	f := g.begin(Transfer{Path: "a", Size: 100_000_000})
	g.at(f, 60_000_000, 0) // goes on from 60 MB: those did not go now
	g.look(at)
	for i := 1; i <= 20; i++ {
		g.at(f, 60_000_000+int64(i)*1_000_000, 1_000_000)
		files, w, speed, _ := g.look(at.Add(time.Duration(i) * 500 * time.Millisecond))
		if w.BytesDone != files[0].Done {
			t.Fatalf("%+v of %+v", files, w)
		}
		if i > 2 && (speed < 1_990_000 || speed > 2_010_000) {
			t.Fatalf("%v B/s, not 2 MB", speed)
		}
	}
	if _, _, speed, _ := g.look(at.Add(16 * time.Second)); speed > 700_000 {
		t.Fatalf("stands still, and says %v", speed)
	}
	g.end(f)
	g.at(f, 1, 1) // a piece read after the end
	g.work(Work{})
	files, w, speed, changed := g.look(at.Add(17 * time.Second))
	if len(files) != 0 || w != (Work{}) || speed != 0 || !changed {
		t.Fatalf("%v %+v %v %v", files, w, speed, changed)
	}
	if _, _, _, changed := g.look(at.Add(18 * time.Second)); changed {
		t.Fatal("told again and again")
	}
}
