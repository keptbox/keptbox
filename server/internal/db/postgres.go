package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
)

// PostgreSQL through pgx (ADR 0040), behind a driver of our own that does the three things the queries,
// written once for both, need: their ? numbered; a Go bool given as 0 or 1, as SQLite keeps them (the
// schema's flags are integers on both); and a true or false that comes back (from a comparison, as in
// `owner_id = ?`) answered as 1 or 0, as SQLite answers it, so that it scans into an integer as well as
// into a bool.

const pgDriverName = "kept-postgres"

func init() { sql.Register(pgDriverName, pgDriver{}) }

type pgDriver struct{}

func (pgDriver) Open(name string) (driver.Conn, error) {
	c, err := stdlib.GetDefaultDriver().Open(name)
	if err != nil {
		return nil, err
	}
	return &pgConn{c.(*stdlib.Conn)}, nil
}

type pgConn struct{ c *stdlib.Conn }

func (p *pgConn) Prepare(q string) (driver.Stmt, error) {
	return p.PrepareContext(context.Background(), q)
}
func (p *pgConn) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	st, err := p.c.PrepareContext(ctx, Numbered(q))
	if err != nil {
		return nil, err
	}
	return &pgStmt{st.(*stdlib.Stmt)}, nil
}
func (p *pgConn) Close() error { return p.c.Close() }
func (p *pgConn) Begin() (driver.Tx, error) {
	return p.c.BeginTx(context.Background(), driver.TxOptions{})
}
func (p *pgConn) BeginTx(ctx context.Context, o driver.TxOptions) (driver.Tx, error) {
	return p.c.BeginTx(ctx, o)
}
func (p *pgConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	return p.c.ExecContext(ctx, Numbered(q), args)
}
func (p *pgConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	return intRows(p.c.QueryContext(ctx, Numbered(q), args))
}
func (p *pgConn) Ping(ctx context.Context) error             { return p.c.Ping(ctx) }
func (p *pgConn) ResetSession(ctx context.Context) error     { return p.c.ResetSession(ctx) }
func (p *pgConn) CheckNamedValue(v *driver.NamedValue) error { return checkBool(v) }

func checkBool(v *driver.NamedValue) error {
	if b, ok := v.Value.(bool); ok {
		v.Value = int64(0)
		if b {
			v.Value = int64(1)
		}
	}
	return nil // the rest as pgx takes it: everything, Scanners and Valuers too
}

type pgStmt struct{ s *stdlib.Stmt }

func (s *pgStmt) Close() error  { return s.s.Close() }
func (s *pgStmt) NumInput() int { return s.s.NumInput() }
func (s *pgStmt) Exec(args []driver.Value) (driver.Result, error) {
	return s.s.Exec(args)
}
func (s *pgStmt) Query(args []driver.Value) (driver.Rows, error) {
	return intRows(s.s.Query(args))
}
func (s *pgStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	return s.s.ExecContext(ctx, args)
}
func (s *pgStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	return intRows(s.s.QueryContext(ctx, args))
}
func (s *pgStmt) CheckNamedValue(v *driver.NamedValue) error { return checkBool(v) }

// boolRows answers each true or false as 1 or 0.
type boolRows struct{ driver.Rows }

func intRows(r driver.Rows, err error) (driver.Rows, error) {
	if err != nil {
		return nil, err
	}
	return boolRows{r}, nil
}

func (r boolRows) Next(dest []driver.Value) error {
	if err := r.Rows.Next(dest); err != nil {
		return err
	}
	for i, v := range dest {
		if b, ok := v.(bool); ok {
			dest[i] = int64(0)
			if b {
				dest[i] = int64(1)
			}
		}
	}
	return nil
}

// IsPostgres says whether a setting names a PostgreSQL database rather than leaving SQLite in place.
func IsPostgres(setting string) bool {
	s := strings.ToLower(strings.TrimSpace(setting))
	return strings.HasPrefix(s, "postgres://") || strings.HasPrefix(s, "postgresql://")
}

// OpenPostgres opens the PostgreSQL database at url (postgres://user:password@host/name).
func OpenPostgres(ctx context.Context, url string) (*sql.DB, error) {
	d, err := sql.Open(pgDriverName, url)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", without(err, url))
	}
	d.SetConnMaxIdleTime(5 * time.Minute)
	d.SetMaxOpenConns(20)
	d.SetMaxIdleConns(10)
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := d.PingContext(pingCtx); err != nil {
		d.Close()
		return nil, fmt.Errorf("open database %s: %w", Redacted(url), without(err, url))
	}
	return d, nil
}

// secretIn finds the passwords an address gives after its question mark (password, sslpassword).
var secretIn = regexp.MustCompile(`(?i)([?&][^=&#]*pass[^=&#]*=)([^&#]*)`)

// Redacted is a PostgreSQL address with its passwords hidden, for logs and errors.
func Redacted(address string) string {
	address = secretIn.ReplaceAllString(address, "${1}***")
	scheme := strings.Index(address, "://")
	if scheme < 0 {
		return address
	}
	rest := address[scheme+3:]
	at := strings.LastIndex(rest, "@")
	if at < 0 {
		return address
	}
	if user, _, has := strings.Cut(rest[:at], ":"); has {
		return address[:scheme+3] + user + ":***" + rest[at:]
	}
	return address
}

// without is err with the address in it, as the driver repeats it when it cannot read it, redacted.
func without(err error, address string) error {
	if text := err.Error(); strings.Contains(text, address) || secretIn.MatchString(text) {
		return errors.New(secretIn.ReplaceAllString(strings.ReplaceAll(text, address, Redacted(address)), "${1}***"))
	}
	return err
}

// DialectOf says which database d speaks to.
func DialectOf(d *sql.DB) Dialect {
	if _, ok := d.Driver().(pgDriver); ok {
		return Postgres
	}
	return SQLite
}
