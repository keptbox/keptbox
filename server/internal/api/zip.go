package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// sendZip streams a zip of the items. Nothing is stored, and it starts at
// once. If it breaks, the connection is cut, so that the browser reports a
// failed download instead of keeping a file that looks complete.
func (s *server) sendZip(w http.ResponseWriter, r *http.Request, ids []string, name string) {
	s.sendZipOf(w, r, userFrom(r.Context()).ID, ids, name)
}

func (s *server) sendZipOf(w http.ResponseWriter, r *http.Request, owner string, ids []string, name string) {
	headers := func() {
		h := w.Header()
		h.Set("Content-Type", "application/zip")
		h.Set("Content-Disposition", attachment(name))
		h.Set("Content-Security-Policy", sandboxCSP)
		h.Set("Cache-Control", "no-store")
	}
	if r.Method == http.MethodHead { // only asked what would come: no file is read for it
		headers()
		return
	}
	entries, err := s.Drive.ZipEntries(r.Context(), owner, ids)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	headers()
	defer watched(w, r)()
	if err := s.Drive.SendZip(r.Context(), entries, w); err != nil {
		s.Log.Warn("zip stream failed", "err", err)
		panic(http.ErrAbortHandler)
	}
}

// zipDownload downloads files and folders as one zip: ?id=...&id=...
func (s *server) zipDownload(w http.ResponseWriter, r *http.Request) {
	ids := r.URL.Query()["id"]
	if len(ids) == 0 || len(ids) > 1000 {
		writeError(w, http.StatusBadRequest, "bad_request", "name between 1 and 1000 items with id=")
		return
	}
	r = s.asMember(r, ids[0])
	if !s.inScope(r, ids...) {
		s.fail(w, r, drive.ErrNotFound)
		return
	}
	name := "KeptBox files.zip"
	if len(ids) == 1 {
		n, err := s.Drive.Get(r.Context(), userFrom(r.Context()).ID, ids[0])
		if err != nil {
			s.fail(w, r, err)
			return
		}
		name = n.Name + ".zip"
	}
	s.sendZip(w, r, ids, name)
}

// exportAll downloads everything the user has, like Google Takeout.
func (s *server) exportAll(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	root, err := s.Drive.Root(r.Context(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.sendZip(w, r, []string{root.ID}, "kept-export-"+u.Username+"-"+time.Now().Format("2006-01-02")+".zip")
}

func (s *server) compress(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string   `json:"name"`
		IDs      []string `json:"ids"`
		Password string   `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.IDs) == 0 || len(in.IDs) > 1000 || strings.TrimSpace(in.Name) == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "give the zip a name and between 1 and 1000 items")
		return
	}
	if in.Password != "" && (len([]rune(in.Password)) < 4 || len(in.Password) > auth.MaxPasswordLen) {
		writeError(w, http.StatusBadRequest, "bad_request", "the password must be at least 4 characters")
		return
	}
	release, err := s.Preview.Limit(r.Context()) // heavy work, a few at a time
	if err != nil {
		return // the client went away while waiting
	}
	defer release()
	if !allowedStill(w, r) { // its turn can have taken a while
		return
	}
	if !s.inScope(r, in.IDs...) {
		s.fail(w, r, drive.ErrNotFound)
		return
	}
	n, err := s.Drive.Compress(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), in.Name, in.IDs, in.Password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

// adminDeleteUser deletes an account and all its files, for good. The
// request must repeat the username, so that a mistyped ID cannot do it.
func (s *server) adminDeleteUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Confirm string `json:"confirm"`
		adminProof
	}
	if !readJSON(w, r, &in) {
		return
	}
	actor := userFrom(r.Context())
	u, err := s.Auth.User(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if u.ID == actor.ID {
		writeError(w, http.StatusBadRequest, "invalid_input", "you cannot delete your own account")
		return
	}
	if in.Confirm != u.Username {
		writeError(w, http.StatusBadRequest, "confirm_mismatch", "type the username exactly to confirm")
		return
	}
	if !s.adminAgain(w, r, in.adminProof) {
		return
	}
	s.imports.Stop(u.ID) // nothing new comes in while it goes
	s.Backup.StopAll(u.ID)
	s.works.shut(u.ID)
	s.dupClean.stopAndWait(u.ID) // no background cleanup races with deleting the account
	// With many files it takes a while, and the admin may leave the page meanwhile.
	if err := s.Drive.DeleteAccount(context.WithoutCancel(r.Context()), u.ID, u.Username); err != nil && !errors.Is(err, drive.ErrNotFound) {
		s.works.open(u.ID) // whether they may still sign in is asked at the door
		s.fail(w, r, err)
		return
	}
	s.dupClean.drop(u.ID)
	s.davLocks.drop(u.ID)
	s.works.drop(u.ID)
	s.Log.Warn("account deleted", "by", actor.Username, "user", u.Username)
	w.WriteHeader(http.StatusNoContent)
}
