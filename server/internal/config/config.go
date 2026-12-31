// Package config loads server configuration from flags and KEPT_* environment
// variables. Every setting has a working default, so "kept serve" runs with no
// configuration at all.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Listen  string // address to listen on, e.g. ":8080"
	DataDir string // root of all persistent data
	// FastDir is where the database and the small pictures are, when not in the data folder (ADR 0139), and FastWanted where whoever runs the
	// server wants them: "" for where they are, FastOff for the data folder.
	FastDir, FastWanted string
	// Signpost is the folder named at start. It differs from DataDir when the data was moved
	// to another disk (ADR 0025).
	Signpost string
	// NewData allows a new data folder in a place that looks like an unmounted disk.
	NewData bool
	// DataSeen is a file that is not among the data and says where they were at the last start; empty: nothing is noted. The Docker image names
	// one in the container itself (KEPT_DATA_SEEN).
	DataSeen string
	// DataDirGiven is true when whoever runs the server named the data folder, so there is nothing
	// to ask them at setup.
	DataDirGiven bool
	// Database is where the metadata is: empty for SQLite in the data folder, or a PostgreSQL address
	// (postgres://user:password@host/name; ADR 0040). The files stay in the data folder either way.
	Database string
	// DatabaseGiven is true when whoever runs the server named the database (--database, KEPT_DATABASE):
	// then it is not chosen in the web app (K1730).
	DatabaseGiven bool
	// DatabaseManaged is true when the database is a PostgreSQL KeptBox runs itself, in the data folder
	// (ADR 0048): the server starts it before it opens it, and stops it after.
	DatabaseManaged bool
	LogLevel        slog.Level
	LogFormat       string // "text" or "json"
	// TrustProxy makes the server believe X-Forwarded-For/-Proto, for running
	// behind a reverse proxy (Caddy, nginx, Traefik). Leave off otherwise.
	TrustProxy bool
	// PublicURL is the address people use from outside, e.g.
	// https://kept.example.com. Requests for that host are treated as HTTPS
	// (secure cookies, passkeys) whatever headers a proxy sends. Requests for
	// other hosts (a LAN address) are unaffected.
	PublicURL string
	// ScanInterval is how often the files folder and the attached disks are fully
	// re-scanned for changes made outside KeptBox: 0 never, ScanAuto as the scanner
	// sees fit (ADR 0096). Watch picks up local changes within seconds; network
	// file systems need the periodic scan.
	ScanInterval time.Duration
	Watch        bool
	// PreviewWorkers bounds concurrent thumbnail generation and archive
	// reading. Each image decode can use up to ~150 MB, so the default is
	// small enough for a 1 GB Raspberry Pi.
	PreviewWorkers int
	// VersionDays keeps old versions this long (the newest few per file are
	// always kept). TrashDays empties the trash of older items. 0 = forever.
	VersionDays int
	TrashDays   int
	// Disks are folders elsewhere on the server, shown read-only as top-level
	// folders of a user (ADR 0014). Only whoever runs the server can set them:
	// an administrator's account must not reach any path the server can read.
	Disks []Disk
	// DiskRoots are where an administrator may choose disks and backup folders in the web app.
	// Only whoever runs the server can change them: an administrator's session must not reach
	// everything the server can read. "~" is the home folder of the user KeptBox runs as, on the main
	// disk, with rules of its own (ADR 0054).
	DiskRoots []string
	// BackupTargets are where users may send encrypted backups (ADR 0019). Like
	// disks, only whoever runs the server can set them.
	BackupTargets []BackupTarget
	// UpdateURL is asked once a day for the newest version: by default the release manifest on
	// GitHub, "off" for never (ADR 0021, ADR 0049). The administrator can also turn it off in the
	// web app; that is a setting, not here.
	UpdateURL string
	// DropboxAppKey is a Dropbox app's key, for bringing files in from Dropbox (K1140). Only the key: the
	// sign-in is PKCE, so no app secret is kept. Empty means Dropbox is not offered.
	DropboxAppKey string
}

// BackupTarget names a place for backups: a folder, or rclone:remote:path.
type BackupTarget struct{ Name, Spec string }

// parseBackupTargets reads "disk=/mnt/e/backup;drive=rclone:gdrive:KeptBox".
func parseBackupTargets(s, dataDir string) ([]BackupTarget, error) {
	var out []BackupTarget
	for _, item := range strings.Split(s, ";") {
		if strings.TrimSpace(item) == "" {
			continue
		}
		name, spec, ok := strings.Cut(item, "=")
		if !ok || name == "" || spec == "" {
			return nil, fmt.Errorf("invalid backup target %q: want name=/path or name=rclone:remote:path", item)
		}
		if !strings.HasPrefix(spec, "rclone:") {
			if !filepath.IsAbs(spec) {
				return nil, fmt.Errorf("invalid backup target %q: the path must be absolute", item)
			}
			if below(spec, dataDir) || below(Real(spec), Real(dataDir)) {
				return nil, fmt.Errorf("invalid backup target %q: a backup inside the data folder is no backup", item)
			}
		}
		out = append(out, BackupTarget{Name: name, Spec: spec})
	}
	return out, nil
}

// Disk attaches Path as the folder Name of the account User.
type Disk struct{ User, Name, Path string }

// parseDisks reads "alice:Photos=/mnt/d/Photos;bob:Backup=/mnt/e".
func parseDisks(s, dataDir string) ([]Disk, error) {
	var out []Disk
	for _, item := range strings.Split(s, ";") {
		if strings.TrimSpace(item) == "" {
			continue
		}
		who, path, ok := strings.Cut(item, "=")
		user, name, ok2 := strings.Cut(who, ":")
		if !ok || !ok2 || user == "" || name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
			return nil, fmt.Errorf("invalid disk %q: want user:Name=/path", item)
		}
		if !filepath.IsAbs(path) {
			return nil, fmt.Errorf("invalid disk %q: the path must be absolute", item)
		}
		path = filepath.Clean(path)
		// Also where links lead: through one the database and everybody's files would show on the disk.
		if below(dataDir, path) || below(Real(dataDir), Real(path)) {
			return nil, fmt.Errorf("invalid disk %q: it contains the data folder", item)
		}
		if below(path, dataDir) || below(Real(path), Real(dataDir)) {
			return nil, fmt.Errorf("invalid disk %q: it is inside the data folder", item)
		}
		out = append(out, Disk{User: user, Name: name, Path: path})
	}
	return out, nil
}

// below reports whether path is parent or in it.
func below(path, parent string) bool {
	rel, err := filepath.Rel(parent, filepath.Clean(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Real is where a full path leads once its links are followed, also when the end of it is not there yet.
func Real(path string) string {
	path = filepath.Clean(path)
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(Real(parent), filepath.Base(path))
}

// Data layout under DataDir:
//
//	files/            users' files as plain files (the current version)
//	.kept/db.sqlite   metadata database
//	.kept/backups/    automatic database backups taken before migrations
//	.kept/versions/   older file versions (content-addressed)
//	.kept/trash/      trashed file contents
//	.kept/thumbs/     generated previews
//
// With a fast folder, the database and the previews are in its .kept instead (fast.go).
func (c Config) FilesDir() string  { return filepath.Join(c.DataDir, "files") }
func (c Config) StateDir() string  { return filepath.Join(c.DataDir, ".kept") }
func (c Config) DBPath() string    { return filepath.Join(c.FastState(), "db.sqlite") }
func (c Config) BackupDir() string { return filepath.Join(c.StateDir(), "backups") }

// EnsureDirs creates the data layout if it does not exist yet.
func (c Config) EnsureDirs() error {
	if err := os.MkdirAll(c.StateDir(), 0o750); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	return c.ensureIn()
}

// ensureIn makes what is missing in a state folder that is there, and never that one: with it, a disk that has just gone would look like a new server.
func (c Config) ensureIn() error {
	for _, d := range []string{
		c.BackupDir(),
		filepath.Join(c.StateDir(), "versions"),
		filepath.Join(c.StateDir(), "trash"),
		filepath.Join(c.StateDir(), "locked"),
		c.ThumbsDir(),
		c.FilesDir(),
	} {
		err := os.Mkdir(d, 0o750)
		if errors.Is(err, fs.ErrExist) {
			err = os.MkdirAll(d, 0o750) // a folder, or a link to one, and nothing else
		}
		if err != nil {
			return fmt.Errorf("create data directory: %w", err)
		}
	}
	c.markData()
	return nil
}

// Load reads configuration. Flags take precedence over environment variables,
// which take precedence over defaults.
func Load(args []string, getenv func(string) string, output io.Writer) (Config, error) {
	env := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}

	// What cannot be read is said, and the default used. How long to keep what is deleted is not guessed, though:
	// "never" read as 30 days would delete what somebody meant to keep.
	unread := func(key, instead string) {
		fmt.Fprintf(output, "%s=%s cannot be read; it is %s\n", key, strings.TrimSpace(getenv(key)), instead)
	}
	onOff := func(key string, def bool) bool {
		v := strings.TrimSpace(getenv(key))
		on, ok := switched(v)
		if v == "" || !ok {
			if v != "" {
				unread(key, strconv.FormatBool(def))
			}
			return def
		}
		return on
	}
	number := func(key string, def int) int {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			n, err := strconv.Atoi(v)
			if err == nil {
				return n
			}
			unread(key, strconv.Itoa(def))
		}
		return def
	}
	fs := flag.NewFlagSet("kept serve", flag.ContinueOnError)
	fs.SetOutput(output)
	listen := fs.String("listen", env("KEPT_LISTEN", ":8080"), "address to listen on (env KEPT_LISTEN)")
	dataDir := fs.String("data-dir", env("KEPT_DATA_DIR", "./data"), "data directory (env KEPT_DATA_DIR)")
	fastDir := fs.String("fast-dir", env("KEPT_FAST_DIR", ""), "a folder on a fast disk (SSD) for the database and the small pictures, the files staying in the data folder; "+
		"off brings them back (env KEPT_FAST_DIR)")
	database := fs.String("database", env("KEPT_DATABASE", ""), "empty for SQLite in the data folder, or postgres://user:password@host/name (env KEPT_DATABASE)")
	newData := fs.Bool("new-data", false, "start a new server even where it looks like a disk is not mounted")
	logLevel := fs.String("log-level", env("KEPT_LOG_LEVEL", "info"), "debug, info, warn or error (env KEPT_LOG_LEVEL)")
	logFormat := fs.String("log-format", env("KEPT_LOG_FORMAT", "text"), "text or json (env KEPT_LOG_FORMAT)")
	scanInterval := scanEvery(ScanAuto)
	if v := strings.TrimSpace(getenv("KEPT_SCAN_INTERVAL")); v != "" {
		if err := scanInterval.Set(v); err != nil {
			scanInterval = scanEvery(ScanAuto)
			unread("KEPT_SCAN_INTERVAL", "auto")
		}
	}
	fs.Var(&scanInterval, "scan-interval", "full re-scan of the files folder and the attached disks, like 15m or 12h; 0 disables; auto: once a day, "+
		"and every 15 minutes only what cannot be watched (env KEPT_SCAN_INTERVAL)")
	watch := fs.Bool("watch", onOff("KEPT_WATCH", true), "watch the files folder for changes made outside KeptBox (env KEPT_WATCH)")
	previewWorkers := fs.Int("preview-workers", number("KEPT_PREVIEW_WORKERS", defaultPreviewWorkers(runtime.NumCPU(), machineMemory())), "concurrent thumbnail/archive jobs (env KEPT_PREVIEW_WORKERS)")
	publicURL := fs.String("public-url", env("KEPT_PUBLIC_URL", ""), "address used from outside, e.g. https://kept.example.com (env KEPT_PUBLIC_URL)")
	versionDays := fs.Int("version-days", number("KEPT_VERSION_DAYS", 90), "keep old file versions this many days; 0 = forever (env KEPT_VERSION_DAYS)")
	trashDays := fs.Int("trash-days", number("KEPT_TRASH_DAYS", 30), "delete items in the trash after this many days; 0 = never (env KEPT_TRASH_DAYS)")
	disks := fs.String("disks", env("KEPT_DISKS", ""), "folders shown read-only to a user, e.g. alice:Photos=/mnt/d/Photos;bob:Backup=/mnt/e (env KEPT_DISKS)")
	diskRoots := fs.String("disk-roots", env("KEPT_DISK_ROOTS", "/mnt:/media:/run/media:/srv:~"), "where disks can be chosen in the web app, separated by :; ~ is the home folder of the user KeptBox runs as (env KEPT_DISK_ROOTS)")
	backupTargets := fs.String("backup-targets", env("KEPT_BACKUP_TARGETS", ""), "where users can send encrypted backups, e.g. disk=/mnt/e/backup;drive=rclone:gdrive:KeptBox (env KEPT_BACKUP_TARGETS)")
	updateURL := fs.String("update-url", env("KEPT_UPDATE_URL", OfficialUpdates), "address of the release manifest, asked once a day; off = never (env KEPT_UPDATE_URL)")
	trustProxy := fs.Bool("trust-proxy", onOff("KEPT_TRUST_PROXY", false), "trust X-Forwarded-* headers from a reverse proxy (env KEPT_TRUST_PROXY)")
	dropboxKey := fs.String("dropbox-app-key", env("KEPT_DROPBOX_APP_KEY", ""), "a Dropbox app's key, to bring files in from Dropbox; no secret needed (env KEPT_DROPBOX_APP_KEY)")
	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if fs.NArg() > 0 {
		return Config{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	said := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { said[f.Name] = true })
	for name, key := range map[string]string{"version-days": "KEPT_VERSION_DAYS", "trash-days": "KEPT_TRASH_DAYS"} {
		if v := strings.TrimSpace(getenv(key)); v != "" && !said[name] {
			if _, err := strconv.Atoi(v); err != nil {
				return Config{}, fmt.Errorf("%s=%s is not a number of days; 0 is for ever", key, v)
			}
		}
	}

	var level slog.Level
	if err := level.UnmarshalText([]byte(*logLevel)); err != nil {
		return Config{}, fmt.Errorf("invalid log level %q", *logLevel)
	}
	if *database != "" && !strings.HasPrefix(*database, "postgres://") && !strings.HasPrefix(*database, "postgresql://") {
		return Config{}, errors.New("the database must be empty (SQLite in the data folder) or a postgres:// address")
	}
	if *logFormat != "text" && *logFormat != "json" {
		return Config{}, fmt.Errorf("invalid log format %q (want text or json)", *logFormat)
	}
	if *publicURL != "" {
		u, err := url.Parse(*publicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || (u.Path != "" && u.Path != "/") {
			return Config{}, fmt.Errorf("invalid public URL %q: want e.g. https://kept.example.com", *publicURL)
		}
		*publicURL = u.Scheme + "://" + u.Host
	}
	abs, err := filepath.Abs(*dataDir)
	if err != nil {
		return Config{}, fmt.Errorf("resolve data directory: %w", err)
	}
	given := strings.TrimSpace(getenv("KEPT_DATA_DIR")) != ""
	// KEPT_ASK_DISK: the folder KEPT_DATA_DIR names is where to start, and the setup still asks which disk
	// the data goes on when there is more than one (the Docker image sets both: /data, and the host's
	// disks under /mnt and /media where compose.yml mounts them).
	if onOff("KEPT_ASK_DISK", false) {
		given = false
	}
	fs.Visit(func(f *flag.Flag) { given = given || f.Name == "data-dir" })
	named := abs
	if abs, err = Follow(named); err != nil {
		return Config{}, err
	}

	attached, err := parseDisks(*disks, abs)
	if err != nil {
		return Config{}, err
	}

	targets, err := parseBackupTargets(*backupTargets, abs)
	if err != nil {
		return Config{}, err
	}

	fast, err := fastSetting(*fastDir)
	if err != nil {
		return Config{}, err
	}
	c := Config{
		BackupTargets:  targets,
		UpdateURL:      updateAddress(*updateURL),
		DropboxAppKey:  strings.TrimSpace(*dropboxKey),
		Disks:          attached,
		DiskRoots:      strings.FieldsFunc(*diskRoots, func(r rune) bool { return r == ':' }),
		Listen:         *listen,
		Database:       *database,
		DatabaseGiven:  strings.TrimSpace(*database) != "",
		DataDir:        abs,
		Signpost:       named,
		DataDirGiven:   given,
		NewData:        *newData,
		DataSeen:       strings.TrimSpace(getenv("KEPT_DATA_SEEN")),
		LogLevel:       level,
		LogFormat:      *logFormat,
		TrustProxy:     *trustProxy,
		PublicURL:      *publicURL,
		VersionDays:    min(max(0, *versionDays), longest),
		TrashDays:      min(max(0, *trashDays), longest),
		ScanInterval:   time.Duration(scanInterval),
		Watch:          *watch,
		PreviewWorkers: min(max(1, *previewWorkers), 64),
	}
	if IsFast(abs) {
		return Config{}, fmt.Errorf("%s holds only a database, whose files are elsewhere: it is the folder of KEPT_FAST_DIR, not of KEPT_DATA_DIR", abs)
	}
	if c, err = c.WithFast(fast); err != nil {
		return Config{}, err
	}
	if c.inFast(abs) {
		return Config{}, fmt.Errorf("%s is in the hidden folder with KeptBox's database; choose a data folder elsewhere", abs)
	}
	for _, d := range c.Disks {
		if c.inFast(d.Path) {
			return Config{}, fmt.Errorf("invalid disk %q: KeptBox's database is there", d.Path)
		}
	}
	for _, t := range c.BackupTargets {
		if !strings.HasPrefix(t.Spec, "rclone:") && c.inFast(t.Spec) {
			return Config{}, fmt.Errorf("invalid backup target %q: KeptBox's database is there", t.Spec)
		}
	}
	return c, nil
}

// longest is a hundred years in days: more than 292 years of nanoseconds wrap around, and what was deleted an hour
// ago would be older than that.
const longest = 36500

// switched reads a switch as people write one; ok is false for anything else.
func switched(v string) (on, ok bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "yes":
		return true, true
	case "off", "no":
		return false, true
	}
	on, err := strconv.ParseBool(strings.ToLower(strings.TrimSpace(v)))
	return on, err == nil
}

// SwitchedOff is whether a KEPT_ variable that is on without being set was turned off.
func SwitchedOff(v string) bool {
	on, ok := switched(v)
	return ok && !on
}

// ScanAuto is ScanInterval when nobody chose one.
const ScanAuto time.Duration = -1

// scanEvery is the -scan-interval flag: a duration, or auto.
type scanEvery time.Duration

func (e *scanEvery) String() string {
	if *e < 0 {
		return "auto"
	}
	return time.Duration(*e).String()
}

func (e *scanEvery) Set(v string) error {
	if v == "auto" {
		*e = scanEvery(ScanAuto)
		return nil
	}
	d, err := time.ParseDuration(v)
	if err == nil && d < 0 {
		err = errors.New("it cannot be less than 0")
	}
	*e = scanEvery(d)
	return err
}

// defaultPreviewWorkers: up to four, so a grid of new photos fills fast, also on a four-core laptop; with 8 GB
// and more cores than that, half of them, up to eight (ADR 0052).
// Each big photo takes tens of MB while it is decoded, so with little memory, or when it cannot be
// told, it stays at half the cores (a small Raspberry Pi keeps two).
func defaultPreviewWorkers(cpus int, memory int64) int {
	if memory >= 7<<30 { // a machine sold with 8 GB says a little less
		return min(cpus, max(4, min(8, cpus/2)))
	}
	if memory >= 4<<30 {
		return min(cpus, 4)
	}
	return min(cpus, max(2, min(4, cpus/2)))
}

// memoryOf reads the machine's memory from the text of /proc/meminfo; 0 if it does not say.
func memoryOf(meminfo string) int64 {
	for line := range strings.Lines(meminfo) {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == "MemTotal:" {
			if kb, err := strconv.ParseInt(f[1], 10, 64); err == nil && kb > 0 {
				return kb << 10
			}
		}
	}
	return 0
}

// machineMemory is what this machine has, or 0 where /proc/meminfo is not there.
func machineMemory() int64 {
	text, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	return memoryOf(string(text))
}

// OfficialUpdates is the newest release's manifest on GitHub (update.Official; config does not import
// update).
const OfficialUpdates = "https://github.com/keptbox/keptbox/releases/latest/download/keptbox.json"

// updateAddress turns "off" (or an empty value) into no address.
func updateAddress(s string) string {
	if s = strings.TrimSpace(s); s == "" || strings.EqualFold(s, "off") {
		return ""
	}
	return s
}
