package api

import (
	"cmp"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// Albums (ADR 0034). Who may do what is decided in the drive; these only read and answer.

func (s *server) albums(w http.ResponseWriter, r *http.Request) {
	// Without a kind those of photos: apps from before albums of songs know no others (ADR 0094).
	items, err := s.Drive.AlbumsOf(r.Context(), userFrom(r.Context()).ID, cmp.Or(r.URL.Query().Get("kind"), drive.AlbumPhotos))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) createAlbum(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name  string   `json:"name"`
		Kind  string   `json:"kind"`
		Items []string `json:"items"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Items) > drive.MaxAlbumAdd {
		writeError(w, http.StatusBadRequest, "bad_request", "at most 1000 items at a time")
		return
	}
	a, err := s.Drive.CreateAlbumOf(r.Context(), userFrom(r.Context()).ID, cmp.Or(in.Kind, drive.AlbumPhotos), in.Name, in.Items)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

func (s *server) album(w http.ResponseWriter, r *http.Request) {
	me, id := userFrom(r.Context()).ID, r.PathValue("album")
	a, err := s.Drive.AlbumInfo(r.Context(), me, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	members, err := s.Drive.AlbumMembers(r.Context(), me, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"album": a, "members": members})
}

func (s *server) updateAlbum(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name    *string `json:"name"`
		CoverID *string `json:"cover_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	me, id := userFrom(r.Context()).ID, r.PathValue("album")
	if err := s.Drive.UpdateAlbum(r.Context(), me, id, in.Name, in.CoverID); err != nil {
		s.fail(w, r, err)
		return
	}
	a, err := s.Drive.AlbumInfo(r.Context(), me, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *server) deleteAlbum(w http.ResponseWriter, r *http.Request) {
	if err := s.Drive.DeleteAlbum(r.Context(), userFrom(r.Context()).ID, r.PathValue("album")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) albumItems(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.AlbumItems(r.Context(), userFrom(r.Context()).ID, r.PathValue("album"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writePart(w, r, items)
}

func (s *server) addToAlbum(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []string `json:"items"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Items) == 0 || len(in.Items) > drive.MaxAlbumAdd {
		writeError(w, http.StatusBadRequest, "bad_request", "send between 1 and 1000 items")
		return
	}
	added, skipped, err := s.Drive.AddToAlbum(r.Context(), userFrom(r.Context()).ID, r.PathValue("album"), in.Items)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"added": added, "skipped": skipped})
}

// arrangeAlbum puts the songs of an album in this order.
func (s *server) arrangeAlbum(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []string `json:"items"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Items) > 10000 {
		writeError(w, http.StatusBadRequest, "bad_request", "at most 10000 items")
		return
	}
	if err := s.Drive.ArrangeAlbum(r.Context(), userFrom(r.Context()).ID, r.PathValue("album"), in.Items); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) removeFromAlbum(w http.ResponseWriter, r *http.Request) {
	if err := s.Drive.RemoveFromAlbum(r.Context(), userFrom(r.Context()).ID, r.PathValue("album"), r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// albumOpen opens an item for anyone in the album; the drive checks it all again.
func (s *server) albumOpen(r *http.Request) (*os.File, drive.Node, error) {
	return s.Drive.OpenAlbumItem(r.Context(), userFrom(r.Context()).ID, r.PathValue("album"), r.PathValue("id"))
}

func (s *server) shareAlbum(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	var in struct {
		Username string `json:"username"`
		CanAdd   *bool  `json:"can_add"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	// Only the owner may: asked first, so that trying names here tells a stranger nothing.
	if a, err := s.Drive.AlbumInfo(r.Context(), u.ID, r.PathValue("album")); err != nil {
		s.fail(w, r, err)
		return
	} else if !a.Mine {
		s.fail(w, r, drive.ErrAlbumOwnerOnly)
		return
	}
	if !s.maySearch(w, u.ID) {
		return
	}
	to, err := s.Auth.UserByUsername(r.Context(), strings.ToLower(strings.TrimSpace(in.Username)))
	if errors.Is(err, auth.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no_such_account", "there is no account with this username")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	canAdd := in.CanAdd == nil || *in.CanAdd
	if err := s.Drive.ShareAlbum(r.Context(), u.ID, r.PathValue("album"), to.ID, canAdd); err != nil {
		s.fail(w, r, err)
		return
	}
	s.Log.Info("album shared", "user", u.Username, "album", r.PathValue("album"), "with", to.Username, "can_add", canAdd)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) leaveAlbum(w http.ResponseWriter, r *http.Request) {
	if err := s.Drive.LeaveAlbum(r.Context(), userFrom(r.Context()).ID, r.PathValue("album"), r.PathValue("member")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
