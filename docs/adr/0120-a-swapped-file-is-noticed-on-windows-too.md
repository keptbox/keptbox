# ADR 0120: A file swapped for one of the same size and date is noticed on Windows too

- Status: accepted
- Date: 2026-12-29
- Builds on: [ADR 0033](0033-desktop-client-in-go.md), [ADR 0086](0086-the-desktop-program-on-windows.md)

## Context

The desktop program does not read every file on each pass. A file whose size and date are as they were is believed to be the same. Programs can set a
file's date: copying keeps it, and so does unpacking an archive. A file in the place of another, as big and with the same date, looked the same.

On Linux and macOS the program also compares when anything of the file last changed (*ctime*), which the system notes by itself. Windows notes it as well,
as *ChangeTime*. Go reads it with each listing and leaves it out, so there only size and date counted: the server kept the old content, both for
folders kept in sync and for those that are only backed up.

## Decision

**The time comes from a listing of the folder.** `winfs.ChangeTimes` asks Windows for it folder by folder while the tree is walked (`FileFullDirectoryInfo`). No file is
opened for it. A folder that cannot be listed this way, and a disk that does not note it (FAT, exFAT), goes by size and date as before.

**Only whether a file is read again depends on it.** The last look before a file is replaced or renamed here goes by size and date on Windows, as before: what a listing says and what
the file itself says need not agree there in every moment, and a file with two names would then never be synced.

**A file whose content is not here is left out of it.** OneDrive's *Free up space* takes the content away and changes this time. Reading the file for that would bring it back.

**What an older version wrote down is completed.** An entry without this time gets it in the next pass, on every system. If the file changed more than an hour after it was last read, it is
read once more: that finds files that were swapped before the update. The hour is there as a downloaded file counts as read from the moment its download began.

## Considered

- *Asking for each file by itself*: one open per file and pass, a hundred thousand for a big folder.
- *Reading everything once after the update*: hours of work for a big folder, for the few files whose time tells that they have to be read.
- *Comparing the file's number (its index on the disk)*: finds another file in its place, not the same file written over.

## Consequences

- Whatever touches a file without changing it (its rights, its marks, a new name) has it read once more. Nothing is sent when the content is the same. Linux and macOS have always done so.
- Tried in Wine and with entries as an older version leaves them. Not yet tried on a real NTFS disk.
