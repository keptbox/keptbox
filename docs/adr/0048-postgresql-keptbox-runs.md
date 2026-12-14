# ADR 0048: PostgreSQL that KeptBox sets up and runs itself, and the disk asked about in Docker

Status: accepted · 2026-12-06. Changes ADR 0042's "KeptBox does not install or
run PostgreSQL".

## Context

ADR 0042 put the choice of database in the setup. Its PostgreSQL wanted an address: a server, a user, a
password and an empty database, made beforehand with commands the page showed. The owner, a careful user
and not a database administrator, could not get past that page with PostgreSQL. ADR 0042 had kept KeptBox
out of running PostgreSQL because of the upgrades between major versions it would have to look after.

The Docker image names its data folder (`KEPT_DATA_DIR=/data`), and a named folder is never asked about,
so in Docker the setup never asked which disk the data goes on, and the container saw no other disk.

## Decision

**PostgreSQL, chosen, is first one KeptBox sets up**: "KeptBox sets it up", nothing to type. Second, "one
that already runs", with the form of ADR 0042; when a PostgreSQL answers on this machine (port 5432 on
localhost, or the hosts `postgres` and `db` as compose files name them, or the usual socket folders), it
says so and fills in the server.

- **Its programs are the system's.** The Docker image has Alpine's `postgresql17`. Elsewhere KeptBox
  finds them on PATH and where Debian, Fedora, Alpine and Homebrew put them (`KEPT_POSTGRES_BIN` names
  another place). KeptBox fetches no database server: one is the system's to install and to update with
  its security fixes. Where there is none, the setup shows the one command that installs it
  (`sudo apt install postgresql`, `sudo dnf install postgresql-server`) and a "Look again" button.
- **In the data folder**, `.kept/postgres`, made by `initdb` into a folder beside it that takes its place
  only when whole. The data folder moves (`kept move`, the setup's disk) with it: the address is worked
  out at each start from where the data folder is, and `.kept/database` holds only the word `managed`.
- **Reached only through a socket** in `.kept/pg` (a folder of its own in the temporary folder when that
  path is too long for a socket), mode 0700; `listen_addresses` is empty, so nothing listens on the
  network, and the socket needs no password: only the server's user (and root) can open its folder.
  `initdb --auth-host=reject` refuses the network even if someone turned it on.
- **Started and stopped with the server**, as its child, in a process group of its own (Ctrl+C in a
  terminal reaches KeptBox, which stops PostgreSQL after its own last write). Stopped "fast" (sessions
  end, everything written), and at once if that takes over a minute; its journal makes both safe. Started
  after the data folder's lock is taken, so a PostgreSQL still running from a server that crashed is
  KeptBox's own and is stopped and started afresh. A command run beside the server (`kept backup`,
  `kept reset-2fa`) uses the server's; run without it, the command starts it under the lock and stops
  it after.
- **One major version.** The image names `postgresql17`. A database made with PostgreSQL 17 is only ever
  opened by PostgreSQL 17: KeptBox looks for that version among those installed (Debian keeps the old one
  beside a new one), and without it the start stops with which version it needs. Moving it to a newer
  version is a later decision (`pg_upgrade` with both installed, or a move through SQLite).
- **Backed up as any PostgreSQL is**: the daily copies of ADR 0040 (`.kept/backups/daily-*.keptdump.gz`).
  The database folder itself, copied while it runs, is not a backup, and the install guide says so.
- **Chosen at the setup**, it is made and started once, then stopped, before it is kept: what goes wrong
  is said on the page, not by a server that does not come back. **Moved into from the admin page**, it is
  made at the start that does the move. Either way a database folder already there (from an earlier move
  away from it, a setup not finished) goes among the backups as it is, never filled over, never removed.
  A move into it that fails removes the folder it made and keeps the database in use.
- KeptBox does not run as root, and PostgreSQL refuses to: as root, "KeptBox sets it up" is not offered,
  and the page says why.

**The disk in Docker.** `KEPT_ASK_DISK=true`: the folder `KEPT_DATA_DIR` names is where to start, and the
setup still asks which disk the data goes on when there is more than one. The image sets it, and
`deploy/compose.yml` mounts the host's `/mnt` and `/media` (with `rslave`, so that a disk mounted later
shows). The disks are found as before (ADR 0044, the mounts in `/proc/self/mountinfo` that are disks);
the data goes in a `keptbox` folder on the one chosen, and `/data` keeps the signpost to it, as `kept move`
does. A flag (`--data-dir`) still wins: whoever names the folder on the command line is not asked.

## Not

- Fetching PostgreSQL's programs from the internet, or installing a system package: KeptBox never runs
  as root.
- Upgrading the database between major versions by itself.
- Listening on the network, or a password for the socket.
- Mounting the whole host into the container: only `/mnt` and `/media`.

## Tested

- `pgrun`: which programs are found (the newest; the version the database was made with; another major
  refused with what is needed; `KEPT_POSTGRES_BIN` first; incomplete or silent installs skipped); the
  address (the socket, no password; the socket folder's fallback for long paths); what answers where
  (only real sockets and open ports). For real, in PostgreSQL's own container (`tools/managed-postgres.sh`,
  part of the `postgres` check): made, written, stopped, started again with what was written, a
  left-over one taken over; the socket's folder 0700; no initdb folder left; nothing on the network.
- The move at the start, for real: SQLite into it with every row, the setting `managed`, the next start
  reading it; not into itself; a command with the server stopped starting it and stopping it after; back
  to SQLite; into it again with the old folder among the backups.
- The API: offered only where its programs are, with their version; 409 where they are not; programs that
  do not start said so at the setup, with nothing kept and no restart; cross-site refused; for real,
  chosen at the setup, made, kept, and stopped again for the start that follows.
- `KEPT_ASK_DISK`: the variable with it asks, a flag still wins (mutation-checked).
- e2e: the setup's "KeptBox sets it up" after "Look again", nothing typed; "one that already runs" with
  the server filled in; the admin page's move into it.
- Not tested here: a machine with two real disks inside Docker (the development machine has one); the image's own
  PostgreSQL is tried by hand at delivery.
