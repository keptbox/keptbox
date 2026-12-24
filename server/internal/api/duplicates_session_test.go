package api_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/keptbox/keptbox/server/internal/api"
)

// rev-dupes 7: signing out the device that started a clean-up stops it at the next group.
// rev-dupes 10: while it runs, the one-group clean-up is refused, so Stop stops all that moves copies.
func TestBackgroundCleanStopsAtSignOut(t *testing.T) {
	alice := newClient(t)
	root := alice.setup()
	for i := 0; i < 3; i++ {
		body := fmt.Sprintf("group-%d-contents", i)
		alice.tusUpload(root, fmt.Sprintf("g%d-1.txt", i), body)
		alice.tusUpload(root, fmt.Sprintf("g%d-2.txt", i), body)
	}
	atGroup1, release := make(chan struct{}), make(chan struct{})
	var paused atomic.Bool
	api.OnDuplicateGroup(t, func(ctx context.Context, idx int) {
		if idx == 1 && paused.CompareAndSwap(false, true) {
			close(atGroup1)
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
	})
	alice.expect(alice.do("POST", "/api/v1/me/duplicates/cleaning", ""), 202)
	<-atGroup1
	var conflict struct {
		Error struct{ Code string } `json:"error"`
	}
	alice.expect(alice.do("POST", "/api/v1/me/duplicates/clean", `{"groups":[]}`), 409).json(&conflict)
	if conflict.Error.Code != "clean_running" {
		t.Fatalf("one-group clean during a run: %+v", conflict)
	}
	alice.expect(alice.do("POST", "/api/v1/auth/logout", ""), 204)
	close(release)

	again := alice.anon()
	again.expect(again.do("POST", "/api/v1/auth/login", `{"login":"alice","password":"correct horse battery"}`), 200)
	job := waitCleanJob(t, again)
	if job.State != "stopped" || job.Trashed != 1 {
		t.Fatalf("after sign-out: %+v", job)
	}
}

// rev-dupes 5: a list shown for another account (a tab left open across a sign-in) cleans nothing.
func TestBackgroundCleanRefusesAnotherAccountsList(t *testing.T) {
	alice := newClient(t)
	root := alice.setup()
	alice.tusUpload(root, "a.txt", "same bytes")
	alice.tusUpload(root, "b.txt", "same bytes")
	var out struct {
		Error struct{ Code string } `json:"error"`
	}
	alice.expect(alice.do("POST", "/api/v1/me/duplicates/cleaning", `{"account":"someone-else"}`), 409).json(&out)
	if out.Error.Code != "account_changed" {
		t.Fatalf("%+v", out)
	}
}
