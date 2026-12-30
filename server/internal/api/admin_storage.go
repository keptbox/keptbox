package api

import (
	"context"
	"errors"
	"net/http"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/names"
)

// Places on the server, chosen in the web app (ADR 0014). Each change asks for the password again:
// these reach outside what an account normally can.

var (
	errNoRclone   = errors.New("rclone is not installed on the server")
	errPlaceName  = errors.New("a place of that name exists")
	errFixedPlace = errors.New("this place is in the server's settings")
	errBadRemote  = errors.New("this is not an rclone remote")
	// The names `rclone config` accepts, and no more.
	rcloneRemoteRule = regexp.MustCompile(`^[\p{L}\p{N}_.+@][\p{L}\p{N}_.+@ -]*:[^\x00-\x1f]*$`)
)

type backupPlace struct {
	Name  string `json:"name"`
	Spec  string `json:"spec"`
	Fixed bool   `json:"fixed"`
}

func (s *server) passwordAgain(w http.ResponseWriter, r *http.Request, password string) bool {
	checked, ok := s.allowPassword(w, r)
	if !ok {
		return false
	}
	err := s.Auth.CheckPassword(r.Context(), userFrom(r.Context()).ID, password)
	checked(err)
	if err != nil {
		s.fail(w, r, err)
		return false
	}
	return allowedStill(w, r)
}

func (s *server) adminStorage(w http.ResponseWriter, r *http.Request) {
	disks, err := s.Drive.ManagedDisks(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	fixed, err := s.Drive.ListDisks(r.Context()) // those of the server's settings, read-only (ADR 0014)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	places := []backupPlace{}
	for _, name := range s.Backup.TargetNames() {
		spec, _ := s.Backup.Spec(name)
		places = append(places, backupPlace{Name: name, Spec: spec, Fixed: slices.Contains(s.Backup.Fixed, name)})
	}
	_, rcloneErr := exec.LookPath("rclone")
	writeJSON(w, http.StatusOK, map[string]any{"disks": disks, "fixed_disks": fixed, "places": places, "rclone": rcloneErr == nil,
		"container":   s.UpdateHow == "container", // where `rclone config` is typed (ADR 0124)
		"backup_hour": s.Backup.Hour(r.Context())})
}

// adminBackupHour chooses when backups run each night (K1040).
func (s *server) adminBackupHour(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hour int `json:"hour"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.Backup.SetHour(r.Context(), in.Hour); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminFolders lists the folders to choose from: without a path the disks and where else to start, with
// one the folders in it, and what can be done with it (ADR 0054).
func (s *server) adminFolders(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	items, err := s.Drive.BrowsePlaces(path)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := map[string]any{"items": items}
	if path != "" && r.URL.Query().Get("for") == "disk" {
		out["here"] = s.Drive.LookAtDiskPlace(path) // a disk may hold the data folder, a backup place not
	} else if path != "" {
		out["here"] = s.Drive.LookAtPlace(path)
	}
	writeJSON(w, http.StatusOK, out)
}

// newPlace makes the folder asked for with a disk or a backup place, after the password was checked.
// Without one there is nothing to make, nor to undo.
func (s *server) newPlace(path, name string) (string, func(), error) {
	if name == "" {
		return path, func() {}, nil
	}
	return s.Drive.NewPlace(path, name)
}

// adminAddDisk attaches a disk (ADR 0044): how it shows, who reaches it and how, and a limit. A request
// with only user_id, as the web app sent before, attaches it for that person to read, as before.
func (s *server) adminAddDisk(w http.ResponseWriter, r *http.Request) {
	var in struct {
		drive.DiskSpec
		NewFolder string `json:"new_folder"` // made in path, and attached instead of it
		UserID    string `json:"user_id"`
		Password  string `json:"password"`
	}
	if !readJSON(w, r, &in) || !s.passwordAgain(w, r, in.Password) {
		return
	}
	owner := userFrom(r.Context()).ID
	if in.Layout == "" && in.UserID != "" {
		owner = in.UserID
		in.Layout, in.InPhotos = drive.LayoutShared, true
		in.People = []drive.DiskPerson{{UserID: in.UserID}}
	}
	path, undo, err := s.newPlace(in.Path, in.NewFolder)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	in.Path = path
	if in.NewFolder != "" {
		err = s.Drive.MarkDisk(path) // just made, so surely there, though empty
	}
	if err == nil {
		err = s.notABackupPlace(path)
	}
	var disk drive.ManagedDisk
	if err == nil {
		disk, err = s.Drive.AttachDisk(r.Context(), owner, in.DiskSpec)
	}
	if err != nil {
		undo()
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, disk)
}

// adminChangeDisk changes who reaches a disk, the limits, and whether its photos show.
func (s *server) adminChangeDisk(w http.ResponseWriter, r *http.Request) {
	var in struct {
		drive.DiskSpec
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) || !s.passwordAgain(w, r, in.Password) {
		return
	}
	disk, err := s.Drive.ChangeDisk(r.Context(), r.PathValue("id"), in.DiskSpec)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, disk)
}

// errOverlapsBackup is a disk and a backup place one inside the other: the disk would list the backup,
// or the backup would hold the disk (ADR 0044).
var errOverlapsBackup = errors.New("a disk and a backup place may not be one inside the other")

// notABackupPlace refuses a disk folder that a backup place is in, or that is in one.
func (s *server) notABackupPlace(path string) error {
	real, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return nil // CheckPlace says what is wrong with it
	}
	for _, name := range s.Backup.TargetNames() {
		spec, _ := s.Backup.Spec(name)
		if strings.HasPrefix(spec, "rclone:") || !filepath.IsAbs(spec) {
			continue
		}
		place, err := filepath.EvalSymlinks(spec)
		if err != nil {
			place = filepath.Clean(spec)
		}
		if within(real, place) || within(place, real) {
			return errOverlapsBackup
		}
	}
	return nil
}

// notADisk refuses a backup place that a disk is in, or that is in one: whoever writes to the disk could change the backups.
func (s *server) notADisk(ctx context.Context, real string) error {
	attached, err := s.Drive.ListDisks(ctx)
	if err != nil {
		return err
	}
	managed, err := s.Drive.ManagedDisks(ctx)
	if err != nil {
		return err
	}
	paths := []string{}
	for _, a := range attached {
		paths = append(paths, a.Path)
	}
	for _, m := range managed {
		paths = append(paths, m.Path)
	}
	for _, p := range paths {
		if disk := config.Real(p); within(real, disk) || within(disk, real) {
			return errOverlapsBackup
		}
	}
	return nil
}

func within(path, parent string) bool {
	rel, err := filepath.Rel(parent, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (s *server) adminRemoveDisk(w http.ResponseWriter, r *http.Request) {
	var in passwordBody
	if !readJSON(w, r, &in) || !s.passwordAgain(w, r, in.Password) {
		return
	}
	if err := s.Drive.RemoveDisk(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) adminAddPlace(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name      string `json:"name"`
		Path      string `json:"path"`
		NewFolder string `json:"new_folder"` // made in path, and used instead of it
		Remote    string `json:"remote"`
		Password  string `json:"password"`
	}
	if !readJSON(w, r, &in) || !s.passwordAgain(w, r, in.Password) {
		return
	}
	if in.Remote != "" {
		in.NewFolder = ""
	}
	path, undo, err := s.newPlace(in.Path, in.NewFolder)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	spec, err := s.placeSpec(path, in.Remote)
	if err == nil && in.Remote == "" {
		err = s.notADisk(r.Context(), spec)
	}
	if err == nil {
		err = s.addPlace(r.Context(), in.Name, spec)
	}
	if err != nil {
		undo()
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, backupPlace{Name: strings.TrimSpace(in.Name), Spec: spec})
}

func (s *server) placeSpec(path, remote string) (string, error) {
	if remote != "" {
		if !rcloneRemoteRule.MatchString(remote) || strings.HasPrefix(remote, "-") {
			return "", errBadRemote
		}
		return "rclone:" + remote, nil
	}
	return s.Drive.CheckPlace(path)
}

func (s *server) addPlace(ctx context.Context, name, spec string) error {
	clean, err := names.Clean(name)
	if err != nil {
		return err
	}
	if _, taken := s.Backup.Spec(clean); taken {
		return errPlaceName
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO backup_places (name, spec, created_at) VALUES (?, ?, ?)`, clean, spec, time.Now().UnixMilli()); err != nil {
		return err
	}
	s.Backup.AddPlace(clean, spec)
	return nil
}

// adminRemovePlace removes a place. If backups go there it says whose, and removing it anyway stops
// those: a place that is gone is the one running the server's to decide. Nothing on it is deleted.
func (s *server) adminRemovePlace(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
		Force    bool   `json:"force"`
	}
	if !readJSON(w, r, &in) || !s.passwordAgain(w, r, in.Password) {
		return
	}
	name := r.PathValue("name")
	if slices.Contains(s.Backup.Fixed, name) {
		s.fail(w, r, errFixedPlace)
		return
	}
	users, err := s.Backup.Users(r.Context(), name)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(users) > 0 && !in.Force {
		writeJSON(w, http.StatusConflict, map[string]any{"error": apiError{Code: "place_in_use", Message: "backups go to this place: " + strings.Join(users, ", ")}, "users": users})
		return
	}
	if err := s.Backup.DropPlace(r.Context(), name); err != nil {
		s.fail(w, r, err)
		return
	}
	res, err := s.DB.ExecContext(r.Context(), `DELETE FROM backup_places WHERE name = ?`, name)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "no such place")
		return
	}
	s.Backup.RemovePlace(name)
	w.WriteHeader(http.StatusNoContent)
}

// adminRemotes lists what rclone knows on this server: `rclone config` reaches some 70 services,
// and each can be a place for backups. Each comes with its kind ("drive", "webdav"), so that the web app
// can say what a remote named "server:" is (K1753).
func (s *server) adminRemotes(w http.ResponseWriter, r *http.Request) {
	items, types := []string{}, map[string]string{}
	if out, err := exec.CommandContext(r.Context(), "rclone", "listremotes", "--long").Output(); err == nil {
		items, types = parseRemotes(string(out))
	} else if out, err := exec.CommandContext(r.Context(), "rclone", "listremotes").Output(); err == nil {
		items, _ = parseRemotes(string(out)) // an rclone too old for --long: names only
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "types": types})
}

// parseRemotes reads `rclone listremotes [--long]`: a name ending in ":" on each line, then its kind.
// A name may hold spaces, so the kind is what follows the last ":" of the line.
func parseRemotes(out string) ([]string, map[string]string) {
	items, types := []string{}, map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		i := strings.LastIndex(line, ":")
		if i <= 0 {
			continue
		}
		name := line[:i+1]
		items = append(items, name)
		if kind := strings.TrimSpace(line[i+1:]); kind != "" {
			types[name] = kind
		}
	}
	return items, types
}
