package desktop_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

type intercept func(*http.Request) (*http.Response, error)

func (i intercept) RoundTrip(r *http.Request) (*http.Response, error) { return i(r) }

func TestAnotherComputerSavesDuringUpload(t *testing.T) {
	w := newWorld(t)
	w.upload(w.synced, "note", "base")
	w.sync()
	other := newComputer(t, w, "second", 7)
	syncOther := func() {
		t.Helper()
		if rep, err := other.e.Sync(w.ctx); err != nil || len(rep.Problems) != 0 {
			t.Fatal(rep, err)
		}
	}
	syncOther()
	if err := os.WriteFile(filepath.Join(other.local, "note"), []byte("theirs"), 0600); err != nil {
		t.Fatal(err)
	}
	w.write("note", "mine")
	raced := false
	w.e.R = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: intercept(func(r *http.Request) (*http.Response, error) {
		if !raced && r.Method == "PATCH" && strings.Contains(r.URL.Path, "/uploads/") {
			raced = true
			syncOther()
		}
		return http.DefaultTransport.RoundTrip(r)
	})})
	if rep := w.sync(); !raced || rep.Conflicts != 1 {
		t.Fatal(rep)
	}
	syncOther()
	w.engine()
	w.sync()
	w.same()
	got := w.there()
	if len(got) != 2 || got["note"] != "theirs" || got["note (conflict, laptop, 2026-12-01 14.05)"] != "mine" {
		t.Fatal(got)
	}
}
