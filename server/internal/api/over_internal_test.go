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
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/config"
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
