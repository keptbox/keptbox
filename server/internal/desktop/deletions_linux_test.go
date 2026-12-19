package desktop_test

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

func TestReviewSurvivesRestartAndPutBackRestoresBothSides(t *testing.T) {
	w := newWorld(t)
	c := clientFor(t, w)
	for _, p := range []string{"a", "b", "d/c", "d/e"} {
		w.write(p, p)
	}
	c.Pass(w.ctx)
	folder := w.at("d")
	if err := w.r.Trash(w.ctx, folder.ID, folder.Rev); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"a", "b"} {
		if err := os.Remove(filepath.Join(w.local, p)); err != nil {
			t.Fatal(err)
		}
	}
	c.Pass(w.ctx)
	f := c.Status().Folders[0]
	if !f.ManyGone || f.Review.Here != 2 || f.Review.There != 2 {
		t.Fatal(f)
	}
	// A new name collision must not take the old file's place.
	w.write("a", "local edit")
	c, err := desktop.Open(c.SettingsFile())
	if err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	if w.there()["b"] != "b" || w.here()["d/c"] != "d/c" || c.Status().State != desktop.NeedsYou {
		t.Fatal(c.Status())
	}
	b := w.at("b")
	if err := w.r.Trash(w.ctx, b.ID, b.Rev); err != nil {
		t.Fatal(err)
	}
	if err := c.ResolveDeletions(w.synced.ID, c.Status().Folders[0].Review, true); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	if c.Status().State != desktop.Idle || w.at("d").ID != folder.ID || w.here()["b"] != "b" || w.here()["a"] != "a" || c.Status().Report.Conflicts != 1 {
		t.Fatal(c.Status(), w.here())
	}
	w.same()
}

func TestApprovalCannotDeleteMoreOrNewerFiles(t *testing.T) {
	w := newWorld(t)
	c := clientFor(t, w)
	for _, p := range []string{"a", "b", "c"} {
		w.write(p, p)
	}
	c.Pass(w.ctx)
	for _, p := range []string{"a", "b", "c"} {
		os.Remove(filepath.Join(w.local, p))
		c.Pass(w.ctx)
		switch p {
		case "a":
			if _, ok := w.there()["a"]; ok {
				t.Fatal("exactly one third should pass")
			}
		case "b":
			if !c.Status().Folders[0].ManyGone {
				t.Fatal(c.Status())
			}
			if err := c.ResolveDeletions(w.synced.ID, c.Status().Folders[0].Review, false); err != nil {
				t.Fatal(err)
			}
		case "c":
			if !c.Status().Folders[0].ManyGone || len(w.there()) != 2 {
				t.Fatal(c.Status())
			}
		}
	}
	w.upload(w.synced, "b", "late")
	if err := c.ResolveDeletions(w.synced.ID, c.Status().Folders[0].Review, false); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	if len(w.there()) != 1 || w.here()["b"] != "late" {
		t.Fatal(c.Status(), w.there())
	}
	w.same()
}

func TestFiftyOneOfManyStops(t *testing.T) {
	w := newWorld(t)
	for i := range 210 {
		w.write(fmt.Sprint(i), "x")
	}
	w.sync()
	for i := range 50 {
		if err := os.Remove(filepath.Join(w.local, fmt.Sprint(i))); err != nil {
			t.Fatal(err)
		}
	}
	if rep := w.sync(); rep.TrashedThere != 50 {
		t.Fatal(rep)
	}
	for i := range 51 {
		if err := os.Remove(filepath.Join(w.local, fmt.Sprint(i+50))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.e.Sync(w.ctx); !errors.Is(err, desktop.ErrManyGone) || len(w.there()) != 160 {
		t.Fatal(err)
	}
}

func TestNewChildArrivesJustBeforeTrash(t *testing.T) {
	w := newWorld(t)
	w.write("box/a", "old")
	w.sync()
	dir := w.at("box")
	os.RemoveAll(filepath.Join(w.local, "box"))
	w.approve()
	w.e.R = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: intercept(func(r *http.Request) (*http.Response, error) {
		if r.Method == "DELETE" && r.URL.Path == "/api/v1/nodes/"+dir.ID {
			w.upload(dir, "new", "late")
		}
		return http.DefaultTransport.RoundTrip(r)
	})})
	if rep, err := w.e.Sync(w.ctx); err != nil || len(rep.Problems) != 1 || w.there()["box/new"] != "late" {
		t.Fatal(rep, err)
	}
	w.sync()
	w.same()
}
