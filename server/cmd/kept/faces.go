package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/faces"
	"github.com/keptbox/keptbox/server/internal/preview"
)

// facesLoop reads one's photos for faces in the background (ADR 0039), from their prepared previews, a
// photo at a time, resting as long as it works. The models are fetched first; without the network it
// tries again later. The recognizer is the one the administrator chose (K1716), taken at each round; with
// faces turned off, nothing is fetched and no helper started until they are turned on again.
func facesLoop(ctx context.Context, log *slog.Logger, d *drive.Drive, p *preview.Service, newFinder func(choice string) *faces.Finder) {
	choice, _ := d.FacesModel(ctx)
	f := newFinder(choice)
	defer func() { f.Close() }()
	ready := false
	for {
		if now, err := d.FacesModel(ctx); err == nil && now != f.Choice() {
			f.Close()
			f = newFinder(now)
			ready = false
			log.Info("faces: the model chosen", "model", now)
		}
		off := f.Choice() == faces.Off
		if !ready && !off {
			if err := f.Prepare(ctx); err != nil {
				log.Warn("faces: the models", "err", err)
			} else if again, err := d.FacesEngine(ctx, f.Engine()); err != nil {
				log.Warn("faces: the models", "err", err)
			} else {
				if again > 0 {
					log.Info("faces: other models, photos without faces read again", "models", f.Engine(), "photos", again)
				}
				ready = true
			}
		}
		if ready && !off {
			if err := scanFaces(ctx, log, d, p, f); err != nil && ctx.Err() == nil {
				log.Warn("faces", "err", err)
			}
		}
		wait := 10 * time.Minute
		if !ready && !off {
			wait = 30 * time.Minute
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-d.FacesWakes():
		}
	}
}

// scanFaces goes through what is waiting. The helper stopping ends the round: it is started again next.
func scanFaces(ctx context.Context, log *slog.Logger, d *drive.Drive, p *preview.Service, f *faces.Finder) error {
	for {
		batch, err := d.PhotosToScan(ctx, 200) // looking for them reads every photo's note: not for a few at a time
		if err != nil || len(batch) == 0 {
			return err
		}
		looked := 0
		for _, n := range batch {
			started := time.Now()
			key := fmt.Sprintf("%s-%d", n.ID, n.Rev)
			path, ok := p.PreparedPath(key)
			if !ok {
				if _, here := prepareOne(ctx, log, d, p, n); !here {
					continue // in the trash since the list was made: looked at when it comes back
				}
				path, ok = p.PreparedPath(key)
			}
			var found []drive.FoundFace
			if ok {
				helperTurns.Lock()
				started = time.Now()
				found, err = f.Find(ctx, path)
				helperTurns.Unlock()
				if errors.Is(err, faces.ErrHelper) {
					return err
				}
				if err != nil {
					log.Debug("faces: a picture", "node", n.ID, "err", err)
					found = nil
				}
			}
			if err := d.SaveFaces(ctx, n, found); err != nil {
				return err
			}
			looked++
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Since(started)):
			}
		}
		if looked == 0 {
			return nil // all of them went to the trash meanwhile: the next round has a new list
		}
	}
}
