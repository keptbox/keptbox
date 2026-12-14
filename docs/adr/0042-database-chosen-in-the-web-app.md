# ADR 0042: SQLite or PostgreSQL chosen in the web app

Status: accepted · 2026-11-22 (K1730)

## Context

ADR 0040 made PostgreSQL a choice beside SQLite, by one setting (`--database`, `KEPT_DATABASE`) and a
command to copy between them with the server stopped. The choice belongs in the first setup,
told so that it helps to choose, and so does a move between the two from the admin page if it can be done
safely. Most people install by dropping the program in and running it (ADR 0041); a setting they must
write where the server starts is a step many will not take.

## Decision

- **The setup asks**, after the disk and before the first account: built in (SQLite) or PostgreSQL, with
  what each is good for and "Not sure? Choose the built-in one". PostgreSQL wants an address; the server
  tries it (it must answer and hold no KeptBox tables) before keeping it, and says what went wrong
  (no answer, wrong password, no such database) without the password. The address is kept in
  `.kept/database`, mode 0600, written whole or not at all; the server starts again with it (as after
  choosing a disk). Nothing is in the database yet, so nothing is copied; the folder's tie to its
  database (ADR 0040) is made anew.
- **The start's word wins.** When `--database` or `KEPT_DATABASE` names a database, the file is not read,
  the setup does not ask, and the admin page says where it is changed.
- **The admin page moves it**, with the administrator's password. The PostgreSQL database is tried as at
  the setup. The move is not done by the running server: it writes a request (`.kept/database-move`) and
  starts again, and the start does the move before it opens the database for anything else, so nothing
  writes during the copy. It is the copy of `kept database copy`: every table's rows checked; into SQLite
  through a file of its own, put in place only when whole. Only then is the setting changed. The database
  it leaves is not changed; SQLite's file goes to `.kept/backups/`, so that a setting lost later can never
  start the server on an old copy (the folder's tie refuses an empty database instead).
- **A failed move changes nothing.** The request is removed before the copy, so a move that fails is not
  tried again at every start; the reason is written to `.kept/database-move-result.json` and shown on the
  admin page.
- If the chosen PostgreSQL cannot be reached at a start, the message names the file it is kept in and how
  to name another.

## Told plainly (K1738)

(Changed by ADR 0048, 2026-12-06: KeptBox now sets up and runs a PostgreSQL of its own where PostgreSQL is
installed, still without installing it; the form below is the second way, for one that already runs.)

The owner, looking at the first version: "it asks for an address: what do we do, do we install it, do we
download it to the server?" So: KeptBox does not install or run PostgreSQL. Running one for it would make
KeptBox look after a second program's upgrades between major versions, for no gain on one home server,
where the built-in one is the right choice and is said to be. The PostgreSQL card says whom it is for
("only if you already run PostgreSQL and back it up, or the database must be on another machine"); chosen,
it shows the two ways to make one (Debian/Ubuntu and Docker, ready to copy) and asks for its parts: server
(localhost), port (5432), database and user (kept), and the password. The address is made from them.

## Before the first account

The setup's question is open to whoever reaches a new server first, as the setup itself is: they could
also create the administrator. The address is only accepted while no account exists and the start names
no database; same-origin requests only; a few tries a minute per address (the sign-in limiter), as the
server reaches out to the address it is given.

## Not

- Moving while the server serves: a copy that is not of one moment, or a pause nobody sees coming.
- Removing the database moved away from.

## Tested

- The move at the start: SQLite to PostgreSQL and back, every row along; the setting 0600; SQLite's file
  among the backups; the folder still its database's; the start's word over the file; a database with
  KeptBox's tables refused; a request that is not one ignored; a failed copy into SQLite leaving no file
  and the setting as it was. The set-aside, the start's word and the removed request each mutation-checked.
- The API: the setup's choice (SQLite, PostgreSQL tried and kept, bad addresses, nobody there without the
  password said back, cross-site refused, closed after the first account, not where the start names it);
  the admin's (administrators only, the password, a database in use refused, the request written). The
  password check, the setup's account check, the start's word, one address only and the empty check each
  mutation-checked.
- e2e: the setup's step (the built-in one chosen, PostgreSQL's address wanted and tried, the error shown);
  the admin page's section, its warning, password and result.

*That whoever comes first sets the server up was looked at again and left so, 2026-12-13: [ADR 0062](0062-what-the-review-before-the-release-changed.md).*
