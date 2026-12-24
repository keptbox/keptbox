package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/faces"
	"github.com/keptbox/keptbox/server/internal/preview"
)

// helperTurns has the helpers that look into photos, for faces and for text, take turns: they never work both at once.
var helperTurns sync.Mutex

// photoReader is what reads the text; phototext.Reader, or a test's.
type photoReader interface {
	Prepare(ctx context.Context) error
	Read(ctx context.Context, path string) (string, error)
	Close()
}

// textsLoop reads the text in photos in the background (ADR 0071), from their prepared previews, a photo at a time. The
// helper lets everything else on the machine go first, so it rests only on a small machine or during an import. Only when
// the administrator turned it on: until then nothing is fetched or started.
func textsLoop(ctx context.Context, log *slog.Logger, d *drive.Drive, p *preview.Service, r photoReader, status *faces.Status) {
	defer r.Close()
	ready := false
	for {
		wait := 10 * time.Minute
		if on, err := d.PhotoTextOn(ctx); err != nil {
			log.Warn("photo text", "err", err)
		} else if on {
			if !ready {
				err := r.Prepare(ctx)
				if ready = err == nil; !ready {
					log.Warn("photo text: the models", "err", err)
					wait = 30 * time.Minute
				}
			}
			if ready {
				small := p.PreparesAtOnce() < 2
				rest := func(took time.Duration) time.Duration { return restAfter(took, small, d.BringingIn()) }
				if err := readTexts(ctx, log, d, p, r, rest); err != nil && ctx.Err() == nil {
					log.Warn("photo text", "err", err)
					status.Failed(err.Error())
				} else {
					status.Failed("")
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-d.TextsWakes():
		}
	}
}

// readTexts goes through what is waiting. It ends when reading is turned off meanwhile, or the helper stops: that one is
// started again at the next round. rest says how long to pause after a photo that took so long.
func readTexts(ctx context.Context, log *slog.Logger, d *drive.Drive, p *preview.Service, r photoReader, rest func(time.Duration) time.Duration) error {
	for {
		batch, err := d.PhotosToRead(ctx, 100)
		if err != nil || len(batch) == 0 {
			return err
		}
		for _, n := range batch {
			if on, err := d.PhotoTextOn(ctx); err != nil || !on {
				return err
			}
			key := fmt.Sprintf("%s-%d", n.ID, n.Rev)
			path, ok := p.PreparedPath(key)
			if !ok {
				prepareOne(ctx, log, d, p, n)
				path, ok = p.PreparedPath(key)
			}
			var text string
			var took time.Duration
			if ok {
				helperTurns.Lock()
				started := time.Now()
				text, err = r.Read(ctx, path)
				took = time.Since(started)
				helperTurns.Unlock()
				if errors.Is(err, faces.ErrHelper) {
					return err
				}
				if err != nil {
					log.Debug("photo text: a picture", "node", n.ID, "err", err)
				}
			}
			if err := d.SavePhotoText(ctx, n, text); err != nil {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(rest(took)):
			}
		}
	}
}
