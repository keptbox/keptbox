package desktop_test

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// A file that goes into the locked folder leaves a copy in the trash of the computer, for anybody there to read. The person is
// asked, and it goes only when they say so and the server has the very same file in the locked folder just then.
func TestACopyOfALockedFileIsAskedAbout(t *testing.T) {
	w := newWorld(t)
	for _, f := range []string{"keep.txt", "private.jpg", "other.jpg", "deleted.txt", "In/deep.jpg", "worn.jpg"} {
		w.write(f, "what is in "+f)
	}
	w.sync()
	in := findChild(w, w.synced.ID, "In")
	lock := func(ids ...string) {
		t.Helper()
		if went, refused, err := w.d.LockMany(w.ctx, w.user.ID, ids); err != nil || len(refused) > 0 || len(went) != len(ids) {
			t.Fatal(went, refused, err)
		}
	}
	private, other, deep := findChild(w, w.synced.ID, "private.jpg"), findChild(w, w.synced.ID, "other.jpg"), findChild(w, in.ID, "deep.jpg")
	worn := findChild(w, w.synced.ID, "worn.jpg")
	lock(private.ID, other.ID, deep.ID, worn.ID)
	gone := findChild(w, w.synced.ID, "deleted.txt")
	if err := w.d.Trash(w.ctx, w.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}
	w.approve()
	if rep := w.sync(); rep.TrashedHere != 5 {
		t.Fatalf("%+v", rep)
	}
	here := func() string {
		var out []string
		filepath.Walk(filepath.Join(w.local, desktop.Kept, "trash"), func(p string, fi os.FileInfo, err error) error {
			if err == nil && !fi.IsDir() {
				out = append(out, fi.Name())
			}
			return nil
		})
		return strings.Join(out, " ")
	}
	names := func(s *desktop.LockedAway) string {
		if s == nil {
			return ""
		}
		var out []string
		for _, p := range s.Paths() {
			out = append(out, filepath.Base(p))
		}
		return strings.Join(out, " ")
	}
	if got := here(); got != "deep.jpg deleted.txt other.jpg private.jpg worn.jpg" {
		t.Fatalf("nothing goes by itself: %s", got)
	}
	w.engine() // the program is started again before anybody looks
	shown := w.e.LockedNow()
	if names(shown) != "deep.jpg other.jpg private.jpg worn.jpg" || shown.Bytes() != int64(len("what is in In/deep.jpgwhat is in other.jpgwhat is in private.jpgwhat is in worn.jpg")) {
		t.Fatalf("asked about %s", names(shown))
	}

	// Since the question was asked one was deleted for good there, one is not what it was on the server's disk, and one was
	// changed here.
	if err := os.WriteFile(filepath.Join(w.data, ".kept", "locked", worn.ID), []byte("WHAT is in worn.jpg"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, refused, err := w.d.PurgeLocked(w.ctx, w.user.ID, []string{other.ID}); err != nil || len(refused) > 0 {
		t.Fatal(refused, err)
	}
	for _, p := range shown.Paths() {
		if strings.HasSuffix(p, "deep.jpg") {
			if err := os.WriteFile(filepath.Join(w.local, p), []byte("WHAT is in In/deep.jpg"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := w.e.RemoveLockedNow(w.ctx, shown); err == nil {
		t.Fatal("three of them could not go, and nobody was told")
	}
	if got := here(); got != "deep.jpg deleted.txt other.jpg worn.jpg" {
		t.Fatalf("left here: %s", got)
	}
	w.write("new.txt", "so that there is something to do")
	w.sync()
	if got := names(w.e.LockedNow()); got != "deep.jpg worn.jpg" {
		t.Fatalf("still asked about %q", got)
	}
	w.same()
}

// The server cannot be reached just after: it is asked again, and what it does not know is never offered.
func TestALockedCopyIsAskedAboutLater(t *testing.T) {
	w := newWorld(t)
	w.write("keep.txt", "keep")
	w.write("private.jpg", "private")
	w.sync()
	n := findChild(w, w.synced.ID, "private.jpg")
	if _, _, err := w.d.LockMany(w.ctx, w.user.ID, []string{n.ID}); err != nil {
		t.Fatal(err)
	}
	w.approve()
	away := true
	r, err := desktop.SignIn(w.ctx, w.url, "alice", "correct horse battery", "", &http.Client{Transport: roundTrip(func(q *http.Request) (*http.Response, error) {
		if away && q.URL.Path == "/api/v1/locked/held" {
			return nil, errors.New("not reached")
		}
		return http.DefaultTransport.RoundTrip(q)
	})})
	if err != nil {
		t.Fatal(err)
	}
	w.e.R = r
	w.sync()
	if s := w.e.LockedNow(); s != nil {
		t.Fatalf("offered without the server's word: %v", s.Paths())
	}
	away = false
	w.engine()
	w.write("new.txt", "so that there is something to do")
	w.sync()
	if s := w.e.LockedNow(); s == nil || len(s.Paths()) != 1 {
		t.Fatal("never asked again")
	}
}
