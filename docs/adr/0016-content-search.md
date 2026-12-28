# ADR 0016: Search inside files

Status: accepted · 2026-11-06

## Context

Searching names is not enough once there are many documents. Files come from anyone, so
reading them is exposed to the same abuse as previews (ADR 0006), and the server must stay
small: no Tika, no Elasticsearch, no outside programs.

## Decision

- **SQLite FTS5**, which the driver already includes: a `content_fts` table with the text and
  a `content_index` table saying which revision of each file was read (migration 0008).
  `unicode61` with `remove_diacritics 2`, so `cicekci` finds `çiçekçi`.
- **What is read:** text files by extension or type, and the text of `docx`, `odt`, `odp`
  and `ods` (a zip with XML inside, read with the standard library). **Not PDFs:** that
  needs a PDF parser in the server, which ADR 0006 keeps out. (Changed: see the amendment below.)
- **Bounded:** files up to 50 MB, at most 1 MiB of text each, at most 32 MiB of XML read
  once unzipped, with XML nesting capped at 64, tokens at 500,000, any single tag/comment/directive
  at 64 KiB, attributes at 256 per element and 4 MiB in all (documents exceeding these bounds are
  taken as text-less). A binary file with a text name is skipped (NUL bytes,
  invalid UTF-8). XML entities are not expanded by Go's decoder, and broken XML keeps what
  was read.
- **When:** a background job after each scan round, one file at a time, so within seconds of
  an upload when the watcher is on, otherwise at the next scan. Text is stored once per
  revision; a file is read again when its revision changes, which a move also does.
- **Searching:** words are always quoted before reaching FTS5, so nothing typed is taken
  as query syntax. The last word matches as a prefix, because results follow the typing.
  Only the owner's own live files are found, and a file changed since it was read is left
  out until it is read again, so no old words show up.
- **Stored text is a copy of file contents in the database.** A deleted file's text goes
  with it, by a foreign key and a trigger. The text is in database backups, which are
  encrypted (ADR 0005). Vault files are never indexed: the server cannot read them.

## Amended 2026-12-06: PDFs (plan 53)

PDFs are read with poppler's `pdftotext`, the same outside program family that already makes
their thumbnails (ADR 0038), and only when it is on PATH (the Docker image has it). It runs with
the file on its standard input, no arguments from the file, a 30-second limit after which it is
killed, and its output is bounded like any other text (1 MiB). Without the program PDFs are left
unread as before, and nothing fails. Migration 0039 forgets PDFs that were marked read with no
text, so that a server which gains the program reads its old PDFs too.

Tested: a fake program standing in for `pdftotext` (found, not found, too slow: the limit was
removed once to prove its test), a real PDF found by a word on a machine with poppler, and the
migration.


## Not yet

- Files shared with you are not searched; only your own.
- No ranking by recency, and no stemming: `elephants` does not find `elephant`.

## Tested

Go tests: each type, Turkish letters, any input as a query (no errors), the changed, trashed
and purged cases, other users, and limits with a 60 MB zip bomb of XML, a fake `docx` and
a binary `.txt`. Quoting, the owner check, both text limits and the trashed-folder check
were each broken once to prove their tests. e2e: a word in an uploaded file is found.
`TestSearchInsideALongTextIsQuick` did not finish its first search in 90 seconds with the old way.
