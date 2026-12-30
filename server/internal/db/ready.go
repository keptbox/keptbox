package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strings"
	"sync/atomic"
)

// --- Statements kept ready ----------------------------------------------------------
//
// SQLite reads a statement and works out how to do it before it does it, and for one that changes nodes, with all
// that refers to them, that takes a millisecond: longer than the change. The driver did it anew each time, so
// moving 3,000 files to the trash spent most of its time reading the same six statements 3,000 times. Each
// connection keeps those it used last (ADR 0103). PostgreSQL's driver does the same by itself.

// sqlite is the driver, with its functions and settings.
var sqlite driver.Driver

// most is how many statements a connection keeps: about what the server's busiest requests use together.
const most = 64

// longest is how long a statement may be to be kept: long lists of IDs are hardly ever asked twice.
const longest = 4000

func init() {
	d, err := sql.Open("sqlite", "") // the one its functions and settings were registered with; opens nothing
	if err != nil {
		panic(err)
	}
	sqlite = d.Driver()
}

type ready struct {
	driver.Driver
	*settler
}

func (r ready) Open(name string) (driver.Conn, error) {
	c, err := r.Driver.Open(name)
	if err != nil {
		return nil, err
	}
	return &readyConn{sqliteConn: c.(sqliteConn), kept: map[string]*readyStmt{}}, nil
}

// sqliteConn is what database/sql uses of the driver's connection.
type sqliteConn interface {
	driver.Conn
	driver.ConnPrepareContext
	driver.ConnBeginTx
	driver.ExecerContext
	driver.QueryerContext
	driver.Pinger
	driver.SessionResetter
	driver.Validator
}

// readyConn is one connection with its statements. database/sql uses it from one goroutine at a time.
type readyConn struct {
	sqliteConn
	kept  map[string]*readyStmt
	turn  int64 // goes up with each use
	reads int   // how many were read, for tests
	twice int   // how often one was wanted while it was in use, for tests
}

type readyStmt struct {
	stmt interface {
		driver.Stmt
		driver.StmtExecContext
		driver.StmtQueryContext
	}
	busy bool // its answers are being read
	used int64
}

func worthKeeping(query string) bool {
	if len(query) > longest {
		return false
	}
	query = strings.TrimLeft(query, " \t\r\n")
	word, _, _ := strings.Cut(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		return r
	}, query[:min(len(query), 8)]), " ")
	switch strings.ToUpper(word) {
	case "SELECT", "WITH", "INSERT", "UPDATE", "DELETE":
		return true
	}
	return false
}

// take gives the statement for a query, or nil when it is to be done without: it is in use, or not to be kept, or
// SQLite does not take it, which it then says itself.
func (c *readyConn) take(ctx context.Context, query string) *readyStmt {
	s := c.kept[query]
	if s == nil {
		if !worthKeeping(query) || len(c.kept) >= most && !c.drop() {
			return nil
		}
		p, err := c.sqliteConn.PrepareContext(ctx, query)
		if err != nil {
			return nil
		}
		s = &readyStmt{}
		if s.stmt, _ = p.(interface {
			driver.Stmt
			driver.StmtExecContext
			driver.StmtQueryContext
		}); s.stmt == nil {
			p.Close()
			return nil
		}
		c.kept[query] = s
		c.reads++
	}
	if s.busy {
		c.twice++
		return nil
	}
	c.turn++
	s.used = c.turn
	return s
}

// drop lets go of the one not used for longest. It says no when all are in use.
func (c *readyConn) drop() bool {
	oldest := ""
	for q, s := range c.kept {
		if !s.busy && (oldest == "" || s.used < c.kept[oldest].used) {
			oldest = q
		}
	}
	if oldest == "" {
		return false
	}
	c.kept[oldest].stmt.Close()
	delete(c.kept, oldest)
	return true
}

// heard is told every statement, for tests: how the database would go about it can then be asked of the very text the
// program uses.
var heard atomic.Pointer[func(query string)]

// Hear has f told every statement from now on, until the answer is called. For tests only; f may be called from
// several goroutines at a time.
func Hear(f func(query string)) (stop func()) {
	heard.Store(&f)
	return func() { heard.Store(nil) }
}

func said(query string) {
	if f := heard.Load(); f != nil {
		(*f)(query)
	}
}

func (c *readyConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	said(query)
	s := c.take(ctx, query)
	if s == nil {
		return c.sqliteConn.ExecContext(ctx, query, args)
	}
	return s.stmt.ExecContext(ctx, args)
}

func (c *readyConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	said(query)
	s := c.take(ctx, query)
	if s == nil {
		return c.sqliteConn.QueryContext(ctx, query, args)
	}
	rows, err := s.stmt.QueryContext(ctx, args)
	if err != nil {
		return nil, err
	}
	s.busy = true
	return &readyRows{Rows: rows, s: s}, nil
}

func (c *readyConn) Close() error {
	for q, s := range c.kept {
		s.stmt.Close()
		delete(c.kept, q)
	}
	return c.sqliteConn.Close()
}

// readyRows are a kept statement's answers: until they are closed it is not used for anything else.
type readyRows struct {
	driver.Rows
	s *readyStmt
}

func (r *readyRows) Close() error {
	err := r.Rows.Close()
	r.s.busy = false
	return err
}
