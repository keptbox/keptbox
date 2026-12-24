# ADR 0090: The sync program can keep a folder on another disk of the server

Status: accepted · 2026-12-24. Brings ADR 0044 (disks) to the desktop program.

## Context

A server can have more disks than the one with KeptBox's own files (ADR 0044). The web and the phone show them beside My files, each a place of its
own. The desktop program knew nothing of them: a folder of the computer always went to My files, and the disks' folders were listed among My files'
without a word about what they were.

## Decision

**The page to choose folders asks which disk, when there is more than one.** My files and each disk are listed with the room left there, whose it is
when somebody else shares it, and whether it is connected. One that is away, or that the person may only read, is shown and cannot be chosen. The
computer's own folder is made on the disk chosen, and the folders to pick from are those of that disk. A server without other disks asks nothing.
Until the server has said which disks it has, nothing starts: a folder must not go to a place nobody chose.

**All of My files does not bring the disks with it.** Their folders are left on the server at first, and can be ticked: a disk may be many times larger
than the computer.

**A disk that is away changes nothing on either side.** The program asks for the disks before it looks at a folder that is on one. When it is not
connected, the folder waits and one sentence says why. An empty mount point is never taken for "all deleted". What changed on the computer meanwhile
goes when the disk is back.

**A folder on a disk that is in somebody else's files is listed again each minute.** The person's own list of changes does not have what others
do there. A listing that takes long holds twenty times as long as it took.

## Consequences

- A folder kept already stays where it is. To move it to another disk, stop syncing it and add it again.
- What another person changes on a shared disk arrives within about a minute, not within seconds.
- At most one small request more at each look.
