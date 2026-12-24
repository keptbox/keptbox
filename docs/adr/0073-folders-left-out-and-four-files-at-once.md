# ADR 0073: Folders left out on a computer, and four files at once

Status: accepted · 2026-12-23. Builds on ADR 0033, 0045 and 0072.

## Context

A kept folder came whole or not at all. Files on demand (ADR 0063) helps with little space, on Linux only. And a pass moved one
file at a time: with thousands of small files the line stood idle while each waited for the server's answers.

## Decision

**A folder of the server's can be left out on this computer.** The choice is in the settings of this computer alone, by the
folder's node: renamed or moved on the server, it stays left out. The person ticks folders in a tree, when a folder is added (nothing
of the others ever comes) or later.

**Left out while it is here, it leaves**, and this is the part that removes files:

- What is new or changed here is sent first, as always. A conflict keeps both on the server.
- A file goes only after its bytes here were read, the server has just read the same bytes from its own disk (the check
  of ADR 0063; where many files have one size, they are downloaded and compared instead), and what was moved out of the way was read once more. If any of
  this fails the file stays and the window says so.
- The state forgets the files, on the disk, before they go. While a folder is leaving, a file missing here is never a deletion. A folder
  no longer left out is compared as if for the first time. So neither a power cut nor a change of mind can turn "not here" into "delete there".
- What the server never had (links, temporary files) stays, and its folder with it.

**When it has left, its place is not touched.** Something new here under its name is not sent, removed or mixed with the server's
folder; the window says to give it another name. Deleting or renaming the folder around it here does not delete it on the server: that
folder comes back, empty but for it.

**With files on demand there is nothing to leave out**: turning it on clears the list, and all of it is shown.

**Four files go at once.** New files, sent or brought, go beside the pass; folders, changed files, conflicts, renames and
deletions stay in it, in their order, and deletions wait for all of the rest. What the engine knows stays behind one lock, let go only while waiting for the network
or reading a file, as files on demand already does. Disk space is counted for all of them together, and so are the speed limits. A pass that is stopped waits for its files to let go.

## What this costs

- The server reads every file that leaves from its disk: a large folder takes a while to go.
- Files directly in the kept folder always come; only folders can be left out.
- A file moved here into the place of a folder that was left out is not synced there, and goes to the server's trash from where it was. The file here stays.
- An older version of the program does not know the list and brings everything.
- Still missing: packages for Windows and macOS.
