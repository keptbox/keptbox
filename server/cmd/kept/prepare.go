package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/preview"
)

// prepareLoop makes previews ahead of anyone looking at them: right after an upload, and in the
// background for what was there already. Several at once where the machine has the places for it
// (preview.PreparesAtOnce), and it lets whoever is looking at pictures go first. On a small machine it is one
// at a time, resting as long as it works. Whoever looks at a picture before this reached it gets it made on
// the spot.
func prepareLoop(ctx context.Context, log *slog.Logger, d *drive.Drive, p *preview.Service) {
	check := time.NewTicker(10 * time.Minute)
	defer check.Stop()
	for {
		if _, err := d.IndexPhotos(ctx); err != nil && ctx.Err() == nil {
			log.Warn("prepare: reading photos", "err", err)
		}
		if _, err := d.IndexSongs(ctx); err != nil && ctx.Err() == nil {
			log.Warn("prepare: reading songs", "err", err)
		}
		made, err := prepareAll(ctx, log, d, p, p.PreparesAtOnce() < 2)
		if err != nil && ctx.Err() == nil {
			log.Warn("prepare", "err", err)
		}
		if made > 0 {
			d.WakeFaces() // what was made may have faces to read
			d.WakeTexts() // and text
		}
		select {
		case <-ctx.Done():
			return
		case <-check.C:
		case <-d.PreparingWakes():
			// Files come in bursts.
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}
}

// restAfter is how long to rest after a picture that took so long: four times that while an import goes on, once on
// a small machine, else not at all.
func restAfter(took time.Duration, small, importing bool) time.Duration {
	switch {
	case importing:
		return 4 * took
	case small:
		return took
	}
	return 0
}

// prepareAll goes through what is waiting, and answers how many it was. With rest, it pauses between pictures.
func prepareAll(ctx context.Context, log *slog.Logger, d *drive.Drive, p *preview.Service, rest bool) (made int, err error) {
	ctx = preview.Ahead(ctx)
	for {
		batch, err := d.PhotosToPrepare(ctx, 50)
		if err != nil || len(batch) == 0 {
			return made, err
		}
		next := make(chan drive.Node)
		var work sync.WaitGroup
		var failed atomic.Pointer[error]
		var done atomic.Int32
		workers := p.PreparesAtOnce()
		if d.BringingIn() {
			workers = 1 // the files that come want the disk first; who looks at a picture still gets it made
		}
		for range workers {
			work.Go(func() {
				for n := range next {
					if failed.Load() != nil {
						continue
					}
					started := time.Now()
					hash, here := prepareOne(ctx, log, d, p, n)
					err := ctx.Err()
					if err == nil && here {
						err = d.MarkPrepared(ctx, n, hash)
						done.Add(1)
					}
					if err != nil {
						failed.Store(&err)
						continue
					}
					if pause := restAfter(time.Since(started), rest, d.BringingIn()); pause > 0 {
						select {
						case <-ctx.Done():
						case <-time.After(pause):
						}
					}
				}
			})
		}
		for _, n := range batch {
			next <- n
		}
		close(next)
		work.Wait()
		if err := failed.Load(); err != nil {
			return made, *err
		}
		made += int(done.Load())
		if done.Load() == 0 {
			return made, nil // all of them went to the trash meanwhile: the next round has a new list
		}
	}
}

// prepareOne makes the previews of one. here is false when it went to the trash meanwhile, by itself or with its folder: it
// waits as it did, for when it comes back. So does one that came when the server had too much open: it would never have had
// its picture, its faces and its text. One whose file cannot be opened is here, and has no preview.
func prepareOne(ctx context.Context, log *slog.Logger, d *drive.Drive, p *preview.Service, n drive.Node) (hash []byte, here bool) {
	f, _, err := d.Open(ctx, n.OwnerID, n.ID)
	if err != nil {
		if _, err := d.Get(ctx, n.OwnerID, n.ID); errors.Is(err, drive.ErrNotFound) {
			return nil, false
		}
		if f, _, err = d.Open(ctx, n.OwnerID, n.ID); err != nil { // once more: it may have come back from the trash between the two
			return nil, !drive.IsBusy(err)
		}
	}
	defer f.Close()
	key := fmt.Sprintf("%s-%d", n.ID, n.Rev)
	// A film with no picture yet gets one from ffmpeg, where it is installed (K115).
	if mime := ""; !p.HasThumbnail(key) {
		if n.Mime != nil {
			mime = *n.Mime
		}
		if p.CanFrame(n.Name, mime) {
			if drive.IsBusy(p.Frame(ctx, key, n.Name, mime, f)) {
				return nil, false
			}
		}
	}
	hash, err = p.Prepare(ctx, key, f)
	if drive.IsBusy(err) {
		return nil, false
	}
	if err != nil && !errors.Is(err, preview.ErrUnsupported) && !errors.Is(err, preview.ErrTooLarge) && ctx.Err() == nil {
		log.Warn("prepare", "node", n.ID, "err", err)
	}
	return hash, true
}
