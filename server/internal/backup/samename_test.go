package backup

import (
	"context"
	"io"
	"maps"
	"strings"
	"testing"
	"time"
)

// forgetful is a place that leaves some of what it has out of its list, as one does that is behind.
type forgetful struct {
	*Folder
	out string
}

func (f *forgetful) List(ctx context.Context, prefix string) (map[string]int64, error) {
	all, err := f.Folder.List(ctx, prefix)
	maps.DeleteFunc(all, func(name string, _ int64) bool { return name == f.out })
	return all, err
}

// A snapshot never takes the name of one that is there, also when the place does not list that one and the clock says the same time again.
func TestASnapshotTakesNobodysName(t *testing.T) {
	ctx, place := context.Background(), &Folder{Dir: t.TempDir()}
	e := newRepo(t, place)
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	run := func(now time.Time, says string) string {
		t.Helper()
		e.Now = func() time.Time { return now }
		res, err := e.Run(ctx, &memSource{files: map[string]string{"a.txt": says}})
		if err != nil {
			t.Fatal(err)
		}
		return res.Snapshot
	}
	first := run(at, "first")
	run(at.Add(time.Second), "second")
	e.Target = &forgetful{place, first}
	third := run(at, "third")
	e.Target = place
	if third == first {
		t.Error("the third has the name of the first")
	}
	for name, want := range map[string]string{first: "first", third: "third"} {
		if got := restored(t, e, name)["a.txt"]; got != want {
			t.Errorf("%s holds %q, want %q", name, got, want)
		}
	}
}

// boastful is a place that says it has whatever it is asked for.
type boastful struct{ *Folder }

func (b *boastful) Get(ctx context.Context, name string) (io.ReadCloser, error) {
	if r, err := b.Folder.Get(ctx, name); err == nil {
		return r, nil
	}
	return io.NopCloser(strings.NewReader("yes")), nil
}

// One like that is not asked for ever.
func TestAPlaceThatHasEveryNameEndsTheRun(t *testing.T) {
	e := newRepo(t, &boastful{&Folder{Dir: t.TempDir()}})
	if _, err := e.Run(t.Context(), &memSource{files: map[string]string{"a.txt": "one"}}); err == nil {
		t.Error("a snapshot was put somewhere")
	}
}
