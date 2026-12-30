package api

import (
	"net/http"
	"strings"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// fromBrowser says whether a request's session is not the app's own (review F1): a browser's, also
// when its cookie is sent as a Bearer token, or one the app got through a browser's sign-in before the
// account password was typed in the app. The web app's code comes from the server; with the vault only
// in the app, such a session gets no header to try passwords against and cannot write one.
func fromBrowser(r *http.Request) bool {
	return !appFrom(r.Context())
}

// confirmApp makes the app's session the app's own, with the account password: for a session the app
// got through the server's page (passkeys), which a stolen browser session could also have asked for.
func (s *server) confirmApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"` // the authenticator's, when two-factor is on (review A2)
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || !fromTheApp(r) {
		writeError(w, http.StatusForbidden, "app_only", "only the app can do this")
		return
	}
	if !s.passwordAgain(w, r, in.Password) { // limited like a sign-in
		return
	}
	// It stands in for a sign-in in the app, so it asks what a sign-in asks.
	if !s.secondFactor(w, r, userFrom(r.Context()), in.Code) {
		return
	}
	switch ok, err := s.Auth.MarkApp(r.Context(), tokenFrom(r)); {
	case err != nil:
		s.fail(w, r, err)
		return
	case !ok:
		writeError(w, http.StatusForbidden, "app_only", "only the app's own sign-in can be confirmed")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) getVault(w http.ResponseWriter, r *http.Request) {
	v, err := s.Drive.VaultHeader(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if v.AppOnly && fromBrowser(r) {
		v.Header = nil
	}
	writeJSON(w, http.StatusOK, v)
}

// vaultAppOnly turns the vault-only-in-the-app setting on (from anywhere) or off (from the app only:
// a page in a browser must not be able to undo it).
func (s *server) vaultAppOnly(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On bool `json:"on"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !in.On && fromBrowser(r) {
		writeError(w, http.StatusForbidden, "app_only", "this can be turned off only in the app")
		return
	}
	if err := s.Drive.SetVaultAppOnly(r.Context(), userFrom(r.Context()).ID, in.On); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// refusedInBrowser answers for a vault that opens only in the app, to a browser.
func (s *server) refusedInBrowser(w http.ResponseWriter, r *http.Request) bool {
	if !fromBrowser(r) {
		return false
	}
	v, err := s.Drive.VaultHeader(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return true
	}
	if v.AppOnly {
		writeError(w, http.StatusForbidden, "app_only", "this vault opens only in the KeptBox app")
		return true
	}
	return false
}

func (s *server) putVault(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Header   string `json:"header"`
		Revision int64  `json:"revision"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if s.refusedInBrowser(w, r) {
		return
	}
	if in.Header == "" || len(in.Header) > drive.MaxVaultHeader {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid vault header")
		return
	}
	v, err := s.Drive.SetVaultHeader(r.Context(), userFrom(r.Context()).ID, in.Header, in.Revision)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"revision": v.Revision, "began": v.Began})
}

func (s *server) vaultItems(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.VaultItems(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) putVaultItem(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Meta  string `json:"meta"`
		Began int64  `json:"began"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if s.refusedInBrowser(w, r) {
		return
	}
	if in.Meta == "" || len(in.Meta) > drive.MaxVaultMeta {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid vault item")
		return
	}
	if err := s.Drive.SetVaultItem(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), in.Meta, in.Began); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// trashVaultItem moves a sealed file to the trash while its sealed name is the one the caller gave it (If-Match: its SHA-256).
func (s *server) trashVaultItem(w http.ResponseWriter, r *http.Request) {
	if s.refusedInBrowser(w, r) {
		return
	}
	sum := strings.Trim(r.Header.Get("If-Match"), `"`)
	if sum == "" {
		writeError(w, http.StatusPreconditionRequired, "rev_required", "send If-Match with the SHA-256 of the sealed name")
		return
	}
	if err := s.Drive.TrashVaultItem(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), sum); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteVault starts the vault over, for whoever lost both its password and recovery key. The
// account password is asked again: a session left open must not be enough to wipe it.
func (s *server) deleteVault(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if s.refusedInBrowser(w, r) {
		return
	}
	u := userFrom(r.Context())
	if !s.passwordAgain(w, r, in.Password) { // limited like a sign-in
		return
	}
	if err := s.Drive.DeleteVault(r.Context(), u.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.Log.Info("vault deleted to start over", "user", u.Username)
	w.WriteHeader(http.StatusNoContent)
}
