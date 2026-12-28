package api

import (
	"context"
	"hash"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/keptbox/keptbox/server/internal/backup"
	"github.com/zeebo/blake3"
)

// NewBackup builds the backup manager from the server's settings.
func NewBackup(d Deps) *backup.Manager {
	m := &backup.Manager{DB: d.DB, Specs: map[string]string{}, Log: d.Log, Source: d.Drive.BackupSource,
		NewHash:       func() hash.Hash { return blake3.New() },
		Staging:       filepath.Join(d.Config.StateDir(), "backup-staging"),
		RestoreFolder: d.Drive.RestoreFolder,
		Restored:      d.Drive.Rescan,
		Room:          d.Drive.RoomFor,
	}
	for _, t := range d.Config.BackupTargets {
		m.Specs[t.Name] = t.Spec
		m.Names = append(m.Names, t.Name)
	}
	m.Fixed = slices.Clone(m.Names)
	// Those added in the web app; a place in the settings keeps its name.
	rows, err := d.DB.QueryContext(context.Background(), `SELECT name, spec FROM backup_places ORDER BY created_at`)
	if err != nil {
		d.Log.Warn("reading backup places", "err", err)
		return m
	}
	var gone []string
	for rows.Next() {
		var name, spec string
		if rows.Scan(&name, &spec) != nil || m.Specs[name] != "" {
			continue
		}
		// Places made by connecting Google Drive from the web app, which is gone (ADR 0035, K1104): they go
		// too, with the backups to them. Nothing on Google Drive is deleted.
		if strings.HasPrefix(spec, "rclone:keptbox-gdrive") {
			gone = append(gone, name)
			continue
		}
		m.AddPlace(name, spec)
	}
	rows.Close()
	for _, name := range gone {
		ctx := context.Background()
		if err := m.DropPlace(ctx, name); err == nil {
			_, err = d.DB.ExecContext(ctx, `DELETE FROM backup_places WHERE name = ?`, name)
		}
		d.Log.Info("a Google Drive place made in the web app was taken away", "place", name)
	}
	return m
}

func (s *server) backupStatus(w http.ResponseWriter, r *http.Request) {
	st, err := s.Backup.Status(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *server) backupEnable(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Target     string `json:"target"`
		Passphrase string `json:"passphrase"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	me := userFrom(r.Context()).ID
	if in.Passphrase != "" && !s.newBackups.Allow(me) { // each is a new one on the place, and slow to make
		w.Header().Set("Retry-After", "600")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many backups turned on; wait a few minutes")
		return
	}
	if err := s.Backup.Enable(r.Context(), me, in.Target, in.Passphrase); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) backupFolders(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Target  string   `json:"target"`
		Folders []string `json:"folders"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Folders) > maxListFolders {
		writeError(w, http.StatusBadRequest, "bad_request", "too many folders")
		return
	}
	id := userFrom(r.Context()).ID
	for _, folder := range in.Folders {
		if _, err := s.Drive.Get(r.Context(), id, folder); err != nil {
			s.fail(w, r, err) // only one's own
			return
		}
	}
	if err := s.Backup.SetFolders(r.Context(), id, in.Target, in.Folders); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type backupPlaceBody struct {
	Target     string `json:"target"`
	Snapshot   string `json:"snapshot"`
	Passphrase string `json:"passphrase"`
}

func (s *server) backupDisable(w http.ResponseWriter, r *http.Request) {
	var in backupPlaceBody
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.Backup.Disable(r.Context(), userFrom(r.Context()).ID, in.Target); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) backupRun(w http.ResponseWriter, r *http.Request) {
	var in backupPlaceBody
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.Backup.Start(userFrom(r.Context()).ID, in.Target); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *server) backupStop(w http.ResponseWriter, r *http.Request) {
	var in backupPlaceBody
	if !readJSON(w, r, &in) {
		return
	}
	s.Backup.Stop(userFrom(r.Context()).ID, in.Target)
	w.WriteHeader(http.StatusNoContent)
}

// A passphrase given here opens a backup the server has no key for. It is limited like a password:
// a wrong guess costs the server real work, and each right one opens someone's files.
func (s *server) backupSnapshots(w http.ResponseWriter, r *http.Request) {
	var in backupPlaceBody
	if !readJSON(w, r, &in) {
		return
	}
	checked := func(error) {}
	if in.Passphrase != "" {
		var ok bool
		if checked, ok = s.allowPassword(w, r); !ok {
			return
		}
	}
	items, err := s.Backup.Snapshots(r.Context(), userFrom(r.Context()).ID, in.Target, in.Passphrase)
	checked(err)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) backupRestore(w http.ResponseWriter, r *http.Request) {
	var in backupPlaceBody
	if !readJSON(w, r, &in) {
		return
	}
	if in.Passphrase != "" { // the try is not given back: whether it was right shows only later, in the background
		if _, ok := s.allowPassword(w, r); !ok {
			return
		}
	}
	if err := s.Backup.Restore(userFrom(r.Context()).ID, in.Target, in.Snapshot, in.Passphrase); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}
