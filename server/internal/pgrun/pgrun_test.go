package pgrun

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" for database/sql
)

// fakePostgres makes a folder with programs that answer --version as PostgreSQL major would.
func fakePostgres(t *testing.T, major string, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	if len(names) == 0 {
		names = []string{"postgres", "initdb", "pg_ctl"}
	}
	for _, n := range names {
		script := "#!/bin/sh\necho 'postgres (PostgreSQL) " + major + ".4'\n"
		if err := os.WriteFile(filepath.Join(dir, n), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestFindTakesTheNewestOrTheOneTheDatabaseWasMadeWith(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // none on PATH
	v16, v17 := fakePostgres(t, "16"), fakePostgres(t, "17")
	globs := []string{v16, v17}
	if p, err := find(0, "", globs); err != nil || p.Dir != v17 || p.Major != 17 {
		t.Fatalf("the newest: %+v %v", p, err)
	}
	if p, err := find(16, "", globs); err != nil || p.Dir != v16 {
		t.Fatalf("the one the database was made with: %+v %v", p, err)
	}
	_, err := find(15, "", globs)
	if !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "made with PostgreSQL 15") || !strings.Contains(err.Error(), "has PostgreSQL 17") {
		t.Fatalf("another major version must not be taken: %v", err)
	}
	if p, err := find(0, v16, globs); err != nil || p.Dir != v16 {
		t.Fatalf("KEPT_POSTGRES_BIN wins: %+v %v", p, err)
	}
}

func TestFindWantsAllThreeProgramsThatRun(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	half := fakePostgres(t, "17", "postgres", "initdb") // no pg_ctl
	notRun := fakePostgres(t, "17")
	os.Chmod(filepath.Join(notRun, "initdb"), 0o644)
	if _, err := find(0, "", []string{half, notRun, filepath.Join(t.TempDir(), "nothing")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an incomplete install was taken: %v", err)
	}
	silent := t.TempDir()
	for _, n := range []string{"postgres", "initdb", "pg_ctl"} {
		os.WriteFile(filepath.Join(silent, n), []byte("#!/bin/sh\necho hello\n"), 0o755)
	}
	if _, err := find(0, "", []string{silent}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a program that does not say it is PostgreSQL was taken: %v", err)
	}
}

func TestTheAddressReachesTheSocketWithNoPassword(t *testing.T) {
	state := t.TempDir()
	cfg, err := pgconn.ParseConfig(Address(state))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != SocketDir(state) || cfg.User != User || cfg.Database != Database || cfg.Password != "" {
		t.Fatalf("%+v", cfg)
	}
	// The data folder's own when short enough for a socket; else one of its own, the same every time.
	if SocketDir("/data/.kept") != "/data/.kept/pg" {
		t.Fatal(SocketDir("/data/.kept"))
	}
	long := "/" + strings.Repeat("very-long-folder-name/", 5) + ".kept"
	a, b := SocketDir(long), SocketDir(long+"2")
	if a == b || !strings.HasPrefix(a, os.TempDir()) || a != SocketDir(long) || len(filepath.Join(a, ".s.PGSQL.5432")) > maxSocket {
		t.Fatalf("%s %s", a, b)
	}
}

func TestRunningKnocksOnlyWhereOneAnswers(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	sockets := t.TempDir()
	s, err := net.Listen("unix", filepath.Join(sockets, ".s.PGSQL."+port))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	plain := t.TempDir()
	os.WriteFile(filepath.Join(plain, ".s.PGSQL."+port), nil, 0o600) // a file, not a socket
	got := running(context.Background(), []string{"127.0.0.1", "nobody.invalid"}, []string{sockets, plain}, port)
	if strings.Join(got, ",") != "127.0.0.1,"+sockets {
		t.Fatalf("%v", got)
	}
}

// TestARealOne runs where PostgreSQL's programs are (tools/check.sh runs it in PostgreSQL's container):
// made, started, used, stopped, started again with what was written, and a left-over one taken over.
func TestARealOne(t *testing.T) {
	if _, err := Find(0); err != nil {
		t.Skip("no PostgreSQL here:", err)
	}
	state := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()
	s, err := Start(ctx, state, log)
	if err != nil {
		t.Fatal(err)
	}
	use := func(q string) int {
		t.Helper()
		d, err := sql.Open("pgx", Address(state))
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		if _, err := d.Exec(`CREATE TABLE IF NOT EXISTS t (n int)`); err != nil {
			t.Fatal(err)
		}
		if q != "" {
			if _, err := d.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		var n int
		if err := d.QueryRow(`SELECT count(*) FROM t`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if use(`INSERT INTO t VALUES (1)`) != 1 {
		t.Fatal("not written")
	}
	if fi, err := os.Stat(SocketDir(state)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("the socket's folder is open to others: %v %v", fi.Mode(), err)
	}
	if _, err := os.Stat(Cluster(state) + ".part"); !os.IsNotExist(err) {
		t.Fatal("initdb's folder was left")
	}
	// Nobody gets in over the network: it does not listen there, and would refuse if it did.
	if _, err := connect(ctx, "postgres://kept@127.0.0.1:5432/kept?sslmode=disable"); err == nil {
		t.Fatal("it listens on the network")
	}
	c, err := connect(ctx, Address(state))
	if err != nil {
		t.Fatal(err)
	}
	var listen, hba string
	c.QueryRow(ctx, `SHOW listen_addresses`).Scan(&listen)
	c.QueryRow(ctx, `SELECT string_agg(type || ' ' || auth_method, ',') FROM pg_hba_file_rules`).Scan(&hba)
	c.Close(ctx)
	if listen != "" || strings.Contains(hba, "host trust") || !strings.Contains(hba, "host reject") {
		t.Fatalf("listens on %q, lets in %q", listen, hba)
	}
	s.Stop()
	if _, err := os.Stat(filepath.Join(Cluster(state), "postmaster.pid")); !os.IsNotExist(err) {
		t.Fatal("not stopped")
	}

	s, err = Start(ctx, state, log)
	if err != nil {
		t.Fatal(err)
	}
	if use("") != 1 {
		t.Fatal("what was written is gone")
	}
	// KeptBox ends without stopping it (a crash): the next start takes over.
	s.cmd.Process.Release()
	s2, err := Start(ctx, state, log)
	if err != nil {
		t.Fatalf("a PostgreSQL left running is not taken over: %v", err)
	}
	defer s2.Stop()
	if use(`INSERT INTO t VALUES (2)`) != 2 {
		t.Fatal("not the same database")
	}
}
