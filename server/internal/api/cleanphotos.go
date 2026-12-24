package api

import (
	"net/http"

	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/preview"
)

// Photos to clean up (ADR 0068): similar, blurred, screenshots. Only shown; deleting is the ordinary trash.

type cleanGroup struct {
	Best  string       `json:"best"`
	Kept  []string     `json:"kept"`
	Items []drive.Node `json:"items"`
}

func (s *server) cleanPhotos(w http.ResponseWriter, r *http.Request) {
	q, user := r.URL.Query(), userFrom(r.Context()).ID
	kind := q.Get("kind")
	offset, okO := wholeNumber(q.Get("offset"))
	limit, okL := wholeNumber(q.Get("limit"))
	if !okO || !okL || limit > 500 || (kind != "" && kind != "similar" && kind != "blurred" && kind != "screenshots") {
		writeError(w, http.StatusBadRequest, "bad_request", "kind must be similar, blurred or screenshots, and limit a whole number up to 500")
		return
	}
	if limit == 0 {
		limit = 100
	}
	found, err := s.Drive.CleanPhotosPart(r.Context(), user, drive.CleanLimits{Same: preview.SameLook, Blurred: preview.BlurredBelow}, offset == 0)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if kind == "" {
		one := func(count int, bytes int64) map[string]any { return map[string]any{"count": count, "bytes": bytes} }
		writeJSON(w, http.StatusOK, map[string]any{
			"similar":     one(len(found.Similar), found.Bytes.Similar),
			"blurred":     one(len(found.Blurred), found.Bytes.Blurred),
			"screenshots": one(len(found.Screenshots), found.Bytes.Screenshots),
			"waiting":     found.Waiting,
		})
		return
	}
	if kind == "similar" {
		groups := []cleanGroup{}
		from := min(int(offset), len(found.Similar))
		to := min(from+int(limit), len(found.Similar))
		for _, g := range found.Similar[from:to] {
			nodes, err := s.Drive.DuplicateCopies(r.Context(), user, g.IDs)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			if len(nodes) > 1 { // one put in the trash meanwhile leaves no group
				groups = append(groups, cleanGroup{Best: g.Best, Kept: g.Kept, Items: inOrder(nodes, g.IDs)})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"groups": groups, "total": len(found.Similar), "more": to < len(found.Similar)})
		return
	}
	ids := found.Blurred
	if kind == "screenshots" {
		ids = found.Screenshots
	}
	from := min(int(offset), len(ids))
	to := min(from+int(limit), len(ids))
	nodes, err := s.Drive.DuplicateCopies(r.Context(), user, ids[from:to])
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": inOrder(nodes, ids[from:to]), "total": len(ids), "more": to < len(ids)})
}

func inOrder(nodes []drive.Node, ids []string) []drive.Node {
	by := make(map[string]drive.Node, len(nodes))
	for _, n := range nodes {
		by[n.ID] = n
	}
	out := make([]drive.Node, 0, len(nodes))
	for _, id := range ids {
		if n, ok := by[id]; ok {
			out = append(out, n)
		}
	}
	return out
}

// keepPhotos notes that these stay, and are not offered for cleaning up again.
func (s *server) keepPhotos(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if len(body.IDs) == 0 || len(body.IDs) > 1000 {
		writeError(w, http.StatusBadRequest, "bad_request", "give up to 1000 ids")
		return
	}
	kept, err := s.Drive.KeepPhotos(r.Context(), userFrom(r.Context()).ID, body.IDs)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"kept": kept})
}
