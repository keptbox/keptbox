package api

import "net/http"

// photoReading says whether faces are looked for and text is read in one's own photos (ADR 0082), and whether the
// administrator has each turned on for this server.
func (s *server) photoReading(w http.ResponseWriter, r *http.Request) {
	people, texts, err := s.Drive.PhotoReading(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	model, err := s.Drive.FacesModel(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	reads, err := s.Drive.PhotoTextOn(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	here := s.FacesOn != nil && s.FacesOn.Load()
	type choice struct {
		On     bool `json:"on"`
		Server bool `json:"server"`
	}
	writeJSON(w, http.StatusOK, map[string]choice{"people": {people, here && model != "off"}, "texts": {texts, here && reads}})
}

// setPhotoReading keeps the person's own choice; against one, what was found of it is deleted.
func (s *server) setPhotoReading(w http.ResponseWriter, r *http.Request) {
	var in struct {
		People *bool `json:"people"`
		Texts  *bool `json:"texts"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.People == nil && in.Texts == nil {
		writeError(w, http.StatusBadRequest, "bad_request", "people or texts must be true or false")
		return
	}
	if err := s.Drive.SetPhotoReading(r.Context(), userFrom(r.Context()).ID, in.People, in.Texts); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
