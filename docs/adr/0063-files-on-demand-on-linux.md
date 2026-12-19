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

Serialize changes with the pass. Download to a temporary file, check length and
the server's hash when known, then put it in place without replacing a new arrival.
Free only after reading the actual bytes and asking the server again for a matching
hash. Skip open files and refuse links. Save the online state before removing bytes.
A crash between the two leaves a real file, which takes precedence.

## Tests

Run the engine and the file operations against the real server in process. Count
content requests. Cover listings, opens, changed revisions, broken transfers,
offline restarts, edits, freeing, pins, switching modes and the socket. Exercise
the mount through ordinary file calls too where /dev/fuse works. On KDE, try the
overlay and both actions with the plugins from ADR 0046 and an editor.
