package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/keptbox/keptbox/server/internal/helpers"
	"github.com/keptbox/keptbox/server/internal/preview"
)

// helpersLoop fetches the programs the server runs beside itself, unless they are there (K1717), and
// hands them on: ffmpeg and the PDF drawing to the previews, the python to faces. Faces start once, after
// the first try: with the fetched python when it worked, else with the system's, if any. Without the
// network it tries again every hour.
func helpersLoop(ctx context.Context, log *slog.Logger, kit *helpers.Kit, p *preview.Service, startFaces func(python string)) {
	started := false
	for {
		if err := kit.Ensure(ctx); err == nil {
			p.UseHelpers(kit.FFmpeg(), kit.Python(), kit.PDFScript())
			log.Info("helpers: ready", "ffmpeg", kit.FFmpeg() != "", "python", kit.Python())
			if !started {
				startFaces(kit.Python())
			}
			return
		} else if ctx.Err() == nil {
			log.Warn("helpers: could not fetch the programs for pictures of videos, PDFs and faces; trying again in an hour (KEPT_HELPERS=off stops this)", "err", err)
		}
		if !started {
			startFaces("") // the system's python meanwhile, if it has OpenCV
			started = true
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
	}
}
