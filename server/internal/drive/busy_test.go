package drive_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// A server that has too many files open for a moment knows nothing about a file by not getting it: it is not gone, and what is read of it once
// is read later.
func TestAFileThatCannotBeHadNowIsNotGone(t *testing.T) {
	e := setup(t)
	note := e.upload(e.root, "note.txt", "the word is marzipan", "")
	photo := e.upload(e.root, "sea.jpg", drive.PhotoTaken("2024:11:07 10:00:00"), "")
	own := e.upload(e.root, "own.jpg", drive.PhotoTaken("2024:11:08 10:00:00"), "")
	e.lock(own.ID)
	stop := drive.TooMuchOpen(e.cfg.DataDir)
	defer stop()
	if f, _, err := e.d.Open(e.ctx, e.user.ID, note.ID); !errors.Is(err, drive.ErrBusy) || errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("%v %v", f, err)
	}
	if _, _, err := e.d.OpenLocked(e.ctx, e.user.ID, own.ID); !errors.Is(err, drive.ErrBusy) || errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("in the locked folder: %v", err)
	}
	c := contentOf("other than it was")
	c.ID = photo.ID
	if got, err := e.d.Compare(e.ctx, e.user.ID, []drive.Content{c}, false); err == nil {
		t.Fatalf("said of a file that could not be looked at: %q", got)
	}
	e.index()
	e.readPhotos()
	stop()
	if hits := e.searchInside("marzipan"); len(hits) != 0 {
		t.Fatalf("%v", hits)
	}
	if n := e.index(); n != 1 {
		t.Fatalf("%d read for the search", n)
	}
	if hits := e.searchInside("marzipan"); len(hits) != 1 {
		t.Fatalf("%v", hits)
	}
	if n := e.readPhotos(); n != 1 {
		t.Fatalf("%d photos read", n)
	}
}

// Nor is an earlier version another photo than the phone's by not being had now.
func TestAVersionThatCannotBeHadNowIsNotAnother(t *testing.T) {
	e := setup(t)
	n := e.upload(e.root, "sea.jpg", "the sea as it was", "")
	n = e.upload(e.root, "sea.jpg", "the sea, cropped", "replace")
	c := contentOf("the sea as it was")
	c.ID = n.ID
	ask := func() (string, error) {
		got, err := e.d.Compare(e.ctx, e.user.ID, []drive.Content{c}, false)
		if err != nil {
			return "", err
		}
		return got[0], nil
	}
	stop := drive.TooMuchOpen(filepath.Join(e.cfg.StateDir(), "versions"))
	defer stop()
	if got, err := ask(); err == nil {
		t.Fatalf("said of a version that could not be looked at: %q", got)
	}
	stop()
	if got, err := ask(); err != nil || got != drive.CompareEdited {
		t.Fatalf("%q %v", got, err)
	}
}
