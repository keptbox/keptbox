# ADR 0061: A setting sits with its subject

Status: accepted · 2026-12-13. Changes where things are in the Android app (ADR 0023); what they do is as it was.

## Context

The app's last tab, Account, had grown to one long page: a card with the space used, the connection, places such as the trash, and
settings. The Backup page was as long, and mixed. Photos' switch for mobile data stood below the folders, next to a limit that
counts for both, so nobody could tell what belonged to what.

## Decision

**A setting is with the thing it is about.** What is only about photos is on the photos' page, what is only about a folder is on that
folder's page. Only what counts for all is outside: the month's limit on mobile data, only while charging, speed and notifications.

**The Backup page is a list of what is backed up,** a card each: the photos, and every folder. A card says when it goes, over what, and
whether it is through. Its page has the same order for both: what, where to, when, connection. "Only while charging" sets every card
at once; when only some have it on, as could be chosen before, it names them.

**A switch that needs another shows once that one is on.** "Videos on mobile data too" comes with "Also on mobile data". Turning the
first off turns the second off. Videos alone over mobile data could be chosen before: then the second switch stays in sight.

**The last tab is Settings:** a short list, each subject on its own page, with its state in a line. On
top are the letter, the name and, for who runs the server, Administration; under them the connection, at home or remote, which is
looked at and changed too often for a page of its own. How much space is used is on Home.

**Places are a group of their own there:** transfers, shared with me, shared links, on this phone, recent, clean up and trash. They are
not settings, but they are where they were. Tiles on top of My files were tried and taken out again before any release: they took the
first third of the page, and that page is for one's folders.

**A page is not made for two rows.** "Advanced" held WebDAV and the logs, "Help and version" held two rows as well: all four are on
Settings itself. What was sent last is listed at the foot of the Backup page instead of behind a row, and the month's limit on mobile
data is typed right where the usual amounts are: behind a row of its own, at the very end, the field for it was not found.

## Consequences

Most settings are one tap further away than they were, and found by their subject instead of by reading a long page.

The web app keeps its own order: its side bar already has the places, and its Settings the subjects.
