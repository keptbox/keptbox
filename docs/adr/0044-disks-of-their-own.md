# ADR 0044: Disks of their own

Status: accepted · 2026-11-23. Replaces ADR 0014's "read-only" for disks attached in the web app.
Disks in `KEPT_DISKS` stay as ADR 0014 says.

## Context

ADR 0014 made attached disks read-only, one account each, and listed what writing would need. That is
wanted now. A case to have in mind: a big NTFS disk on a Windows machine that runs the server in WSL. It
is also used from Windows, comes and goes, and is seen in WSL as `/mnt/e`. One wants to see it from the
phone when it is there, put files on it, and give other people a share of it, some reading only.

## Decision

**What an administrator chooses when attaching** (web app, the password again, below the allowed roots
as before):

- **How it shows.** *Shared folder*: everyone given access sees the disk's files as they are; this is the
  disk with things already on it. *A folder each*: KeptBox makes `KeptBox/<username>` on the disk for each
  person, and each sees only their own; this is a disk used as more room.
- **Who may reach it, and how:** per person, *reads* or *reads and writes*. At first only the one who
  attached it, who reads and writes: a disk usually holds someone's files already.
- **A limit** for those who write: one value for everyone, and a different one for some. None at first.
  Only what was put there through KeptBox counts, by whoever put it (`nodes.added_by`); what Windows put
  there counts for nobody. KeptBox's own quota does not count disks, as before.
- **Photos:** off at first. A disk with tens of thousands of photos would fill everyone's Photos at once,
  and the server would make pictures and look for faces in all of them for days.

**How it is kept** (migration 0037): `disks` (name, path, layout, owner, photos, limit) and `disk_access`
(person, writes, limit). A disk in the shared layout is a top-level folder in its owner's tree, as in ADR
0014, and the others are members of it as a shared folder (ADR 0018), with rights made from their access:
reads is looking only, reads and writes is add, edit and delete. So every rule of ADR 0018 holds unchanged:
the scope, `inScope` for other node IDs, the rights checked on every request. Such a membership is a disk to
the apps, not an item of Shared with me. A disk in the folder-each layout is one disk per person, each their
own, at `KeptBox/<username>`; removing someone leaves their folder on the disk. The disks attached before
become shared-layout disks that their one person reads, so nothing changes for them.

**Writing on a disk.** Everything goes through `safefs.go` as before; the checks now ask whether the person
may write there, not only whether it is a disk.

- KeptBox keeps its own folder on the disk, `.keptbox/` at its root: uploads in progress and the trash. It
  is hidden from listings and the scanner. Uploads (and WebDAV's) are written there, so the last step is a
  rename on the same file system: never a half file under the real name, and no copy of a big file.
- **The trash is on the disk** (`.keptbox/trash/<id>`), with the same 30 days, restore and empty as
  everywhere. Moving a 50 GB film to the main disk's trash would be a copy.
- **No versions.** A file replaced on a disk puts the old one in the disk's trash, under its own name, for
  30 days. Ground rule 1 holds without keeping versions of an 8 TB disk.
- **A disk that is away** refuses every change with a message that says so, before anything is sent.
- **Across disks** (or between a disk and KeptBox's own): copy, compare, then the original goes to its
  trash. Never deleted before the copy is checked.

**Hashing.** Files on disks are not hashed in the background: an 8 TB disk would be read whole, for days,
and may be unplugged meanwhile. A file gets its hash when it is uploaded, or when it is copied or moved and
compared. What needs a hash (duplicates in Clean up) passes over disk files without one. Listing a big disk
the first time takes the walk only.

**Backups.** Files on disks are not in KeptBox's nightly backup, and the apps say so. A disk may be a backup
place too, but a backup place may not be inside an attached folder, nor an attached folder inside a backup
place: the scanner would list the backup.

**The apps** show disks only when there is more than one, KeptBox's own included. Web: the disks in the side
menu, a disk button beside "My files", the path starting with the disk. App: tabs in My files, swiped like
Photos' tabs, with a down arrow at their end for the full list; on Home a deck of cards whose disk-bound parts
(space, "On your server", the trash) follow the disk in front; one current disk for Home and My files.

**The phone's backup** may go to a folder on a disk the person writes to. While the disk is away it waits.
Free up space does not delete a photo whose only copy on the server is on a disk.

## Consequences

- Windows' changes are seen at the next scan: the WSL mount of a Windows drive tells nothing as it changes.
- A Windows-side rename looks like a delete and an add when the inode changes, as for any outside change.
- WSL does not mount a drive plugged in after it started. The disk shows as away until it is mounted
  (`sudo mount -t drvfs E: /mnt/e`); the install guide says so. Not tried here: no WSL on this machine.
- A member who only reads a shared-layout disk sees all of it; a narrower share is a shared folder inside it.

## Not yet

- **Moving across disks in the background.** A move to another disk is done while the request waits (the
  server has no write timeout, so a big one is not cut off), one file at a time outside the write lock;
  the apps show it as any move. A move of many gigabytes keeps the page waiting until it is done.
- WebDAV's uploads wait in the data folder and are copied to a disk at the end.
- Deleting an account leaves its items in a disk's trash on that disk.

## Tested

Drive tests on a disk in a temporary folder: an upload to a disk waits on the disk and is renamed into place;
who added a file counts it, what was there before counts for nobody; KeptBox's folder is never listed; the
disk's files stay unhashed; a move across disks (a file out of a disk, a folder onto one) copies,
compares and puts the original in its own trash, a copy that does not read back the same removes nothing
and takes a half-made folder back, and a move onto a disk keeps to its limit and to its being away; the trash, restore (to the disk's top when its folder is gone) and emptying on the
disk; a replaced file in the disk's trash, no version, restored beside the new one; a disk away refuses an
upload, a delete and a new folder, makes nothing on the mount point, and a `.keptbox` left there does not make
it look present; the disk itself is not renamed, moved or deleted; a limit for everyone and a person's own
above it, KeptBox's quota not counting; a read-only disk unchanged byte for byte; a folder each, nobody seeing
another's, a person taken away keeping their folder; a shared disk reached as a member, reading or writing
as chosen, not listed as shared, taken away from one and from everyone with the disk unchanged; a new disk
left out of Photos unless chosen. The older form of attaching (one person, reading) still passes its API
test. Eighteen guards were each broken once and each failed a test: the away check, the read-only check, the
disk itself, the disk's trash, the limit, the shared listing, the members' rights, KeptBox's folder not
counting as the disk, the check before anything is made for the trash, a replaced file to the trash, uploads
waiting on the disk, the unhashed mark, Photos, and for moves the comparison, the check of where it goes,
its room, taking a half copy back, and sending a move across disks that way at all. Not tried on a real NTFS disk, nor on WSL.

*No link is followed on an attached disk, and room there is held, since 2026-12-13: [ADR 0062](0062-what-the-review-before-the-release-changed.md).*

*A new disk is shown before the account is looked through, since 2026-12-24: its folder is there as soon as it is attached, and fills while it is
listed. A folder on a disk goes back to a date from what is in the disk's trash: [ADR 0022](0022-going-back-to-a-date.md).*
