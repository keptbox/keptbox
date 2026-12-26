package api

import (
	"net/http"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// arrangePhotos puts one's own photos into folders by album and by date (ADR 0107), or with "plan" says how many would go
// and changes nothing. In the background it is a work like a long move (ADR 0104).
func (s *server) arrangePhotos(w http.ResponseWriter, r *http.Request) {
	var in struct {
		drive.Arrangement
		Plan       bool `json:"plan"`
		Background bool `json:"background"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.From) == 0 {
		writeError(w, http.StatusBadRequest, "bad_request", "say which folders the photos are in now")
		return
	}
	user := userFrom(r.Context()).ID
	if in.Plan {
		plan, err := s.Drive.PlanArrange(r.Context(), user, in.Arrangement)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, plan)
		return
	}
	s.work(w, r, "arrange", in.From[0].Into, len(in.From), in.Background, func(r *http.Request) ([]drive.Node, []refusal, error) {
		went, refused, err := s.Drive.Arrange(r.Context(), user, in.Arrangement)
		return went, s.said(r, refused), err
	})
}

// phoneAlbums takes a phone's word on which of its albums photos are of that were on the server before it came to send them
// (ADR 0107): by the album's name, their files here.
func (s *server) phoneAlbums(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Albums map[string][]string `json:"albums"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	noted, err := s.Drive.PhoneAlbums(r.Context(), userFrom(r.Context()).ID, in.Albums)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"noted": noted})
}
