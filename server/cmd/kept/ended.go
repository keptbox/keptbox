package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/dbcopy"
)

// When a copy of the database takes the place of the one of now, some rows of it are held against that one: what is gone from it goes, and what it changed is as it
// is now. Nothing is added that the copy does not have: what a newer version made may mean something else to an older one.

// waysIn are the tables that say who gets in and to what, with the columns that name a row. kept: one the copy does not have is put in. A second factor turned on
// since then stays on, a vault begun since then is not to be opened without its header, and what was sealed since then has its name nowhere else.
var waysIn = []struct {
	table string
	key   []string
	kept  bool
}{
	{table: "sessions", key: []string{"token_hash"}},
	{table: "app_passwords", key: []string{"id"}},
	{table: "passkeys", key: []string{"id"}},
	{table: "shares", key: []string{"id"}},
	{table: "shared_folders", key: []string{"node_id", "user_id"}},
	{table: "disk_access", key: []string{"disk_id", "user_id"}},
	{table: "album_members", key: []string{"album_id", "user_id"}},
	{table: "share_link_items", key: []string{"link_id", "node_id"}},
	{table: "share_links", key: []string{"id"}},
	{table: "totp", key: []string{"user_id"}, kept: true},
	{table: "totp_recovery", key: []string{"user_id", "code_hash"}, kept: true},
	{table: "vault", key: []string{"user_id"}, kept: true},
	{table: "vault_items", key: []string{"node_id"}, kept: true},
}

// ofUsers is what of an account says who gets in. The rest of it (name, quota) goes back with the copy.
var ofUsers = []string{"password_hash", "is_admin", "disabled_at"}

type tableRows struct {
	columns []string
	rows    map[string]map[string]any
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func rowsOf(ctx context.Context, q querier, table string, key []string) (tableRows, error) {
	return rowsWhere(ctx, q, table, `1 = 1`, key)
}

func rowsWhere(ctx context.Context, q querier, table, where string, key []string) (tableRows, error) {
	out := tableRows{rows: map[string]map[string]any{}}
	rows, err := q.QueryContext(ctx, `SELECT * FROM `+table+` WHERE `+where)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	if out.columns, err = rows.Columns(); err != nil {
		return out, err
	}
	for rows.Next() {
		vals, at := make([]any, len(out.columns)), make([]any, len(out.columns))
		for i := range vals {
			at[i] = &vals[i]
		}
		if err := rows.Scan(at...); err != nil {
			return out, err
		}
		row := map[string]any{}
		for i, c := range out.columns {
			row[c] = vals[i]
		}
		out.rows[named(row, key)] = row
	}
	return out, rows.Err()
}

func named(row map[string]any, key []string) string {
	var b strings.Builder
	for _, k := range key {
		fmt.Fprintf(&b, "%s\x00", row[k])
	}
	return b.String()
}

// whoGetsIn is what of a database is held against a copy of it.
type whoGetsIn struct {
	users  tableRows
	tables map[string]tableRows
	sealed tableRows // the vaults' files, without the trash
	vaults tableRows // the folders they are in
}

// whoGetsInNow reads it from the server's database.
func whoGetsInNow(ctx context.Context, cfg config.Config) (*whoGetsIn, error) {
	up, err := managedUp(ctx, cfg, true)
	if err != nil {
		return nil, err
	}
	defer up()
	d, err := openDatabase(ctx, cfg)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	w := &whoGetsIn{tables: map[string]tableRows{}}
	if w.users, err = rowsOf(ctx, d, "users", []string{"id"}); err != nil {
		return nil, err
	}
	for _, t := range waysIn { // this version has them all: one that is not there is damage
		if w.tables[t.table], err = rowsOf(ctx, d, t.table, t.key); err != nil {
			return nil, fmt.Errorf("%s: %w", t.table, err)
		}
	}
	const sealed = `trashed_at IS NULL AND id IN (SELECT node_id FROM vault_items)`
	if w.sealed, err = rowsWhere(ctx, d, "nodes", sealed, []string{"id"}); err != nil {
		return nil, err
	}
	if w.vaults, err = rowsWhere(ctx, d, "nodes", `trashed_at IS NULL AND id IN (SELECT parent_id FROM nodes WHERE `+sealed+`)`, []string{"id"}); err != nil {
		return nil, err
	}
	return w, nil
}

// keepEnded makes a copy of the database say of who gets in what the database of now says. With nil, for a database that cannot be read any more, everybody signs in
// again: that needs the password, which is the most that can be asked of a copy.
func (w *whoGetsIn) keepEnded(ctx context.Context, d *sql.DB) error {
	have, err := dbcopy.Tables(ctx, d)
	if err != nil {
		return err
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if w == nil {
		for _, t := range []string{"sessions", "app_passwords"} {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+t); err != nil {
				return err
			}
		}
		return tx.Commit()
	}
	if err := w.keepUsers(ctx, tx); err != nil {
		return err
	}
	if err := w.keepSealed(ctx, tx); err != nil {
		return err
	}
	for _, t := range waysIn {
		now := w.tables[t.table]
		if !slices.Contains(have, t.table) { // the copy is older than that
			continue
		}
		copied, err := rowsOf(ctx, tx, t.table, t.key)
		if err != nil {
			return fmt.Errorf("%s: %w", t.table, err)
		}
		where := strings.Join(t.key, ` = ? AND `) + ` = ?`
		for name, was := range copied.rows {
			key := make([]any, len(t.key))
			for i, k := range t.key {
				key[i] = was[k]
			}
			is, there := now.rows[name]
			if there {
				// One that now names an account the copy does not have cannot be as it is now, and is not left as it was.
				if there, err = overwrite(ctx, tx, t.table, copied.columns, was, is, where, key); err != nil {
					return fmt.Errorf("%s: %w", t.table, err)
				}
			}
			if !there {
				if _, err := tx.ExecContext(ctx, `DELETE FROM `+t.table+` WHERE `+where, key...); err != nil {
					return fmt.Errorf("%s: %w", t.table, err)
				}
			}
		}
		for name, is := range now.rows {
			if _, there := copied.rows[name]; there || !t.kept {
				continue
			}
			if _, err := put(ctx, tx, t.table, copied.columns, is); err != nil {
				return fmt.Errorf("%s: %w", t.table, err) // not of an account that is newer than the copy: that is no error
			}
		}
	}
	return tx.Commit()
}

// put adds a row of now, of the columns named that it has, and says whether the copy could take it.
func put(ctx context.Context, tx *sql.Tx, table string, columns []string, row map[string]any) (bool, error) {
	var cols, marks []string
	var vals []any
	for _, c := range columns {
		if v, ok := row[c]; ok {
			cols, marks, vals = append(cols, c), append(marks, `?`), append(vals, v)
		}
	}
	return try(ctx, tx, `INSERT INTO `+table+` (`+strings.Join(cols, `, `)+`) VALUES (`+strings.Join(marks, `, `)+`)`, vals)
}

// ofNodes is what a scan writes of a file it finds. The rest is made from it again.
var ofNodes = strings.Fields(`id owner_id parent_id name name_key kind size content_hash mime rev mtime created_at disk_ino disk_mtime unhashed`)

// keepSealed puts in the files that were sealed into a vault since the copy was made. A scan would find them too, under other ids, and their names, which only the
// database has, would belong to nothing.
func (w *whoGetsIn) keepSealed(ctx context.Context, tx *sql.Tx) error {
	copied, err := rowsWhere(ctx, tx, "nodes", `id IN (SELECT node_id FROM vault_items)`, []string{"id"})
	if err != nil {
		return err
	}
	folders := map[string]any{} // of now, and which it is in the copy
	for name, is := range w.sealed.rows {
		if _, there := copied.rows[name]; there {
			continue
		}
		of := fmt.Sprint(is["parent_id"])
		in, known := folders[of]
		if !known {
			if in, err = w.vaultFolder(ctx, tx, is["parent_id"]); err != nil {
				return err
			}
			folders[of] = in
		}
		if in == nil {
			continue
		}
		row := maps.Clone(is)
		row["parent_id"] = in
		done, err := put(ctx, tx, "nodes", ofNodes, row)
		if err != nil {
			return err
		}
		if !done { // the copy has it, as a file somewhere else: it came into the vault since
			row["trashed_at"] = nil
			if _, err := overwrite(ctx, tx, "nodes", append([]string{"trashed_at"}, ofNodes...), nil, row, `id = ?`, []any{is["id"]}); err != nil {
				return err
			}
		}
	}
	return nil
}

// vaultFolder is the folder of now in the copy: itself, or one of its name at the same place, or put in. Nil when there is no place for it.
func (w *whoGetsIn) vaultFolder(ctx context.Context, tx *sql.Tx, id any) (any, error) {
	is, ok := w.vaults.rows[named(map[string]any{"id": id}, []string{"id"})]
	if !ok {
		return nil, nil
	}
	const same = `SELECT id FROM nodes WHERE kind = 'dir' AND trashed_at IS NULL AND (id = ? OR (parent_id = ? AND name_key = ?)) ORDER BY CASE WHEN id = ? THEN 0 ELSE 1 END LIMIT 1`
	for range 2 {
		var in string
		if err := tx.QueryRowContext(ctx, same, id, is["parent_id"], is["name_key"], id).Scan(&in); err == nil {
			return in, nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if done, err := put(ctx, tx, "nodes", ofNodes, is); err != nil || !done {
			return nil, err
		}
	}
	return nil, nil
}

// overwrite puts in a row the values of now, of the columns both have, and says whether the copy could take them.
func overwrite(ctx context.Context, tx *sql.Tx, table string, columns []string, was, is map[string]any, where string, key []any) (bool, error) {
	var set []string
	var args []any
	for _, c := range columns {
		if v, ok := is[c]; ok && fmt.Sprint(v) != fmt.Sprint(was[c]) {
			set, args = append(set, c+` = ?`), append(args, v)
		}
	}
	if len(set) == 0 {
		return true, nil
	}
	return try(ctx, tx, `UPDATE `+table+` SET `+strings.Join(set, `, `)+` WHERE `+where, append(args, key...))
}

// try does one change of a transaction that may be refused, and says whether it was done.
func try(ctx context.Context, tx *sql.Tx, change string, args []any) (bool, error) {
	if _, err := tx.ExecContext(ctx, `SAVEPOINT one`); err != nil {
		return false, err
	}
	_, failed := tx.ExecContext(ctx, change, args...)
	if failed != nil {
		if _, err := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT one`); err != nil {
			return false, err
		}
	}
	_, err := tx.ExecContext(ctx, `RELEASE SAVEPOINT one`)
	return failed == nil, err
}

func (w *whoGetsIn) keepUsers(ctx context.Context, tx *sql.Tx) error {
	copied, err := rowsOf(ctx, tx, "users", []string{"id"})
	if err != nil {
		return err
	}
	admins := 0
	for name, was := range copied.rows {
		is, there := w.users.rows[name]
		if !there { // the account was deleted since: its files are gone, and nobody signs in to it
			is = map[string]any{"password_hash": was["password_hash"], "is_admin": was["is_admin"], "disabled_at": time.Now().UnixMilli()}
		}
		if _, err := overwrite(ctx, tx, "users", ofUsers, was, is, `id = ?`, []any{was["id"]}); err != nil {
			return err
		}
	}
	const count = `SELECT count(*) FROM users WHERE is_admin = 1 AND disabled_at IS NULL`
	if err := tx.QueryRowContext(ctx, count).Scan(&admins); err != nil || admins > 0 {
		return err
	}
	// The administrators of now are all newer than the copy. Somebody has to be able to let the others in again: those it had.
	for _, was := range copied.rows {
		if was["disabled_at"] == nil && fmt.Sprint(was["is_admin"]) == "1" {
			if _, err := tx.ExecContext(ctx, `UPDATE users SET is_admin = 1, disabled_at = NULL WHERE id = ?`, was["id"]); err != nil {
				return err
			}
		}
	}
	return nil
}
