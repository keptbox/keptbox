# 0135: The last of the room on a full disk

Date: 2026-12-30. Status: accepted. Builds on ADR 0025.

## What was wrong

KeptBox refuses uploads while less than 512 MB is free, so a disk that is full to the last block was filled by something else: a log, a container, a copy made by hand. A file of 64 MB is kept for that and given up when less
than 32 MB is free, so that people can sign in and delete something. The program that fills the disk goes on in that moment and takes the 64 MB as well.

In a small virtual machine with another program that writes until nothing goes any more: nobody could sign in or delete (507 for each), and a server that was started again did not start, or started and refused every
sign-in. The one way left was to make room on the server by hand. A disk with less than 1 GB free had nothing set aside at all.

## Decision

- There are two pieces: `.kept/reserve` (64 MB, as before) and `.kept/reserve-last` (16 MB). The first goes as before. The last goes only when a change somebody asked for could not be written and there still is no room
  (`ReleaseBallast(asked)`). That request is answered with "the disk is full"; the next one goes through.
- A start on a full disk gives up one piece before the database is opened (`RoomToStart`), the first there is.
- The last piece is set aside from 256 MB free on, so a small disk has one too. Both are set aside again once there is room.

### A folder that may hold only so much

A NAS can give a shared folder a quota. The numbers of the disk say nothing of it, and SQLite calls the end of it a fault of the disk ("disk I/O error"). In the virtual machine, with 400 MB for the data folder on btrfs, the
server said that the disk was away, started again, and then did not start any more.

- After such an error, and at a start, the server writes 1 MB in its own folder to see whether it goes (`takesNothing`). When it does not, that is a full disk and handled as one.
- What somebody sends does not get the room that is given up (`giveRoom`): a phone that backs up its photos took both pieces before a person could sign in. Uploads are refused until there are 256 MB again, which the file system
  is asked for without writing them (`isTight`, `hasRoom`). One that cannot be asked is taken at the word of its numbers.
- What was given up is set aside again within a minute of somebody using the server, not at the next hourly round, and only where twice as much stays free.
- A server that finds no room at a start and has nothing left to give up says so, and names the quota.

## Consequences

- 80 MB of the disk are kept, not 64.
- A program that never stops writing takes the last piece too, some moments after it was given up. KeptBox cannot help that.

## Checks

`storage_test.go`, red before. The virtual machine on ext4, btrfs and XFS: the disk filled while the server runs and while it is off, twice in a row; signing in, changing the password, deleting, emptying the trash, and the plug
pulled after it. What was said yes to was there. On a btrfs that is full to the last block, files deleted in the last seconds before the power went were there again: nothing was lost by it, and they can be deleted again.
