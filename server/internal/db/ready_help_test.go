package db

import (
	"context"
	"database/sql"
	"testing"
)

type kept struct {
	t   *testing.T
	ctx context.Context
	*sql.DB
}

func (k *kept) do(q string, args ...any) {
	k.t.Helper()
	if _, err := k.ExecContext(k.ctx, q, args...); err != nil {
		k.t.Fatal(q, err)
	}
}

func (k *kept) name(id int) (s string) {
	k.t.Helper()
	if err := k.QueryRowContext(k.ctx, `SELECT name FROM t WHERE id = ?`, id).Scan(&s); err != nil {
		k.t.Fatal(err)
	}
	return s
}

func (k *kept) conn(see func(c *readyConn)) {
	k.t.Helper()
	c, err := k.Conn(k.ctx)
	if err != nil {
		k.t.Fatal(err)
	}
	defer c.Close()
	if err := c.Raw(func(d any) error { see(d.(*readyConn)); return nil }); err != nil {
		k.t.Fatal(err)
	}
}

func (k *kept) read() (n int) { k.conn(func(c *readyConn) { n = c.reads }); return n }
func (k *kept) held() (n int) { k.conn(func(c *readyConn) { n = len(c.kept) }); return n }
