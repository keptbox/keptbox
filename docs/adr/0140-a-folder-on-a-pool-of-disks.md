# ADR 0140: A folder on a pool of disks is known by what is in it

Status: accepted · 2026-12-31. For 0.10.10.

## Context

KeptBox knows a file or a folder that was moved outside it by its number on the disk (its inode). A pool that shows several disks as one (Unraid's shares, mergerfs) has no number of its own to give to a folder, which
is on all of its disks at once. mergerfs makes one from where the folder is; others give one for as long as the pool is mounted. So a folder that is moved there has another number, and what comes in its place can have the old one.

The tests of the files, run on a real mergerfs, showed what follows from that:

- A folder renamed or moved outside KeptBox was a new one. Its files stayed the same, for they have the numbers of their disk, but its shares, its links and its star were gone.
- When the server stopped just after it had put a folder in the trash and another had come in its place, the new one was taken for the old one, and what was in the old one could not be found in the trash.
- When it stopped just after a folder had come back from the trash, that was a new folder, and an entry stayed in the trash that opened to nothing.
- A folder moved out of the files and attached as a disk was a new one.

## Decision

On a pool, and only there, a folder that is new and one that is gone from its place are the same when **everything that was in the one is in the other, and nothing else**: files by their number, size and time, folders in it by the same
rule. An empty folder is known by its name when the folder around it is known, and else by its time (a program makes many in the same moment). A folder with something in it that is not listed (a link, a name that cannot be read) is not matched, as nobody knows whether the other had that too. With less it may be another folder that only got some of its files. So a folder that was moved and
in which something was added or taken away before the next look is a new one there; its files stay the same.

A folder in the trash under the ID of one that seems to be in its place says that the one in its place is another. A folder that comes back from the trash is known by its time and by what is in it.

Whether a folder is on a pool is what the kernel says of the mount. Everywhere else nothing changes: there a number is a folder's own, and one with another number is another folder, whatever is in it.

## Known limits

- Two folders that swap their names between two looks keep their IDs with the names, on a pool as on any disk: what is at a place is the folder of that place. Their files keep their own.
- An empty folder that is moved out of the files and attached as a disk is a new one.
- An account whose folder is empty on a pool can be deleted, also when it is empty because one of the pool's disks is missing: the number cannot tell the two apart, and an account emptied by hand must be able to go. The files on
  the missing disk stay there.
- When one of the pool's disks goes in the moment in which the server starts, an empty folder left in the place of the data is taken for the data folder for the same reason. The server stops as it cannot open its database there, makes
  no new one, and leaves an empty `files` folder behind (`TestADiskThatGoesWhileTheServerStarts` fails on a pool). A pool that goes as a whole is noticed as everywhere.
- Unraid's own file system (shfs) was not tried; the rule needs nothing of it but that files keep their numbers. Where they do not, it is as before: a moved folder is a new one.

## Tests

`server/internal/drive/pool_test.go`, on an ordinary disk with the numbers changed to what they would be. All tests of `internal/drive` were run on a mergerfs 2.42 pool of two folders as well. Four fail there, as they
ask for more than this rule gives or than the pool can hold: a folder renamed after a file was moved out of it, and one to which something was added after it was renamed (`TestScanFollowsMovesByInode`, a part of
`TestWhatWasMovedOnTheDiskIsTheSame`: a new folder, the same files), the account's own folder (`TestAnAccountIsNotDeletedWhileItsFolderIsAway`, one of the limits), and folders laid deeper than the pool can open
(`TestAZipGoesOnPastANameTooLongForIt`).

Corrected on 2026-12-31, before it was in any version: an empty folder in one that was moved was looked for by its time alone, and with another empty one of that time gone as well, neither it nor the folder around it was recognised. Seen on
the test machine, whose files have times 4 ms apart, in one of a hundred runs; `TestAnEmptyFolderInAMovedOneIsNotAnotherOfTheSameTime` shows it every time.
