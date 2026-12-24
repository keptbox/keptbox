package api

import "net/http"

// arrivals says what others sent through the person's open links and is not seen yet (ADR 0079).
func (s *server) arrivals(w http.ResponseWriter, r *http.Request) {
	a, err := s.Drive.Arrivals(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"arrivals": a})
}

// arrivalsSeen puts it away, on every device, up to what was shown.
func (s *server) arrivalsSeen(w http.ResponseWriter, r *http.Request) {
	var in struct {
		To int64 `json:"to"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.To <= 0 {
		writeError(w, http.StatusBadRequest, "bad_request", "to is what the arrivals said")
		return
	}
	if err := s.Drive.ArrivalsSeen(r.Context(), userFrom(r.Context()).ID, in.To); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
