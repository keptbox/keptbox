# ADR 0022: Going back to a date

Status: accepted · 2026-11-06

## Context

Ransomware or a bad script can change thousands of files through a sync client or WebDAV.
Restoring them one by one is hopeless (docs/security-lessons.md).

## Decision

- A folder, or all of My files, can go back to a date, with a **preview first**.
- **Only steps that can be undone:** a file gets back the version it had, and what it replaces
  stays as a version; deleted items come back from the trash; items newer than the date go to
  the trash. Nothing is overwritten or deleted.
- **Owner only.** Members of a shared folder cannot.

## What it cannot do

- **Files changed on the disk itself** have no versions (ADR 0004). They are listed and left alone.
- Old versions and the trash expire. A date further back than they reach gets what is left.
- **Moves and renames are not undone.** A file moved out of the folder stays where it is.
- Attached disks are left out; they are read-only.

## Tested

Go tests: changed, deleted, new and untouched files; the preview changing nothing; other folders
untouched; what was replaced still there as a version; the whole account; changes on disk
reported and left alone; another user's folder; attached disks. e2e in the browser. It uses the
existing, tested steps for restoring versions and from the trash.
