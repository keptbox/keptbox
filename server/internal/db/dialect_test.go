package db

import "testing"

func TestNumberedCountsOnlyThePlaceholders(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`SELECT 1`, `SELECT 1`},
		{`SELECT * FROM t WHERE a = ? AND b = ?`, `SELECT * FROM t WHERE a = $1 AND b = $2`},
		{`INSERT INTO t (a, b, c) VALUES (?,?,?)`, `INSERT INTO t (a, b, c) VALUES ($1,$2,$3)`},
		// Text in quotes is left as it is, a doubled quote inside too.
		{`SELECT '?' , ? FROM t WHERE x = 'it''s ?' AND y = ?`, `SELECT '?' , $1 FROM t WHERE x = 'it''s ?' AND y = $2`},
		{`SELECT "odd?name" FROM t WHERE a = ?`, `SELECT "odd?name" FROM t WHERE a = $1`},
		// Comments too.
		{"SELECT ? -- what?\nFROM t WHERE a = ?", "SELECT $1 -- what?\nFROM t WHERE a = $2"},
		{`SELECT ? /* a ? here */ , ?`, `SELECT $1 /* a ? here */ , $2`},
		// An unclosed quote or comment does not run past the end.
		{`SELECT 'abc`, `SELECT 'abc`},
		{`SELECT ? /* open`, `SELECT $1 /* open`},
		{`SELECT ? --`, `SELECT $1 --`},
	} {
		if got := Numbered(c.in); got != c.want {
			t.Errorf("Numbered(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

func TestNumberedPastNine(t *testing.T) {
	q := ""
	for i := 0; i < 12; i++ {
		q += "?,"
	}
	if got := Numbered(q); got != "$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12," {
		t.Fatal(got)
	}
}
