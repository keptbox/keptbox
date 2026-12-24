# ADR 0004: Changes made outside KeptBox

Status: accepted · 2026-11-05. When scans happen has changed: [ADR 0096](0096-watching-instead-of-looking.md).

## Context

Files are stored as plain files (ADR 0001). People will copy files onto the server
directly, over SMB, with rsync or in a file manager. Nextcloud ignores such changes until
an admin runs `occ files:scan`, and other products refuse to support it at all. If
KeptBox mishandles it, it loses track of files, or, worse, forgets files that only
looked missing.

## Decision

A **scanner** reconciles each user's folder (`files/<username>/`) with the database:

- **When:** at startup, every `KEPT_SCAN_INTERVAL` (default 15 min), and 2 seconds
  after the file system reports a change (inotify via fsnotify, `KEPT_WATCH`). Network
  file systems mounted from elsewhere do not report changes, so the timer covers them.
  If the inotify watch limit is reached, the scanner logs it once and relies on the timer.
- **Disk identity:** for every node KeptBox records the inode and the modification time
  (ns) it last saw (`disk_ino`, `disk_mtime`, migration 0003). KeptBox's own writes
  record them too, so scans see no difference and stay quiet.
- **Added** files and folders are indexed. Their content hash is computed in the
  background. The hash is checked against size, mtime and inode before and after
  hashing, so a file being written is never hashed half-way.
- **Changed** files (size, mtime or inode differ) get a new revision. Their hash is cleared
  and recomputed. The previous content cannot be kept, because it was overwritten outside
  KeptBox.
- **Moved or renamed** items keep their identity. A tracked item that disappeared and an
  untracked one that appeared with the same inode are the same item. This includes
  everything inside folders that disappeared, matched at any depth of newly appearing
  folders. Sync clients see a move, not a delete followed by a create.
- **Removed** items are dropped from the database (`purge` in the journal).
- **Two-phase application:** a scan walks without the write lock, then re-checks every
  step under the lock right before applying it. Applying never overrides a change
  KeptBox made in the meantime.

Safety rules:

1. If a user's folder is missing (storage not mounted), nothing is changed for that user.
2. Removals are withheld and logged when they would affect more than 25 % of a user's
   items (once more than 50 are affected), or all of them.
3. Symbolic links, devices and sockets are never indexed. Every disk operation below
   `files/` (reading, uploading, replacing, creating folders, renaming, trashing, the
   scanner's listing and hashing) resolves its path inside an `os.Root` opened at
   `files/<username>/`, so a link that leads out of the user's folder is refused, at any
   depth: someone who can change their folder outside KeptBox cannot swap a tracked
   folder for a link to another account's folder, the database or the rest of the
   server. A link in place of a tracked file is refused even inside the folder. Renames
   are made relative to the two opened parent folders with `renameat2(RENAME_NOREPLACE)`
   on Linux, so they cannot replace something that appeared at the last moment. (Until
   the security review of 2026-11-05 only the last part of a path was checked, and only
   for downloads: reads, writes and deletes went through a swapped-in folder link.)
4. Names that are invalid on other platforms, not in NFC, or that collide by case are
   reported in the log, never renamed. OS clutter (`.DS_Store`, `Thumbs.db`, `._*`,
   office lock files) is ignored.

## Consequences

- Every scan triggered by a change walks the user's whole tree. Measured: 20,200 items
  are indexed in 2.3 s on first sight, and a rescan with nothing changed takes 0.2 s.
  Resolving paths safely (rule 3) costs some system calls: on the same machine, 2.5 s →
  2.7 s for the first scan and 0.19 s → 0.26 s for a rescan (2026-11-05).
  Very large trees can later scan only the folders that reported changes.
- On platforms without inodes (Windows servers), outside moves are seen as delete plus
  create.
- Reporting skipped items in the admin panel, not only in the log, is future work.

*What KeptBox itself had moved when it stopped is looked for before it counts as missing, since 2026-12-13: [ADR 0062](0062-what-the-review-before-the-release-changed.md).*
