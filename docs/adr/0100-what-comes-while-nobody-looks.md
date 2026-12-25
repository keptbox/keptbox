# ADR 0100: What comes to a disk while nobody looks

Status: accepted · 2026-12-25. Adds to ADR 0096.

## Context

The owner's security camera writes films to an attached disk day and night. ADR 0096 has them seen at once, and seeing them writes to the list of files and
makes small pictures. Both are on the disk of the data folder, another one, which was woken for each film and never slept. A setting to leave a
folder out was thought of. It would ask people to know why a disk wakes up.

## Decision

**While nobody uses KeptBox, what changes on an attached disk is only kept in mind.** After ten minutes without use the scanner no longer scans a disk for its
changes. It does so

- as soon as somebody uses KeptBox: the page or the app shows what was there, and what is new two seconds or so later, as with any change;
- with the next change in that person's own folder, which is on the disk of the data folder and wakes it anyway;
- in the daily scan.

**Housekeeping follows what was saved.** Old sessions, the trash and old versions were looked through every hour, and each round noted its time in the database,
so a server nobody used wrote 24 times a day (measured on the owner's: 224 KB at 01:25, 02:25, 04:25, 05:25). A round now comes ten to twenty minutes after
the last thing was saved, while the disk is still awake from it, or every hour while things are saved all the time. With nothing saved there is one a
day. It also writes down when devices were last used (ADR 0096), so that this has no hour of its own. With a PostgreSQL elsewhere, whose
writes cannot be seen, it stays at every hour.

**The daily scan comes after use too.** It came at the time of day the server was started, which can be the night. Once half a day has passed since the last
one, it comes ten to twenty minutes after somebody used KeptBox. A day without use still ends with one.

**Use** is any request of somebody signed in, of a WebDAV program, or through a link. Not use: a question whether something is new, whatever the desktop program
only reads (it asks every half minute and lists its folders every five), and strangers. The desktop program counts when it sends something, and when it begins
to listen, as the computer was turned on then.

A person's own folder is scanned at once as before. So is a disk that is not surely watched: it is looked through every 15 minutes (ADR 0096).

## Consequences

- What goes by age (the trash after 30 days, old versions, uploads given up) can stay up to a day longer on a server nobody uses.

- With a disk that a folder is synced from, what another program puts there while nobody uses KeptBox reaches the computers later: with the next use, at the
  latest after a day. What a person puts there on a computer, the web or the phone is not affected.
- What waits is lost at a stop, and found by the scan at the start.
- A page or the app left open all night is no use. Its first click is.
- Moving a file from a disk where something waits to the own folder keeps its identity: the disk is looked at with that scan.
