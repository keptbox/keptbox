package api_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/api"
)

// rev-dupes2 2: Stop while the background run is still planning ends it as stopped; the last run's result
// does not come back, and the start does not fail.
func TestStopWhilePlanningIsAStoppedRun(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	c.tusUpload(root, "a1.txt", "same bytes")
	c.tusUpload(root, "a2.txt", "same bytes")
	c.expect(c.do("POST", "/api/v1/me/duplicates/cleaning", ""), 202) // a first run, done
	if first := waitCleanJob(t, c); first.State != "done" {
		t.Fatalf("first run: %+v", first)
	}
	c.tusUpload(root, "b1.txt", "other bytes")
	c.tusUpload(root, "b2.txt", "other bytes")

	planning, stopped := make(chan struct{}), make(chan struct{})
	api.OnDuplicatePlan(t, func(ctx context.Context) {
		close(planning)
		<-stopped
		<-ctx.Done()
	})
	answer := make(chan int, 1)
	go func() { answer <- c.do("POST", "/api/v1/me/duplicates/cleaning", "").StatusCode }()
	<-planning
	c.expect(c.do("DELETE", "/api/v1/me/duplicates/cleaning", ""), 204)
	close(stopped)
	if code := <-answer; code != 202 {
		t.Fatalf("the start answered %d", code)
	}
	var now struct {
		Job *cleanJobView `json:"job"`
	}
	c.expect(c.do("GET", "/api/v1/me/duplicates/cleaning", ""), 200).json(&now)
	if now.Job == nil || now.Job.State != "stopped" {
		t.Fatalf("after Stop while planning: %+v", now.Job)
	}
}

// rev-dupes2 5: while a one-group clean-up goes, a background run is refused, as the other way round.
func TestOneGroupCleanAndBackgroundRunExcludeEachOther(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	keep := c.tusUpload(root, "k.txt", "same bytes")
	other := c.tusUpload(root, "o.txt", "same bytes")
	holding, release := make(chan struct{}), make(chan struct{})
	api.OnSingleClean(t, func() {
		close(holding)
		<-release
	})
	done := make(chan int, 1)
	body := fmt.Sprintf(`{"groups":[{"keep":%q,"remove":[{"id":%q,"rev":%s}]}]}`, keep, other, strings.Trim(c.rev(other), `"`))
	go func() { done <- c.do("POST", "/api/v1/me/duplicates/clean", body).StatusCode }()
	<-holding
	c.expect(c.do("POST", "/api/v1/me/duplicates/cleaning", fmt.Sprintf(`{"keep":[%q]}`, other)), 409)
	close(release)
	if code := <-done; code != 200 {
		t.Fatalf("the one-group clean-up answered %d", code)
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+keep, ""), 200)
}
