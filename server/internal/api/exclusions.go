package api

import (
	"context"
	"net/http"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// typeExclusions lists the folders left out of a kind's list.
func (s *server) typeExclusions(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.TypeExclusions(r.Context(), userFrom(r.Context()).ID, r.PathValue("category"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeExclusions(w, r, items)
}

// typeInclusions lists the folders a kind's list is kept to (2026-12-05).
func (s *server) typeInclusions(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.TypeInclusions(r.Context(), userFrom(r.Context()).ID, r.PathValue("category"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeExclusions(w, r, items)
}

// writeExclusions answers the folders left out, and the disk each is on, so that the apps show them under
// their disk (2026-11-24).
func (s *server) writeExclusions(w http.ResponseWriter, r *http.Request, items []drive.Node) {
	ids := make([]string, len(items))
	for i, n := range items {
		ids[i] = n.ID
	}
	within, err := s.Drive.WithinDisk(r.Context(), userFrom(r.Context()).ID, ids)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "disks": within})
}

// setTypeExclusions replaces the folders left out of a kind's list.
func (s *server) setTypeExclusions(w http.ResponseWriter, r *http.Request) {
	s.setTypeFolders(w, r, s.Drive.SetTypeExclusions)
}

// setTypeInclusions replaces the folders a kind's list is kept to; none puts the whole tree back.
func (s *server) setTypeInclusions(w http.ResponseWriter, r *http.Request) {
	s.setTypeFolders(w, r, s.Drive.SetTypeInclusions)
}

// maxListFolders is how many folders one list is kept to or without: everything at the top of a full account fits.
const maxListFolders = 1000

func (s *server) setTypeFolders(w http.ResponseWriter, r *http.Request, set func(ctx context.Context, userID, category string, folderIDs []string) ([]drive.Node, error)) {
	var in struct {
		Folders []string `json:"folders"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Folders) > maxListFolders {
		writeError(w, http.StatusBadRequest, "bad_request", "too many folders")
		return
	}
	items, err := set(r.Context(), userFrom(r.Context()).ID, r.PathValue("category"), in.Folders)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeExclusions(w, r, items)
}

// suggestedFolders lists the folders Photos could be kept to: those whose photos say when they were taken,
// not a program's pictures (2026-12-05).
func (s *server) suggestedFolders(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.SuggestedFolders(r.Context(), userFrom(r.Context()).ID, r.PathValue("category"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// shownFolders lists the folders a kind's list has something from now: where "Only these" begins (2026-12-24).
func (s *server) shownFolders(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.ShownFolders(r.Context(), userFrom(r.Context()).ID, r.PathValue("category"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeExclusions(w, r, items)
}
