# ADR 0035: Backups to a disk, each night at an hour

Status: accepted · 2026-11-16. Changes ADR 0027 and ADR 0031.

## Context

Backups should go to a disk the server has, chosen from a
list, each night, new and changed files only. Most of it was there: a plain copy
(ADR 0019) is ordinary files that open without KeptBox, only what changed is copied, what was deleted or
replaced stays in `.deleted/` for 30 days, and an unmounted disk is not written to. What was missing was
the list of disks and the hour; and the way Google Drive was set up from the web app had to go.

## Decision

- **Disks are offered.** When an administrator adds a backup place, the mount points below the allowed
  roots (`KEPT_DISK_ROOTS`) come first, with their free space, from `/proc/self/mountinfo`. What only
  the system has (proc, tmpfs, overlay and the like) and the disk of the data folder are left out. A
  folder can still be chosen below the roots as before.
- **Each night at an hour.** Backups run when they have not run since the chosen hour last came, in the
  server's own time; 03:00 unless the administrator chooses another, kept in `server_settings`. A run
  that failed still comes back within the hour; one a person stopped waits for the next night.
- **Connecting Google Drive from the web app goes.** Places already made through it stay as rclone places; "Another
  cloud" stays for whoever set up rclone on the server.

## Consequences

- A disk mounted outside the allowed roots is not offered; whoever runs the server decides the roots.
- On a server whose clock is UTC the hour is UTC.
