package backup

import (
	"errors"
	"testing"
	"time"
)

// A run that ends while somebody asks how it stands is either still going or told with its own result, never as "nothing runs" with the result
// of the run before: the page stops asking then, and a backup that failed went on being shown as done.
func TestARunThatEndsWhileItsStateIsReadIsNotShownAsTheOneBefore(t *testing.T) {
	m, _ := place(t)
	if err := m.Enable(t.Context(), "u1", "disk", ""); err != nil {
		t.Fatal(err)
	}
	m.finish("u1", "disk", Result{Files: 1}, nil)
	_, run, ok := m.begin("u1", "disk")
	if !ok {
		t.Fatal("not begun")
	}
	m.placesMu.Lock() // the answer waits here, with one half of it read
	got := make(chan Status)
	go func() {
		s, err := m.Status(t.Context(), "u1")
		if err != nil {
			t.Error(err)
		}
		got <- s
	}()
	time.Sleep(300 * time.Millisecond)
	m.finish("u1", "disk", Result{}, errors.New("the disk is gone"))
	m.end("u1", "disk", run)
	m.placesMu.Unlock()
	s := <-got
	if len(s.Places) != 1 || s.Places[0].Backup == nil {
		t.Fatalf("%+v", s)
	}
	if p := s.Places[0]; p.Progress == nil && p.Backup.LastError == nil {
		t.Error("nothing runs, and the last run went well: it failed")
	}
}
