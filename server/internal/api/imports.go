package api

import (
	"net/http"
	"strings"

	"github.com/keptbox/keptbox/server/internal/importer"
)

// Bringing files in from another service (K1041, ADR 0036): one import per person at a time, in the
// background; this says how it goes, starts one, and stops it.

func (s *server) importStatus(w http.ResponseWriter, r *http.Request) {
	// dropbox: whether this server can bring files in from Dropbox (an app key is set, K1140).
	writeJSON(w, http.StatusOK, map[string]any{"job": s.imports.Status(userFrom(r.Context()).ID), "dropbox": s.imports.DropboxKey != ""})
}

func (s *server) importStart(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind     string `json:"kind"` // webdav, takeout, dropbox or immich
		URL      string `json:"url"`
		Code     string `json:"code"` // dropbox: what its page showed
		Username string `json:"username"`
		Password string `json:"password"`
		APIKey   string `json:"api_key"` // immich: one made there, used for this run only and kept nowhere
		NodeID   string `json:"node_id"`
		// immich: what is left out, asked at the start (the owner, 2026-12-09, 2026-12-12); all come unless said
		NoAlbums bool `json:"no_albums"`
		NoPeople bool `json:"no_people"`
		NoPhotos bool `json:"no_photos"`
		NoVideos bool `json:"no_videos"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	user := userFrom(r.Context()).ID
	var err error
	switch strings.TrimSpace(in.Kind) {
	case "webdav":
		root, rerr := s.Drive.Root(r.Context(), user)
		if rerr != nil {
			s.fail(w, r, rerr)
			return
		}
		err = s.imports.WebDAV(r.Context(), user, root.ID, in.URL, in.Username, in.Password)
	case "dropbox":
		root, rerr := s.Drive.Root(r.Context(), user)
		if rerr != nil {
			s.fail(w, r, rerr)
			return
		}
		err = s.imports.DropboxImport(r.Context(), user, root.ID, in.Code)
	case "immich":
		root, rerr := s.Drive.Root(r.Context(), user)
		if rerr != nil {
			s.fail(w, r, rerr)
			return
		}
		err = s.imports.Immich(r.Context(), user, root.ID, in.URL, in.APIKey, importer.ImmichWhat{Albums: !in.NoAlbums, People: !in.NoPeople, NoPhotos: in.NoPhotos, NoVideos: in.NoVideos})
	case "takeout":
		if _, gerr := s.Drive.Get(r.Context(), user, in.NodeID); gerr != nil {
			s.fail(w, r, gerr)
			return
		}
		err = s.imports.Takeout(user, in.NodeID)
	default:
		err = importer.ErrBadAddress
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": s.imports.Status(user)})
}

// dropboxStart begins a Dropbox sign-in (K1140): the page to open, where Dropbox shows a code to paste.
func (s *server) dropboxStart(w http.ResponseWriter, r *http.Request) {
	address, err := s.imports.DropboxStart(userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": address})
}

func (s *server) importStop(w http.ResponseWriter, r *http.Request) {
	s.imports.Stop(userFrom(r.Context()).ID)
	w.WriteHeader(http.StatusNoContent)
}
