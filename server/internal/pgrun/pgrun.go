// Package pgrun runs a PostgreSQL of KeptBox's own (ADR 0048): made in the data folder, started with the
// server and stopped with it, reached only through a socket in a folder no other user can open. Whoever
// sets KeptBox up chooses PostgreSQL and types nothing: no address, no user, no password.
//
// It uses PostgreSQL's programs where they are: the Docker image has them; on another machine they come
// with the system's postgresql package. KeptBox does not fetch them itself (ADR 0048: a database server
// is the system's to install and update, and a wrong one is not something to find out about later).
package pgrun

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
)

// Programs is where PostgreSQL's programs are, and which major version they are.
type Programs struct {
	Dir   string
	Major int
}

var (
	// ErrNotFound: no PostgreSQL programs on this machine.
	ErrNotFound = errors.New("PostgreSQL is not installed on this machine")
	// ErrRoot: PostgreSQL does not run as root, and KeptBox does not change user for it.
	ErrRoot = errors.New("KeptBox runs as root, and PostgreSQL does not: run KeptBox as a user of its own")
)

// Where PostgreSQL's programs are on the usual systems: Debian and Ubuntu keep one folder per major
// version, Red Hat's and Fedora's PGDG packages too, Alpine keeps them under libexec, macOS under Homebrew.
var searched = []string{
	"/usr/lib/postgresql/*/bin",
	"/usr/pgsql-*/bin",
	"/usr/libexec/postgresql*",
	"/usr/local/pgsql/bin",
	"/opt/homebrew/opt/postgresql@*/bin",
	"/usr/local/opt/postgresql@*/bin",
}

// Find looks for PostgreSQL's programs: in KEPT_POSTGRES_BIN when it is set, else on PATH and in the
// usual places. want is the major version a database was made with; 0 takes the newest there is.
func Find(want int) (Programs, error) {
	if os.Geteuid() == 0 {
		return Programs{}, ErrRoot
	}
	return find(want, os.Getenv("KEPT_POSTGRES_BIN"), searched)
}

func find(want int, given string, globs []string) (Programs, error) {
	var dirs []string
	if given != "" {
		dirs = []string{given}
	} else {
		if p, err := exec.LookPath("postgres"); err == nil {
			if real, err := filepath.EvalSymlinks(p); err == nil {
				dirs = append(dirs, filepath.Dir(real))
			}
			dirs = append(dirs, filepath.Dir(p))
		}
		for _, g := range globs {
			m, _ := filepath.Glob(g)
			dirs = append(dirs, m...)
		}
	}
	var found []Programs
	seen := map[string]bool{}
	for _, d := range dirs {
		if seen[d] {
			continue
		}
		seen[d] = true
		if !runnable(filepath.Join(d, "postgres")) || !runnable(filepath.Join(d, "initdb")) || !runnable(filepath.Join(d, "pg_ctl")) {
			continue
		}
		major, err := versionOf(filepath.Join(d, "postgres"))
		if err != nil {
			continue
		}
		found = append(found, Programs{Dir: d, Major: major})
	}
	if len(found) == 0 {
		return Programs{}, ErrNotFound
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].Major > found[j].Major })
	if want == 0 {
		return found[0], nil
	}
	for _, p := range found {
		if p.Major == want {
			return p, nil
		}
	}
	return Programs{}, fmt.Errorf("KeptBox's database was made with PostgreSQL %d, and this machine has PostgreSQL %d: install PostgreSQL %d beside it, or start the server with KEPT_POSTGRES_BIN set to where its programs are (%w)", want, found[0].Major, want, ErrNotFound)
}

func runnable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0
}

var versionRe = regexp.MustCompile(`\(PostgreSQL\) (\d+)`)

// versionOf asks a postgres program its version: "postgres (PostgreSQL) 17.6" is 17.
func versionOf(program string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, program, "--version").Output()
	if err != nil {
		return 0, err
	}
	m := versionRe.FindSubmatch(out)
	if m == nil {
		return 0, fmt.Errorf("%s did not say its version", program)
	}
	return strconv.Atoi(string(m[1]))
}

// Cluster is where the database lives, in the data folder's .kept.
func Cluster(stateDir string) string { return filepath.Join(stateDir, "postgres") }

// maxSocket is how long a socket's path may be (108 bytes on Linux, 104 on macOS, with room to spare).
const maxSocket = 100

// SocketDir is the folder of the socket the server is reached through: in the data folder when its path is
// short enough for a socket, else a folder of its own in the system's temporary folder, named after the
// data folder so that two servers on one machine do not meet.
func SocketDir(stateDir string) string {
	in := filepath.Join(stateDir, "pg")
	if len(filepath.Join(in, ".s.PGSQL.5432")) <= maxSocket {
		return in
	}
	sum := sha256.Sum256([]byte(stateDir))
	return filepath.Join(os.TempDir(), "keptbox-pg-"+hex.EncodeToString(sum[:6]))
}

// makeSocketDir makes the folder of the socket, for this user alone. In the temporary folder anybody on the machine can be there first, with a folder
// or a link of that name, and answer in the database's place.
func makeSocketDir(sock string) error {
	if err := os.MkdirAll(sock, 0o700); err != nil {
		return err
	}
	if fi, err := os.Lstat(sock); err != nil || !fi.IsDir() || !ownedByMe(fi) {
		return fmt.Errorf("the folder for the database's socket (%s) is not this user's", sock)
	}
	return os.Chmod(sock, 0o700)
}

// Database and User are the database and the role KeptBox makes and uses.
const (
	Database = "kept"
	User     = "kept"
)

// Address is the address KeptBox opens the database at: through the socket, with no password, which
// only the server's own user can reach.
func Address(stateDir string) string {
	return "postgres://" + User + "@/" + Database + "?host=" + url.QueryEscape(SocketDir(stateDir)) + "&sslmode=disable"
}

// Server is a running PostgreSQL of KeptBox's.
type Server struct {
	cmd     *exec.Cmd
	exited  chan struct{}
	cluster string
	log     *slog.Logger
}

// startWithin is how long PostgreSQL may take to start: after a crash it first replays its journal.
const startWithin = 5 * time.Minute

// Start makes the database if there is none yet, and starts it. A PostgreSQL still running on it from a
// server that ended without stopping it (a crash, a kill) is stopped first, so that this one is KeptBox's.
func Start(ctx context.Context, stateDir string, log *slog.Logger) (*Server, error) {
	cluster := Cluster(stateDir)
	want := 0
	if raw, err := os.ReadFile(filepath.Join(cluster, "PG_VERSION")); err == nil {
		if want, err = strconv.Atoi(strings.TrimSpace(string(raw))); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Join(cluster, "PG_VERSION"), err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	progs, err := Find(want)
	if err != nil {
		return nil, err
	}
	if want == 0 {
		if err := initCluster(ctx, progs, cluster, log); err != nil {
			return nil, err
		}
	}
	sock := SocketDir(stateDir)
	if err := makeSocketDir(sock); err != nil {
		return nil, err
	}
	stopLeftOver(ctx, progs, cluster, log)
	logFile, err := openLog(filepath.Join(stateDir, "postgres.log"))
	if err != nil {
		return nil, err
	}
	defer logFile.Close() // the child has its own copy
	cmd := exec.Command(filepath.Join(progs.Dir, "postgres"), "-D", cluster, "-k", sock,
		"-c", "listen_addresses=", "-c", "unix_socket_permissions=0700", "-c", "max_connections=60")
	cmd.Stdout, cmd.Stderr = logFile, logFile
	// A group of its own: Ctrl+C in a terminal reaches KeptBox, which stops it after its last write,
	// not PostgreSQL before it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	s := &Server{cmd: cmd, exited: make(chan struct{}), cluster: cluster, log: log}
	go func() {
		cmd.Wait()
		close(s.exited)
	}()
	log.Info("database: starting KeptBox's PostgreSQL", "version", progs.Major, "at", cluster)
	if err := s.ready(ctx, stateDir); err != nil {
		s.Stop()
		return nil, fmt.Errorf("KeptBox's PostgreSQL did not start: %w; see %s", err, filepath.Join(stateDir, "postgres.log"))
	}
	return s, nil
}

// initCluster makes the database folder, whole or not at all: initdb writes into a folder beside it,
// which takes its place only when initdb ended well.
func initCluster(ctx context.Context, progs Programs, cluster string, log *slog.Logger) error {
	part := cluster + ".part"
	if err := os.RemoveAll(part); err != nil { // left by a start that was cut off; nothing in it is used
		return err
	}
	log.Info("database: making KeptBox's PostgreSQL", "version", progs.Major, "at", cluster)
	cmd := exec.CommandContext(ctx, filepath.Join(progs.Dir, "initdb"), "-D", part, "-U", User,
		"-E", "UTF8", "--no-locale", "--auth-local=trust", "--auth-host=reject")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		os.RemoveAll(part)
		return fmt.Errorf("making the database (initdb): %w: %s", err, lastLines(out.String(), 5))
	}
	return os.Rename(part, cluster)
}

// stopLeftOver stops a PostgreSQL still running on the cluster. Only a server of KeptBox's on this data
// folder runs one there, and the data folder's lock says there is no other KeptBox now.
func stopLeftOver(ctx context.Context, progs Programs, cluster string, log *slog.Logger) {
	if _, err := os.Stat(filepath.Join(cluster, "postmaster.pid")); err != nil {
		return
	}
	ctl := filepath.Join(progs.Dir, "pg_ctl")
	if exec.CommandContext(ctx, ctl, "status", "-D", cluster).Run() != nil {
		return // a stale file: PostgreSQL sees that itself
	}
	log.Warn("database: KeptBox's PostgreSQL was still running from before; stopping it to start it again")
	if out, err := exec.CommandContext(ctx, ctl, "stop", "-D", cluster, "-m", "fast", "-w", "-t", "60").CombinedOutput(); err != nil {
		log.Warn("database: stopping the PostgreSQL left running", "err", err, "out", lastLines(string(out), 3))
	}
}

// Rest makes sure that no PostgreSQL runs on the cluster in stateDir, so that its files can be copied. Call it with the data folder locked.
func Rest(ctx context.Context, stateDir string, log *slog.Logger) error {
	cluster := Cluster(stateDir)
	if _, err := os.Stat(filepath.Join(cluster, "postmaster.pid")); err != nil {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(cluster, "PG_VERSION"))
	if err != nil {
		return err
	}
	want, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Join(cluster, "PG_VERSION"), err)
	}
	progs, err := Find(want)
	if err != nil {
		return err
	}
	stopLeftOver(ctx, progs, cluster, log)
	if exec.CommandContext(ctx, filepath.Join(progs.Dir, "pg_ctl"), "status", "-D", cluster).Run() == nil {
		return errors.New("KeptBox's PostgreSQL still runs, and could not be stopped")
	}
	return ctx.Err()
}

// ready waits until the database answers, and makes KeptBox's database in it the first time.
func (s *Server) ready(ctx context.Context, stateDir string) error {
	deadline := time.Now().Add(startWithin)
	admin := "postgres://" + User + "@/postgres?host=" + url.QueryEscape(SocketDir(stateDir)) + "&sslmode=disable"
	for {
		c, err := connect(ctx, admin)
		if err == nil {
			defer c.Close(context.Background())
			// The one that answers must be this one, not one left running on the same socket.
			if pid, err := s.runningPid(); err != nil || pid != s.cmd.Process.Pid {
				return fmt.Errorf("another PostgreSQL answers on its socket (%d, not %d): %v", pid, s.cmd.Process.Pid, err)
			}
			var n int
			if err := c.QueryRow(ctx, `SELECT count(*) FROM pg_database WHERE datname = $1`, Database).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				if _, err := c.Exec(ctx, `CREATE DATABASE `+Database); err != nil {
					return err
				}
			}
			return nil
		}
		select {
		case <-s.exited:
			return errors.New("it ended")
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("no answer after %s: %w", startWithin, err)
		}
	}
}

// runningPid is the process postmaster.pid names: the PostgreSQL that runs on the cluster.
func (s *Server) runningPid() (int, error) {
	raw, err := os.ReadFile(filepath.Join(s.cluster, "postmaster.pid"))
	if err != nil {
		return 0, err
	}
	first, _, _ := strings.Cut(string(raw), "\n")
	return strconv.Atoi(strings.TrimSpace(first))
}

func connect(ctx context.Context, address string) (*pgx.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return pgx.Connect(ctx, address)
}

// Stop asks PostgreSQL to stop after what it is doing ("fast": open sessions end, the rest is written),
// and, if it has not after a minute, to stop at once; its journal makes that safe too.
func (s *Server) Stop() {
	if s == nil {
		return
	}
	select {
	case <-s.exited:
		return
	default:
	}
	s.cmd.Process.Signal(syscall.SIGINT)
	select {
	case <-s.exited:
		s.log.Info("database: KeptBox's PostgreSQL stopped")
	case <-time.After(time.Minute):
		s.log.Warn("database: KeptBox's PostgreSQL did not stop in a minute; stopping it at once")
		s.cmd.Process.Signal(syscall.SIGQUIT)
		<-s.exited
	}
}

// openLog opens PostgreSQL's log for appending, started afresh when it has grown past a few megabytes.
func openLog(path string) (*os.File, error) {
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if fi, err := os.Stat(path); err == nil && fi.Size() > 4<<20 {
		flags |= os.O_TRUNC
	}
	return os.OpenFile(path, flags, 0o600)
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " / ")
}

func ownedByMe(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid()
}

// Answers says whether KeptBox's PostgreSQL for this data folder runs now.
func Answers(ctx context.Context, stateDir string) bool {
	c, err := connect(ctx, Address(stateDir))
	if err != nil {
		return false
	}
	c.Close(context.Background())
	return true
}

// StartFresh starts KeptBox's PostgreSQL with nothing in it, for a setup or a move into it: a database
// folder there from before (an earlier move away from it, a setup that was not finished) is put into
// asideDir as it is, never filled over and never removed.
func StartFresh(ctx context.Context, stateDir, asideDir string, log *slog.Logger) (*Server, error) {
	cluster := Cluster(stateDir)
	if _, err := os.Stat(cluster); err == nil {
		if err := os.MkdirAll(asideDir, 0o750); err != nil {
			return nil, err
		}
		aside := filepath.Join(asideDir, "postgres-before-"+time.Now().Format("20060102-150405"))
		if err := os.Rename(cluster, aside); err != nil {
			return nil, fmt.Errorf("put the PostgreSQL folder from before aside: %w", err)
		}
		log.Info("database: the PostgreSQL folder from before is among the backups", "at", aside)
	}
	return Start(ctx, stateDir, log)
}
