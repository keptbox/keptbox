package drive_test

import (
	"fmt"
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// TestPeopleListTime measures the People list with many people (the owner: 761 people took 3.2 s,
// 2026-12-12). Run by hand: KEPT_BENCH_PEOPLE=1 go test -run TestPeopleListTime ./internal/drive -v
func TestPeopleListTime(t *testing.T) {
	if os.Getenv("KEPT_BENCH_PEOPLE") == "" {
		t.Skip("by hand only")
	}
	e := setup(t)
	r := rand.New(rand.NewPCG(1, 2))
	const people, each = 760, 40
	for p := range people {
		for i := range each {
			n := e.upload(e.root, fmt.Sprintf("p%d-%d.jpg", p, i), "pic", "")
			if err := e.d.SaveFaces(e.ctx, n, found(faceOf(uint64(p+1), 0.05, r))); err != nil {
				t.Fatal(err)
			}
		}
	}
	// A folder left out of Photos, as many have: the list then checks every face's folder.
	away, err := e.d.Mkdir(e.ctx, e.user.ID, e.root.ID, "Screenshots", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.SetTypeExclusions(e.ctx, e.user.ID, drive.CategoryMedia, []string{away.ID}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		start := time.Now()
		got, err := e.d.People(e.ctx, e.user.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%d people listed in %v", len(got), time.Since(start))
	}
}
