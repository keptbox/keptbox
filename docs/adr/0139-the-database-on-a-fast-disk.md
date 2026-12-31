# ADR 0139: The database on a fast disk, the files on a big one

Status: accepted · 2026-12-31. For 0.10.10.

## Context

KeptBox keeps everything in one folder. Whoever has a big hard disk for the files and an SSD for the system had to choose: everything on the hard disk, which then wakes for each list and each small picture, or everything on
the SSD, which is too small for the files. People asked for the two apart. Moving `.kept` by hand behind a link worked by accident and broke with an update, a restored backup or a move.

On a pool of disks (Unraid, mergerfs) there was something else: what changes there cannot be seen, so everything on it was looked through every 15 minutes, and no disk of it ever slept.

## Decision

**One setting, for a folder.** `KEPT_FAST_DIR` names a folder on the fast disk. At the next start KeptBox takes its database there, and the small pictures after it, while it runs already. `off` brings both back. Without the
setting nothing changes for anybody.

**What goes there** is what is read all the time and what cannot be done without the database: the database (SQLite, or the cluster of KeptBox's own PostgreSQL), the small pictures, the room set aside for a full disk, and the
marks of a running server. **What stays with the files**: the trash, old versions, uploads on their way (they become files by being renamed), the locked folder, the programs KeptBox fetches, and the daily copies of the database.
So the copies are not on the disk whose loss they are for.

**The truth is in the data folder, not in the setting.** `.kept/fast` there names the folder and an id, and the fast folder has the same id (`fast-of`). The setting only says where the database should go. So `kept backup`, `kept
move` and the others find it without the setting, and a start without the setting finds it too. A fast folder that is missing, or that is another server's, stops the start: a new, empty database is never begun in its place.

**The move** happens at a start, with both folders locked. The database is copied, compared byte by byte, and only then named in `.kept/fast`, in one rename. Cut off at any moment, the next start has the one or the other, whole.
The old one goes among the copies. The data folder remembers the ids of the folders it was in (`fast-was`), so that the same one can be chosen again; a database found there is put aside, not deleted and not used. `KeptBox.txt` in
the folder says to people what it is, and later that it is not used any more. The small pictures are fetched afterwards in the background, one by one; one that is asked for meanwhile is read from where it was. They are not left to be made anew: the pictures of films that a
phone sent could not be.

**What is refused**, with nothing changed: a folder in the data folder, one of the container's own that is not mounted, one where disks get mounted but none is, a file system that cannot hold a database, one with a database in it
already, too little room, a database behind a link.

**A folder and its copy are told apart, or nobody is served.** Copied by hand, either folder brings the note or the mark along. When `KEPT_FAST_DIR` names one and the database in use is in another with the same id, one of the
two is older, and the server does not guess: it stops and says what to do. The mark also has the data folder's path. When that is another folder that still has the note, this one is a copy of it, and would work on the other's
live database: it stops as well, unless a copy of the fast folder is named, which is then its own. Paths that are not there say nothing (a container sees others than the machine), and the lock in the fast folder keeps two servers from one database in any case.

**The hidden `.kept` in the fast folder is KeptBox's own like the data folder's**: it is not offered as a disk, not listed, scanned or watched when it lies on an attached disk, and no disk, backup place or data folder may be in it.
What lies beside it is not KeptBox's: somebody may name the whole SSD and keep other things there, attach it as a disk, or have the data on it too.

**Room is counted on both disks.** The fast one being full stops uploads as well: a file without its line in the database would be lost to the person. The administrator sees the room on both.

**A smaller picture is made from a larger one without opening the file**, so that looking through photos leaves the hard disk alone. The original is read when somebody zooms in, plays, opens or downloads it.

**A pool is looked through when its disks are in use.** Every 15 minutes as before, but only if somebody opened or changed a file since the last look, or, with the database on the same disks, used KeptBox at all. After a quiet
time the next look comes with the next use, and the daily one comes in any case. A network share is looked at as before: it is another machine's.

**Housekeeping goes by the disk it looks at.** A round follows what was saved (ADR 0100), and with the database on a disk of its own that says nothing of the disk with the files. So a round after a change in the database alone leaves
that disk out: the daily copy, the old uploads, the trash and the contents of old versions come after a file was opened or sent, while the disk is still awake, and once a day.

## What this means

- The two folders belong together. A copy of the data folder alone has the files and the daily copies of the database, not the live one.
- With a new machine both are moved. `kept move` takes the data folder; the fast one goes with a new `KEPT_FAST_DIR`.
- A version before this one does not know the note. It makes an empty database in the data folder, sees by the folder's id that it is not the one it was used with, and stops. This version puts that empty one aside again.
  `kept update --rollback` says so beforehand: start once with `KEPT_FAST_DIR=off`, then go back.
- Opening a file, an upload, the nightly copy of the database and the daily look still wake the hard disk.

## Not done

- No choice in the web app: which folder is on an SSD is known when the server is set up, and a container has to be given it anyway.
- The search in the text of photos is in the database and goes along. Files themselves are never placed by how often they are used.

## Tests

`server/cmd/kept/fast_test.go`: there and back, cut off at each step, each refusal, whole servers of older versions brought up and taken there at one start. KeptBox's own PostgreSQL in `tools/managed-postgres.sh`.
`server/internal/preview/fetch_test.go`: the pictures. `server/cmd/kept/rounds_test.go`: housekeeping. `server/internal/drive/fast_test.go` and `follow_linux_test.go`: the room, the disks, the pools. All of the server's tests pass with `KEPT_TEST_FAST=1` too, which puts every
test's database into a folder of its own.

Measured on 2026-12-31 on a mergerfs pool whose program writes down what it is asked, before housekeeping was mended: 80 small pictures of 40 photos asked the pool for 1 name with the database apart, and opened 80 files on it without. In 71 minutes,
most of them with nobody there, nothing was written to the pool with the database apart, and about 0.5 MB in several goes without. The files were in the machine's memory all the time, so that nothing was read from the disk proves nothing.

Measured once more after it, for 69 minutes: nothing written to the pool. Its folders were looked at once after the last use, by the scan and by housekeeping, and again after a photo had been opened. A server that cannot fetch its programs or models
(this one had no network) tries again each half hour or hour, and looks at the folder they belong in.
