package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// What Google really said to the owner, through rclone.
const googleLimit = `rclone rcat: exit status 1: " }, "reason": "RATE_LIMIT_EXCEEDED" }, { "@type": "type.googleapis.com/google.rpc.Help", "links": [ { "description": "Request a higher quota limit.", "url": "https://cloud.google.com/docs/quotas/help/request_increase" } ] } ] , rateLimitExceeded`

func TestTooFastIsNotFull(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want error
	}{
		"google limit":   {errors.New(googleLimit), ErrTargetBusy},
		"user limit":     {errors.New("googleapi: Error 403: User Rate Limit Exceeded., userRateLimitExceeded"), ErrTargetBusy},
		"http":           {errors.New("HTTP error 429 (429 Too Many Requests)"), ErrTargetBusy},
		"drive is full":  {errors.New("googleapi: Error 403: The user's Drive storage quota has been exceeded., storageQuotaExceeded"), ErrTargetFull},
		"disk is full":   {fmt.Errorf("write: %w", syscall.ENOSPC), ErrTargetFull},
		"something else": {errors.New("connection reset"), nil},
	} {
		got := fullError(c.err)
		if c.want == nil {
			if !errors.Is(got, c.err) {
				t.Errorf("%s: %v", name, got)
			}
			continue
		}
		if !errors.Is(got, c.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
	if strings.Contains(fullError(errors.New(googleLimit)).Error(), "googleapis") {
		t.Error("people should not read Google's JSON")
	}
}

// busy says "too fast" a number of times, then behaves.
type busy struct {
	*Folder
	mu      sync.Mutex
	refuse  int
	refused int
}

func (b *busy) Put(ctx context.Context, name string, r io.Reader) error {
	b.mu.Lock()
	no := b.refuse > 0
	if no {
		b.refuse--
		b.refused++
	}
	b.mu.Unlock()
	if no {
		io.Copy(io.Discard, r)
		return errors.New(googleLimit)
	}
	return b.Folder.Put(ctx, name, r)
}

func engineOn(t *testing.T, target Target) *Engine {
	t.Helper()
	c, keys, err := NewConfig("a long passphrase")
	if err != nil {
		t.Fatal(err)
	}
	if err := CreateRepo(context.Background(), target, "repo", c); err != nil {
		t.Fatal(err)
	}
	return &Engine{Target: target, Repo: "repo", Keys: keys, NewHash: func() hash.Hash { return sha256.New() }, Now: time.Now, Waits: []time.Duration{time.Millisecond, time.Millisecond}}
}

func TestAPlaceThatSaysTooFastIsWaitedFor(t *testing.T) {
	target := &busy{Folder: &Folder{Dir: t.TempDir()}}
	e := engineOn(t, target)
	target.refuse = 2
	var phases []string
	e.Report = func(p Progress) { phases = append(phases, p.Phase) }
	res, err := e.Run(context.Background(), &memSource{files: map[string]string{"a.txt": "one", "b.txt": "two"}})
	if err != nil || res.Uploaded != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	if !strings.Contains(strings.Join(phases, " "), "waiting") {
		t.Fatalf("nobody was told: %v", phases)
	}
	if names, _ := e.Snapshots(context.Background()); len(names) != 1 {
		t.Fatalf("%v", names)
	}
}

func TestAPlaceThatStaysBusyEndsTheRunAndTheNextGoesOn(t *testing.T) {
	target := &busy{Folder: &Folder{Dir: t.TempDir()}}
	e := engineOn(t, target)
	src := &memSource{files: map[string]string{"a.txt": "one"}}
	target.refuse = 100
	_, err := e.Run(context.Background(), src)
	if !errors.Is(err, ErrTargetBusy) {
		t.Fatalf("got %v", err)
	}
	if names, _ := e.Snapshots(context.Background()); len(names) != 0 {
		t.Fatal("a snapshot of what is not there")
	}
	target.refuse = 0
	if res, err := e.Run(context.Background(), src); err != nil || res.Uploaded != 1 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestStoppingEndsTheWait(t *testing.T) {
	target := &busy{Folder: &Folder{Dir: t.TempDir()}}
	e := engineOn(t, target)
	e.Waits = []time.Duration{time.Hour}
	target.refuse = 100
	ctx, cancel := context.WithCancel(context.Background())
	e.Report = func(p Progress) {
		if p.Phase == "waiting" {
			if p.Until == 0 {
				t.Error("nobody said until when")
			}
			cancel()
		}
	}
	done := make(chan error)
	go func() {
		_, err := e.Run(ctx, &memSource{files: map[string]string{"a.txt": "one"}})
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("it went on waiting")
	}
}

// batcher sends through Flush, as one rclone would.
type batcher struct {
	*Folder
	mu       sync.Mutex
	staged   map[string][]byte
	flushes  int
	failNext int
	direct   int
}

func (b *batcher) CanStage() bool { return true }

func (b *batcher) Stage(_ context.Context, name string, r io.Reader) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.staged[name] = data
	return nil
}

func (b *batcher) Flush(ctx context.Context, sent func(int64)) error {
	b.flushes++
	if b.failNext > 0 {
		b.failNext--
		return errors.New(googleLimit)
	}
	for name, data := range b.staged {
		if err := b.Folder.Put(ctx, name, bytes.NewReader(data)); err != nil {
			return err
		}
		sent(int64(len(data)))
	}
	clear(b.staged)
	return nil
}

func (b *batcher) Drop() { clear(b.staged) }

func (b *batcher) Put(ctx context.Context, name string, r io.Reader) error {
	if strings.Contains(name, "/blobs/") {
		b.direct++
	}
	return b.Folder.Put(ctx, name, r)
}

func TestSmallFilesGoInBatches(t *testing.T) {
	target := &batcher{Folder: &Folder{Dir: t.TempDir()}, staged: map[string][]byte{}}
	e := engineOn(t, target)
	files := map[string]string{}
	for i := range stageFiles + 5 {
		files[fmt.Sprintf("f%d.txt", i)] = fmt.Sprintf("content %d", i)
	}
	var last Progress
	e.Report = func(p Progress) { last = p }
	res, err := e.Run(context.Background(), &memSource{files: files})
	if err != nil || res.Uploaded != len(files) {
		t.Fatalf("%+v %v", res, err)
	}
	if target.direct != 0 || target.flushes != 2 {
		t.Fatalf("direct %d, flushes %d", target.direct, target.flushes)
	}
	if last.Files != last.FilesTotal || last.Bytes != last.BytesTotal || last.FilesTotal != len(files) {
		t.Fatalf("%+v", last)
	}
	dest := t.TempDir()
	if _, err := e.Restore(context.Background(), "", dest); err != nil {
		t.Fatal(err)
	}
}

func TestASnapshotNeverNamesWhatIsStillInABatch(t *testing.T) {
	target := &batcher{Folder: &Folder{Dir: t.TempDir()}, staged: map[string][]byte{}, failNext: 100}
	e := engineOn(t, target)
	_, err := e.Run(context.Background(), &memSource{files: map[string]string{"a.txt": "one"}})
	if !errors.Is(err, ErrTargetBusy) {
		t.Fatalf("got %v", err)
	}
	if names, _ := e.Snapshots(context.Background()); len(names) != 0 {
		t.Fatal("a snapshot without its files")
	}
}

func TestABatchThatFailedOnceGoesAgain(t *testing.T) {
	target := &batcher{Folder: &Folder{Dir: t.TempDir()}, staged: map[string][]byte{}, failNext: 1}
	e := engineOn(t, target)
	if res, err := e.Run(context.Background(), &memSource{files: map[string]string{"a.txt": "one"}}); err != nil || res.Uploaded != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if target.flushes != 2 {
		t.Fatalf("flushes %d", target.flushes)
	}
}

func TestAFileThatChangesIsNotStaged(t *testing.T) {
	target := &batcher{Folder: &Folder{Dir: t.TempDir()}, staged: map[string][]byte{}}
	e := engineOn(t, target)
	src := &memSource{files: map[string]string{"a.txt": "one", "b.txt": "two"}, lie: map[string]bool{"a.txt": true}}
	res, err := e.Run(context.Background(), src)
	if err != nil || res.Uploaded != 1 || res.Skipped != 1 {
		t.Fatalf("%+v %v", res, err)
	}
}

// small is a place that says how much room it has.
type small struct {
	*Folder
	free int64
	puts int
}

func (s *small) Space(context.Context) (int64, int64, bool) { return s.free, s.free * 2, true }

func (s *small) Put(ctx context.Context, name string, r io.Reader) error {
	s.puts++
	return s.Folder.Put(ctx, name, r)
}

func TestACloudTooSmallIsToldBeforeSending(t *testing.T) {
	target := &small{Folder: &Folder{Dir: t.TempDir()}, free: 10}
	e := engineOn(t, target)
	target.puts = 0
	_, err := e.Run(context.Background(), &memSource{files: map[string]string{"a.txt": strings.Repeat("x", 5000)}})
	if !errors.Is(err, ErrTargetFull) || target.puts != 0 {
		t.Fatalf("%v, %d sent", err, target.puts)
	}
}

func TestARestoreThatDoesNotFitDoesNotStart(t *testing.T) {
	target := &Folder{Dir: t.TempDir()}
	e := engineOn(t, target)
	if _, err := e.Run(context.Background(), &memSource{files: map[string]string{"a.txt": "one"}}); err != nil {
		t.Fatal(err)
	}
	full := errors.New("no room")
	e.Room = func(int64) error { return full }
	if _, err := e.Restore(context.Background(), "", t.TempDir()); !errors.Is(err, full) {
		t.Fatalf("got %v", err)
	}
}
