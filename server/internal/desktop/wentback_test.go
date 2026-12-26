package desktop_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// A server that a backup was put back on has lost files. That is seen in every case, or they would look deleted there and go from here
// too.

const precious = "made after the backup"

// keeps says that name is on both sides with what was written here.
func (w *world) keeps(name, content string) {
	w.t.Helper()
	if here, there := w.here(), w.there(); here[name] != content || there[name] != content {
		w.t.Errorf("%s: here %q, there %q", name, here[name], there[name])
	}
}

// ten are files enough that one of them gone is no reason to ask first.
func (w *world) ten() {
	w.t.Helper()
	for i := range 10 {
		w.write(fmt.Sprintf("old%02d.txt", i), fmt.Sprint(i))
	}
}

// The line was cut just as a pass wanted to know how far the server's journal goes.
func TestTheServerWentBackAfterAPassThatCouldNotReadTheJournal(t *testing.T) {
	for _, up := range ways {
		for _, changed := range []bool{false, true} { // whether the pass sent a new version of a file, besides a new one
			t.Run(fmt.Sprintf("up=%v changed=%v", up, changed), func(t *testing.T) {
				w := newWorld(t)
				w.way(up)
				w.ten()
				w.write("a.txt", "one")
				w.sync()
				w.sync()
				mark, old := w.mark(), w.at("a.txt")
				w.write("new.txt", precious)
				if changed {
					w.write("a.txt", "two, newer")
				}
				asked := 0
				w.through(func(q *http.Request) (*http.Response, error) {
					if q.URL.Path == "/api/v1/changes" {
						if asked++; asked > 1 {
							return &http.Response{StatusCode: 503, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}")), Request: q}, nil
						}
					}
					return http.DefaultTransport.RoundTrip(q)
				})
				w.sync()
				if asked < 2 {
					t.Fatal("the journal was not asked for again")
				}
				if changed {
					w.backTo(mark, "one", old)
				} else {
					w.backTo(mark, "")
				}
				w.through(http.DefaultTransport.RoundTrip)
				w.way(up) // started anew
				w.upload(w.synced, "other.txt", "makes the program look")
				for range 3 {
					if _, err := w.e.Sync(w.ctx); err != nil {
						t.Fatal(err)
					}
				}
				w.keeps("new.txt", precious)
				if changed {
					here := w.here()
					found := false
					for name, content := range here {
						found = found || strings.HasPrefix(name, "a") && content == "two, newer"
					}
					if !found {
						t.Errorf("the newer version is gone: %v", here)
					}
				}
			})
		}
	}
}

// The same, and the server did not go back: what somebody deleted there since is deleted here, not sent again.
func TestAJournalThatCouldNotBeReadBringsNothingBack(t *testing.T) {
	for _, half := range []bool{false, true} { // whether a first part of it came
		t.Run(fmt.Sprintf("half=%v", half), func(t *testing.T) {
			w := newWorld(t)
			w.ten()
			if err := os.Mkdir(filepath.Join(w.local, "sub"), 0o750); err != nil {
				t.Fatal(err)
			}
			w.sync()
			w.write("sub/new.txt", "sent, then deleted there with its folder: the journal says nothing of the file")
			asked := 0
			w.through(func(q *http.Request) (*http.Response, error) {
				if q.URL.Path != "/api/v1/changes" {
					return http.DefaultTransport.RoundTrip(q)
				}
				if asked++; asked == 1 {
					return http.DefaultTransport.RoundTrip(q)
				}
				if !half || asked > 2 {
					return nil, io.ErrUnexpectedEOF
				}
				res, err := http.DefaultTransport.RoundTrip(q)
				if err != nil {
					return nil, err
				}
				raw, _ := io.ReadAll(res.Body)
				res.Body.Close()
				raw = []byte(strings.Replace(string(raw), `"has_more":false`, `"has_more":true`, 1))
				res.Body, res.ContentLength = io.NopCloser(strings.NewReader(string(raw))), int64(len(raw))
				res.Header.Del("Content-Length")
				return res, nil
			})
			w.sync()
			if want := map[bool]int{false: 2, true: 3}[half]; asked < want {
				t.Fatalf("the journal was asked for %d times", asked)
			}
			n := w.at("sub")
			if err := w.d.Trash(w.ctx, w.user.ID, n.ID, n.Rev); err != nil {
				t.Fatal(err)
			}
			w.through(http.DefaultTransport.RoundTrip)
			w.engine()
			w.e.Guard = 20 // it is one file, and all of its folder
			for range 2 {
				w.sync()
			}
			if here, there := w.here(), w.there(); here["sub/new.txt"] != "" || there["sub/new.txt"] != "" {
				t.Errorf("here %q, there %q", here["sub/new.txt"], there["sub/new.txt"])
			}
		})
	}
}

// The journal grew again since, and has at the very same number an entry about the very same file.
func TestTheServerWentBackAndIsAsFarAgain(t *testing.T) {
	for _, up := range ways {
		t.Run(fmt.Sprintf("up=%v", up), func(t *testing.T) {
			w := newWorld(t)
			w.way(up)
			w.ten()
			w.write("a.txt", "one")
			w.sync()
			mark, old := w.mark(), w.at("a.txt")
			w.write("new.txt", precious)
			w.sync()
			w.write("a.txt", "two")
			w.sync()
			w.sync()
			far := w.mark()
			w.backTo(mark, "one", old)
			for i := 0; w.mark() < far-1; i++ {
				w.upload(w.synced, fmt.Sprintf("other%d.txt", i), "x")
			}
			name := "a, renamed.txt"
			if _, err := w.d.Update(w.ctx, w.user.ID, old.ID, old.Rev, drive.Change{Name: &name}); err != nil {
				t.Fatal(err)
			}
			if w.mark() != far {
				t.Fatalf("the journal is at %d, not %d", w.mark(), far)
			}
			w.upload(w.synced, "last.txt", "x")
			w.way(up)
			for range 3 {
				if _, err := w.e.Sync(w.ctx); err != nil {
					t.Fatal(err)
				}
			}
			w.keeps("new.txt", precious)
		})
	}
}

// A state that says how far it read, and not what was there.
func TestTheServerWentBackAndTheStateDoesNotSayWhatItSaw(t *testing.T) {
	w := newWorld(t)
	w.ten()
	w.sync()
	mark := w.mark()
	w.write("new.txt", precious)
	w.sync()
	w.sync()
	raw, err := os.ReadFile(w.e.F.State)
	if err != nil {
		t.Fatal(err)
	}
	var st map[string]any
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"head", "tail", "tail_at", "mark"} {
		delete(st, k)
	}
	raw, _ = json.Marshal(st)
	if err := os.WriteFile(w.e.F.State, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	w.backTo(mark, "")
	w.upload(w.synced, "there.txt", "made there since")
	w.engine()
	for range desktop.FullListingEvery + 2 {
		if _, err := w.e.Sync(w.ctx); err != nil {
			t.Fatal(err)
		}
	}
	w.keeps("new.txt", precious)
	w.keeps("there.txt", "made there since")
}

// In a folder of somebody else's, what is sent is in their journal and not in one's own.
func TestTheServerWentBackWithAFolderOfAnothers(t *testing.T) {
	for _, up := range ways {
		t.Run(fmt.Sprintf("up=%v", up), func(t *testing.T) {
			w, disk := diskWorld(t)
			b, err := auth.New(w.db).CreateUser(w.ctx, auth.NewUser{Username: "bob", Email: "bob@example.com", Password: "correct horse battery"}, false,
				func(tx *sql.Tx, u auth.User) error { _, err := w.d.CreateRoot(w.ctx, tx, u.ID, u.Username); return err })
			if err != nil {
				t.Fatal(err)
			}
			list, _ := w.d.ManagedDisks(w.ctx)
			if _, err := w.d.ChangeDisk(w.ctx, list[0].ID, drive.DiskSpec{People: []drive.DiskPerson{{UserID: w.user.ID, Write: true}, {UserID: b.ID, Write: true}}}); err != nil {
				t.Fatal(err)
			}
			w.d.WaitDisks()
			if w.r, err = desktop.SignIn(w.ctx, w.url, "bob", "correct horse battery", "", nil); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(desktop.SetForeignFor(0))
			w.e = nil
			w.way(up)
			w.ten()
			w.sync()
			w.sync()
			mark := w.mark()
			w.write("new.txt", precious)
			w.sync()
			w.sync()
			for _, q := range []string{`DELETE FROM nodes WHERE name = 'new.txt'`, fmt.Sprintf(`DELETE FROM change_log WHERE seq > %d`, mark)} {
				if _, err := w.db.Exec(q); err != nil {
					t.Fatal(q, err)
				}
			}
			w.numbersFrom(mark)
			if err := os.Remove(filepath.Join(disk, "Laptop", "new.txt")); err != nil {
				t.Fatal(err)
			}
			w.way(up)
			time.Sleep(5 * time.Millisecond) // the listing is too old then
			for range 3 {
				if _, err := w.e.Sync(w.ctx); err != nil {
					t.Fatal(err)
				}
			}
			w.keeps("new.txt", precious)
		})
	}
}
