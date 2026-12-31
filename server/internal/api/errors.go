package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/backup"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/importer"
	"github.com/keptbox/keptbox/server/internal/names"
	"github.com/keptbox/keptbox/server/internal/preview"
	"github.com/keptbox/keptbox/server/internal/share"
)

var errorMap = []struct {
	err    error
	status int
	code   string
}{
	{drive.ErrDiskAway, http.StatusConflict, "disk_away"}, // before "not found": a file on such a disk is both, and is not gone
	{drive.ErrNotFound, http.StatusNotFound, "not_found"},
	{drive.ErrAlbumName, http.StatusBadRequest, "invalid_name"},
	{drive.ErrAlbumKind, http.StatusBadRequest, "bad_request"},
	{drive.ErrPersonName, http.StatusBadRequest, "invalid_name"},
	{drive.ErrFacesModel, http.StatusBadRequest, "invalid_model"},
	{drive.ErrFacesDiffer, http.StatusConflict, "faces_differ"},
	{drive.ErrNotAlbumItem, http.StatusBadRequest, "not_album_item"},
	{drive.ErrAlbumOwnerOnly, http.StatusForbidden, "owner_only"},
	{drive.ErrAlbumViewOnly, http.StatusForbidden, "view_only"},
	{drive.ErrAlbumSelf, http.StatusBadRequest, "own_account"},
	{backup.ErrNoSuchTarget, http.StatusBadRequest, "no_such_target"},
	{backup.ErrShortPassphrase, http.StatusBadRequest, "short_passphrase"},
	{backup.ErrLongPassphrase, http.StatusBadRequest, "long_passphrase"},
	{backup.ErrNotEnabled, http.StatusConflict, "backup_off"},
	{backup.ErrWrongKey, http.StatusForbidden, "wrong_passphrase"},
	{backup.ErrBusy, http.StatusConflict, "backup_busy"},
	{backup.ErrTargetBusy, http.StatusServiceUnavailable, "target_busy"},
	{backup.ErrTargetGone, http.StatusConflict, "target_gone"},
	{backup.ErrNotYours, http.StatusConflict, "backup_not_yours"},
	{backup.ErrTargetFull, http.StatusInsufficientStorage, "target_full"},
	{drive.ErrReadOnlyDisk, http.StatusForbidden, "read_only_disk"},
	{drive.ErrDiskItself, http.StatusForbidden, "disk_itself"},
	{drive.ErrDiskLimit, http.StatusInsufficientStorage, "disk_limit"},
	{drive.ErrBadLayout, http.StatusBadRequest, "bad_request"},
	{drive.ErrNoPeople, http.StatusBadRequest, "bad_request"},
	{errOverlapsBackup, http.StatusConflict, "overlaps_backup"},
	{errAppChallenge, http.StatusBadRequest, "bad_challenge"},
	{errAppCode, http.StatusBadRequest, "bad_code"},
	{errNoRclone, http.StatusConflict, "no_rclone"},
	{backup.ErrBadHour, http.StatusBadRequest, "bad_request"},
	{importer.ErrRunning, http.StatusConflict, "import_running"},
	{importer.ErrBadAddress, http.StatusBadRequest, "bad_request"},
	{importer.ErrRefused, http.StatusBadRequest, "import_refused"},
	{importer.ErrNotWebDAV, http.StatusBadRequest, "import_not_webdav"},
	{importer.ErrNotImmich, http.StatusBadRequest, "import_not_immich"},
	{importer.ErrImmichKey, http.StatusBadRequest, "import_key_refused"},
	{importer.ErrImmichNoKey, http.StatusBadRequest, "bad_request"},
	{importer.ErrImmichNothing, http.StatusBadRequest, "bad_request"},
	{importer.ErrForbidden, http.StatusBadRequest, "import_forbidden"},
	{importer.ErrTooMany, http.StatusBadRequest, "import_too_many"},
	{importer.ErrNoDropbox, http.StatusNotFound, "dropbox_not_set_up"},
	{importer.ErrDropboxExpired, http.StatusBadRequest, "dropbox_expired"},
	{importer.ErrDropboxCode, http.StatusBadRequest, "dropbox_code_refused"},
	{errPlaceName, http.StatusConflict, "name_taken"},
	{errFixedPlace, http.StatusForbidden, "fixed_place"},
	{errBadRemote, http.StatusBadRequest, "bad_remote"},
	{drive.ErrPlaceNotAllowed, http.StatusForbidden, "place_not_allowed"},
	{drive.ErrPlaceNotFolder, http.StatusBadRequest, "place_not_folder"},
	{drive.ErrPlaceDataFolder, http.StatusBadRequest, "place_data_folder"},
	{drive.ErrKeptBoxOwn, http.StatusConflict, "keptbox_own"},
	{drive.ErrPlaceHome, http.StatusBadRequest, "place_home"},
	{drive.ErrPlaceProgram, http.StatusBadRequest, "place_program"},
	{drive.ErrPlaceExists, http.StatusConflict, "place_exists"},
	{drive.ErrPlaceNoWrite, http.StatusForbidden, "place_not_writable"},
	{drive.ErrDiskNameTaken, http.StatusConflict, "name_taken"},
	{drive.ErrStorageUnavailable, http.StatusServiceUnavailable, "storage_unavailable"},
	{auth.ErrNotFound, http.StatusNotFound, "not_found"},
	{drive.ErrConflict, http.StatusConflict, "conflict"},
	{drive.ErrNotZip, http.StatusUnsupportedMediaType, "not_zip"},
	{drive.ErrZipPassword, http.StatusUnprocessableEntity, "zip_password"},
	{drive.ErrExtractIntoVault, http.StatusUnprocessableEntity, "extract_into_vault"},
	{drive.ErrUnknownCategory, http.StatusBadRequest, "bad_request"},
	{drive.ErrNotInVaultFolder, http.StatusUnprocessableEntity, "not_in_vault_folder"},
	{drive.ErrVaultFolder, http.StatusForbidden, "vault_folder"},
	{errNotAllowed, http.StatusForbidden, "not_allowed"},
	{errLockedClosed, http.StatusForbidden, "locked"},
	{errTooMuchWork, http.StatusTooManyRequests, "rate_limited"},
	{errMayNotDelete, http.StatusForbidden, "not_allowed"},
	{errMayNotAdd, http.StatusForbidden, "not_allowed"},
	{errMayNotReplace, http.StatusForbidden, "not_allowed"},
	{errOnlyOwner, http.StatusForbidden, "not_owner"},
	{drive.ErrRestoreOutside, http.StatusForbidden, "not_owner"},
	{drive.ErrZipTooDeep, http.StatusUnprocessableEntity, "zip_too_deep"},
	{drive.ErrZipTooMany, http.StatusUnprocessableEntity, "zip_too_many"},
	{drive.ErrZipBadPath, http.StatusUnprocessableEntity, "zip_bad_path"},
	{drive.ErrZipDishonest, http.StatusUnprocessableEntity, "zip_dishonest"},
	{drive.ErrDiskConflict, http.StatusConflict, "disk_conflict"},
	{drive.ErrStale, http.StatusPreconditionFailed, "stale"},
	{drive.ErrOtherVault, http.StatusConflict, "other_vault"},
	{drive.ErrNotDir, http.StatusBadRequest, "not_a_folder"},
	{drive.ErrIsDir, http.StatusBadRequest, "is_a_folder"},
	{drive.ErrCycle, http.StatusBadRequest, "cycle"},
	{drive.ErrTooDeep, http.StatusBadRequest, "too_deep"},
	{drive.ErrRoot, http.StatusBadRequest, "root"},
	{drive.ErrLockVault, http.StatusUnprocessableEntity, "vault_folder"},
	{drive.ErrLockOnDisk, http.StatusUnprocessableEntity, "lock_on_disk"},
	{drive.ErrNotInTrash, http.StatusBadRequest, "not_in_trash"},
	{drive.ErrNotFavorable, http.StatusBadRequest, "not_favorable"},
	{drive.ErrNotSame, http.StatusConflict, "not_same"},
	{drive.ErrCopyDiffers, http.StatusConflict, "copy_differs"},
	{errCleanRunning, http.StatusConflict, "clean_running"},
	{errMayNotMove, http.StatusForbidden, "not_allowed"},
	{errMayNotRestore, http.StatusForbidden, "not_allowed"},
	{drive.ErrOffsetMismatch, http.StatusConflict, "offset_mismatch"},
	{drive.ErrUploadBusy, http.StatusLocked, "upload_busy"},
	{drive.ErrTooLarge, http.StatusRequestEntityTooLarge, "too_large"},
	{drive.ErrTooManyUploads, http.StatusTooManyRequests, "too_many_uploads"},
	{preview.ErrUnsupported, http.StatusUnsupportedMediaType, "no_preview"},
	{preview.ErrBadEdit, http.StatusBadRequest, "bad_request"},
	{preview.ErrNotEditable, http.StatusUnsupportedMediaType, "not_editable"},
	{preview.ErrNotText, http.StatusUnsupportedMediaType, "not_text"},
	{preview.ErrNotArchive, http.StatusUnsupportedMediaType, "not_archive"},
	{preview.ErrTooLarge, http.StatusRequestEntityTooLarge, "too_large_to_preview"},
	{preview.ErrEntryTooBig, http.StatusRequestEntityTooLarge, "entry_too_large"},
	{preview.ErrEncrypted, http.StatusUnprocessableEntity, "encrypted"},
	{preview.ErrUnreadable, http.StatusUnprocessableEntity, "unreadable"},
	{preview.ErrBudget, http.StatusUnprocessableEntity, "archive_too_large"},
	{preview.ErrDeadline, http.StatusUnprocessableEntity, "archive_too_slow"},
	{preview.ErrTooMany, http.StatusUnprocessableEntity, "archive_too_many_files"},
	{preview.ErrEntryNotFound, http.StatusNotFound, "not_found"},
	{share.ErrNotFound, http.StatusNotFound, "link_not_found"},
	{share.ErrExpired, http.StatusGone, "link_expired"},
	{share.ErrExhausted, http.StatusGone, "link_exhausted"},
	{share.ErrPasswordRequired, http.StatusUnauthorized, "password_required"},
	{share.ErrBadPassword, http.StatusUnauthorized, "bad_password"},
	{share.ErrInvalid, http.StatusBadRequest, "invalid_link"},
	{share.ErrNotAllowed, http.StatusForbidden, "not_allowed"},
	{names.ErrInvalid, http.StatusBadRequest, "invalid_name"},
	{drive.ErrArrangeDate, http.StatusBadRequest, "bad_request"},
	{auth.ErrInvalidInput, http.StatusBadRequest, "invalid_input"},
	{auth.ErrBadCredentials, http.StatusUnauthorized, "bad_credentials"},
	{auth.ErrSessionNotFound, http.StatusUnauthorized, "unauthenticated"},
	{auth.ErrPageKeyTaken, http.StatusConflict, "page_key_taken"},
	{auth.ErrTOTPRequired, http.StatusUnauthorized, "totp_required"},
	{auth.ErrBadCode, http.StatusUnauthorized, "bad_code"},
	{auth.ErrTOTPOn, http.StatusConflict, "totp_on"},
	{auth.ErrTOTPOff, http.StatusConflict, "totp_off"},
	{auth.ErrTOTPBegin, http.StatusConflict, "totp_begin"},
	{auth.ErrSetupDone, http.StatusConflict, "setup_done"},
	{auth.ErrUsernameTaken, http.StatusConflict, "username_taken"},
	{auth.ErrEmailTaken, http.StatusConflict, "email_taken"},
	{auth.ErrDisabled, http.StatusForbidden, "disabled"},
	{auth.ErrLastAdmin, http.StatusConflict, "last_admin"},
	{auth.ErrWrongPassword, http.StatusForbidden, "wrong_password"},
	{auth.ErrNoPassword, http.StatusForbidden, "no_password"},
	{drive.ErrVersionNotFound, http.StatusNotFound, "not_found"},
	{drive.ErrQuotaExceeded, http.StatusRequestEntityTooLarge, "quota_exceeded"},
	{drive.ErrLinkFull, http.StatusRequestEntityTooLarge, "link_full"},
	{drive.ErrFileKind, http.StatusUnsupportedMediaType, "file_kind"},
	{drive.ErrFileFalse, http.StatusUnsupportedMediaType, "file_false"},
	{drive.ErrDiskFull, http.StatusInsufficientStorage, "disk_full"},
	{drive.ErrStorageOffline, http.StatusServiceUnavailable, "storage_offline"},
	{drive.ErrStorageReadOnly, http.StatusServiceUnavailable, "storage_read_only"},
	// Not 403, which the apps take for a right the person lost in a shared folder.
	{drive.ErrDiskPermission, http.StatusInternalServerError, "disk_permission"},
	{drive.ErrFileTooBigForDisk, http.StatusRequestEntityTooLarge, "file_too_big_for_disk"},
}

// errorCode is the stable code and the message for people of err, as fail would answer it; for one of many
// answered together (K1770). Anything unknown is logged and hidden.
func (s *server) errorCode(r *http.Request, err error) (code, message string) {
	err = s.Drive.OrAway(err)
	for _, m := range errorMap {
		if errors.Is(err, m.err) {
			return m.code, err.Error()
		}
	}
	if away := s.Drive.StorageProblem(); away != nil { // whatever failed, it did because of that
		return s.errorCode(r, away)
	}
	s.Log.Error("request failed", "method", r.Method, "path", logPath(r), "err", err)
	if known := s.Drive.StorageError(err); known != nil {
		if errors.Is(known, drive.ErrDiskFull) {
			s.giveRoom(r)
		}
		return s.errorCode(r, known)
	}
	return "internal", "something went wrong on the server"
}

// giveRoom gives up some of the room set aside after r could not be done for want of it. Not for what somebody sends: it would fill that as well,
// and nobody could sign in and delete something (ADR 0135).
func (s *server) giveRoom(r *http.Request) {
	if r.Method == http.MethodPut || strings.Contains(r.URL.Path, "/uploads") {
		return
	}
	s.Drive.ReleaseBallast(changes(r.Method))
}

// fail writes the error response for err. Known errors carry a stable code
// and a message meant for people; anything else is logged and hidden.
func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil && !errors.Is(err, drive.ErrUploadBusy) {
		// The client went away (a video was skipped, a tab closed): nobody is
		// listening, and it is not a fault of the server. A write to an upload that was
		// ended for a newer one looks the same from here, and may still be listening:
		// with nothing written it would hear 200.
		s.Log.Debug("request abandoned", "method", r.Method, "path", logPath(r), "err", err)
		return
	}
	err = s.Drive.OrAway(err)
	for _, m := range errorMap {
		if errors.Is(err, m.err) {
			writeError(w, m.status, m.code, err.Error())
			return
		}
	}
	if away := s.Drive.StorageProblem(); away != nil {
		s.fail(w, r, away)
		return
	}
	s.Log.Error("request failed", "method", r.Method, "path", logPath(r), "err", err)
	if known := s.Drive.StorageError(err); known != nil {
		if errors.Is(known, drive.ErrDiskFull) {
			s.giveRoom(r)
		}
		// The disk is there and the database still fails: it went and came back between two
		// looks, and the handle on the old one is dead. Only starting again opens it afresh.
		if errors.Is(known, drive.ErrStorageOffline) && strings.Contains(err.Error(), "disk I/O error") && s.Restart != nil && s.Drive.StorageProblem() == nil {
			s.Log.Warn("the database cannot be read on a disk that is there; starting again")
			s.Restart()
		}
		s.fail(w, r, known)
		return
	}
	writeError(w, http.StatusInternalServerError, "internal", "something went wrong on the server")
}
