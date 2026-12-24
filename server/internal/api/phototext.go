package api

import "net/http"

// adminPhotoText says whether the text in photos is read here (ADR 0071), and how far it is.
func (s *server) adminPhotoText(w http.ResponseWriter, r *http.Request) {
	on, err := s.Drive.PhotoTextOn(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	done, total, err := s.Drive.PhotosRead(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := map[string]any{"available": s.FacesOn != nil && s.FacesOn.Load(), "on": on, "read": done, "photos": total}
	if s.TextsStatus != nil {
		if name, got, all, failed := s.TextsStatus.StatusNow(); name != "" || failed != "" {
			out["download"] = map[string]any{"file": name, "done": got, "total": all, "error": failed}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// adminSetPhotoText turns reading the text in photos on or off.
func (s *server) adminSetPhotoText(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On *bool `json:"on"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.On == nil {
		writeError(w, http.StatusBadRequest, "bad_request", "on must be true or false")
		return
	}
	if err := s.Drive.SetPhotoText(r.Context(), *in.On); err != nil {
		s.fail(w, r, err)
		return
	}
	s.Log.Info("text in photos", "by", userFrom(r.Context()).Username, "on", *in.On)
	w.WriteHeader(http.StatusNoContent)
}
