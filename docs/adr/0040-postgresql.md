# ADR 0040: PostgreSQL as a choice beside SQLite

Status: accepted · 2026-11-21 (K1712)

## Context

The server keeps its metadata in SQLite (ADR 0001): one file in the data folder, nothing else to install,
enough for a family or a small office. The setup should offer PostgreSQL too, and a
way to move between the two. Bigger installations already run PostgreSQL and back it up their own way;
some want the database on another machine.

What is tied to SQLite today, measured on 2026-11-21: about 300 queries written for it (`?` placeholders,
`INSERT OR IGNORE` and `OR REPLACE`, `COLLATE NOCASE`); 36 migrations in its dialect; search inside files
with FTS5 (`MATCH`, `snippet`); and whatever works on the database file itself: `VACUUM INTO` for the
backup before an upgrade and for `kept backup`, `PRAGMA quick_check` at start, WAL checkpoints, and
`kept move` taking the file along with the data folder.

## Decision

- **Chosen at setup, by one setting.** `--database` / `KEPT_DATABASE`: empty means SQLite in the data
  folder, as today; `postgres://…` means that PostgreSQL database. The files stay in the data folder either
  way. The setup instructions and the Compose file ask which; the admin page says which is in use.
- **Driver:** pgx (pure Go, MIT), through `database/sql`, so the server stays one static program.
- **One set of queries.** They stay written with `?`; on PostgreSQL a thin layer in `internal/db` numbers
  them (`$1`, `$2`…) before they go. What differs is written in the subset both understand:
  `INSERT … ON CONFLICT DO NOTHING` / `DO UPDATE` (SQLite has it since 3.24) instead of `OR IGNORE` /
  `OR REPLACE`; `lower(x) = lower(?)` instead of `COLLATE NOCASE`. The few that cannot be shared (search,
  database upkeep) ask `db.Dialect` and are tested on both.
- **Two sets of migrations, one schema.** PostgreSQL starts from a baseline equal to SQLite's schema at
  migration 0036, then every new migration is written in both dialects with the same number. A test
  compares the two: the same tables, columns, and the same answers to the same queries.
- **Search inside files:** FTS5 stays on SQLite. On PostgreSQL a `tsvector` column with the `simple`
  configuration (no language guessed) and a GIN index; the snippet from `ts_headline`.
- **What worked on the file:** on PostgreSQL the backup before an upgrade and `kept backup` are a
  logical copy the server writes itself, table by table, in a format of its own: no `pg_dump` needed on
  the machine. The same format moves an installation between the two: `kept database copy --to
  postgres://…` (or `--to sqlite`), with the server stopped; it checks every table's count afterwards and
  leaves the source untouched. `quick_check` and checkpoints are SQLite's alone; PostgreSQL's own upkeep
  (autovacuum) is left to it.
- **Tests:** every Go test runs on SQLite as now, and on PostgreSQL too when `KEPT_TEST_POSTGRES` names
  one; the checks start one in a Podman container (`postgres:17`), so both are tested before each commit.

- **The data folder and its database are tied together** (found while trying it): on PostgreSQL they
  live apart, so the first start writes one id into both (`.kept/database-id`, `server_settings`). Another
  folder's database, an empty database for a folder that had one, or a second folder on a database in use
  stops the start with what to do; `--new-data` ties them anew. A copy made by `kept database copy`
  carries the id. The data folder is known by a mark of its own (`.kept/kept-data`), not by `db.sqlite`.

- **Chosen in the web app too** (K1730): at the setup, and moved from the admin page at a start of its own;
  see ADR 0042.

## Not

- MySQL, or any other database.
- Running PostgreSQL for the owner: KeptBox uses one it is given.
- Two servers sharing one database: still one KeptBox per data folder (ADR 0001).

## Order of the work (K1712a–g)

a. The layer in `internal/db` (dialect, numbering), the shared subset in the queries; SQLite only, all
   tests as before. b. PostgreSQL's baseline and its migrations, the schema compared. c. The tests run on
   PostgreSQL and pass (types: PostgreSQL does not take `true` for an integer column, nor `1` for a
   boolean). d. Search. e. Backups and the upgrade backup. f. `kept database copy` both ways, the setting,
   setup instructions, Compose, the admin page. g. PostgreSQL in the checks.

## Tested

- `db.Numbered` (quotes, comments, past nine); the driver on PostgreSQL 17 (numbering, bools in and out,
  transactions, prepared statements); the schema compared with SQLite's (tables, columns, NOT NULL,
  indexes), each mutation-checked.
- Every Go test of the drive, the API, the importer and backups runs on both (`KEPT_TEST_DB=postgres`);
  on PostgreSQL they found a disk check that looked for the SQLite file, comparisons read as numbers,
  `group_concat`, case in emails and names, and three queries only SQLite took; all fixed for both.
- Search: typed words never become query syntax; a deleted file's text leaves the index (the trigger
  mutation-checked).
- The data folder holds nothing of a file deleted for good on either; on PostgreSQL the database is not
  in it, and its freed pages are PostgreSQL's to reuse and vacuum.
- Copies (`dbcopy`): SQLite to SQLite, to PostgreSQL and back, every row and type equal; forged copies (a
  table or column name made to be SQL, counts that do not add up, cut off) refused with nothing left; the
  order of a folder tree and PostgreSQL's counters mutation-checked; an upgrade on PostgreSQL backed up
  first and the copy loadable; a rollback putting a PostgreSQL database back; `kept database copy` both
  ways, refused into a database in use, over a file, or with the server running; the folder and database
  tie.
- By hand with the built program: on PostgreSQL, setup, a login in capitals, a file found from the disk,
  search finding "çiçekçi" for "cicekci", `kept backup`; copied to SQLite and started there with the same
  account, file and search; the folder with an empty PostgreSQL database refused.
