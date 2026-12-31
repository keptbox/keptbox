// Command kept is the KeptBox server.
//
// Usage:
//
//	kept serve [flags]   start the server (default command)
//	kept version         print version information
package main

import (
	"bufio"
	"cmp"
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/auth"
	bkp "github.com/keptbox/keptbox/server/internal/backup"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/dbcopy"
	"github.com/keptbox/keptbox/server/internal/disks"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/faces"
	"github.com/keptbox/keptbox/server/internal/helpers"
	"github.com/keptbox/keptbox/server/internal/migrate"
	"github.com/keptbox/keptbox/server/internal/pgrun"
	"github.com/keptbox/keptbox/server/internal/phototext"
	"github.com/keptbox/keptbox/server/internal/preview"
	"github.com/keptbox/keptbox/server/internal/share"
	"github.com/keptbox/keptbox/server/internal/update"
	"github.com/keptbox/keptbox/server/internal/version"
	"github.com/zeebo/blake3"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		fmt.Fprintln(os.Stderr, "kept:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	cmd := "serve"
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "serve":
		return serve(args, stderr)
	case "backup":
		return dbBackup(args, stdout, stderr)
	case "move":
		return moveCommand(args, stdout, stderr)
	case "restore":
		return restore(args, stdout, stderr)
	case "reset-2fa":
		return resetTwoFactor(args, stdout, stderr)
	case "database":
		return databaseCommand(args, stdout, stderr)
	case "update":
		return updateCommand(args, stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, version.String())
		return nil
	case "help":
		usage(stdout)
		return nil
	default:
		usage(stderr)
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `KeptBox — your files, at home.

Usage:
  kept serve [flags]    start the server (default)
  kept backup [flags]   write a consistent copy of the database (safe while running)
  kept restore [flags]  bring files back from an encrypted backup
  kept move <folder>    take the data to another disk; the start command stays the same
  kept reset-2fa <user> turn off two-factor sign-in for someone who lost it
  kept database copy    copy the database to PostgreSQL or SQLite (the server stopped)
  kept update [flags]   install a signed new version, or go back to the one before
  kept version          print version information

Run "kept serve -h" or "kept backup -h" to see their flags.
`)
}

func serve(args []string, stderr io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := untilTheDiskIsThere(ctx, 2*time.Second, stderr, func() error { return serveUntil(ctx, args, stderr) })
	if errors.Is(err, errRestart) {
		return startAgain()
	}
	return err
}

// keepCrashes has a crash anywhere, a goroutine's included, leave what happened in a file the administrator sees
// in the web app (K1102): a page that said only "500" while the server started again told nobody why.
func keepCrashes(cfg config.Config, log *slog.Logger) {
	f, err := os.OpenFile(api.CrashFile(cfg), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		log.Warn("keeping crashes", "err", err)
	}
}

// errRestart ends a server that should start again: the database and the lock are let go of first.
var errRestart = errors.New("restart")

// serveUntil runs the server until ctx ends.
func serveUntil(ctx context.Context, args []string, stderr io.Writer) (err error) {
	cfg, err := config.Load(args, os.Getenv, stderr)
	if err != nil {
		return err
	}
	// The database chosen in the web app, when the start names none (K1730).
	if cfg, err = cfg.WithSavedDatabase(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	log := newLogger(cfg, stderr)
	seen, listens := cfg.See(), false
	defer func() { // whatever failed on the way, it did because of that
		if away := seen.StillThere(); err != nil && !listens && away != nil && !errors.Is(err, config.ErrDiskMissing) {
			err = fmt.Errorf("%w (%w)", away, err)
		}
	}()
	log.Info("starting KeptBox", "version", version.Version, "data_dir", cfg.DataDir)

	if err := cfg.CheckNewData(); err != nil {
		return err
	}
	if os.Getenv(startedAgain) != "" && !config.HasData(cfg.DataDir) {
		return fmt.Errorf("%w: %s had this server's data a moment ago", config.ErrDiskMissing, cfg.DataDir)
	}
	if err := seen.EnsureDirs(); err != nil {
		return explainStart(cfg, err)
	}
	if err := cfg.NoteData(); err != nil {
		log.Warn("that the data is in this folder could not be noted (KEPT_DATA_SEEN); started with the data's disk away, KeptBox would begin a new server in the empty folder", "data_dir", cfg.DataDir, "err", err)
	}
	keepCrashes(cfg, log)

	release, err := lockAll(cfg)
	if err != nil {
		return explainStart(cfg, err)
	}
	defer release()
	// Where the settings want the database (KEPT_FAST_DIR), before anything opens it.
	if was := cfg.FastDir; cfg.FastWanted != "" || was != "" {
		if cfg, err = settleFast(ctx, cfg, log); err != nil {
			return explainStart(cfg, err)
		}
		if cfg.FastDir != was {
			also, err := lockFast(cfg)
			if err != nil {
				return explainStart(cfg, err)
			}
			defer also()
			seen = cfg.See()
			keepCrashes(cfg, log)
		}
	}
	// After the lock: a second start that is refused must not touch the first one's mark.
	stopMark := keepRunningMark(cfg, log, time.Minute)
	defer stopMark()

	if drive.RoomToStart(cfg.FastState()) {
		log.Warn("the disk is full: gave up some of the room set aside, so that the server can start and people can make room")
	}
	// KeptBox's own PostgreSQL (ADR 0048), under the lock: no other server runs on this data folder.
	var pg *pgrun.Server
	if cfg.DatabaseManaged {
		if pg, err = pgrun.Start(ctx, cfg.FastState(), log); err != nil {
			return explainStart(cfg, err)
		}
	}
	defer func() { pg.Stop() }() // after the database is closed; the move below may start one

	// A move to the other database asked for on the admin page, before anything opens this one (K1730).
	cfg, pg = movePending(ctx, cfg, pg, log)
	if err := databaseThere(cfg); err != nil {
		return err
	}
	open := openDatabase
	if seen.SQLite && !db.IsPostgres(cfg.Database) { // it was there, so none is made
		open = func(ctx context.Context, cfg config.Config) (*sql.DB, error) { return db.OpenThere(ctx, cfg.DBPath()) }
	}
	database, err := open(ctx, cfg)
	if err != nil {
		return explainStart(cfg, err)
	}
	defer database.Close()
	if err := seen.StillThere(); err != nil { // PostgreSQL is elsewhere, and is not to be tied to what is here now
		return err
	}
	if db.DialectOf(database) == db.Postgres {
		log.Info("database: PostgreSQL", "at", db.Redacted(cfg.Database))
	} else {
		err := db.Check(ctx, database)
		if errors.Is(err, db.ErrSearchIndexDamaged) {
			// Only the index for search inside files: made again, and the files read for it again (K1718).
			log.Warn("the search index was damaged; it is made again and the files are read for it again", "err", err)
			if err := db.RebuildSearchIndex(ctx, database); err != nil {
				return explainStart(cfg, err)
			}
			err = db.Check(ctx, database)
		}
		if err != nil {
			return explainStart(cfg, err)
		}
		if mode, err := db.JournalMode(ctx, database); err == nil && mode != "wal" {
			log.Warn("this disk cannot do the database's fast mode, so a slower one is used; it is safe", "journal", mode)
		}
	}
	for i, dir := range []string{cfg.DataDir, cfg.FastDir} {
		if i == 1 && dir == "" {
			break
		}
		report := disks.Check(dir)
		if i == 0 && cfg.FastDir != "" {
			report = report.OfFiles()
		}
		for _, note := range append(report.Problems, report.Warnings...) {
			log.Warn(note, []string{"data_dir", "fast_dir"}[i], dir, "file_system", report.Type)
		}
	}

	if _, _, err := belongTogether(ctx, cfg, database); errors.Is(err, ErrOtherDatabase) { // any other error is that of a database without tables yet
		return err
	}
	res, err := migrate.Run(ctx, database, migrate.Embedded(), cfg.BackupDir())
	if err != nil {
		return err
	}
	if res.Applied > 0 {
		log.Info("database migrated", "from", res.From, "to", res.To, "backup", res.Backup)
	}
	if err := bindFolder(ctx, cfg, database); err != nil {
		return err
	}
	// A server that can write nothing takes no sign-in and no upload: better said now than at each of them.
	if err := db.CheckWritable(ctx, database); err != nil {
		return explainStart(cfg, err)
	}

	authSvc := auth.New(database)
	defer func() { // before the database is closed
		saveCtx, cancelSave := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelSave()
		if err := authSvc.SaveSeen(saveCtx); err != nil {
			log.Warn("when devices were last used was not written", "err", err)
		}
	}()
	drv := drive.New(database, cfg, log)
	drv.PDFText, _ = exec.LookPath("pdftotext") // search inside PDFs where poppler is installed (always in the image)
	if err := drv.LoadDisks(ctx); err != nil {
		return err
	}
	links, err := share.New(ctx, database)
	if err != nil {
		return err
	}
	prev := preview.New(cfg.ThumbsDir(), cfg.PreviewWorkers, log)
	prev.From(cfg.PicturesFrom())
	// Everything in the background ends before the database closes and the folder's lock goes: a server
	// started right after this one, as in a restart, must not find this one still writing there.
	var background sync.WaitGroup
	defer func() {
		cancel()
		if !finished(&background, backgroundEnds) {
			log.Warn("shutting down: background work did not end in time")
		}
	}()
	inBackground := func(work func()) {
		background.Add(1)
		go func() {
			defer background.Done()
			steadily(ctx, log, panicWait, work)
		}()
	}
	asked := func(work func(ending context.Context)) { // what somebody asked for, once
		background.Go(func() { work(ctx) })
	}
	ages, booted := &clock{db: database, drive: drv, log: log}, sinceBoot()
	inBackground(func() {
		maintenance(ctx, log, cfg, database, authSvc, drv, prev, ages, booted, newRounds(), time.Minute)
	})
	drv.OnDeleted = func(ids []string) { prev.Forget(ids...) }
	inBackground(func() { drv.DeleteLoop(ctx) })
	inBackground(func() { bringPictures(ctx, cfg, prev, log) })
	inBackground(func() { drv.NewScanner(cfg.ScanInterval, cfg.Watch).Run(ctx) })
	inBackground(func() { prepareLoop(ctx, log, drv, prev) })
	inBackground(func() { looksLoop(ctx, log, drv, prev) })
	// Faces in photos, where python3 with OpenCV is (ADR 0039): the server's own, fetched (K1717), or the
	// system's.
	facesOn, facesOpenCV, facesStatus := new(atomic.Bool), new(atomic.Pointer[string]), new(faces.Status)
	textsStatus := new(faces.Status)
	startFaces := func(fetched string) {
		python, opencv, ok := faces.Available(ctx, fetched)
		if !ok {
			return
		}
		newFinder := func(choice string) *faces.Finder {
			f := faces.New(filepath.Join(cfg.StateDir(), "models"), python, opencv, choice, log)
			f.Report(facesStatus)
			return f
		}
		if faces.ModelsFor(opencv)[0] == faces.YuNet2022 {
			log.Info("faces: OpenCV "+opencv+" runs only the older face finder, which tells people apart less well; "+
				"without KEPT_HELPERS=off the server fetches a newer one itself, or KEPT_FACES_PYTHON can name one", "python", python)
		}
		log.Info("faces: on", "python", python, "opencv", opencv)
		inBackground(func() { facesLoop(ctx, log, drv, prev, newFinder) })
		// The text in photos (ADR 0071), with the same Python.
		reader := phototext.New(filepath.Join(cfg.StateDir(), "models"), python, log)
		reader.Report(textsStatus)
		inBackground(func() { textsLoop(ctx, log, drv, prev, reader, textsStatus) })
		facesOpenCV.Store(&opencv)
		facesOn.Store(true)
	}
	if helpers.Supported() {
		kit := helpers.New(filepath.Join(cfg.StateDir(), "helpers"), log)
		inBackground(func() { helpersLoop(ctx, log, kit, prev, startFaces) })
	} else {
		startFaces("")
	}
	// New versions (ADR 0049): asked once a day unless turned off; only a release signed with a built-in
	// key is told about. A plain install is updated from the admin page; a container gets a new image.
	var updates *update.Watcher
	var installUpdate func(context.Context) (string, error)
	updateHow := "command"
	if inContainer() {
		updateHow = "container"
	}
	if cfg.UpdateURL != "" && update.Versioned(version.Version) {
		keys, _ := update.ParseKeys(update.PublicKeys) // none: nothing is ever believed
		updates = &update.Watcher{Address: cfg.UpdateURL, Current: version.Version, Keys: keys, Client: http.DefaultClient, Log: log,
			Enabled: func(ctx context.Context) bool { return api.UpdatesOn(ctx, database) }}
		inBackground(func() { updates.Loop(ctx) })
		// It starts itself again on Unix only, and can replace only a program it may write beside: under the
		// systemd unit the program is root's, in a place the service cannot write.
		if updateHow != "container" && runtime.GOOS != "windows" && canReplaceItself() {
			updateHow, installUpdate = "button", webInstaller(cfg.UpdateURL)
		}
	}
	backups := api.NewBackup(api.Deps{DB: database, Config: cfg, Log: log, Drive: drv})
	backups.Settled = func() bool { return ages.believed(time.Now(), sinceBoot()-booted) }
	inBackground(func() { backups.Loop(ctx) })

	restart := make(chan struct{}, 1)
	askRestart := func() {
		select {
		case restart <- struct{}{}:
		default:
		}
	}
	inBackground(func() {
		watchDisk(ctx, 5*time.Second, drv.StorageProblem, func() {
			log.Warn("the disk is back; starting again to open it afresh")
			askRestart()
		})
	})
	stopping := make(chan struct{})
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           api.New(api.Deps{Restart: askRestart, Stopping: stopping, Background: asked, DB: database, Config: cfg, Log: log, Backup: backups, Updates: updates, InstallUpdate: installUpdate, UpdateHow: updateHow, Auth: authSvc, Drive: drv, Preview: prev, Share: links, FacesOn: facesOn, FacesOpenCV: facesOpenCV, FacesStatus: facesStatus, TextsStatus: textsStatus}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    api.MaxHead,
		// No Read/WriteTimeout: large uploads and downloads must not be cut off.
	}

	srv.RegisterOnShutdown(func() { close(stopping) })

	errc := make(chan error, 2)
	go func() {
		l, err := net.Listen("tcp", cfg.Listen)
		if err != nil {
			errc <- err
			return
		}
		log.Info("listening", "addr", l.Addr().String()) // said once it is true, with the port the system chose for ":0"
		errc <- srv.Serve(l)
	}()

	if db.DialectOf(database) == db.Postgres { // a SQLite database lies in its folder
		inBackground(func() {
			if err := untilSomebodyIsHere(ctx, cfg, database, 2*time.Second); err != nil {
				errc <- err
			}
		})
	}

	listens = true
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-restart:
		letGo(srv, 5*time.Second, log)
		return errRestart
	case <-ctx.Done():
		log.Info("shutting down")
		letGo(srv, 30*time.Second, log)
	}
	return nil
}

// letGo ends the server: what is being answered has this long to be taken, the rest is cut off. A paused film or a phone out of reach holds its
// connection for as long as it likes. The server took that for a failure: it ended, where it was to start again.
func letGo(srv *http.Server, within time.Duration, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), within)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Info("connections were still open and are cut off", "after", within)
		srv.Close()
	}
}

// backgroundEnds is how long a stopping server waits for its background work. It is asked to stop, and
// long work looks at that often; what still runs after this cannot be allowed to hold a restart back.
const backgroundEnds = 20 * time.Second

// finished waits for the group, for at most limit, and says whether it ended.
func finished(group *sync.WaitGroup, limit time.Duration) bool {
	done := make(chan struct{})
	go func() {
		group.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(limit):
		return false
	}
}

// dailyCopies is how many daily copies of the database are kept.
const dailyCopies = 7

// explainStart says what a failed start means for someone looking at a terminal.
func explainStart(cfg config.Config, err error) error {
	full := "" // the folder whose disk takes nothing: that with the database, or the data folder
	if drive.TakesNothing(cfg.FastState()) {
		full = cmp.Or(cfg.FastDir, cfg.DataDir)
	} else if cfg.FastDir != "" && drive.TakesNothing(cfg.StateDir()) {
		full = cfg.DataDir
	}
	switch {
	case errors.Is(err, syscall.EROFS):
		return fmt.Errorf("the disk with the data (%s) is read-only. On NTFS, Windows may have left it marked as in use: turn off Fast Startup and shut Windows down fully, or run chkdsk. On Linux file systems, the system does this after disk errors: check the disk with fsck. Nothing was changed: %w", cfg.DataDir, err)
	case errors.Is(err, db.ErrReadOnly):
		return fmt.Errorf("the server may not write its database: give %s and what is in it to the user KeptBox runs as. Nothing was changed: %w", cfg.FastState(), err)
	case errors.Is(err, db.ErrDamaged), db.IsDamage(err):
		copies, _ := filepath.Glob(filepath.Join(cfg.BackupDir(), "*.sqlite"))
		sort.Slice(copies, func(i, j int) bool { return newer(copies[i], copies[j]) })
		how := "No copy of the database was found."
		if len(copies) > 0 {
			how = fmt.Sprintf("The newest copy is %s: copy it over %s and remove the -wal and -shm files beside it.", copies[0], cfg.DBPath())
		}
		return fmt.Errorf("the database is damaged, often after a power cut, so the server did not start. Your files are plain files and are not affected. %s (%w)", how, err)
	case full != "":
		return fmt.Errorf("there is no room left where the data is (%s): the disk is full, or the folder holds all it may (a quota). Make room on the disk, or raise the quota, and start again. Nothing was changed: %w", full, err)
	case cfg.DatabaseManaged:
		return fmt.Errorf("%w. KeptBox's own PostgreSQL is in %s and writes what went wrong to %s", err, pgrun.Cluster(cfg.FastState()), filepath.Join(cfg.FastState(), "postgres.log"))
	case db.IsPostgres(cfg.Database) && !cfg.DatabaseGiven:
		// Chosen in the web app (K1730): where that is kept, and how to name another.
		return fmt.Errorf("%w. This PostgreSQL database was chosen in the web app and is kept in %s: start PostgreSQL, or start the server with KEPT_DATABASE set to where it is now", err, cfg.DatabaseFile())
	}
	return err
}

func newer(a, b string) bool {
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return errA == nil && errB == nil && x.ModTime().After(y.ModTime())
}

// resetTwoFactor is the way back for someone who lost their phone and their
// recovery codes. Whoever can run this holds the server anyway.
func resetTwoFactor(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("kept reset-2fa", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", envOr("KEPT_DATA_DIR", "./data"), "data directory (env KEPT_DATA_DIR)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: kept reset-2fa [--data-dir dir] <username>")
	}
	cfg, err := located(*dataDir)
	if err != nil {
		return err
	}
	if err := haveDatabase(cfg); err != nil {
		return err
	}
	ctx := context.Background()
	up, err := managedUp(ctx, cfg, false)
	if err != nil {
		return err
	}
	defer up()
	database, err := openDatabase(ctx, cfg)
	if err != nil {
		return err
	}
	defer database.Close()
	svc := auth.New(database)
	u, err := svc.UserByUsername(ctx, fs.Arg(0))
	if err != nil {
		return err
	}
	if err := svc.TOTPReset(ctx, u.ID); err != nil {
		return err
	}
	if err := db.Settle(database); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Two-factor sign-in is off for %s\n", u.Username)
	return nil
}

// restore needs nothing but the target and the passphrase: not the server, not
// its database. The passphrase comes from KEPT_BACKUP_PASSPHRASE, or stdin.
func restore(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("kept restore", flag.ContinueOnError)
	fs.SetOutput(stderr)
	target := fs.String("target", "", "the backup target: a folder, or rclone:remote:path")
	to := fs.String("to", "", "an empty folder to restore into")
	snapshot := fs.String("snapshot", "", "which snapshot (default: the newest)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *target == "" || *to == "" {
		return errors.New("kept restore: --target and --to are required")
	}
	passphrase := os.Getenv("KEPT_BACKUP_PASSPHRASE")
	if passphrase == "" {
		fmt.Fprint(stderr, "Backup passphrase: ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return err
		}
		passphrase = strings.TrimRight(line, "\r\n")
	}
	ctx := context.Background()
	t, err := bkp.Open(*target)
	if err != nil {
		return err
	}
	repo, keys, err := bkp.FindRepo(ctx, t, passphrase)
	if err != nil {
		return err
	}
	// From a cloud, many files come down together: one by one, each costs a new start of rclone. They wait beside the
	// folder restored into, where there must be room anyway.
	if cloud, ok := t.(*bkp.Rclone); ok {
		if dir, err := os.MkdirTemp(filepath.Dir(filepath.Clean(*to)), ".keptbox-restore-"); err == nil {
			defer os.RemoveAll(dir)
			cloud.Staging = filepath.Join(dir, "batch")
		}
	}
	e := &bkp.Engine{Target: t, Repo: repo, Keys: keys, NewHash: func() hash.Hash { return blake3.New() }, Now: time.Now}
	s, err := e.Restore(ctx, *snapshot, *to)
	var missed *bkp.Missed
	if errors.As(err, &missed) {
		if list, werr := missed.WriteList(*to); werr != nil {
			fmt.Fprintln(stderr, strings.Join(missed.Files, "\n"))
		} else {
			fmt.Fprintf(stderr, "What could not be brought back is listed in %s\n", filepath.Join(*to, list))
		}
	} else if err != nil {
		return err
	}
	if len(s.Extra) > 0 {
		if err := os.WriteFile(filepath.Join(*to, ".keptbox-restore.json"), s.Extra, 0o600); err != nil {
			return err
		}
	}
	when := time.UnixMilli(s.Time).Format(time.RFC1123)
	if missed != nil {
		fmt.Fprintf(stdout, "Restored %d of %d items from %s\n", len(s.Entries)-len(missed.Files), len(s.Entries), when)
		return missed // so that a script sees it too
	}
	fmt.Fprintf(stdout, "Restored %d items from %s\n", len(s.Entries), when)
	return nil
}

// maintenance does housekeeping in-process, so no cron job is needed. It looks every so often whether a round is due.
func maintenance(ctx context.Context, log *slog.Logger, cfg config.Config, database *sql.DB, a *auth.Service, d *drive.Drive, p *preview.Service,
	ages *clock, began time.Duration, due *rounds, look time.Duration) {
	var forgot time.Time
	// With the database on a disk of its own (ADR 0139) what is saved there says nothing of the disk with the files, which may sleep. What looks at that one
	// comes after it was used, while it is still awake, and once a day.
	apart, ofFiles := cfg.FastState() != cfg.StateDir(), *due
	run := func(files bool) {
		// With the disk gone, cleaning up would only record a world without files.
		if err := d.StorageProblem(); err != nil {
			log.Warn("maintenance: waiting for the disk", "err", err)
			return
		}
		// Not before the setup: put back, a copy without accounts would offer the setup, with everybody's files, to whoever comes first,
		// and it would be the only one of that day.
		if !files {
			// with the next that looks at the disk
		} else if !hasAccounts(ctx, database) {
			log.Debug("maintenance: no copy of the database yet, nobody has an account")
		} else if err := dbcopy.DailyCopy(ctx, database, cfg.BackupDir(), time.Now(), dailyCopies); err != nil && ctx.Err() == nil {
			log.Warn("maintenance: daily copy of the database", "err", err)
		}
		if err := d.EnsureBallast(); err != nil {
			log.Warn("maintenance: room for signing in on a full disk", "err", err)
		}
		// Along with this round, so that it need not be written on its own at some hour of the night.
		if err := a.SaveSeen(ctx); err != nil && ctx.Err() == nil {
			log.Warn("maintenance: when devices were last used", "err", err)
		}
		if err := a.PurgeExpired(ctx); err != nil && ctx.Err() == nil {
			log.Warn("maintenance: purge sessions", "err", err)
		}
		if files {
			if err := d.CleanupUploads(ctx); err != nil && ctx.Err() == nil {
				log.Warn("maintenance: clean up uploads", "err", err)
			}
		}
		p.Cleanup(func(id string) (int64, bool) { return d.NodeRev(ctx, id) })
		day := 24 * time.Hour
		if ages.settled(ctx, time.Now(), sinceBoot()-began) && files {
			if n, err := d.PurgeOldTrash(ctx, time.Duration(cfg.TrashDays)*day); err != nil && ctx.Err() == nil {
				log.Warn("maintenance: empty old trash", "err", err)
			} else if n > 0 {
				log.Info("maintenance: deleted old items from the trash", "count", n, "older_than_days", cfg.TrashDays)
			}
			if n, err := d.PruneVersions(ctx, time.Duration(cfg.VersionDays)*day); err != nil && ctx.Err() == nil {
				log.Warn("maintenance: prune versions", "err", err)
			} else if n > 0 {
				log.Info("maintenance: removed old versions", "count", n, "older_than_days", cfg.VersionDays)
			}
		}
		// Words that edits took out of the search index: once a day, since it writes the index anew. After a
		// deletion for good that is done at once.
		if time.Since(forgot) > day {
			if err := d.ForgetWords(ctx); err != nil && ctx.Err() == nil {
				log.Warn("maintenance: search index", "err", err)
			}
			forgot = time.Now()
		}
		d.Scrub(ctx)
		if !files {
			return
		}
		if freed, err := d.CollectVersionBlobs(ctx); err != nil && ctx.Err() == nil {
			log.Warn("maintenance: collect version contents", "err", err)
		} else if freed > 0 {
			log.Info("maintenance: freed space from old versions", "bytes", freed)
		}
	}
	saved := func() time.Time {
		if db.IsPostgres(cfg.Database) && cfg.DatabaseGiven {
			return time.Time{} // elsewhere
		}
		return lastSaved(cfg)
	}
	round := func(files bool) {
		run(files)
		due.done(sinceBoot(), saved())
		if files {
			ofFiles.done(sinceBoot(), d.DisksUsed())
		}
	}
	round(true)
	t := time.NewTicker(look)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			now := due.due(sinceBoot(), saved())
			if !apart {
				if now {
					round(true)
				}
			} else if files := ofFiles.due(sinceBoot(), d.DisksUsed()); files || now {
				round(files)
			}
			if !now && time.Since(d.LastUse()) < 2*look && d.StorageProblem() == nil {
				// Somebody is here, and may have made room on a full disk: what was given up for that is set aside before it is full again.
				if err := d.EnsureBallast(); err != nil {
					log.Warn("maintenance: room for signing in on a full disk", "err", err)
				}
			}
		}
	}
}

// backup writes a consistent copy of the metadata database, even while the
// server is running (SQLite allows a second reader; on PostgreSQL it is a copy
// the server writes, ADR 0040). Files themselves are plain files: back up the
// data folder with any tool, together with this copy.
func dbBackup(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("kept backup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", envOr("KEPT_DATA_DIR", "./data"), "data directory (env KEPT_DATA_DIR)")
	to := fs.String("to", "", "file to write (default: <data-dir>/.kept/backups/manual-<time>.sqlite, or .keptdump.gz on PostgreSQL)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := located(*dataDir)
	if err != nil {
		return err
	}
	if err := haveDatabase(cfg); err != nil {
		return err
	}
	ctx := context.Background()
	up, err := managedUp(ctx, cfg, false)
	if err != nil {
		return err
	}
	defer up()
	database, err := openDatabase(ctx, cfg)
	if err != nil {
		return err
	}
	defer database.Close()
	target := *to
	if target == "" {
		target = filepath.Join(cfg.BackupDir(), "manual-"+time.Now().UTC().Format("20060102T150405Z")+dbcopy.Ext(database))
	}
	if _, err := os.Stat(target); err == nil {
		return fmt.Errorf("%s already exists", target)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return err
	}
	if err := dbcopy.Save(ctx, database, target); err != nil {
		return err
	}
	fmt.Fprintln(stdout, target)
	return nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func newLogger(cfg config.Config, w io.Writer) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogFormat == "json" {
		return slog.New(slog.NewJSONHandler(w, opts))
	}
	return slog.New(slog.NewTextHandler(w, opts))
}

// lastSaved is when the database on this machine was last written: SQLite's log and file, or that of KeptBox's own
// PostgreSQL. With a PostgreSQL elsewhere there is nothing here to look at.
func lastSaved(cfg config.Config) (last time.Time) {
	files, _ := filepath.Glob(filepath.Join(pgrun.Cluster(cfg.FastState()), "pg_wal", "0*"))
	for _, p := range append(files, cfg.DBPath(), cfg.DBPath()+"-wal") {
		if fi, err := os.Stat(p); err == nil && fi.ModTime().After(last) {
			last = fi.ModTime()
		}
	}
	return last
}

// keepRunningMark notes that the server is running, and takes the note away on a clean stop. It is written on
// only when the database was, looked at every so often: a stat is answered from memory, and a server with nothing
// to do writes nothing, so that its disk can spin down. A note found at start means the server went without stopping: killed, out of memory, or the
// machine went off. That goes into the crash file, with about when, for the administrator (K1102).
func keepRunningMark(cfg config.Config, log *slog.Logger, every time.Duration) func() {
	mark := filepath.Join(cfg.FastState(), "running") // beside the database: it is written on whenever that is
	if fi, err := os.Stat(mark); err == nil {
		note := fmt.Sprintf("%s: the server stopped without closing, some time after %s, when it last saved something (killed, out of memory, or the machine went off)\n",
			time.Now().Format(time.RFC3339), fi.ModTime().Format(time.RFC3339))
		if f, err := os.OpenFile(api.CrashFile(cfg), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			f.WriteString(note)
			f.Close()
		}
		log.Warn("the server had stopped without closing", "about", fi.ModTime())
	}
	touch := func() { os.WriteFile(mark, []byte(time.Now().Format(time.RFC3339)), 0o600) }
	saved := lastSaved(cfg)
	touch()
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if now := lastSaved(cfg); now.After(saved) {
					saved = now
					touch()
				}
			}
		}
	}()
	return func() {
		close(done)
		os.Remove(mark)
	}
}
