package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/preview"
)

// looksLoop looks at the prepared photos, for the similar and the blurred ones on Clean up (ADR 0068): one at a time,
// resting twice as long as it works, for nobody waits for it.
func looksLoop(ctx context.Context, log *slog.Logger, d *drive.Drive, p *preview.Service) {
	for {
		if err := lookAll(ctx, d, p); err != nil && ctx.Err() == nil {
			log.Warn("looking at photos", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Minute):
		}
	}
}

func lookAll(ctx context.Context, d *drive.Drive, p *preview.Service) error {
	for {
		batch, err := d.PhotosToLook(ctx, 100)
		if err != nil || len(batch) == 0 {
			return err
		}
		looks := make([]*drive.PhotoLook, len(batch))
		for i, n := range batch {
			started := time.Now()
			if l, ok := p.Look(fmt.Sprintf("%s-%d", n.ID, n.Rev)); ok {
				looks[i] = &drive.PhotoLook{Hash: l.Hash, Sharp: l.Sharp}
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(2 * time.Since(started)):
			}
		}
		if err := d.SaveLooks(ctx, batch, looks); err != nil {
			return err
		}
	}
}
