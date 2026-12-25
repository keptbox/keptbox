package api

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// A request of an account that is just being disabled was let in before, and asks for its work after the others were stopped.
func TestAShutAccountBeginsNoWork(t *testing.T) {
	var ws works
	job := func() *work { return &work{now: workNow{State: "running"}} }
	if err := ws.add("bob", job()); err != nil {
		t.Fatal(err)
	}
	ws.of["bob"][0].stop, ws.of["bob"][0].over = func() {}, make(chan struct{})
	close(ws.of["bob"][0].over)
	ws.shut("bob")
	if err := ws.add("bob", job()); err != errNotAllowed {
		t.Fatalf("begun after all: %v", err)
	}
	if err := ws.add("eve", job()); err != nil {
		t.Fatalf("another account: %v", err)
	}
	ws.open("bob")
	if err := ws.add("bob", job()); err != nil {
		t.Fatalf("let in again: %v", err)
	}
	for range mostWorks {
		_ = ws.add("eve", job())
	}
	if err := ws.add("eve", job()); err != errTooMuchWork {
		t.Fatalf("no end to it: %v", err)
	}
}

// Over in the very moment the request stops waiting for it: answered with what went, not as something that goes on.
func TestAWorkOverJustThenIsAnsweredWhole(t *testing.T) {
	job := &work{now: workNow{ID: "w", Kind: "move", State: "running"}, progress: &drive.Progress{}, over: make(chan struct{})}
	ask := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		(&server{}).answerWork(w, httptest.NewRequest("POST", "/api/v1/nodes/move", nil), job)
		return w
	}
	if w := ask(); w.Code != 202 || !strings.Contains(w.Body.String(), `"state":"running"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	job.now.State = "done" // written before it is over for those who wait
	time.AfterFunc(20*time.Millisecond, func() {
		job.nodes = []drive.Node{{ID: "n1", Name: "a.txt"}}
		close(job.over)
	})
	if w := ask(); w.Code != 200 || !strings.Contains(w.Body.String(), `"n1"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}
