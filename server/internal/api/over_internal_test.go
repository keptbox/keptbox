package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/dav"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// A person who moves and copies all day does not fill the server's memory with what went: the last ones are kept, and
// always the very last, however much it tells of.
func TestWorksThatAreOverAreFew(t *testing.T) {
	now := time.Now().UnixMilli()
	job := func(id, state string, ago int64, nodes int) *work {
		return &work{now: workNow{ID: id, State: state, FinishedAt: now - ago}, nodes: make([]drive.Node, nodes)}
	}
	left := func(all ...*work) string {
		ws := works{of: map[string][]*work{"bob": all}}
		ws.forget("bob")
		var out []string
		for _, w := range ws.of["bob"] {
			out = append(out, w.now.ID)
		}
		return strings.Join(out, " ")
	}
	if got := left(job("a", "done", 3, 9000), job("b", "stopped", 2, 9000), job("c", "running", 0, 0), job("d", "done", 1, 9000)); got != "b c d" {
		t.Errorf("by how much they tell: %q", got)
	}
	if got := left(job("a", "done", 2, 10), job("b", "failed", 1, 90000)); got != "b" {
		t.Errorf("the last one, however large: %q", got)
	}
	if got := left(job("a", "done", workKept.Milliseconds()+5000, 1)); got != "" {
		t.Errorf("long over: %q", got)
	}
	var many []*work
	for i := range 60 {
		many = append(many, job(fmt.Sprint(i), "done", int64(100-i), 1))
	}
	if got := strings.Fields(left(many...)); len(got) != mostOver || got[0] != "40" || got[mostOver-1] != "59" {
		t.Errorf("by number: %v", got)
	}
	ws := works{of: map[string][]*work{"bob": many}, closed: map[string]bool{"bob": true}}
	ws.drop("bob")
	if len(ws.of)+len(ws.closed) != 0 {
		t.Error("an account that is gone is still remembered")
	}
}

// Whole files are read for a checksum: one person has a few such at a time, here as when a file alone is asked for.
func TestSumsTakeTheirTurn(t *testing.T) {
	s := &server{summing: perUser{most: 1}}
	release, _ := s.summing.wait(context.Background(), "bob")
	defer release()
	for name, ask := range map[string]http.HandlerFunc{"verify": s.verifyContents, "compare": s.compareFiles} {
		ctx, stop := context.WithTimeout(context.WithValue(context.Background(), ctxKey{}, auth.User{ID: "bob"}), 50*time.Millisecond)
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"items":[{"id":"x","sha256":"`+strings.Repeat("a", 64)+`","size":3}]}`)).WithContext(ctx)
		func() {
			defer func() {
				if recover() != nil { // there is no drive behind it
					t.Errorf("%s did not wait for its turn", name)
				}
			}()
			ask(httptest.NewRecorder(), r)
			if ctx.Err() == nil {
				t.Errorf("%s answered without a turn", name)
			}
		}()
		stop()
	}
}

// What is answered for many at once lets the reserve go on a full disk, as an answer for one does.
func TestAFullDiskAmongManyLetsTheReserveGo(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir()}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	reserve := filepath.Join(cfg.StateDir(), "reserve")
	log := slog.New(slog.DiscardHandler)
	s := &server{Deps: Deps{Drive: drive.New(dbtest.Open(t, cfg.DBPath()), cfg, log), Log: log}}
	for text, goes := range map[string]bool{"attempt to write a readonly database (8)": false, "database or disk is full (13)": true} {
		if err := os.WriteFile(reserve, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		code, _ := s.errorCode(httptest.NewRequest("POST", "/", nil), errors.New(text))
		if _, err := os.Stat(reserve); errors.Is(err, os.ErrNotExist) != goes || code == "internal" {
			t.Errorf("%s: %s, reserve: %v", text, code, err)
		}
	}
}

// What somebody sends does not get the room that is given up so that people can sign in and make some: it would fill that too.
func TestWhatIsSentDoesNotGetTheRoomSetAside(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir()}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	reserve := filepath.Join(cfg.StateDir(), "reserve")
	log := slog.New(slog.DiscardHandler)
	s := &server{Deps: Deps{Drive: drive.New(dbtest.Open(t, cfg.DBPath()), cfg, log), Log: log}}
	for _, ask := range []struct {
		method, path string
		goes         bool
	}{
		{"POST", "/api/v1/uploads", false}, {"PATCH", "/api/v1/uploads/x", false}, {"PATCH", "/api/v1/public/x/uploads/y", false}, {"PUT", "/dav/a.txt", false},
		{"POST", "/api/v1/auth/login", true}, {"DELETE", "/api/v1/nodes/x", true}, {"MOVE", "/dav/a.txt", true},
	} {
		if err := os.WriteFile(reserve, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		s.fail(httptest.NewRecorder(), httptest.NewRequest(ask.method, ask.path, nil), errors.New("database or disk is full (13)"))
		if _, err := os.Stat(reserve); errors.Is(err, os.ErrNotExist) != ask.goes {
			t.Errorf("%s %s: %v", ask.method, ask.path, err)
		}
	}
}

// What fails while the data folder goes, does so because of that: "not found" is no answer then, for one or for one of many.
func TestWhatFailsWhileTheDataFolderIsAway(t *testing.T) {
	cfg := config.Config{DataDir: filepath.Join(t.TempDir(), "data")}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	s := &server{Deps: Deps{Drive: drive.New(dbtest.Open(t, filepath.Join(t.TempDir(), "db.sqlite")), cfg, log), Log: log}}
	says := func(err error) string {
		w, r := httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil)
		s.fail(w, r, err)
		code, _ := s.errorCode(r, err)
		if !strings.Contains(w.Body.String(), `"`+code+`"`) {
			t.Errorf("%v: %s for one and %s among many", err, w.Body, code)
		}
		return code
	}
	for _, away := range []bool{false, true} {
		if away {
			if err := errors.Join(os.Rename(cfg.DataDir, cfg.DataDir+".away"), os.Mkdir(cfg.DataDir, 0o750)); err != nil {
				t.Fatal(err)
			}
		}
		for err, there := range map[error]string{drive.ErrNotFound: "not_found", drive.ErrVersionNotFound: "not_found", errors.New("anything else"): "internal", drive.ErrConflict: "conflict"} {
			want := there
			if away && there != "conflict" {
				want = "storage_offline"
			}
			if got := says(err); got != want {
				t.Errorf("away %v, %v: %s, not %s", away, err, got, want)
			}
		}
	}
}

// Over WebDAV what the server could not open for a moment is not "not found": a program that keeps two folders the same would take it for deleted.
func TestWebDAVSaysThatItIsBusy(t *testing.T) {
	w := httptest.NewRecorder()
	(&davResponse{ResponseWriter: w, fs: &dav.FS{Full: fmt.Errorf("%w: %w", drive.ErrBusy, syscall.EMFILE)}, full: func() { t.Error("the disk is not full") }}).WriteHeader(404)
	if w.Code != 503 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}
