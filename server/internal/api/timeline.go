package api

import (
	"net/http"
	"slices"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// How many files one answer has at most, but for a single month with more: that comes whole.
const timelineMost = 2000

// timeline is the whole list of photos or videos for a phone that keeps it (ADR 0069). Without months, each month's
// count and tag; with them, the files of as many of those as fit, whole months only: the rest are asked for again.
func (s *server) timeline(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := drive.BrowseQuery{Category: q.Get("type"), NoHidden: q.Get("no_hidden") == "1"}
	if query.Category != "images" && query.Category != "videos" {
		writeError(w, http.StatusBadRequest, "bad_request", "type must be images or videos")
		return
	}
	months, err := s.Drive.Timeline(r.Context(), userFrom(r.Context()).ID, query)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	asked := q["month"]
	if len(asked) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"months": months})
		return
	}
	type full struct {
		drive.TimelineMonth
		Items []drive.Node `json:"items"`
	}
	out, n := []full{}, 0
	for _, m := range months {
		if !slices.Contains(asked, m.Month) {
			continue
		}
		if n += m.Count; n > timelineMost && len(out) > 0 {
			break
		}
		items, err := s.Drive.TimelineFiles(r.Context(), m)
		if err == nil {
			items, err = s.Drive.WithDurations(r.Context(), items)
		}
		if items, err = s.withFavorites(r, items, err); err != nil {
			s.fail(w, r, err)
			return
		}
		out = append(out, full{m, items})
	}
	writeJSON(w, http.StatusOK, map[string]any{"months": out})
}
