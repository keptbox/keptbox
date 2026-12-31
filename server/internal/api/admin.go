package api

import (
	"database/sql"
	"errors"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/update"
	"github.com/keptbox/keptbox/server/internal/version"
)

// admin requires a signed-in administrator.
func (s *server) admin(h http.HandlerFunc) http.Handler {
	return s.authed(func(w http.ResponseWriter, r *http.Request) {
		if !userFrom(r.Context()).IsAdmin {
			writeError(w, http.StatusForbidden, "forbidden", "only administrators can do this")
			return
		}
		h(w, r)
	})
}

type adminUser struct {
	auth.User
	UsedBytes int64 `json:"used_bytes"`
}

type overview struct {
	Update      *update.Release `json:"update"`
	Version     string          `json:"version"`
	Database    string          `json:"database"` // sqlite or postgres (ADR 0040)
	Users       int             `json:"users"`
	ActiveUsers int             `json:"active_users"`
	Files       int64           `json:"files"`
	Bytes       int64           `json:"bytes"`
	DiskFree    *int64          `json:"disk_free"`
	DiskTotal   *int64          `json:"disk_total"`
	// The folder with the database and the small pictures, where it is not in the data folder (ADR 0139).
	FastDir   string `json:"fast_dir,omitempty"`
	FastFree  *int64 `json:"fast_free,omitempty"`
	FastTotal *int64 `json:"fast_total,omitempty"`
	// The last time the server stopped unexpectedly, and how: from CrashFile (K1102).
	Crash   string `json:"crash,omitempty"`
	CrashAt int64  `json:"crash_at,omitempty"`
}

// CrashFile is where the Go runtime writes what made the server stop unexpectedly.
func CrashFile(cfg config.Config) string { return filepath.Join(cfg.FastState(), "last-crash.txt") }

// lastCrash is the end of CrashFile, when there is one.
func (s *server) lastCrash() (string, int64) {
	p := CrashFile(s.Config)
	fi, err := os.Stat(p)
	if err != nil || fi.Size() == 0 {
		return "", 0
	}
	f, err := os.Open(p)
	if err != nil {
		return "", 0
	}
	defer f.Close()
	const most = 16 << 10
	if fi.Size() > most {
		f.Seek(fi.Size()-most, io.SeekStart)
	}
	b, _ := io.ReadAll(io.LimitReader(f, most))
	return string(b), fi.ModTime().UnixMilli()
}

// adminForgetCrash empties CrashFile, once read.
func (s *server) adminForgetCrash(w http.ResponseWriter, r *http.Request) {
	if err := os.Truncate(CrashFile(s.Config), 0); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) adminOverview(w http.ResponseWriter, r *http.Request) {
	users, err := s.Auth.Users(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	files, bytes, err := s.Drive.Totals(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	o := overview{Version: version.Version, Database: db.DialectOf(s.DB).String(), Users: len(users), Files: files, Bytes: bytes, Update: s.Updates.Available()}
	for _, u := range users {
		if !u.Disabled {
			o.ActiveUsers++
		}
	}
	if free, total, ok := s.Drive.DiskSpace(); ok {
		o.DiskFree, o.DiskTotal = &free, &total
	}
	if o.FastDir = s.Config.FastDir; o.FastDir != "" {
		if free, total, ok := s.Drive.QuickSpace(); ok {
			o.FastFree, o.FastTotal = &free, &total
		}
	}
	o.Crash, o.CrashAt = s.lastCrash()
	writeJSON(w, http.StatusOK, o)
}

func (s *server) adminUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.Auth.Users(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	usage, err := s.Drive.UsageByUser(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]adminUser, len(users))
	for i, u := range users {
		out[i] = adminUser{User: u, UsedBytes: usage[u.ID]}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// adminProof is the administrator's own password, which some changes to an account ask for.
type adminProof struct {
	OwnPassword string `json:"own_password"`
}

func (s *server) adminAgain(w http.ResponseWriter, r *http.Request, p adminProof) bool {
	if p.OwnPassword == "" { // no try is counted
		writeError(w, http.StatusForbidden, "password_needed", "this needs your own password too")
		return false
	}
	return s.passwordAgain(w, r, p.OwnPassword)
}

func (s *server) adminCreateUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		auth.NewUser
		adminProof
	}
	if !readJSON(w, r, &in) || in.IsAdmin && !s.adminAgain(w, r, in.adminProof) {
		return
	}
	u, err := s.Auth.CreateUser(r.Context(), in.NewUser, in.IsAdmin, func(tx *sql.Tx, u auth.User) error {
		_, err := s.Drive.CreateRoot(r.Context(), tx, u.ID, u.Username)
		return err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.Log.Info("account created", "by", userFrom(r.Context()).Username, "user", u.Username, "admin", u.IsAdmin)
	writeJSON(w, http.StatusCreated, adminUser{User: u})
}

func (s *server) adminUpdateUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		auth.UserChange
		adminProof
	}
	if !readJSON(w, r, &in) {
		return
	}
	actor := userFrom(r.Context())
	before, err := s.Auth.User(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if (in.Password != nil || in.IsAdmin != nil && *in.IsAdmin && !before.IsAdmin) && !s.adminAgain(w, r, in.adminProof) {
		return
	}
	u, err := s.Auth.UpdateUser(r.Context(), actor.ID, before.ID, in.UserChange)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if u.Disabled {
		s.dupClean.stop(u.ID)
		s.works.shut(u.ID)
		s.imports.Stop(u.ID)
		s.Backup.StopAll(u.ID)
	} else {
		s.works.open(u.ID)
	}
	used, err := s.Drive.Usage(r.Context(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.Log.Info("account changed", "by", actor.Username, "user", u.Username)
	writeJSON(w, http.StatusOK, adminUser{User: u, UsedBytes: used})
}

func (s *server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
		// RemoveAppPasswords also disconnects everything using WebDAV, for when
		// the password may have been stolen. Left out, it is true (K1781, audit A3):
		// a new password keeps no way in made with the old one unless asked to.
		RemoveAppPasswords *bool `json:"remove_app_passwords"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	u := userFrom(r.Context())
	checked, ok := s.allowPassword(w, r)
	if !ok {
		return
	}
	err := s.Auth.ChangePassword(r.Context(), u.ID, in.Current, in.New, tokenFrom(r),
		in.RemoveAppPasswords != nil && !*in.RemoveAppPasswords)
	checked(err)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) devices(w http.ResponseWriter, r *http.Request) {
	items, err := s.Auth.Devices(r.Context(), userFrom(r.Context()).ID, tokenFrom(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) signOutDevice(w http.ResponseWriter, r *http.Request) {
	if err := s.Auth.SignOutDevice(r.Context(), userFrom(r.Context()).ID, r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) signOutOthers(w http.ResponseWriter, r *http.Request) {
	if err := s.Auth.SignOutOthers(r.Context(), userFrom(r.Context()).ID, tokenFrom(r)); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
