# ADR 0106: A folder on a computer can be only backed up

Status: accepted · 2026-12-25.

## Context

A kept folder has gone both ways since the desktop program exists: what is deleted on the computer goes to the trash on the server, and what is deleted on the server goes from the computer.
For files that somebody works on from two computers that is right. For the Desktop, Documents and Pictures of one computer many people expect a backup: clearing the computer must not clear the
server, and nobody wants files from there to turn up on their desktop.

## Decision

For each kept folder there is one question, *How should this folder work?*, with two answers. It is asked when the folder is added and can be changed under it.

| What happens | Keep both the same | Back up only |
|---|---|---|
| New or changed on the computer | goes to the server | goes to the server, a new version of what was there |
| Deleted on the computer | goes to the trash on the server | stays on the server |
| New or changed on the server | comes to the computer | does not come |
| Deleted on the server | goes from the computer | stays on the computer |

A folder that is added goes both ways unless answered otherwise, as before. The computer's own folders are only backed up unless answered otherwise. Folders kept already stay as they are.

**The backup has a pass of its own** (`backup.go`). The pass that goes both ways decides in many places whether a file is to be deleted or written over. A switch in each of them would be one
forgotten place away from a lost file. The backup's pass has no code that writes in the folder or takes anything away on the server, so it cannot.

- *Deleted there, not sent again.* What the person deletes on the server would be back within seconds otherwise. It goes again when it changes here, as on the phone. It has no mark in the file
  manager, because it is only on the computer.
- *Changed on both sides.* The computer's goes on top. The server's stays in the versions of the file. There is no conflict copy: it would have to be written here.
- *Renamed or moved there.* A file is known by its node, so its changes go to where it is now. The same holds for what is new in a folder that was renamed there.
- *Renamed here.* It is renamed there, but only when it is surely the same: its bytes, or for a folder those of a file in it, the smallest that looks the same. Disks give the identity of a deleted file to the next
  new one, and the deleted one is to stay under its own name.
- *A name that is taken there* by something else (a file deleted here, then a folder made with its name; or another folder of this computer that was renamed there): the new one gets a number there, and is known by its node from then on.
- *The server went back in time.* What it lost is sent again. What the person had deleted there is not.
- A change on the server alone makes no pass. A pass with nothing to send does not list the server, but once an hour when something changed there, so that the marks stay true. That the folder
  itself is gone there is noticed in the next pass.

- *Names are compared as the server does.* "Photos" and "photos" are one there. Two of them here get two names there, and a folder that is there in other letters is used, not made again.
- *Files that cannot be written here* (a folder that is only for reading) are backed up too. The program's own `.keptbox` folder is not needed for that.
- *What the server answers is looked at.* A file or folder that it says it made, and that has another name, place or content than what was sent, is not written down as sent.
- What ADR 0108 says of the server's journal, of whole listings and of a link in the folder's place holds here too.

**Changing the answer deletes nothing.** From a backup to both ways, only what is the same on both sides at that moment is taken as known. Everything else is put together as at the first pass: what is
on one side only goes to the other, and of a file that differs both are kept. The other way there is nothing to do. The change is written in the
folder's state at once, not with the next pass, so that changing it back before one was made deletes nothing either.

**An older version of the program** knows no such folder and would keep it in sync, with all its deletions. So the state of a backup has another shape, which an older version refuses to read. An
older version also drops the answer from the settings; the state still says it, and the settings get it back.

## Not done

- The third way, only from the server to the computer. Nobody asked for it.
- With files on demand. There the folder is a view of the server, so there is nothing to back up.
- Deleting old files on the server after a time. The trash and the versions have their own rules, and a backup that shrinks by itself is the surprise this is to avoid.
