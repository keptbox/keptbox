package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/keptbox/keptbox/server/internal/update"
	"github.com/keptbox/keptbox/server/internal/version"
)

// New versions: whether the server asks, what it found, and how this server is updated (ADR 0049).

// UpdatesOn is the administrator's setting: asked at the setup, on unless turned off.
func UpdatesOn(ctx context.Context, db *sql.DB) bool {
	var v string
	err := db.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = 'update_check'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return true
	}
	return err == nil && v != "off"
}

type updatesOut struct {
	Check   bool            `json:"check"`   // the administrator lets the server ask
	Address bool            `json:"address"` // false when the server's settings turn asking off
	Current string          `json:"current"`
	Latest  *update.Release `json:"latest"` // newer than this one, signed; null if none known
	How     string          `json:"how"`    // button, container or command
}

func (s *server) updates(ctx context.Context) updatesOut {
	how := s.UpdateHow
	if how == "" {
		how = "command"
	}
	out := updatesOut{Check: UpdatesOn(ctx, s.DB), Address: s.Updates != nil, Current: version.Version, How: how}
	if out.Check {
		out.Latest = s.Updates.Available()
	}
	return out
}

func (s *server) adminUpdates(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.updates(r.Context()))
}

func (s *server) adminSetUpdates(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Check bool `json:"check"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	value := "on"
	if !in.Check {
		value = "off"
	}
	_, err := s.DB.ExecContext(r.Context(),
		`INSERT INTO server_settings (key, value) VALUES ('update_check', ?)
		 ON CONFLICT (key) DO UPDATE SET value = excluded.value`, value)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if s.Updates != nil {
		// Asked now (or forgotten now), not tomorrow; it must not hold the answer up.
		go s.Updates.CheckNow(context.WithoutCancel(r.Context()))
	}
	writeJSON(w, http.StatusOK, s.updates(r.Context()))
}

var errNotHere = errors.New("this server is not updated from the web app: see how on the Administration page")

// adminInstallUpdate does what kept update does, after the password, then starts the server again.
func (s *server) adminInstallUpdate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !s.passwordAgain(w, r, in.Password) {
		return
	}
	if s.InstallUpdate == nil || s.Restart == nil {
		writeError(w, http.StatusConflict, "not_here", errNotHere.Error())
		return
	}
	if !s.updating.TryLock() {
		writeError(w, http.StatusConflict, "busy", "an update is being installed")
		return
	}
	v, err := s.InstallUpdate(r.Context())
	if err != nil {
		s.updating.Unlock() // else it stays: the server starts again, and a second one until then would take the new build for the one before
		if errors.Is(err, update.ErrUpToDate) {
			writeError(w, http.StatusConflict, "up_to_date", "this is the newest version")
			return
		}
		s.Log.Warn("update not installed", "err", err)
		writeError(w, http.StatusBadGateway, "update_failed", "the update was not installed: "+err.Error())
		return
	}
	s.Log.Info("update installed; starting again", "version", v, "was", version.Version)
	writeJSON(w, http.StatusAccepted, map[string]string{"version": v})
	s.Restart()
}

// appUpdate tells the Android app of the newest release's app, signed like the server's build (ADR 0049).
// Anyone signed in may ask: it is the same for everyone, and says nothing about the server.
func (s *server) appUpdate(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Version string `json:"version,omitempty"`
		URL     string `json:"url,omitempty"`
	}{}
	if UpdatesOn(r.Context(), s.DB) {
		out.Version, out.URL = s.Updates.App()
	}
	writeJSON(w, http.StatusOK, out)
}
