# ADR 0096: Watching instead of looking

Status: accepted · 2026-12-24. Changes when scans happen (ADR 0004) and has attached disks watched (ADR 0014, ADR 0044). The safety rules of
ADR 0004 stay as they are.

## Context

Every 15 minutes the scanner went through every folder of every person, also when nothing had changed, and an attached disk was looked at only
then: what another program put on it showed up to a quarter of an hour late. A server runs day and night. The owner's hard disk, in a bedroom,
could never sleep. Making the timer slow helped the disk, and made the disk's changes show hours late.

Three faults were hidden by the frequent scan. A folder renamed outside KeptBox was no longer watched itself. What changed while the first scan
ran was not told. And each change anywhere, an upload to the data folder for example, had every disk of that person gone through.

## Decision

**The kernel tells, for disks too.** `files/` and every attached disk that is there are watched with inotify, each on its own
(`internal/watch`). Telling costs no reading: a disk that sleeps goes on sleeping, and being watched does not keep it from being unmounted.
KeptBox's own folder on a disk, and the data folder where it is on that disk, are passed over.

**Only what changed is scanned.** After a change in someone's own folder their disks are left out of the scan, not even asked whether they are
there; after a change on one disk, the others are. What is known of a disk that is left out stays as it is. When something is missing or new, the disks
that may have changed are looked at after all: it may have been moved there or come from there, and keeps its identity then.

**Nobody has to choose a time.** Without `KEPT_SCAN_INTERVAL` (or with `auto`), everything is scanned at the start and once a day. Every 15 minutes
only what is not *surely* watched is looked at:

- network shares, pools that show other folders (mergerfs), container layers: any file system but those of this machine's own disks, also when one is
  mounted somewhere inside a disk;
- folders beyond the kernel's limit (`fs.inotify.max_user_watches`), or that cannot be told apart (one folder mounted at two places);
- everything, with `KEPT_WATCH=false` or on a system other than Linux.

A scan that fails, because the database was busy for example, is made up for by a full one after 15 minutes.

A disk of the settings (`KEPT_DISKS`) whose person gets an account after the start is scanned with that person's folder the first time.

A time that somebody set is kept: everything is scanned that often, and what is watched is still seen at once.

**Disks that come and go.** Every 30 seconds the scanner compares the kernel's list of mounts, which is in memory. When a disk comes back it is
watched anew and scanned. A place that is mounted only when somebody goes there (autofs) is not gone to.

**A busy disk rests between scans.** After a scan of a disk the next one waits twenty times as long as that took, at most 15 minutes. A program that
writes there all the time would have it scanned without end otherwise.

**A file counts as written when it is closed.** Each piece written was a change before, so a film being downloaded was read again and again for its
checksum.

**When something was last used is kept in mind.** Being asked is no reason to write. A computer with the desktop program asks every half minute, and
its session's time was written every five minutes, so the database's disk never slept while a computer was on. That time (and an app password's) is
now written once a day, for all of them together, and when the server stops. The lists show the exact time. After a power cut it can be up to a day old, and a
session ends 29 to 30 days after its last use.

## Consequences

- Tried with a disk mounted, unmounted and mounted again under a running server (a tmpfs in its own mount namespace): unmounting works while it is
  watched, and changes are seen at once after it is back.
- A disk is watched only after its folders were gone through once, so on a very large one changes show at once only some minutes after a start.
- Each watched folder takes 1 to 2 KB of the kernel's memory.
- A file that a program keeps open for days is seen when it is made, when it is closed, and at every scan in between.
- Whatever slips through (a program that writes to the bare device, a fault here) is found by the daily scan. That comes after somebody used KeptBox, or
  after a day without use (ADR 0100).
- Each new file is written to the database and gets its small pictures (about 0.3 MB for a clip of a camera, measured). Where a camera or another program
  puts files on an attached disk all day, the disk of the data folder wakes for each: keep such a folder outside what is attached.
- A change on a disk still has that whole disk gone through, not only the folder it is in.
