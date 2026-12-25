# ADR 0052: Lists and pictures at once

Status: accepted · 2026-12-08

## Context

In a large library, with a phone always sending to it, "All audio" took ten seconds to open, 180 archives three, and after
scrolling, the photos stayed blurred for up to two minutes, in the app and on the site. The goal: every list opens within a second, and goes on as one scrolls, everywhere,
without having to name each place.

What was slow, measured with 150,000 files:

- Each list by kind walked all files of all folders, joined and sorted them, and then picked the kind in Go (2 to 2.5 s, whatever the kind).
- Scaling a 12 megapixel photo took 1.5 s, one at a time, and the server rested as long as it worked. Looking for photos still to prepare read whole tables every few seconds.
- The site asked for pictures of 512 and 1024, the server prepares 768 and 2048: each was made while one looked.
- The phone fetched pictures in the order they were asked for, and never dropped any: after a long scroll the ones on screen came last.
- On the site, each file that arrived anywhere loaded the whole photo list again, several times at once, and put the person back at the top.

## Decision

**Lists (server).** The database works out a file's kind itself (a generated column), and has an index for each order with the folder in it. A list walks the folders only
and reads the files from the index, as many as asked for, merging the parts. The rules on who sees what (the vault, folders left out, the trash, other disks) stay in one place,
and a test compares the result with going through everything by hand, on random libraries. JSON is sent compressed. A list that takes over a second is written in the log.

**Lists (app and site).** The first part is small (300) and shown at once. Files, kinds and the clean-up list fetch the next part when the end comes near; photos, albums and people go on by themselves,
since the handle for the years needs all of them, and are drawn again only when they have doubled. Photos and videos together show nothing older than the last of a kind still
coming, so nothing is put in above what one looks at. When files change, what is there stays until the new list is whole, one load at a time, with a rest in between.

**Pictures (server).** A faster way to scale. Several at once, by the machine's cores and memory. Who looks goes before what is prepared ahead, the last asked for first; every fourth place goes to the one that has waited
longest, so nobody waits for ever. A request that was given up leaves the line. A picture already made is sent without opening the original, after the same check of who may see it.

**Pictures (app and site).** Both ask for the sizes the server has ready. The app has its own line: what is on screen, the last asked for first, then what comes next with at most half of the places. What was scrolled past leaves,
and gives up its connection if someone else waits. Only an answer that is a picture is kept.

## What this costs

Migration 0040 adds columns and indexes to the files' table: 4 seconds at the first start and 80 MB of database for 150,000 files. Each write of a file updates more
indexes.

Not chosen: a cache of ready lists, which would have to be right after every change; and pages by number, where a big list could not be scrolled through.

## Later: small questions of a big table (2026-12-25)

A review of what grows with the library found answers that read every file of the server to say something about a few: the size of a small folder (64 ms with 200,000 files, now
0.5), what a person has on a disk, whether an item is in a shared folder. SQLite had begun with all the files and looked for each among the few. Each now begins with the few
(`CROSS JOIN`, as the lists do). Which old versions share a stored content has an index of its own (migration 0058), since everything that writes waits while it is asked.

A search with filters asked for pages of 2,000, each time sorting all the files, and gave up after 50,000: with a filter nothing passed, 25 passes. It is one question now: the
folders that show, the kind, the endings and the size are all part of it, and there is no point at which it gives up.

`TestNothingCommonReadsEveryFile` listens to the very statements these ask and has SQLite say how it would go about each, with its tables counted and not; a search is compared with
going through everything by hand. Some still read every file, on purpose: totals of an account, and work done once a night.
