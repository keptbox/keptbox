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
- Disks: see below.

## Changed 2026-12-24: one folder, from anywhere

The owner wanted to take a single folder back to a day, from its own menu or from Rewind, on the phone too.

- **One way for all of it:** a folder's *Go back to a date…* opens Rewind for that folder. Its calendar marks the days something changed **in it**
  (`/me/rewind?folder=`). The day chosen, the folder is seen as it was, single things are brought back from there, and *Make it as it was then* does
  all of it. The app has the same. The dialog with a date to type is gone, and so is its line in Settings.
- **A folder on a disk KeptBox writes to goes back too** (ADR 0044). A disk keeps no versions: what was replaced lies in its trash with the name and
  the age of what took its place. The first to go after the date is what the file held then; it takes its place again, and the newer one goes to the
  trash. What KeptBox only *found* on a disk after the date, older than the date itself, stays: it was there, and nobody knew.
- **Going back with all of My files leaves the disks alone.** One attached after the date would have gone to the trash whole. A disk goes back on its
  own, as a folder does.
- **The vault is left out.** Rewind never showed it, and yet going back with all of My files to a day before the vault was made put it in the trash.
- **Once begun it is finished**, also when whoever asked has gone: a phone that loses its connection does not leave a folder half gone back.

## Tested

Go tests: changed, deleted, new and untouched files; the preview changing nothing; other folders
untouched; what was replaced still there as a version; the whole account; changes on disk
reported and left alone; another user's folder; attached disks; the vault; one who asked and left. The app's screens with a stand-in server. e2e in the browser. It uses the
existing, tested steps for restoring versions and from the trash.
