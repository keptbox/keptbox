# ADR 0063: Files on demand on Linux

Status: accepted · 2026-12-15. Builds on ADR 0002, 0033, 0045 and 0046.

## What the person sees

In the window, choose **Files on demand** for one kept folder. It starts off, including
for every folder already kept. Switching it on leaves the files here alone. The first
listing of a new folder brings names, sizes and dates. Opening a file brings its bytes.
A preview, an indexer or a backup program can open a file too.

The window and Dolphin's KeptBox menu offer **Keep on this device** and **Free up space**
for a file or a whole folder. A folder's choice covers new files too. A choice inside
it can differ. Dolphin shows a cloud for **Online only**. A folder with files still
online needs a connection to open them all. Turning the feature off brings the missing
files on the next passes.

## Options

* A small file with an extra suffix costs little. A Dolphin action or an association
  could replace it with the real file. Scripts, editors and backups see the wrong name
  or copy the stub. Two real names can collide with the convention. A sparse file with
  the right name is worse. A read can succeed with zeros. A watcher hears of the open
  too late to prevent it. Neither gives a safe offline error.
* A WebDAV location in Dolphin already lists and opens server files. It needs a
  connection and a program that understands the URL. A separate WebDAV mount adds
  another client, with its own cache and write rules. Neither shares our offline
  edits, conflict copies, pins or marks without another layer of work.
* A Linux FUSE file system lets ordinary programs use the same paths. It can answer
  a listing from metadata, wait on open and return an error if the bytes are missing.
  We have to serve file operations, manage mounts and test concurrent edits. There
  is an extra trip through the client for file operations. A slow download can hold
  up other work in that folder. The client must run to see online files.

## Decision

Use FUSE in the desktop process. Use github.com/hanwen/go-fuse/v2 v2.10.1
(New BSD, three clauses, compatible with AGPLv3). Go's standard library has no
FUSE server. This module handles the kernel protocol, file handles and the mount
helper in Go. It needs Linux's /dev/fuse and fusermount3 from fuse3. No new system
package or C headers. The module's tests use kylelemons/godebug and
moby/sys/mountinfo (both Apache 2.0). Their checksums go in go.sum.
Neither is linked into the client. Leave the folder alone and report a mount failure. Never
fall back to downloading the whole tree.

Open the real directory before mounting over it. The engine reaches it through
its open directory descriptor in /proc/self/fd. It never scans its own mount.
There is no move to a cache, even for a folder already full. On unmount the ordinary
files, including unsent changes, stay at the same paths. Do not put the program's
own settings under a mount. Close programs using the folder before changing modes.
After a crash a disconnected mount may need `fusermount3 -u`.

Keep directories on disk. In the saved base record which files live only on the
server, including their node, revision and hash. Write them in a separate
part of the state file. A client from before this change would otherwise treat
every missing copy as a request to delete the file. Absence of their bytes is normal,
even after a restart, a failed download or a switch back to full sync. An explicit
delete is different. Keep the existing deletion guard, journal and conflict rules.
Read the last listing and cached files offline. An uncached open can fail. Local
edits wait for a pass. An open keeps the copy until space is freed or the server
changes it. Save a replaced copy in local trash. Never prune unsent edits.

Only the mounting account gets access. Warn before enabling the view. Keep
`.keptbox` hidden while mounted. To recover a copy, close files, quit KeptBox
and show hidden files in the folder. Deleted and replaced files can still take
space in `.keptbox/trash`. Where hard links are unavailable, finish and sync
a safety copy before replacing a file. Refuse the replacement if the old file
is open or the copy fails.

Keep changes to the base under the engine lock. Reserve each affected path
and its parents against a conflicting operation. Let unrelated files open,
including online files, during server calls, transfers, state writes and copies
to trash. Keep state writes in order and include unfinished Free operations
in every snapshot. Defer edits made during a pass, Keep or Free to the next pass.
Cancel outstanding requests on exit. A truncate to zero needs no download.
Keep the base revision for conflict detection.
A local file keeps its inode through upload. An online name keeps its virtual
inode when downloaded.

Another disk inside the folder, mounted there or a btrfs subvolume, numbers its
files from the start again. The FUSE library takes two files of one number for one
file, so what was written to a file on the first disk went into a file on the
second. A file on another disk than the folder's own therefore gets a number made
of its disk and its inode (`diskNode.number`, 2026-12-30).

A listing has `.` and `..` like any other. KDE reads from `.` whether a folder may
be written to, and refused to paste into an empty one without it.

Download to a temporary file, check length and the server's hash when known,
then put it in place without replacing a new arrival. Keep ordinary permission
bits locally for the same node and verified bytes only. Never give a changed
download the execute bits of its predecessor.

Free only after checking the local bytes and the node, and asking
`POST /files/verify` for a fresh disk read. If it finds a different eligible
copy, also read and check the node the view will open. A missing or inconclusive
answer leaves the local file in place. Empty files stay here. Skip open files
and refuse links. Save the online state before removing bytes. A real local
file takes precedence after a crash. Report leftover copies in `.keptbox/free-*`
for inspection. They may contain unsent changes.

## Safety copies (amended in round 3)

Remove a safety copy automatically only when it matches the last synced
bytes, the same node is listed in the server trash and a fresh
`POST /files/verify` with `trashed: true` confirms that node, size and
SHA-256 from the server's disk. Check the local bytes again before removal.
A duplicate, a cached hash or a listing alone is insufficient. A server
without the `trashed` question refuses it (400) or answers about live files only, never with the
trashed node, so it leaves every copy in place.

Never automatically remove unsent changes or copies of unknown origin.
In **Folders**, show the count and size of local safety copies without
confirmed recovery on the server. **Show** lists the paths without exposing
the hidden folder through FUSE. **Remove** asks for confirmation and applies
only to the files shown. Refuse changed or open files. Keep interrupted
`free-*` files separate for recovery.

## Tests

Run the engine and the file operations against the real server in process. Count
content requests. Cover listings, opens, changed revisions, broken transfers,
offline restarts, edits, freeing, pins, switching modes and the socket. Exercise
the mount through ordinary file calls too where /dev/fuse works. On KDE, try the
overlay and both actions with the plugins from ADR 0046 and an editor.
