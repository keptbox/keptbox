package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/dbcopy"
	"github.com/keptbox/keptbox/server/internal/migrate"
	"github.com/keptbox/keptbox/server/internal/update"
	"github.com/keptbox/keptbox/server/internal/version"
)

// located is the configuration of a command that works on the data, wherever it was moved to.
func located(dir string) (config.Config, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return config.Config{}, err
	}
	real, err := config.Follow(abs)
	if err != nil {
		return config.Config{}, err
	}
	// The database, as the server is told it (ADR 0040): the commands read the same setting.
	// and the one chosen in the web app when it names none (K1730).
	given := strings.TrimSpace(os.Getenv("KEPT_DATABASE"))
	cfg, err := config.Config{DataDir: real, Signpost: abs, Database: given, DatabaseGiven: given != ""}.WithFast(strings.TrimSpace(os.Getenv("KEPT_FAST_DIR")))
	if err != nil {
		return config.Config{}, err
	}
	return cfg.WithSavedDatabase()
}

func lockPath(cfg config.Config) string { return filepath.Join(cfg.StateDir(), "server.lock") }

// inContainer is a variable so tests can run where it is true. Docker leaves /.dockerenv, Podman
// /run/.containerenv.
var inContainer = func() bool {
	for _, f := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(f); err == nil {
			return true
		}
	}
	return false
}

// canReplaceItself says whether Update now could work here: the new program is written beside the old one.
func canReplaceItself() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return false
	}
	return canWriteIn(filepath.Dir(exe))
}

// canWriteIn tries it: permissions alone do not show a read-only mount or the unit's sandbox.
func canWriteIn(dir string) bool {
	f, err := os.CreateTemp(dir, ".kept-update-*")
	if err != nil {
		return false
	}
	f.Close()
	return os.Remove(f.Name()) == nil
}

// webInstaller is what "Update now" on the admin page runs (ADR 0049): kept update's steps for the
// running binary, from the manifest at from. The server starts again after it.
func webInstaller(from string) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		if exe, err = filepath.EvalSymlinks(exe); err != nil {
			return "", err
		}
		keys, err := update.ParseKeys(update.PublicKeys)
		if err != nil {
			return "", err
		}
		migs, err := migrate.Load(migrate.Embedded())
		if err != nil {
			return "", err
		}
		in := update.Installer{Exe: exe, Current: version.Version, Schema: len(migs), Keys: keys, Client: http.DefaultClient, Platform: update.Platform()}
		m, err := update.Fetch(ctx, in.Client, from)
		if err != nil {
			return "", err
		}
		if _, err := in.Check(m); err != nil {
			return "", err
		}
		if err := in.Install(ctx, m); err != nil {
			return "", err
		}
		return m.Version, nil
	}
}

func updateCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) > 0 {
		switch args[0] {
		case "keygen":
			return updateKeygen(args[1:], stdout)
		case "sign":
			return updateSign(args[1:], stdout, stderr)
		}
	}
	fs := flag.NewFlagSet("kept update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	from := fs.String("from", envOr("KEPT_UPDATE_URL", update.Official), "https address of the update manifest, or a local file (env KEPT_UPDATE_URL)")
	check := fs.Bool("check", false, "only say what is available")
	back := fs.Bool("rollback", false, "go back to the build before the last update")
	dataDir := fs.String("data-dir", envOr("KEPT_DATA_DIR", "./data"), "data directory, for --rollback (env KEPT_DATA_DIR)")
	restoreDB := fs.Bool("restore-database", false, "with --rollback: also put the database back as it was before the upgrade")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if inContainer() {
		return errors.New("inside a container the image is what gets updated: pull the new image and recreate the container")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *back {
		return rollback(ctx, exe, *dataDir, *restoreDB, stdout)
	}
	if *from == "" || strings.EqualFold(*from, "off") {
		return errors.New("no update address: use --from or KEPT_UPDATE_URL")
	}
	keys, err := update.ParseKeys(update.PublicKeys)
	if err != nil {
		return err
	}
	migs, err := migrate.Load(migrate.Embedded())
	if err != nil {
		return err
	}
	in := update.Installer{Exe: exe, Current: version.Version, Schema: len(migs), Keys: keys, Client: http.DefaultClient, Platform: update.Platform()}
	m, err := update.Fetch(ctx, in.Client, *from)
	if err != nil {
		return err
	}
	if _, err := in.Check(m); err != nil {
		if errors.Is(err, update.ErrUpToDate) {
			fmt.Fprintf(stdout, "%s is the newest version.\n", version.Version)
			return nil
		}
		return err
	}
	if *check {
		fmt.Fprintf(stdout, "Version %s is available (this is %s).\n", m.Version, version.Version)
		return nil
	}
	if err := in.Install(ctx, m); err != nil {
		return err
	}
	fmt.Fprintf(stdout, `Version %s is in place. The running server is still the old one: restart it now.
The first start may upgrade the database, after saving a copy of it.
If something is wrong: stop the server and run "kept update --rollback".
`, m.Version)
	return nil
}

// rollback goes back to the previous build. A newer build may have upgraded the database,
// and an older one refuses that. Putting the database back undoes what happened since,
// so it is only done when asked for, and the database of now is kept next to it.
func rollback(ctx context.Context, exe, dataDir string, restoreDB bool, stdout io.Writer) error {
	r, err := update.Previous(exe)
	if err != nil {
		return err
	}
	cfg, err := located(dataDir)
	if err != nil {
		return err
	}
	if cfg.FastDir != "" && !update.PreviousKnows(ctx, exe, "fast-dir") {
		return fmt.Errorf(`the database is in %s, and %s would not look for it there. Nothing was changed.
Bring it back first: start this version once with KEPT_FAST_DIR=off, stop it, and run this again`, cfg.FastDir, r.Version)
	}
	if err := haveDatabase(cfg); err == nil {
		release, err := lockAll(cfg)
		if errors.Is(err, db.ErrLocked) {
			return errors.New("the server is running: stop it first, nothing was changed")
		}
		if err != nil {
			return err
		}
		defer release()
		schema, err := schemaOf(ctx, cfg)
		if err != nil {
			return err
		}
		if schema > r.Schema {
			backup, err := backupFor(cfg, r)
			if err != nil {
				return err
			}
			if !restoreDB {
				return fmt.Errorf(`the database was upgraded, and %s cannot open it. Nothing was changed.
Run this again with --restore-database to put back the database from before the upgrade:
accounts, shares and settings changed since then go back too. Files added since stay on disk
and come back with the next scan. The database of now is kept next to it`, r.Version)
			}
			// Before the database, which only the older build can open afterwards.
			if err := update.CanRestore(ctx, exe, r); err != nil {
				return fmt.Errorf("%w; nothing was changed", err)
			}
			in, unread := whoGetsInNow(ctx, cfg)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := restoreDatabase(ctx, cfg, backup, r.Schema, in); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "The database is back as it was before the upgrade (%s).\n", filepath.Base(backup))
			if unread != nil {
				fmt.Fprintf(stdout, `The database of now could not be read (%v), so everybody has to sign in again. Links, shares and
passwords are as they were before the upgrade: look through them.
`, unread)
			} else {
				fmt.Fprintln(stdout, `Sign-ins, app passwords, links and shares that were ended since then stay ended, and passwords are those of now.
Photos put into the locked folder since then are back where they were before: put them in again.`)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := update.Restore(ctx, exe, r); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Back on %s. Start the server again.\n", r.Version)
	return nil
}

func schemaOf(ctx context.Context, cfg config.Config) (int, error) {
	up, err := managedUp(ctx, cfg, true)
	if err != nil {
		return 0, err
	}
	defer up()
	database, err := openDatabase(ctx, cfg)
	if err != nil {
		return 0, err
	}
	defer database.Close()
	return migrate.CurrentVersion(ctx, database)
}

// backupFor finds the copy made when this schema was upgraded after the update. An
// older copy of the same schema would silently lose much more, so it does not count.
func backupFor(cfg config.Config, r update.Record) (string, error) {
	ext := ".sqlite"
	if db.IsPostgres(cfg.Database) {
		ext = ".keptdump.gz"
	}
	matches, err := filepath.Glob(filepath.Join(cfg.BackupDir(), fmt.Sprintf("db-v%04d-*%s", r.Schema, ext)))
	if err != nil {
		return "", err
	}
	sort.Sort(sort.Reverse(sort.StringSlice(matches)))
	for _, path := range matches {
		fi, err := os.Stat(path)
		if err == nil && fi.ModTime().UnixMilli() >= r.ReplacedAt {
			return path, nil
		}
	}
	return "", fmt.Errorf("no copy of the database from this upgrade in %s: nothing was changed", cfg.BackupDir())
}

func restoreDatabase(ctx context.Context, cfg config.Config, backup string, schema int, in *whoGetsIn) error {
	if db.IsPostgres(cfg.Database) {
		return restorePostgres(ctx, cfg, backup, schema, in)
	}
	path := cfg.DBPath()
	tmp := path + ".restoring"
	err := copyPlain(backup, tmp)
	if err == nil {
		err = readyAs(ctx, tmp, schema, in)
	}
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("%s: %w; nothing was changed", backup, err)
	}
	stamp := time.Now().UTC().Format("20060102T150405")
	// The database of now gets a second name and stays where it is until the other one takes its place: were it moved away first, a power
	// cut in between would leave none, and the server would begin a new one.
	aside := path + ".before-rollback-" + stamp
	from, to := sqliteFiles(path), sqliteFiles(aside)
	linked := os.Link(path, aside) == nil
	if linked {
		from, to = from[1:], to[1:]
	} // else a file system without second names
	back, err := moveAll(from, to)
	if err == nil {
		if err = os.Rename(tmp, path); err != nil {
			back()
		}
	}
	if err != nil {
		if linked {
			os.Remove(aside)
		}
		os.Remove(tmp)
		return fmt.Errorf("put the database back: %w; nothing was changed", err)
	}
	return nil
}

// readyAs looks into a copy of the database before it takes the place of one that works: that it is whole, and of the schema that the
// older build opens.
func readyAs(ctx context.Context, path string, schema int, in *whoGetsIn) error {
	d, err := db.Open(ctx, path)
	if err != nil {
		return err
	}
	defer func() {
		d.Close()
		os.Remove(path + "-wal") // empty once it is closed; beside another name it would be taken for that one's
		os.Remove(path + "-shm")
	}()
	if err := db.Check(ctx, d); err != nil && !errors.Is(err, db.ErrSearchIndexDamaged) {
		return err
	}
	v, err := migrate.CurrentVersion(ctx, d)
	if err == nil && v != schema {
		err = fmt.Errorf("it is of schema %d, not %d", v, schema)
	}
	if err == nil {
		err = in.keepEnded(ctx, d)
	}
	return err
}

func copyPlain(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	if err := dst.Sync(); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}

// updateKeygen makes a signing key. It never replaces one: a lost key means nobody
// can be updated any more, so that must not happen by a repeated command.
func updateKeygen(args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: kept update keygen <file for the private key>")
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(args[0], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(base64.StdEncoding.EncodeToString(private.Seed()) + "\n"); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Private key: %s. Keep it off the server, and keep a copy.\nPublic key, for make build UPDATE_KEYS=...:\n%s\n",
		args[0], base64.StdEncoding.EncodeToString(public))
	return nil
}

func updateSign(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("kept update sign", flag.ContinueOnError)
	fs.SetOutput(stderr)
	keyFile := fs.String("key", "", "the private key")
	binary := fs.String("binary", "", "the build to sign")
	ver := fs.String("version", "", "its version, such as 1.2.0")
	address := fs.String("url", "", "where it can be downloaded, or a file name next to the manifest")
	notes := fs.String("notes", "", "https address of the release notes")
	important := fs.Bool("important", false, "the release fixes a security flaw: administrators are told so")
	platform := fs.String("platform", update.Platform(), "the build's platform")
	manifest := fs.String("manifest", "", "the manifest to write, or add this platform to")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *keyFile == "" || *binary == "" || *ver == "" || *address == "" || *manifest == "" {
		return errors.New("--key, --binary, --version, --url and --manifest are required")
	}
	raw, err := os.ReadFile(*keyFile)
	if err != nil {
		return err
	}
	seed, err := base64.StdEncoding.DecodeString(string(trimNewline(raw)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("that is not a private key from kept update keygen")
	}
	src, err := os.Open(*binary)
	if err != nil {
		return err
	}
	defer src.Close()
	sum := sha256.New()
	size, err := io.Copy(sum, src)
	if err != nil {
		return err
	}
	m := update.Manifest{Version: *ver, URL: *notes, Files: map[string]update.File{}}
	if old, err := os.ReadFile(*manifest); err == nil {
		if err := json.Unmarshal(old, &m); err != nil {
			return err
		}
		if m.Version != *ver {
			return fmt.Errorf("%s is for version %s", *manifest, m.Version)
		}
	}
	f := update.File{URL: *address, SHA256: hex.EncodeToString(sum.Sum(nil)), Size: size}
	key := ed25519.NewKeyFromSeed(seed)
	f.Signature = update.Sign(key, *ver, *platform, f)
	if m.Files == nil {
		m.Files = map[string]update.File{}
	}
	m.Files[*platform] = f
	// The release's own signature, over what the notice shows, made again with each file added.
	if *notes != "" {
		m.URL = *notes
	}
	m.Important = m.Important || *important
	m.Signature = update.SignRelease(key, m)
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(*manifest, append(out, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Signed %s for %s into %s.\n", *ver, *platform, *manifest)
	return nil
}

func trimNewline(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}

// restorePostgres puts a PostgreSQL database back as its copy from before an upgrade (ADR 0040): the
// database of now is copied beside it first; then KeptBox's tables are dropped, made again at the old
// schema, and the copy read into them, all or nothing.
func restorePostgres(ctx context.Context, cfg config.Config, backup string, schema int, in *whoGetsIn) error {
	f, err := os.Open(backup)
	if err != nil {
		return err
	}
	defer f.Close()
	if v, _, err := dbcopy.Info(f); err != nil {
		return fmt.Errorf("%s: %w; nothing was changed", backup, err)
	} else if v != schema {
		return fmt.Errorf("%s is of schema %d, not %d; nothing was changed", backup, v, schema)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	// To its end, before anything goes: its first line can be right and the rest of it missing.
	if err := dbcopy.Check(schema, f); err != nil {
		return fmt.Errorf("%s: %w; nothing was changed", backup, err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	up, err := managedUp(ctx, cfg, true)
	if err != nil {
		return err
	}
	defer up()
	database, err := openDatabase(ctx, cfg)
	if err != nil {
		return err
	}
	defer database.Close()
	now := filepath.Join(cfg.BackupDir(), "db-before-rollback-"+time.Now().UTC().Format("20060102T150405")+".keptdump.gz")
	if err := dbcopy.Save(ctx, database, now); err != nil {
		return fmt.Errorf("the database of now could not be kept, so nothing was changed: %w", err)
	}
	current, err := migrate.CurrentVersion(ctx, database)
	if err != nil {
		return fmt.Errorf("%w; nothing was changed", err)
	}
	put := func(ctx context.Context, from io.Reader, schema int) error {
		if err := dbcopy.Wipe(ctx, database); err != nil {
			return err
		}
		if _, err := migrate.RunTo(ctx, database, migrate.Embedded(), cfg.BackupDir(), schema); err != nil {
			return err
		}
		_, err := dbcopy.Load(ctx, database, schema, from)
		return err
	}
	if err = put(ctx, f, schema); err == nil {
		err = in.keepEnded(ctx, database)
	}
	if err == nil {
		return nil
	}
	// PostgreSQL drops tables one by one here, so what went wrong left the database without them. The one of now goes in again, also when it was Ctrl-C.
	was, back := os.Open(now)
	if back == nil {
		defer was.Close()
		back = put(context.WithoutCancel(ctx), was, current)
	}
	if back != nil {
		return fmt.Errorf("%w; the database of now could not be put back either (%w): it is in %s", err, back, now)
	}
	return fmt.Errorf("%w; the database is as it was", err)
}
