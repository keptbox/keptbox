package api

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/keptbox/keptbox/server/internal/drive"
)

const (
	maxPhoneFolders = 200
	maxPhoneBytes   = 256 << 10
	maxPhoneName    = 100
)

var phoneID = regexp.MustCompile(`^[0-9A-Za-z-]{8,64}$`)

// phones lists what the person's phones back up, for a new one to offer the same (ADR 0110).
func (s *server) phones(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.Phones(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) keepPhone(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name    string                       `json:"name"`
		Folders []map[string]json.RawMessage `json:"folders"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	id, name := r.PathValue("id"), strings.TrimSpace(in.Name)
	if !phoneID.MatchString(id) || name == "" || utf8.RuneCountInString(name) > maxPhoneName || in.Folders == nil || len(in.Folders) > maxPhoneFolders {
		writeError(w, http.StatusBadRequest, "bad_request", "a phone needs an id, a name and its folders, at most 200")
		return
	}
	folders, err := json.Marshal(in.Folders)
	if err != nil || len(folders) > maxPhoneBytes {
		writeError(w, http.StatusBadRequest, "bad_request", "too much is said of the folders")
		return
	}
	if err := s.Drive.KeepPhone(r.Context(), userFrom(r.Context()).ID, drive.Phone{ID: id, Name: name, Folders: folders}); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) forgetPhone(w http.ResponseWriter, r *http.Request) {
	if err := s.Drive.ForgetPhone(r.Context(), userFrom(r.Context()).ID, r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
