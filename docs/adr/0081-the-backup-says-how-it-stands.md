# ADR 0081: The backup says how it stands, album by album and once a week

2026-12-23

## Context

A backup that works says little, and one that stopped weeks ago says little too. The Backup page told how the photos stand as a whole, not
which album was missing some.

## Decision

**Each album chosen says how many of its photos are backed up.** It is counted from the phone's own list of what went, without opening a photo.
Videos count only where videos are to go, and what is in the locked folder does not.

**Check all again** does not take that list for true. The server is asked which of the files it gave an id for are still there. The others are
compared by their bytes, and sent when they are nowhere. This also sends what the person deleted on the server, which a backup otherwise leaves
deleted; so it asks first and says that. It is done at the start of the next run, under the lock every run holds, and not beside one.

**Once a week a notification says what was backed up**: how many files, how much, and whether anything waits, with why. It comes by day, from
the check the phone makes anyway. A week with nothing new and nothing waiting is not spoken of. A week in which nothing went while something
was waiting is. It can be turned off under Speed and notifications.

## Not done

- A phone that does not let the app run in the background gets no summary either. The Backup page says when the phone last let it run.
- Watched folders are counted in the summary, and have no number of files of their own on their cards.
