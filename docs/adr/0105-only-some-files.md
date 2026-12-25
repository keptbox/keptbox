# ADR 0105: Only some files go, and photos can be sorted by date

Status: accepted · 2026-12-25.

## Context

A person who has their old photos elsewhere wants the phone to send new ones only, and to find them on the server in folders by year and month (issue #3). On a computer, a folder of music may hold
covers and lists that nobody needs on the server, a folder of code holds `.git`. Leaving sub-folders out (ADR 0073) does not help there: it goes by place, not by kind.

A rule of what goes can lose files when it is changed later: a sync that no longer sees a file may take it for deleted.

## Decision

**On the phone** each photo has the time it was taken. Two choices, for photos and videos together:

- *From a date on.* An older one that never went is not sent, nor counted as missing. One that went before stays on the server. One that went and was edited since goes again, however old it is, and one
  that the person sends by hand always goes.
  The time is the phone's. For a photo whose date Android cannot read (an old one that was copied to the phone) that is the time of its file, or the day it came if the file is no older: such a one
  goes, rather than stay behind without a word.
  Each other folder of the phone that is backed up has such a date of its own; there it is the day a file was last changed. It has no folders by date: its files lie on the server as they do on the
  phone, or a changed file would not find the one it replaces.
- *Folders*: all in the album's folder, `2026`, or `2026/12` in it. For a
  photo it is what the camera wrote into it, as the server's Photos page has it, or else the phone's. A photo is known by its content, so what went before under another
  choice is found where it is and is not sent twice.

**On a computer** each kept folder has a choice: every file, only some, or all but some, by kind (photos, videos, music, documents: the same lists as on the server's pages) or by the end of the name,
and hidden files or not. What is not synced is *left aside*: for the sync it is as if it were not there, on this computer and on the server.

- It is never sent, brought, changed or deleted. Nothing is written over it either.
- Before a pass looks at anything, what the last ones knew of the files left aside is forgotten, and that is saved. So a file missing on one side is no deletion on the other, also when the
  server could not be reached in between.
- A choice taken back puts both sides together as the first pass does: the same content is joined, two versions are both kept, nothing is removed.
- A folder is made on the other side only for a file that is synced, or when it is empty here too. A folder deleted on one side stays on the other while something left aside is in it. Nobody is asked
  about it.
- A renamed folder takes along what is left aside in it. A file renamed so that the choice no longer holds it has left the synced files: its copy goes to the trash of the other side, as when it is moved out of the
  folder.
- What Windows and macOS hide by a mark of their own counts as hidden. A link in the place of a folder is never taken for a deleted folder.
- Files on demand shows every name and downloads none by itself, so there is no choice to make there.

The program's state is not changed. An older version of the program does not know the choice, and compares all of it again as at the first pass.

## Not done

- Rules by size, by age or by pattern. Kinds and endings are what people asked for, and each rule more is one more way to wonder where a file is.
- Sorting by date on a computer: a kept folder is the same on both sides, so it would move the person's own files.
- Moving what went before into the new folders.
