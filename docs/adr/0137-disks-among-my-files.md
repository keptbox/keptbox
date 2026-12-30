# 0137: Disks among my files

Date: 2026-12-30. Status: accepted. Adds a choice to ADR 0044, which stays the default.

## Context

Attached disks have a place of their own since ADR 0044: at the end of the browser's side menu and behind a button in My files, and as tabs in the app. Someone who attaches the shares of a NAS keeps all their files on
them. For them the disks are "my files", and below Archives in the menu is the wrong place.

ADR 0014 gave reasons to keep disks apart: names would clash, and a disk that goes away looks like half a folder vanishing. Both are about merging what is *in* the disks. A disk as one folder among others has neither
problem: its name is unique there already, and it stays in the list while the disk is away, saying so.

## Decision

- **A choice, "Show disks in My files", in the ⋮ of My files**, beside "Show hidden files", and only where there are disks. Off until someone ticks it, so nothing changes for those who like it as it is. It is kept in the
  browser and on the phone, as the other choices of how files look are, so each person and each device has its own.
- **Chosen**, the disks are folders of My files with a disk's mark, above all others whatever the order is. Someone who has them there keeps their files on them, and sorted among the folders, newest first as the app
  begins, they ended up at the bottom. "Show first" in the sort menu has a tick for them, on until it is taken away; then they are sorted among the others. It is only there where disks are in the list. In the browser they stand under My files in the side menu, where they fold away, and are gone from its end. The disk button and
  the app's tabs go, and the path starts at My files.
- **A disk that someone else let you into** is among them too, though its folder lies in the owner's files.
- **A disk is opened, never chosen.** It has no box, Select all and a box drawn round it pass it over, and its menu has only what does not change it. The server refuses to rename, move or delete a disk in any case
  (`disk_itself`); this way nobody is led to try. The same now holds in the browser for a shared folder kept in My files: chosen alone, it had a bar of buttons that did nothing.
- Something can be dropped on a disk, as on any folder. Where a folder is chosen (Move to…), My files and the disks stay side by side in both looks.
- Home in the app keeps its cards of the disks: they say how much room each has.

## Not done

- One setting for the whole account. The look of files is chosen per device everywhere else.
- Disks inside a folder of My files. A disk is still at the top.

## Tested

`web/e2e/disks-inside.spec.ts`: the menu and the list before and after, kept over a reload, first or among the others, folding, the path, all four ways of choosing passing a disk over and no request sent, dropping onto a disk, someone else's disk,
and back. `mobile/test/disks_test.dart`: the choice, first or among the others, the marks, what a disk says while it is away, the menu, choosing. Not tried with many disks on a real NAS.
