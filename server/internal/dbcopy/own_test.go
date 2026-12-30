package dbcopy_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/dbcopy"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// Each table the migrations make is known as KeptBox's own, or it would not be in a copy; and nobody else's is.
func TestTheTablesAreKeptBoxsOwn(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := migrate.Run(ctx, d, migrate.Embedded(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`CREATE TABLE other_program (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	rows, err := d.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var want []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(n, "content_fts") && !strings.HasPrefix(n, "sqlite_") && !slices.Contains([]string{"content_index", "schema_migrations", "other_program"}, n) {
			want = append(want, n)
		}
	}
	got, err := dbcopy.Tables(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("a new table has to be named in own\n got %v\nwant %v", got, want)
	}
}
