# ADR 0080: Backing up and taking pictures straight into what is shared

2026-12-23

## Context

Two people with a folder or an album together had to put a picture among their own files first and move it after. A folder somebody else shares
is under Shared with me, outside My files, and every place a backup could go to was a path below My files.

## Decision

**A place may be a shared folder, kept by its id.** What a member may see of its path begins at the shared folder, so a path cannot name it. It is
kept as text beside the paths, `shared:ID:name`, the name only to be read. The folder chooser has **Shared with me** as a place of its own where
that can work: for a photo album, a watched folder, what another app shares, and the + menu. Only folders where the person may add are there,
and for a watched folder only where they may also edit, because a changed file replaces the older one. Moving is not offered: it would change
whose file it is (ADR 0018).

**What is among one's own files is sent all the same.** A backup does not send what the server has anywhere (ADR 0065). In a shared folder that
would keep the picture from the others, so only a file of that name with the same bytes in that very folder counts. For this the members of a
shared folder may ask for a file's SHA-256; they can read the file anyway.

**A watched folder goes into a folder of its own name there**, not among what others put, as it replaces files by name.

**When the folder is no longer shared, its backup waits and says so.** Nothing goes to another place instead, nothing is forgotten, and the other
albums and folders go on.

**The locked folder stays apart.** A photo that is locked keeps going to one's own files, whatever its album is set to. One locked while it was
on its way into a shared folder is put in the trash there, as what belongs to somebody else cannot be locked.

**The + menu says where things go**, on top: the page one is on, which is always the one chosen at first, the last three places used, the shared
ones, and any other. Nothing lands with others without a tap that says so. For an album a picture goes to the Camera folder of one's own files and
from there into the album, as an album holds what belongs to its people (ADR 0034). That is written down with the upload, so it still
happens when the app ends in between.

## What this costs

Files in a shared folder belong to its owner and count for the owner's space. A picture that is in one's own files and in a shared folder is
there twice. Free up space does not count a copy in somebody else's folder as a safe one.
