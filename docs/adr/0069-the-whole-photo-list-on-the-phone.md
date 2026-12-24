# ADR 0069: The whole photo list on the phone

Date: 2026-12-22

## Context

The photo page read its list from the server in parts as one scrolled: 160 at first, then 500 at a time. Its end was where the reading had come to, so one could not
go to a year at once, and scrolling fast met a turning ring. The photos of the phone itself were held back with it, as nothing older than the last part read may be shown.
The owner asked why other apps show everything at once (2026-12-22). They keep the list, not the pictures, in a database on the phone, know from it how long the page is, and are told only
what changed.

## Decision

**The app keeps the whole list**, photos and videos each in one file with the other lists kept for when there is no connection. It is on the screen before the server is asked anything,
and it is there with no connection too. The pictures come as before, for what is on the screen.

**The server says a tag for each month** (`GET /me/timeline`): a sum over everything a tile shows of the month's files. The app reads only the months whose tag is another than its own.
This was chosen over following the log of changes (`GET /changes`): a list is also changed by what is in no log of its owner, such as a folder left out of Photos, a date read from
a file later, or a favorite, and a tag cannot miss any of it. A mistake mends itself with the next look. Months are only how the list travels; the page goes by the photo's own day as before.

**The first time**, the first part is shown as before, and the whole list comes behind it and is shown once.

**What goes into the locked folder** leaves this list at once, as it leaves every kept list; an answer from before that is not kept, and is read again. Signing out deletes it.

A server from before has no such list, and is read in parts, as before.

## Not done

- Pictures of the whole library are not brought to the phone beforehand: the cache keeps those one has seen.
- Albums, people and the web app read their lists as before.
