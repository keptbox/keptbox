// Package api is the HTTP layer: the JSON API under /api/v1 and the embedded
// web app on every other path. The contract is documented in api/openapi.yaml.
package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/backup"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/disks"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/faces"
	"github.com/keptbox/keptbox/server/internal/importer"
	"github.com/keptbox/keptbox/server/internal/migrate"
	"github.com/keptbox/keptbox/server/internal/preview"
	"github.com/keptbox/keptbox/server/internal/share"
	"github.com/keptbox/keptbox/server/internal/update"
	"github.com/keptbox/keptbox/server/internal/version"
	"github.com/keptbox/keptbox/server/internal/web"
)

type Deps struct {
	DB      *sql.DB
	Config  config.Config
	Log     *slog.Logger
	Auth    *auth.Service
	Drive   *drive.Drive
	Preview *preview.Service
	Share   *share.Service
	Backup  *backup.Manager
	Updates *update.Watcher // nil if nothing is asked
	// InstallUpdate puts the newest signed release in place of this binary and returns its version
	// (ADR 0049); the server then starts again. Nil where that is not for the server to do.
	InstallUpdate func(context.Context) (string, error)
	// UpdateHow says how this server is updated: "button" (InstallUpdate), "container" (a new image)
	// or "command" (kept update, by whoever runs it).
	UpdateHow string
	// Restart starts the server again, on the disk chosen at setup. Nil where it cannot.
	Restart func()
	// Stopping is closed when the server is told to stop: the streams of news end, which nothing else would end.
	Stopping <-chan struct{}
	// Background runs work that a stopping server waits for; its context ends when the server is to stop. nil: on
	// its own, for tests.
	Background func(work func(ending context.Context))
	// Places lists the disks; nil asks the system. Tests describe a machine here.
	Places func(current string) []disks.Place
	// FacesOn: the faces helper runs here (ADR 0039); without it People says it is not available.
	FacesOn     *atomic.Bool            // may turn on after the start, once the helpers are fetched (K1717)
	FacesOpenCV *atomic.Pointer[string] // the OpenCV finding them, for the administrator
	FacesStatus *faces.Status           // how fetching the face models goes (K1740); may be nil
	TextsStatus *faces.Status           // the same for the text in photos (ADR 0071), and why it cannot be read; may be nil
}

type server struct {
	Deps
	started      time.Time
	appCodes     appCodes
	exports      exportTickets
	mute         muteProxies
	logins       *auth.Limiter // per IP + account name
	loginIPs     *auth.Limiter // per IP, against guessing across many accounts
	unlocks      *auth.Limiter // share-link passwords, per IP + link
	davFails     *auth.Limiter // failed WebDAV sign-ins, per IP, and per IP and what was tried
	davOnce      *auth.Limiter // the same tried again from there, which counts against the IP once in a while
	totpTries    *auth.Limiter // two-factor codes, per account
	totpWrong    *auth.Limiter // wrong two-factor codes in a day, per account
	againFails   *auth.Limiter // wrong passwords of somebody signed in, per account, from anywhere
	userSearches *auth.Limiter // looking for people by name, per account
	accountFails *auth.Limiter // wrong passwords for one account, from anywhere (review A5)
	newBackups   *auth.Limiter // encrypted backups turned on, per account
	newLinks     *auth.Limiter // links given a password, per account: each is hashed
	streams      perUser       // open event streams
	unpacking    perUser       // archives unpacked and duplicates compared
	summing      perUser       // whole files read for their checksum
	sharing      sync.Mutex    // one sharing with an account at a time
	davLocks     davLocks
	locks        openLocks // the locked folders open now (locked.go)
	passkeys     ceremonies
	imports      importer.Manager // bringing files in from another service (K1041)
	dupClean     duplicateCleaner // cleaning up extra copies in the background
	works        works            // moves and copies in the background (work.go)
	working      perUser          // of those, how many go at once

	// The set-up's steps one at a time (K1791, audit A10): the first account, and the choices of where the
	// data lives and which database, each checked and done under it. Once a choice sends the server to start
	// again elsewhere, no account is made here any more.
	setupMu    sync.Mutex
	updating   sync.Mutex // one update installed at a time (ADR 0049)
	restarting bool       // guarded by setupMu
}

var codesAMinute = 5 // two-factor codes, per account; a test of a whole day's takes more

// New returns the root handler.
func New(d Deps) http.Handler {
	if d.Auth == nil {
		d.Auth = auth.New(d.DB)
	}
	if d.Drive == nil {
		d.Drive = drive.New(d.DB, d.Config, d.Log)
		if err := d.Drive.LoadDisks(context.Background()); err != nil {
			d.Log.Warn("reading disks", "err", err)
		}
	}
	if d.Preview == nil {
		d.Preview = preview.New(filepath.Join(d.Config.StateDir(), "thumbs"), d.Config.PreviewWorkers, d.Log)
	}
	d.Preview.Full = d.Drive.Full
	if d.Share == nil {
		sh, err := share.New(context.Background(), d.DB)
		if err != nil {
			panic(fmt.Sprintf("share links: %v", err))
		}
		d.Share = sh
	}
	if d.Backup == nil {
		d.Backup = NewBackup(d)
	}
	s := &server{Deps: d, started: time.Now(), userSearches: auth.NewLimiter(60, 30), totpTries: auth.NewLimiter(codesAMinute, codesAMinute), logins: auth.NewLimiter(10, 10), loginIPs: auth.NewLimiter(60, 30), unlocks: auth.NewLimiter(10, 5), davFails: auth.NewLimiter(10, 10), davOnce: auth.NewSlowLimiter(10*time.Minute, 1),
		// 30 wrong passwords from anywhere, then one a minute: slow for whoever guesses from many
		// addresses, a minute's wait at worst for the owner, never a lock-out.
		accountFails: auth.NewLimiter(1, 30), againFails: auth.NewLimiter(1, 30),
		// Five codes a minute are 7,200 a day, and a month of those finds one. Thirty wrong ones a day do not.
		totpWrong:  auth.NewSlowLimiter(48*time.Minute, 30),
		newBackups: auth.NewSlowLimiter(10*time.Minute, 20), newLinks: auth.NewLimiter(20, 30),
		// What one account does at once, so that it leaves the server to the others too.
		streams: perUser{most: 32}, unpacking: perUser{most: 2}, summing: perUser{most: 4}, working: perUser{most: 3}}
	s.imports.Drive, s.imports.Log, s.imports.DropboxKey, s.imports.Listen = d.Drive, d.Log, d.Config.DropboxAppKey, d.Config.Listen
	s.dupClean.drive, s.dupClean.log = d.Drive, d.Log
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/v1/health", s.health)
	mux.Handle("GET /api/v1/server/info", s.authed(s.info)) // the version is not for strangers (L10)
	mux.HandleFunc("GET /api/v1/server/proof", s.homeProof)
	mux.Handle("GET /api/v1/server/home-key", s.authed(s.getHomeKey))

	mux.HandleFunc("GET /api/v1/setup", s.setupStatus)
	mux.HandleFunc("POST /api/v1/setup", s.setup)
	mux.HandleFunc("POST /api/v1/setup/location", s.setupLocation)
	mux.HandleFunc("POST /api/v1/setup/database", s.setupDatabase) // K1730
	mux.HandleFunc("POST /api/v1/auth/login", s.login)
	mux.Handle("POST /api/v1/auth/page-key", s.authed(s.setPageKey)) // ADR 0114
	mux.Handle("POST /api/v1/auth/app-code", s.authed(s.appCode))
	mux.HandleFunc("POST /api/v1/auth/app-token", s.appToken)
	mux.Handle("POST /api/v1/auth/app-confirm", s.authed(s.confirmApp))
	mux.HandleFunc("POST /api/v1/auth/logout", s.logout)
	mux.Handle("GET /api/v1/me", s.authed(s.me))
	mux.Handle("POST /api/v1/me/password", s.authed(s.changePassword))
	mux.Handle("GET /api/v1/me/passkeys", s.authed(s.listPasskeys))
	mux.Handle("POST /api/v1/me/passkeys/begin", s.authed(s.beginPasskeyRegistration))
	mux.Handle("POST /api/v1/me/passkeys/finish", s.authed(s.finishPasskeyRegistration))
	mux.Handle("DELETE /api/v1/me/passkeys/{id}", s.authed(s.deletePasskey))
	mux.HandleFunc("POST /api/v1/auth/passkey/begin", s.beginPasskeyLogin)
	mux.HandleFunc("POST /api/v1/auth/passkey/finish", s.finishPasskeyLogin)
	mux.Handle("GET /api/v1/me/app-passwords", s.authed(s.listAppPasswords))
	mux.Handle("POST /api/v1/me/app-passwords", s.authed(s.createAppPassword))
	mux.Handle("PATCH /api/v1/me/app-passwords/{id}", s.authed(s.renameAppPassword))
	mux.Handle("DELETE /api/v1/me/app-passwords/{id}", s.authed(s.deleteAppPassword))

	// WebDAV: every method, the whole subtree.
	mux.HandleFunc(davPrefix+"/", s.dav)
	mux.HandleFunc(davPrefix, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			http.Redirect(w, r, davPrefix+"/", http.StatusMovedPermanently)
			return
		}
		s.dav(w, r)
	})

	mux.Handle("GET /api/v1/me/excluded/{category}", s.authed(s.typeExclusions))
	mux.Handle("PUT /api/v1/me/excluded/{category}", s.authed(s.setTypeExclusions))
	mux.Handle("GET /api/v1/me/included/{category}", s.authed(s.typeInclusions))
	mux.Handle("PUT /api/v1/me/included/{category}", s.authed(s.setTypeInclusions))
	mux.Handle("GET /api/v1/me/included/{category}/suggested", s.authed(s.suggestedFolders))
	mux.Handle("GET /api/v1/me/included/{category}/shown", s.authed(s.shownFolders))
	mux.Handle("GET /api/v1/me/vault", s.authed(s.getVault))
	mux.Handle("PUT /api/v1/me/vault", s.authed(s.putVault))
	mux.Handle("PUT /api/v1/me/vault/app-only", s.authed(s.vaultAppOnly))
	mux.Handle("POST /api/v1/me/vault/delete", s.authed(s.deleteVault))
	mux.Handle("GET /api/v1/me/vault/items", s.authed(s.vaultItems))
	mux.Handle("PUT /api/v1/me/vault/items/{id}", s.authed(s.putVaultItem))
	mux.Handle("DELETE /api/v1/me/vault/items/{id}", s.authed(s.trashVaultItem))
	mux.Handle("GET /api/v1/me/phones", s.authed(s.phones))
	mux.Handle("PUT /api/v1/me/phones/{id}", s.authed(s.keepPhone))
	mux.Handle("DELETE /api/v1/me/phones/{id}", s.authed(s.forgetPhone))
	mux.Handle("GET /api/v1/me/disks", s.authed(s.disks))
	mux.Handle("GET /api/v1/me/totp", s.authed(s.totpStatus))
	mux.Handle("POST /api/v1/me/totp/start", s.authed(s.totpStart))
	mux.Handle("POST /api/v1/me/totp/confirm", s.authed(s.totpConfirm))
	mux.Handle("POST /api/v1/me/totp/disable", s.authed(s.totpDisable))
	mux.Handle("GET /api/v1/me/import", s.authed(s.importStatus))
	mux.Handle("POST /api/v1/me/import", s.authed(s.importStart))
	mux.Handle("DELETE /api/v1/me/import", s.authed(s.importStop))
	mux.Handle("POST /api/v1/me/import/dropbox", s.authed(s.dropboxStart)) // a sign-in begun: the page to open (K1140)
	mux.Handle("GET /api/v1/me/backup", s.authed(s.backupStatus))
	mux.Handle("PUT /api/v1/me/backup", s.authed(s.backupEnable))
	mux.Handle("POST /api/v1/me/backup/off", s.authed(s.backupDisable))
	mux.Handle("POST /api/v1/me/backup/run", s.authed(s.backupRun))
	mux.Handle("POST /api/v1/me/backup/stop", s.authed(s.backupStop))
	mux.Handle("POST /api/v1/me/backup/snapshots", s.authed(s.backupSnapshots))
	mux.Handle("POST /api/v1/me/backup/restore", s.authed(s.backupRestore))
	mux.Handle("PUT /api/v1/me/backup/folders", s.authed(s.backupFolders))
	mux.Handle("GET /api/v1/me/alarm", s.authed(s.alarm))
	mux.Handle("POST /api/v1/me/alarm/undo", s.authed(s.undoAlarm))
	mux.Handle("POST /api/v1/me/alarm/seen", s.authed(s.alarmSeen))
	mux.Handle("GET /api/v1/me/arrivals", s.authed(s.arrivals))
	mux.Handle("POST /api/v1/me/arrivals/seen", s.authed(s.arrivalsSeen))
	mux.Handle("GET /api/v1/me/photo-reading", s.authed(s.photoReading)) // ADR 0082
	mux.Handle("PUT /api/v1/me/photo-reading", s.authed(s.setPhotoReading))
	mux.Handle("GET /api/v1/me/devices", s.authed(s.devices))
	mux.Handle("DELETE /api/v1/me/devices/{id}", s.authed(s.signOutDevice))
	mux.Handle("POST /api/v1/me/devices/sign-out-others", s.authed(s.signOutOthers))
	mux.Handle("GET /api/v1/admin/custom-css", s.admin(s.adminCustomCSS))
	mux.Handle("GET /api/v1/admin/faces", s.admin(s.adminFaces))       // K1716
	mux.Handle("GET /api/v1/admin/database", s.admin(s.adminDatabase)) // K1730
	mux.Handle("POST /api/v1/admin/database", s.admin(s.adminMoveDatabase))
	mux.Handle("PUT /api/v1/admin/faces", s.admin(s.adminSetFaces))
	mux.Handle("GET /api/v1/admin/photo-text", s.admin(s.adminPhotoText)) // ADR 0071
	mux.Handle("PUT /api/v1/admin/photo-text", s.admin(s.adminSetPhotoText))
	mux.Handle("PUT /api/v1/admin/custom-css", s.admin(s.adminSetCustomCSS))
	mux.Handle("GET /api/v1/admin/overview", s.admin(s.adminOverview))
	mux.Handle("GET /api/v1/admin/updates", s.admin(s.adminUpdates)) // ADR 0049
	mux.Handle("PUT /api/v1/admin/updates", s.admin(s.adminSetUpdates))
	mux.Handle("POST /api/v1/admin/updates/install", s.admin(s.adminInstallUpdate))
	mux.Handle("GET /api/v1/updates/app", s.authed(s.appUpdate))
	mux.Handle("GET /api/v1/admin/storage", s.admin(s.adminStorage))
	mux.Handle("GET /api/v1/admin/folders", s.admin(s.adminFolders))
	mux.Handle("POST /api/v1/admin/disks", s.admin(s.adminAddDisk))
	mux.Handle("POST /api/v1/admin/disks/{id}/remove", s.admin(s.adminRemoveDisk))
	mux.Handle("PUT /api/v1/admin/disks/{id}", s.admin(s.adminChangeDisk))
	mux.Handle("POST /api/v1/admin/backup-places", s.admin(s.adminAddPlace))
	mux.Handle("GET /api/v1/admin/rclone-remotes", s.admin(s.adminRemotes))
	mux.Handle("POST /api/v1/admin/backup-places/{name}/remove", s.admin(s.adminRemovePlace))
	mux.Handle("DELETE /api/v1/admin/crash", s.admin(s.adminForgetCrash))
	mux.Handle("PUT /api/v1/admin/backup-hour", s.admin(s.adminBackupHour))
	mux.Handle("GET /api/v1/admin/users", s.admin(s.adminUsers))
	mux.Handle("POST /api/v1/admin/users", s.admin(s.adminCreateUser))
	mux.Handle("PATCH /api/v1/admin/users/{id}", s.admin(s.adminUpdateUser))
	mux.Handle("DELETE /api/v1/admin/users/{id}", s.admin(s.adminDeleteUser))

	mux.Handle("GET /api/v1/nodes/{id}", s.authed(s.shared(s.getNode)))
	mux.Handle("PATCH /api/v1/nodes/{id}", s.authed(s.sharedWith(canChange, "rename or move", s.updateNode)))
	mux.Handle("DELETE /api/v1/nodes/{id}", s.authed(s.sharedWith(canDelete, "delete", s.trashNode)))
	mux.Handle("POST /api/v1/nodes/trash", s.authed(s.trashMany))
	mux.Handle("POST /api/v1/nodes/move", s.authed(s.moveMany))                 // K1774
	mux.Handle("POST /api/v1/trash/purge", s.authed(s.purgeMany))               // K1774
	mux.Handle("POST /api/v1/trash/restore", s.authed(s.restoreMany))           // K1774
	mux.Handle("POST /api/v1/me/favorites", s.authed(s.favoriteMany))           // K1774
	mux.Handle("POST /api/v1/me/duplicates/clean", s.authed(s.cleanDuplicates)) // K1775
	mux.Handle("GET /api/v1/me/duplicates/cleaning", s.authed(s.duplicateCleaningStatus))
	mux.Handle("POST /api/v1/me/duplicates/cleaning", s.authed(s.duplicateCleaningStart))
	mux.Handle("DELETE /api/v1/me/duplicates/cleaning", s.authed(s.duplicateCleaningStop))
	mux.Handle("GET /api/v1/nodes/{id}/children", s.authed(s.shared(s.listChildren)))
	mux.Handle("GET /api/v1/nodes/{id}/folder-sizes", s.authed(s.shared(s.folderSizes))) // K902
	mux.Handle("POST /api/v1/nodes/{id}/children", s.authed(s.sharedWith(canAdd, "add", s.createChild)))
	mux.Handle("GET /api/v1/nodes/{id}/path", s.authed(s.shared(s.nodePath)))
	mux.Handle("GET /api/v1/nodes/{id}/content", s.authed(s.shared(s.content(s.ownerOpen, noCount))))
	mux.Handle("GET /api/v1/nodes/{id}/sha256", s.authed(s.shared(s.sha256Of)))
	mux.Handle("GET /api/v1/nodes/{id}/thumbnail", s.authed(s.shared(s.thumbnail(s.ownerOpen, s.ownerNode))))
	mux.Handle("GET /api/v1/nodes/{id}/details", s.authed(s.shared(s.details(s.ownerOpen))))
	mux.Handle("PUT /api/v1/nodes/{id}/thumbnail", s.authed(s.shared(s.putThumbnail(s.ownerOpen))))
	mux.Handle("POST /api/v1/nodes/{id}/edit", s.authed(s.sharedWith(canChange, "change files", s.editPicture)))
	mux.Handle("GET /api/v1/nodes/{id}/versions", s.authed(s.shared(s.listVersions)))
	mux.Handle("DELETE /api/v1/nodes/{id}/versions", s.authed(s.trimVersions))
	mux.Handle("GET /api/v1/nodes/{id}/versions/{vid}/content", s.authed(s.shared(s.versionContent)))
	mux.Handle("GET /api/v1/nodes/{id}/versions/{vid}/thumbnail", s.authed(s.shared(s.thumbnail(s.versionOpen, nil))))
	mux.Handle("POST /api/v1/nodes/{id}/versions/{vid}/restore", s.authed(s.sharedWith(canChange, "bring back an older version", s.restoreVersion)))
	mux.Handle("GET /api/v1/nodes/{id}/text", s.authed(s.shared(s.text(s.ownerOpen, noCount, true))))
	mux.Handle("GET /api/v1/nodes/{id}/archive", s.authed(s.shared(s.archiveList(s.ownerOpen))))
	mux.Handle("GET /api/v1/nodes/{id}/archive/entry", s.authed(s.shared(s.archiveEntry(s.ownerOpen, noCount, true))))

	// The locked folder (ADR 0064): what is in it only through s.unlocked.
	mux.Handle("GET /api/v1/locked", s.authed(s.writeLockedState))
	mux.Handle("POST /api/v1/locked/open", s.authed(s.openLocked))
	mux.Handle("POST /api/v1/locked/close", s.authed(s.closeLocked))
	mux.Handle("POST /api/v1/locked/key", s.authed(s.makeLockedKey))
	mux.Handle("DELETE /api/v1/locked/key", s.authed(s.dropLockedKey))
	mux.Handle("POST /api/v1/locked/items", s.authed(s.lockItems))
	mux.Handle("GET /api/v1/locked/items", s.unlocked(s.listLocked))
	mux.Handle("POST /api/v1/locked/restore", s.unlocked(s.unlockItems))
	mux.Handle("POST /api/v1/locked/purge", s.unlocked(s.purgeLocked))
	mux.Handle("POST /api/v1/locked/held", s.authed(s.lockedHeld))
	mux.Handle("POST /api/v1/locked/items/{id}/verify", s.authed(s.verifyLocked))
	mux.Handle("GET /api/v1/locked/items/{id}/content", s.unlocked(s.content(s.lockedOpen, noCount)))
	mux.Handle("GET /api/v1/locked/items/{id}/thumbnail", s.unlocked(s.thumbnail(s.lockedOpen, s.lockedNode)))
	mux.Handle("PUT /api/v1/locked/items/{id}/thumbnail", s.unlocked(s.putThumbnail(s.lockedOpen)))
	mux.Handle("GET /api/v1/locked/items/{id}/details", s.unlocked(s.details(s.lockedOpen)))

	// Share links: managed by the owner...
	mux.Handle("GET /api/v1/nodes/{id}/links", s.authed(s.nodeLinks))
	mux.Handle("POST /api/v1/nodes/{id}/links", s.authed(s.createLink))
	mux.Handle("POST /api/v1/links", s.authed(s.createItemsLink)) // one link for several (K813)
	mux.Handle("GET /api/v1/links", s.authed(s.allLinks))
	mux.Handle("POST /api/v1/nodes/{id}/shares", s.authed(s.shareWith))
	mux.Handle("GET /api/v1/shared-with-me", s.authed(s.sharedWithMe))
	mux.Handle("GET /api/v1/shared-by-me", s.authed(s.sharedByMe))
	mux.Handle("POST /api/v1/nodes/{id}/rollback", s.authed(s.rollback))
	mux.Handle("GET /api/v1/nodes/{id}/at", s.authed(s.folderAt)) // a folder as it was at a date (K1137)
	mux.Handle("GET /api/v1/me/rewind", s.authed(s.rewindRange))  // what Rewind may go back to (K1201)
	mux.Handle("GET /api/v1/nodes/{id}/members", s.authed(s.members))
	mux.Handle("POST /api/v1/nodes/{id}/members", s.authed(s.addMember))
	mux.Handle("DELETE /api/v1/nodes/{id}/members/{member}", s.authed(s.removeMember))
	mux.Handle("PUT /api/v1/shared/{id}/in-my-files", s.authed(s.setInMyFiles))
	mux.Handle("PUT /api/v1/shared/{id}/in-photos", s.authed(s.setInPhotos))
	mux.Handle("GET /api/v1/nodes/{id}/trash", s.authed(s.sharedWith(canDelete, "see what was deleted", s.folderTrash)))
	mux.Handle("PATCH /api/v1/links/{id}", s.authed(s.updateLink))
	mux.Handle("DELETE /api/v1/links/{id}", s.authed(s.revokeLink))
	// ...and used by anyone who has one. No session is involved.
	mux.HandleFunc("GET /api/v1/public/{token}", s.publicInfo)
	mux.HandleFunc("POST /api/v1/public/{token}/unlock", s.publicUnlock)
	mux.Handle("GET /api/v1/public/{token}/nodes/{id}/children", s.public(s.publicChildren))
	mux.Handle("GET /api/v1/public/{token}/nodes/{id}/path", s.public(s.publicPath))
	mux.Handle("GET /api/v1/public/{token}/nodes/{id}/content", s.publicContent(s.content(s.linkOpen, s.countDownload)))
	mux.Handle("GET /api/v1/public/{token}/nodes/{id}/thumbnail", s.publicContent(s.publicThumbnail))
	mux.Handle("GET /api/v1/public/{token}/zip", s.public(s.publicZip))
	// Signed in as well: into one's own files (K729).
	mux.Handle("POST /api/v1/public/{token}/save", s.authed(s.public(s.publicSave).ServeHTTP))
	mux.Handle("GET /api/v1/public/{token}/nodes/{id}/text", s.public(s.text(s.linkOpen, s.countEach, false)))
	mux.Handle("GET /api/v1/public/{token}/nodes/{id}/archive", s.public(s.archiveList(s.linkOpen)))
	mux.Handle("GET /api/v1/public/{token}/nodes/{id}/archive/entry", s.public(s.archiveEntry(s.linkOpen, s.countEach, false)))
	mux.HandleFunc("OPTIONS /api/v1/public/{token}/uploads", s.tusOptions)
	mux.Handle("POST /api/v1/public/{token}/uploads", s.public(s.publicCreateUpload))
	mux.Handle("HEAD /api/v1/public/{token}/uploads/{uid}", s.public(s.publicUploadOffset))
	mux.Handle("PATCH /api/v1/public/{token}/uploads/{uid}", s.public(s.publicWriteUpload))
	mux.Handle("DELETE /api/v1/public/{token}/uploads/{uid}", s.public(s.publicCancelUpload))

	mux.Handle("GET /api/v1/trash", s.authed(s.listTrash))
	mux.Handle("GET /api/v1/trash/deleting", s.authed(s.trashDeleting))      // ADR 0053
	mux.Handle("GET /api/v1/trash/search", s.authed(s.trashSearch))          // K815
	mux.Handle("GET /api/v1/trash/{id}/children", s.authed(s.trashChildren)) // K815
	mux.Handle("GET /api/v1/me/on-this-day", s.authed(s.onThisDay))
	mux.Handle("GET /api/v1/me/photo-places", s.authed(s.photoPlaces))
	mux.Handle("DELETE /api/v1/trash", s.authed(s.emptyTrash))
	mux.Handle("POST /api/v1/trash/{id}/restore", s.authed(s.sharedWith(canDelete, "bring back from the trash", s.restore)))
	mux.Handle("GET /api/v1/trash/{id}/thumbnail", s.authed(s.sharedWith(canDelete, "see what was deleted", s.thumbnail(s.trashOpen, s.trashedNode))))
	mux.Handle("DELETE /api/v1/trash/{id}", s.authed(s.purge))

	mux.Handle("GET /api/v1/changes", s.authed(s.changes))
	mux.Handle("GET /api/v1/search", s.authed(s.search))
	mux.Handle("GET /api/v1/events", s.authed(s.events))
	mux.Handle("GET /api/v1/files", s.authed(s.browse))
	mux.Handle("GET /api/v1/me/timeline", s.authed(s.timeline))
	mux.Handle("GET /api/v1/zip", s.authed(s.zipDownload))
	mux.Handle("GET /api/v1/me/export", s.authed(s.exportAll))
	mux.Handle("POST /api/v1/me/export", s.authed(s.exportTicket)) // ADR 0114
	mux.Handle("POST /api/v1/nodes/{id}/compress", s.authed(s.sharedWith(canAdd, "add", s.compress)))
	mux.Handle("POST /api/v1/nodes/{id}/copy", s.authed(s.copyNode))
	mux.Handle("POST /api/v1/nodes/copy", s.authed(s.copyMany))          // ADR 0104
	mux.Handle("POST /api/v1/photos/arrange", s.authed(s.arrangePhotos)) // ADR 0107
	mux.Handle("POST /api/v1/photos/phone-albums", s.authed(s.phoneAlbums))
	mux.Handle("GET /api/v1/me/work", s.authed(s.listWork))
	mux.Handle("GET /api/v1/me/work/{work}", s.authed(s.getWork))
	mux.Handle("DELETE /api/v1/me/work/{work}", s.authed(s.stopWork))
	mux.Handle("POST /api/v1/nodes/{id}/extract", s.authed(s.extract))
	mux.Handle("GET /api/v1/activity", s.authed(s.activity))
	mux.Handle("GET /api/v1/me/storage", s.authed(s.storageReport))
	mux.Handle("GET /api/v1/me/duplicates", s.authed(s.duplicates))
	mux.Handle("GET /api/v1/me/clean-photos", s.authed(s.cleanPhotos))
	mux.Handle("POST /api/v1/me/clean-photos/keep", s.authed(s.keepPhotos))
	mux.Handle("GET /api/v1/me/favorites", s.authed(s.favorites))
	mux.Handle("PUT /api/v1/nodes/{id}/favorite", s.authed(s.setFavorite(true)))
	mux.Handle("DELETE /api/v1/nodes/{id}/favorite", s.authed(s.setFavorite(false)))
	mux.Handle("GET /api/v1/users/search", s.authed(s.searchUsers))
	// Albums (ADR 0034): their items are reached only through these routes, never as nodes.
	mux.Handle("GET /api/v1/people", s.authed(s.people)) // faces, ADR 0039
	mux.Handle("GET /api/v1/people/{id}/photos", s.authed(s.personPhotos))
	mux.Handle("PATCH /api/v1/people/{id}", s.authed(s.updatePerson))
	mux.Handle("DELETE /api/v1/people/{id}", s.authed(s.deletePerson)) // K1727
	mux.Handle("POST /api/v1/people/{id}/merge", s.authed(s.mergePerson))
	mux.Handle("DELETE /api/v1/people/{id}/photos/{node}", s.authed(s.removeFromPerson))
	mux.Handle("GET /api/v1/faces/{id}/picture", s.authed(s.facePicture))
	mux.Handle("GET /api/v1/albums", s.authed(s.albums))
	mux.Handle("POST /api/v1/albums", s.authed(s.createAlbum))
	mux.Handle("GET /api/v1/albums/{album}", s.authed(s.album))
	mux.Handle("PATCH /api/v1/albums/{album}", s.authed(s.updateAlbum))
	mux.Handle("DELETE /api/v1/albums/{album}", s.authed(s.deleteAlbum))
	mux.Handle("GET /api/v1/albums/{album}/items", s.authed(s.albumItems))
	mux.Handle("POST /api/v1/albums/{album}/items", s.authed(s.addToAlbum))
	mux.Handle("PUT /api/v1/albums/{album}/order", s.authed(s.arrangeAlbum))
	mux.Handle("DELETE /api/v1/albums/{album}/items/{id}", s.authed(s.removeFromAlbum))
	mux.Handle("POST /api/v1/albums/{album}/items/remove", s.authed(s.removeManyFromAlbum)) // K1774
	mux.Handle("GET /api/v1/albums/{album}/items/{id}/content", s.authed(s.inAlbum(s.content(s.albumOpen, noCount))))
	mux.Handle("GET /api/v1/albums/{album}/items/{id}/thumbnail", s.authed(s.inAlbum(s.thumbnail(s.albumOpen, s.albumNode))))
	mux.Handle("GET /api/v1/albums/{album}/items/{id}/details", s.authed(s.inAlbum(s.details(s.albumOpen))))
	mux.Handle("POST /api/v1/albums/{album}/members", s.authed(s.shareAlbum))
	mux.Handle("DELETE /api/v1/albums/{album}/members/{member}", s.authed(s.leaveAlbum))
	mux.Handle("POST /api/v1/files/verify", s.authed(s.verifyContents))
	mux.Handle("POST /api/v1/files/compare", s.authed(s.compareFiles))
	mux.Handle("POST /api/v1/files/sizes", s.authed(s.haveSizes))
	mux.Handle("POST /api/v1/files/gone", s.authed(s.goneFiles))

	mux.HandleFunc("OPTIONS /api/v1/uploads", s.tusOptions)
	mux.Handle("POST /api/v1/uploads", s.authed(s.createUpload))
	mux.Handle("HEAD /api/v1/uploads/{id}", s.authed(s.sharedUpload(s.uploadOffset)))
	mux.Handle("PATCH /api/v1/uploads/{id}", s.authed(s.sharedUpload(s.writeUpload)))
	mux.Handle("DELETE /api/v1/uploads/{id}", s.authed(s.sharedUpload(s.cancelUpload)))

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such API endpoint")
	})
	mux.HandleFunc("GET /custom.css", s.customCSS)
	mux.Handle("/", web.Handler())

	return strangers(s.recoverer(s.present(s.logRequests(s.hsts(securityHeaders(appCSP(web.InlineScriptHashes()), textGuard(s.storageGuard(mux))))))))
}

// oddText is what no text can hold, a zero byte or broken UTF-8. PostgreSQL takes neither.
func oddText(s string) bool { return strings.ContainsRune(s, 0) || !utf8.ValidString(s) }

// textGuard refuses an address with what no text can hold, a zero byte or broken UTF-8: the database cannot take
// it, and that would look like a failure of the server.
func textGuard(next http.Handler) http.Handler {
	odd := oddText
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			bad := odd(r.URL.Path)
			for name, values := range r.URL.Query() {
				bad = bad || odd(name) || slices.ContainsFunc(values, odd)
			}
			if bad {
				writeError(w, http.StatusBadRequest, "bad_request", "the address has text that cannot be read")
				return
			}
		} else if strings.HasPrefix(r.URL.Path, davPrefix) && odd(r.URL.Path) {
			http.Error(w, "the address has text that cannot be read", http.StatusBadRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// storageGuard answers for the disk before anything touches it. Without it a request would write
// to the empty folder a missing disk leaves on the system disk, and say a file does not exist when
// it only cannot be reached. The web app itself and the setup status still answer, so that the
// message can be shown.
func (s *server) storageGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if usesStorage(r) {
			if err := s.Drive.StorageProblem(); err != nil {
				s.fail(w, r, err)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func usesStorage(r *http.Request) bool {
	switch {
	case r.URL.Path == "/api/v1/health", r.URL.Path == "/api/v1/server/info", r.URL.Path == "/api/v1/setup" && r.Method == http.MethodGet:
		return false
	case strings.HasPrefix(r.URL.Path, "/api/"), strings.HasPrefix(r.URL.Path, "/dav"):
		return true
	}
	return false
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.Drive.StorageProblem(); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "error", "storage": "offline"})
		return
	}
	if err := s.DB.PingContext(ctx); err != nil {
		if r.Context().Err() != nil {
			return // whoever asked is gone, which says nothing of the database
		}
		s.Log.Error("health check: database unreachable", "err", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "error", "error": "database unreachable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type serverInfo struct {
	Name          string `json:"name"`
	Version       string `json:"version"`
	Commit        string `json:"commit"`
	SchemaVersion int    `json:"schema_version"`
	UptimeSeconds int64  `json:"uptime_seconds"`
}

func (s *server) info(w http.ResponseWriter, r *http.Request) {
	schema, err := migrate.CurrentVersion(r.Context(), s.DB)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, serverInfo{
		Name:          "KeptBox",
		Version:       version.Version,
		Commit:        version.Commit,
		SchemaVersion: schema,
		UptimeSeconds: int64(time.Since(s.started).Seconds()),
	})
}

// --- Helpers -----------------------------------------------------------------

// Errors always have this shape: {"error": {"code": "...", "message": "..."}}.
type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]apiError{"error": {Code: code, Message: msg}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(v); err != nil {
		w.WriteHeader(status)
		return
	}
	// A list is names and dates, the same words over and over: a sixth of it goes over the line (ADR 0052).
	// Only here, for the server's own answers: never a person's files, whose sizes and ranges must hold.
	if rec, ok := w.(*statusRecorder); ok && rec.zips && body.Len() > 1400 {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		w.WriteHeader(status)
		gz := zippers.Get().(*gzip.Writer)
		defer zippers.Put(gz)
		gz.Reset(w)
		_, _ = gz.Write(body.Bytes())
		_ = gz.Close()
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(body.Bytes())
}

var zippers = sync.Pool{New: func() any {
	gz, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
	return gz
}}

// readJSON decodes a small JSON body, rejecting unknown fields.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mostJSON(r)))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("invalid JSON body: %v", err))
		return false
	}
	if holdsZero(body) {
		writeError(w, http.StatusBadRequest, "bad_request", "the request has text that cannot be read")
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("invalid JSON body: %v", err))
		return false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "bad_request", "unexpected data after JSON body")
		return false
	}
	return allowedStill(w, r)
}

// holdsZero says whether a text in a JSON body has a zero byte, which JSON writes as \u0000. No text a person means has one, and
// PostgreSQL takes none: it would look like a failure of the server (textGuard does the same for addresses).
func holdsZero(body []byte) bool {
	for {
		i := bytes.IndexByte(body, '\\')
		if i < 0 || i+1 >= len(body) {
			return false
		}
		if bytes.HasPrefix(body[i+1:], []byte("u0000")) {
			return true
		}
		body = body[i+2:] // a backslash and what it stands for, which may be another backslash
	}
}

// clientIP is the address of the client, honouring X-Forwarded-For only
// behind a trusted proxy. The LAST entry is used: it is the one the proxy
// added itself. Earlier entries come from the client and can be made up, so
// trusting them would let anyone dodge the sign-in rate limits.
func (s *server) clientIP(r *http.Request) string {
	if s.Config.TrustProxy {
		if values := r.Header.Values("X-Forwarded-For"); len(values) > 0 {
			all := strings.Split(strings.Join(values, ","), ",")
			// Only an address is one: anything else would be a name of the client's own making, of any length.
			last := strings.TrimSpace(all[len(all)-1])
			if ip, err := netip.ParseAddr(last); err == nil {
				return ip.String()
			}
			if ip, err := netip.ParseAddrPort(last); err == nil { // some proxies add the port
				return ip.Addr().String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// limitKey is the client as rate limits count it: its IPv4 address, or for
// IPv6 its /64, which is what one home or server usually gets. Within a /64
// a client can use a new address for every request, which would reset its
// limits each time. Logs keep the full address (clientIP).
func (s *server) limitKey(r *http.Request) string { return limitKeyOf(s.clientIP(r)) }

func limitKeyOf(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap().WithZone("")
	if a.Is4() {
		return a.String()
	}
	p, err := a.Prefix(64)
	if err != nil {
		return ip
	}
	return p.String()
}

func (s *server) isHTTPS(r *http.Request) bool {
	if r.TLS != nil || (s.Config.TrustProxy && r.Header.Get("X-Forwarded-Proto") == "https") {
		return true
	}
	return s.publicHost(r) && strings.HasPrefix(s.Config.PublicURL, "https://")
}

// publicHost reports whether the request is for the configured public address.
func (s *server) publicHost(r *http.Request) bool {
	if s.Config.PublicURL == "" {
		return false
	}
	_, host, _ := strings.Cut(s.Config.PublicURL, "://")
	return strings.EqualFold(r.Host, host)
}

// sameOrigin reports whether a browser request comes from our own pages.
// Together with SameSite cookies this blocks cross-site request forgery.
func sameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "":
	default:
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // not a browser cross-site request (browsers send Origin on unsafe methods)
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host == r.Host
}

// appCSP is the policy of the app's pages. Inline script is allowed only by
// the hashes of the app's own inline scripts (index.html), never in general:
// HTML that reaches our origin some other way cannot run script there.
func appCSP(scriptHashes []string) string {
	return "default-src 'self'; img-src 'self' data: blob: https://tile.openstreetmap.org https://server.arcgisonline.com; media-src 'self' blob:; " +
		"style-src 'self' 'unsafe-inline'; script-src " + strings.Join(append([]string{"'self'"}, scriptHashes...), " ") + "; " +
		"connect-src 'self'; frame-ancestors 'self'; base-uri 'self'; form-action 'self'"
}

func securityHeaders(csp string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		if (strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/dav")) && !strings.HasPrefix(r.URL.Path, "/api/v1/public/") {
			// Pictures of links may be shown anywhere, and so may the icon, on a dashboard.
			h.Set("Cross-Origin-Resource-Policy", "same-origin")
		}
		if strings.HasPrefix(r.URL.Path, "/s/") || strings.HasPrefix(r.URL.Path, "/api/v1/public/") {
			// Link tokens are in these URLs: never send them on, never index them.
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("X-Robots-Tag", "noindex, nofollow")
		}
		if strings.HasPrefix(r.URL.Path, "/dav") {
			// The only private addresses that end with a file's name, and the same for each account. A proxy that keeps pictures by that
			// ending, whoever asks, keeps none that says this (Nginx Proxy Manager's "Cache Assets" heeds no other word of ours).
			h.Set("Cache-Control", "private, no-cache")
			h.Set("Vary", "*")
		}
		h.Set("Content-Security-Policy", csp)
		next.ServeHTTP(w, r)
	})
}

// hsts tells browsers that reached us over HTTPS to never use plain HTTP for
// this host again (one year; other hosts of the domain are not affected).
// Browsers ignore the header over plain HTTP, and isHTTPS trusts
// X-Forwarded-Proto only from a trusted proxy.
func (s *server) hsts(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.isHTTPS(r) {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
			// Over plain HTTP browsers do not know this, and complain.
			w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		}
		next.ServeHTTP(w, r)
	})
}

// slowAnswer is how long a list may take before the log says so. A test makes it nothing.
var slowAnswer = time.Second

// logPath is a request's path as it may be in a log: the token of a share link opens it, so it stays out. So do the names of files, which are
// in the path over WebDAV: a log is put into a report of a problem, where anybody reads it.
func logPath(r *http.Request) string {
	if strings.HasPrefix(r.URL.Path, "/dav/") {
		return "/dav/…"
	}
	for _, prefix := range []string{"/api/v1/public/", "/s/"} {
		if rest, ok := strings.CutPrefix(r.URL.Path, prefix); ok {
			_, rest, _ = strings.Cut(rest, "/")
			return prefix + "…/" + rest
		}
	}
	return r.URL.Path
}

type statusRecorder struct {
	http.ResponseWriter
	status  int
	zips    bool            // the client reads gzip
	settle  func() error    // what was changed for this answer goes to the disk before it; nil once it did, or when nothing is changed
	unsure  func(err error) // answers instead, when it could not
	refused bool            // it did: what the handler still says is not sent
}

func (r *statusRecorder) WriteHeader(code int) {
	if r.refused {
		return
	}
	if settle := r.settle; settle != nil && code >= 200 {
		r.settle = nil
		if code < 400 {
			if err := settle(); err != nil {
				for _, name := range []string{"Content-Length", "Content-Encoding", "Set-Cookie", "Location", "ETag", "Kept-Node-Id", "Upload-Offset", pageHeader} {
					r.Header().Del(name)
				}
				r.unsure(err)
				r.refused = true
				return
			}
		}
	}
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.settle != nil { // nothing was said yet, which is a 200
		r.WriteHeader(http.StatusOK)
	}
	if r.refused {
		return len(b), nil
	}
	return r.ResponseWriter.Write(b)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// changes says whether a request asks for something to be done, and not only for something to be told.
func changes(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, "PROPFIND":
		return false
	}
	return true
}

func (s *server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK, zips: web.TakesGzip(r)}
		if changes(r.Method) {
			rec.settle = func() error { return db.Settle(s.DB) }
			rec.unsure = func(err error) { s.fail(rec, r, fmt.Errorf("writing the change to the disk: %w", err)) }
		}
		next.ServeHTTP(rec, r)
		if rec.settle != nil { // it said nothing, which is a 200
			rec.WriteHeader(http.StatusOK)
		}
		// A list that takes this long is a fault to find, so it is in the log without asking for more of it.
		if took := time.Since(start); took > slowAnswer && r.Method == http.MethodGet && strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
			s.Log.Warn("slow answer", "path", logPath(r), "type", r.URL.Query().Get("type"), "sort", r.URL.Query().Get("sort"), "took", took.Round(time.Millisecond))
		}
		s.Log.Debug("request", "method", r.Method, "path", logPath(r), "status", rec.status, "duration", time.Since(start))
	})
}

// present tells the drive that somebody is asking for something, for as long as the answer takes: what it does in
// the background gives way to them (ADR 0103). What only waits for news, or asks how far the background work
// is, is not somebody to give way to.
func (s *server) present(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := r.URL.Path; p != "/api/v1/events" && p != "/api/v1/trash/deleting" && p != "/api/v1/changes" && !strings.HasPrefix(p, "/api/v1/me/work") {
			defer s.Drive.Asking()()
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				s.Log.Error("panic serving request", "path", logPath(r), "panic", v, "stack", string(debug.Stack()))
				writeError(w, http.StatusInternalServerError, "internal", "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
