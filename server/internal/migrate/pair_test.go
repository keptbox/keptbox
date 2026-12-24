package migrate_test

import (
	"os"
	"slices"
	"testing"
)

// Every change to the schema since PostgreSQL's baseline is there for both databases.
func TestEachMigrationIsThereForBothDatabases(t *testing.T) {
	names := func(dir string) (out []string) {
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			out = append(out, f.Name())
		}
		return out
	}
	lite, pg := names("migrations"), names("postgres")
	for _, n := range lite {
		if n[:4] > pg[0][:4] && !slices.Contains(pg, n) {
			t.Errorf("%s has no file for PostgreSQL", n)
		}
	}
}
