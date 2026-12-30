package api_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/disks"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

type cleanJobView struct {
	State         string `json:"state"`
	TotalGroups   int    `json:"total_groups"`
	DoneGroups    int    `json:"done_groups"`
	Trashed       int    `json:"trashed"`
	FreedBytes    int64  `json:"freed_bytes"`
	SkippedGroups int    `json:"skipped_groups"`
	RefusedCount  int    `json:"refused_count"`
	Refused       []struct {
		ID      string `json:"id"`
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"refused"`
	Error      string `json:"error"`
	StartedAt  int64  `json:"started_at"`
	FinishedAt int64  `json:"finished_at"`
}

func waitCleanJob(t *testing.T, c *client) cleanJobView {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute) // under the race detector on a busy computer it is twenty times slower
	for time.Now().Before(deadline) {
		var out struct {
			Job *cleanJobView `json:"job"`
		}
		c.expect(c.do("GET", "/api/v1/me/duplicates/cleaning", ""), 200).json(&out)
		if out.Job != nil && out.Job.State != "running" {
			return *out.Job
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("duplicate cleanup did not finish in time")
	return cleanJobView{}
}

// More than 200 duplicate groups: GET /me/duplicates reports the true total and pages cleanly,
// and POST /me/duplicates/cleaning cleans every single group in the background while keeping one copy each.
func TestBackgroundCleanAllOver200Groups(t *testing.T) {
	var data string
	srv, drv := newServerDrive(t, func(c *config.Config) { data = c.DataDir })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()

	const total = 220
	dir := filepath.Join(data, "files", "alice", "Many")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var payloadLen int64
	for i := 0; i < total; i++ {
		body := fmt.Sprintf("duplicate-group-%04d-bytes-payload", i)
		payloadLen = int64(len(body))
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("g%03d-a.txt", i)), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("g%03d-b.txt", i)), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var me struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	c.expect(c.do("GET", "/api/v1/me", ""), 200).json(&me)
	if _, err := drv.ScanUser(context.Background(), me.User.ID); err != nil {
		t.Fatal(err)
	}
	for {
		n, err := drv.HashPending(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
	}

	var page1, page2 struct {
		TotalGroups int   `json:"total_groups"`
		WastedBytes int64 `json:"wasted_bytes"`
		Groups      []struct {
			Copies []struct {
				Node struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"node"`
			} `json:"copies"`
		} `json:"groups"`
	}
	c.expect(c.do("GET", "/api/v1/me/duplicates", ""), 200).json(&page1)
	if page1.TotalGroups != total || len(page1.Groups) != 200 || page1.WastedBytes != total*payloadLen {
		t.Fatalf("page1: total=%d len=%d wasted=%d", page1.TotalGroups, len(page1.Groups), page1.WastedBytes)
	}
	c.expect(c.do("GET", "/api/v1/me/duplicates?offset=200&limit=50", ""), 200).json(&page2)
	if page2.TotalGroups != total || len(page2.Groups) != 20 {
		t.Fatalf("page2: total=%d len=%d", page2.TotalGroups, len(page2.Groups))
	}
	// Pick the second copy to keep in one group, to verify keep preferences work.
	chosenKeep := page1.Groups[0].Copies[1].Node.ID
	chosenDrop := page1.Groups[0].Copies[0].Node.ID

	var started struct {
		Job *cleanJobView `json:"job"`
	}
	c.expect(c.do("POST", "/api/v1/me/duplicates/cleaning", fmt.Sprintf(`{"keep":[%q]}`, chosenKeep)), 202).json(&started)
	if started.Job == nil || started.Job.TotalGroups != total {
		t.Fatalf("started job: %+v", started.Job)
	}

	done := waitCleanJob(t, c)
	if done.State != "done" || done.TotalGroups != total || done.DoneGroups != total || done.Trashed != total || done.FreedBytes != total*payloadLen || done.SkippedGroups != 0 || done.RefusedCount != 0 {
		t.Fatalf("done job: %+v", done)
	}

	// Chosen copy stayed live, its twin went to the trash.
	c.expect(c.do("GET", "/api/v1/nodes/"+chosenKeep, ""), 200)
	c.expect(c.do("GET", "/api/v1/nodes/"+chosenDrop, ""), 404)

	// Zero duplicate groups remain; all 220 originals remain live on disk and all 220 extras are in trash.
	var after struct {
		TotalGroups int `json:"total_groups"`
	}
	c.expect(c.do("GET", "/api/v1/me/duplicates", ""), 200).json(&after)
	if after.TotalGroups != 0 {
		t.Fatalf("remaining duplicate groups: %d", after.TotalGroups)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != total {
		t.Fatalf("live files left on disk = %d, want %d (one copy per group)", len(entries), total)
	}
	var trash struct {
		Items []struct{ ID string } `json:"items"`
		Total int                   `json:"total"`
	}
	c.expect(c.do("GET", "/api/v1/trash?limit=500", ""), 200).json(&trash)
	if len(trash.Items) != total {
		t.Fatalf("trashed items = %d, want %d", len(trash.Items), total)
	}
}

// A copy changed on disk behind KeptBox's back is refused and skipped, never retried forever,
// while every valid duplicate group is still cleaned.
func TestBackgroundCleanRefusesChangedFileAndSkipsGroup(t *testing.T) {
	var data string
	srv, _ := newServerDrive(t, func(c *config.Config) { data = c.DataDir })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()

	g1Keep := c.tusUpload(root, "g1-a.txt", "group one bytes")
	g1Drop := c.tusUpload(root, "g1-b.txt", "group one bytes")
	g2Keep := c.tusUpload(root, "g2-a.txt", "group two bytes!")
	g2Good := c.tusUpload(root, "g2-b.txt", "group two bytes!")
	g2Changed := c.tusUpload(root, "g2-c.txt", "group two bytes!")

	// Mutate g2-c.txt in place (same size) so the DB hash is stale.
	if err := os.WriteFile(filepath.Join(data, "files", "alice", "g2-c.txt"), []byte("GROUP two bytes!"), 0o600); err != nil {
		t.Fatal(err)
	}

	c.expect(c.do("POST", "/api/v1/me/duplicates/cleaning", ""), 202)
	done := waitCleanJob(t, c)
	if done.State != "done" || done.TotalGroups != 2 || done.DoneGroups != 2 || done.Trashed != 2 || done.SkippedGroups != 1 || done.RefusedCount != 1 {
		t.Fatalf("done job: %+v", done)
	}
	if len(done.Refused) != 1 || done.Refused[0].ID != g2Changed || done.Refused[0].Code != "not_same" {
		t.Fatalf("refused: %+v", done.Refused)
	}
	// Kept copies and the changed copy are still live; identical extras went to the trash.
	for _, live := range []string{g1Keep, g2Keep, g2Changed} {
		c.expect(c.do("GET", "/api/v1/nodes/"+live, ""), 200)
	}
	for _, gone := range []string{g1Drop, g2Good} {
		c.expect(c.do("GET", "/api/v1/nodes/"+gone, ""), 404)
	}
}

// Never deletes the last copy: both in synchronous cross-group swap requests and when the kept copy
// disappears concurrently while a background job runs.
func TestCleanDuplicatesNeverDeletesLastCopy(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	a := c.tusUpload(root, "swap-a.txt", "swap bytes")
	b := c.tusUpload(root, "swap-b.txt", "swap bytes")

	// Adversarial cross-group swap via POST /me/duplicates/clean must refuse both.
	var res manyAnswer
	c.expect(c.do("POST", "/api/v1/me/duplicates/clean", fmt.Sprintf(
		`{"groups":[{"keep":%q,"remove":[{"id":%q,"rev":%s}]},{"keep":%q,"remove":[{"id":%q,"rev":%s}]}]}`,
		a, b, strings.Trim(c.rev(b), `"`), b, a, strings.Trim(c.rev(a), `"`),
	)), 200).json(&res)
	if len(res.Refused) != 2 || res.codes()[a] != "not_same" || res.codes()[b] != "not_same" {
		t.Fatalf("cross-group swap: %+v", res)
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+a, ""), 200)
	c.expect(c.do("GET", "/api/v1/nodes/"+b, ""), 200)

	// Background job: trash the kept copy while paused before group 0 -> last copy stays alive!
	paused := make(chan struct{})
	resume := make(chan struct{})
	api.OnDuplicateGroup(t, func(ctx context.Context, idx int) {
		if idx == 0 {
			close(paused)
			select {
			case <-resume:
			case <-ctx.Done():
			}
		}
	})
	c.expect(c.do("POST", "/api/v1/me/duplicates/cleaning", fmt.Sprintf(`{"keep":[%q]}`, a)), 202)
	<-paused
	// Another device trashes a while the background job is about to clean {a, b}.
	c.expect(c.do("DELETE", "/api/v1/nodes/"+a, "", "If-Match", c.rev(a)), 204)
	close(resume)

	done := waitCleanJob(t, c)
	if done.State != "done" || done.Trashed != 0 {
		t.Fatalf("expected 0 trashed when only 1 live copy remained: %+v", done)
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+b, ""), 200)
}

// Progress reporting, refusing a second start while running, owner isolation, auth, and stopping mid-run.
func TestBackgroundCleanStopSecondStartAndIsolation(t *testing.T) {
	admin := newClient(t)
	root := admin.setup()
	_, bob, bobRoot := admin.addUser("bob", "")

	for i := 0; i < 4; i++ {
		body := fmt.Sprintf("alice-group-%d-contents", i)
		admin.tusUpload(root, fmt.Sprintf("a%d-1.txt", i), body)
		admin.tusUpload(root, fmt.Sprintf("a%d-2.txt", i), body)
	}
	bob.tusUpload(bobRoot, "b1.txt", "bob duplicate bytes")
	bob.tusUpload(bobRoot, "b2.txt", "bob duplicate bytes")

	// Unauthenticated requests are refused.
	for _, method := range []string{"GET", "POST", "DELETE"} {
		admin.anon().expect(admin.anon().do(method, "/api/v1/me/duplicates/cleaning", ""), 401)
	}

	// Before anything runs, status is null.
	var initial struct {
		Job *cleanJobView `json:"job"`
	}
	admin.expect(admin.do("GET", "/api/v1/me/duplicates/cleaning", ""), 200).json(&initial)
	if initial.Job != nil {
		t.Fatalf("expected nil job before start: %+v", initial.Job)
	}

	// Pause Alice right before group 1 (so group 0 is already done and flushed).
	atGroup1 := make(chan struct{})
	release := make(chan struct{})
	var alicePaused atomic.Bool
	api.OnDuplicateGroup(t, func(ctx context.Context, idx int) {
		if idx == 1 && alicePaused.CompareAndSwap(false, true) {
			close(atGroup1)
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
	})

	admin.expect(admin.do("POST", "/api/v1/me/duplicates/cleaning", ""), 202)
	<-atGroup1

	// Live progress shows 1 of 4 done and freed bytes > 0.
	var mid struct {
		Job *cleanJobView `json:"job"`
	}
	admin.expect(admin.do("GET", "/api/v1/me/duplicates/cleaning", ""), 200).json(&mid)
	if mid.Job == nil || mid.Job.State != "running" || mid.Job.TotalGroups != 4 || mid.Job.DoneGroups != 1 || mid.Job.Trashed != 1 || mid.Job.FreedBytes <= 0 {
		t.Fatalf("mid-run progress: %+v", mid.Job)
	}

	// A second start while running is refused with 409 clean_running.
	var conflict struct {
		Error struct{ Code string } `json:"error"`
	}
	admin.expect(admin.do("POST", "/api/v1/me/duplicates/cleaning", ""), 409).json(&conflict)
	if conflict.Error.Code != "clean_running" {
		t.Fatalf("second start error: %+v", conflict)
	}

	// Bob sees nothing of Alice's job, cannot stop hers, and can run his own independently.
	var bobStatus struct {
		Job *cleanJobView `json:"job"`
	}
	bob.expect(bob.do("GET", "/api/v1/me/duplicates/cleaning", ""), 200).json(&bobStatus)
	if bobStatus.Job != nil {
		t.Fatalf("bob saw alice's job: %+v", bobStatus.Job)
	}
	bob.expect(bob.do("DELETE", "/api/v1/me/duplicates/cleaning", ""), 204)
	bob.expect(bob.do("POST", "/api/v1/me/duplicates/cleaning", ""), 202)
	bobDone := waitCleanJob(t, bob)
	if bobDone.State != "done" || bobDone.Trashed != 1 {
		t.Fatalf("bob job: %+v", bobDone)
	}
	// Alice's job is still running (Bob's DELETE did not affect her).
	admin.expect(admin.do("GET", "/api/v1/me/duplicates/cleaning", ""), 200).json(&mid)
	if mid.Job == nil || mid.Job.State != "running" {
		t.Fatalf("alice's job should still be running: %+v", mid.Job)
	}

	// Alice stops her job.
	admin.expect(admin.do("DELETE", "/api/v1/me/duplicates/cleaning", ""), 204)
	stopped := waitCleanJob(t, admin)
	if stopped.State != "stopped" || stopped.DoneGroups != 1 || stopped.Trashed != 1 {
		t.Fatalf("stopped job: %+v", stopped)
	}

	// Remaining 3 groups are still there, and starting again finishes them.
	close(release)
	admin.expect(admin.do("POST", "/api/v1/me/duplicates/cleaning", ""), 202)
	finished := waitCleanJob(t, admin)
	if finished.State != "done" || finished.TotalGroups != 3 || finished.DoneGroups != 3 || finished.Trashed != 3 {
		t.Fatalf("second run after stop: %+v", finished)
	}
}

// The job does not survive a server restart (no stale running lock, already-trashed copies stay in
// trash, remaining groups stay untouched, and a new start works immediately).
// It also stops cleanly if the account is disabled or deleted.
func TestBackgroundCleanDoesNotSurviveRestartDisableOrDelete(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir()}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	d := dbtest.Open(t, cfg.DBPath())
	if _, err := migrate.Run(context.Background(), d, migrate.Embedded(), cfg.BackupDir()); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	makeServer := func() *httptest.Server {
		drv := drive.New(d, cfg, log)
		srv := httptest.NewServer(api.New(api.Deps{
			DB:     d,
			Config: cfg,
			Log:    log,
			Drive:  drv,
			Places: func(current string) []disks.Place { return []disks.Place{{Path: current, Current: true}} },
		}))
		t.Cleanup(srv.Close)
		return srv
	}

	srv1 := makeServer()
	jar1, _ := cookiejar.New(nil)
	alice := &client{t: t, url: srv1.URL, c: &http.Client{Jar: jar1}}
	root := alice.setup()
	bobUser, bob, bobRoot := alice.addUser("bob", "")
	carolUser, carol, carolRoot := alice.addUser("carol", "")

	for i := 0; i < 3; i++ {
		body := fmt.Sprintf("restart-group-%d", i)
		alice.tusUpload(root, fmt.Sprintf("r%d-a.txt", i), body)
		alice.tusUpload(root, fmt.Sprintf("r%d-b.txt", i), body)
	}
	for i := 0; i < 2; i++ {
		body := fmt.Sprintf("bob-disable-%d", i)
		bob.tusUpload(bobRoot, fmt.Sprintf("bd%d-a.txt", i), body)
		bob.tusUpload(bobRoot, fmt.Sprintf("bd%d-b.txt", i), body)
		cbody := fmt.Sprintf("carol-delete-%d", i)
		carol.tusUpload(carolRoot, fmt.Sprintf("cd%d-a.txt", i), cbody)
		carol.tusUpload(carolRoot, fmt.Sprintf("cd%d-b.txt", i), cbody)
	}

	// 1) Account disabled stops Bob's running job.
	bobPaused := make(chan struct{})
	bobRelease := make(chan struct{})
	var bobHit atomic.Bool
	api.OnDuplicateGroup(t, func(ctx context.Context, idx int) {
		if idx == 1 && bobHit.CompareAndSwap(false, true) {
			close(bobPaused)
			select {
			case <-bobRelease:
			case <-ctx.Done():
			}
		}
	})
	bob.expect(bob.do("POST", "/api/v1/me/duplicates/cleaning", ""), 202)
	<-bobPaused
	alice.expect(alice.do("PATCH", "/api/v1/admin/users/"+bobUser.ID, `{"disabled":true}`), 200)
	// Re-enable Bob and sign back in (disabling revoked his sessions) to inspect his job state.
	alice.expect(alice.do("PATCH", "/api/v1/admin/users/"+bobUser.ID, `{"disabled":false}`), 200)
	bob.expect(bob.do("POST", "/api/v1/auth/login", `{"login":"bob","password":"another good password"}`), 200)
	bobDone := waitCleanJob(t, bob)
	if bobDone.State != "stopped" {
		t.Fatalf("bob job after disable = %+v, want stopped", bobDone)
	}
	close(bobRelease)

	// 2) Account deleted stops & waits for Carol's running job before removing her account.
	carolPaused := make(chan struct{})
	var carolHit atomic.Bool
	api.OnDuplicateGroup(t, func(ctx context.Context, idx int) {
		if idx == 1 && carolHit.CompareAndSwap(false, true) {
			close(carolPaused)
			<-ctx.Done()
		}
	})
	carol.expect(carol.do("POST", "/api/v1/me/duplicates/cleaning", ""), 202)
	<-carolPaused
	alice.expect(alice.do("DELETE", "/api/v1/admin/users/"+carolUser.ID, `{"confirm":"carol","own_password":"correct horse battery"}`), 204)

	// 3) Server restart: pause Alice after 1 group, stop old instance, start fresh instance on same DB+disk.
	alicePaused := make(chan struct{})
	var aliceHit atomic.Bool
	api.OnDuplicateGroup(t, func(ctx context.Context, idx int) {
		if idx == 1 && aliceHit.CompareAndSwap(false, true) {
			close(alicePaused)
			<-ctx.Done()
		}
	})
	alice.expect(alice.do("POST", "/api/v1/me/duplicates/cleaning", ""), 202)
	<-alicePaused
	// End the old server's goroutine cleanly before simulating a new server process on the same DB.
	alice.expect(alice.do("DELETE", "/api/v1/me/duplicates/cleaning", ""), 204)
	waitCleanJob(t, alice)

	// Clear the test hook for the restarted server.
	api.OnDuplicateGroup(t, nil)
	srv2 := makeServer()
	jar2, _ := cookiejar.New(nil)
	alice2 := &client{t: t, url: srv2.URL, c: &http.Client{Jar: jar2}}
	alice2.expect(alice2.do("POST", "/api/v1/auth/login", `{"login":"alice","password":"correct horse battery"}`), 200)

	// No job state survived the restart; remaining 2 groups are intact and can be cleaned right away.
	var afterRestart struct {
		Job *cleanJobView `json:"job"`
	}
	alice2.expect(alice2.do("GET", "/api/v1/me/duplicates/cleaning", ""), 200).json(&afterRestart)
	if afterRestart.Job != nil {
		t.Fatalf("job survived server restart: %+v", afterRestart.Job)
	}
	var remaining struct {
		TotalGroups int `json:"total_groups"`
	}
	alice2.expect(alice2.do("GET", "/api/v1/me/duplicates", ""), 200).json(&remaining)
	if remaining.TotalGroups != 2 {
		t.Fatalf("remaining groups after restart = %d, want 2", remaining.TotalGroups)
	}
	alice2.expect(alice2.do("POST", "/api/v1/me/duplicates/cleaning", ""), 202)
	done2 := waitCleanJob(t, alice2)
	if done2.State != "done" || done2.TotalGroups != 2 || done2.Trashed != 2 {
		t.Fatalf("clean after restart: %+v", done2)
	}
}
