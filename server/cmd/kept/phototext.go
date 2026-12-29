package main

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/faces"
	"github.com/keptbox/keptbox/server/internal/phototext"
	"github.com/keptbox/keptbox/server/internal/preview"
)

// helperTurns has the helpers that look into photos, for faces and for text, take turns: they never work both at once.
var helperTurns sync.Mutex

// photoReader is what reads the text; phototext.Reader, or a test's.
type photoReader interface {
	Prepare(ctx context.Context) error
	Read(ctx context.Context, paths []string) ([]phototext.Read, error)
	Close()
}

// textsAtOnce is how many photos the helper is given together, to work on side by side.
const textsAtOnce = 8

// textsLoop reads the text in photos in the background (ADR 0071), from their prepared previews, several at a time. The
// helper lets everything else on the machine go first, so it rests, and takes them one by one, only on a small machine
// or during an import. Only when the administrator turned it on: until then nothing is fetched or started.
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
				many := func() int {
					if small || d.BringingIn() {
						return 1
					}
					return textsAtOnce
				}
				if err := readTexts(ctx, log, d, p, r, many, rest); err != nil && ctx.Err() == nil {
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

// readTexts goes through what is waiting, as many together as many says. It ends when reading is turned off meanwhile,
// or the helper stops: those are started again at the next round. rest says how long to pause after some that took so
// long.
func readTexts(ctx context.Context, log *slog.Logger, d *drive.Drive, p *preview.Service, r photoReader, many func() int, rest func(time.Duration) time.Duration) error {
	for {
		waiting, err := d.PhotosToRead(ctx, 100)
		if err != nil || len(waiting) == 0 {
			return err
		}
		read := 0
		for len(waiting) > 0 {
			if on, err := d.PhotoTextOn(ctx); err != nil || !on {
				return err
			}
			part := waiting[:min(len(waiting), max(1, many()))]
			waiting = waiting[len(part):]
			var paths []string
			of := make([]int, len(part)) // which of paths each is, from 1; none: there is nothing to read it from
			away := make([]bool, len(part))
			for i, n := range part {
				key := fmt.Sprintf("%s-%d", n.ID, n.Rev)
				path, ok := p.PreparedPath(key)
				if !ok {
					_, here := prepareOne(ctx, log, d, p, n)
					away[i] = !here
					path, ok = p.PreparedPath(key)
				}
				if ok {
					paths = append(paths, path)
					of[i] = len(paths)
				}
			}
			var got []phototext.Read
			var took time.Duration
			if len(paths) > 0 {
				helperTurns.Lock()
				started := time.Now()
				got, err = r.Read(ctx, paths)
				took = time.Since(started)
				helperTurns.Unlock()
				if err != nil {
					return err
				}
			}
			for i, n := range part {
				if away[i] {
					continue // in the trash since the list was made: read when it comes back
				}
				var text string
				if of[i] > 0 {
					it := got[of[i]-1]
					if text = it.Text; it.Err != nil {
						log.Debug("photo text: a picture", "node", n.ID, "err", it.Err)
					}
				}
				if err := d.SavePhotoText(ctx, n, text); err != nil {
					return err
				}
				read++
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(rest(took)):
			}
		}
		if read == 0 {
			return nil // all of them went to the trash meanwhile: the next round has a new list
		}
	}
}
