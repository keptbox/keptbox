# ADR 0060: A limit on mobile data for backup

Status: accepted · 2026-12-12. Adds to ADR 0031 (what starts a backup).

## Context

Photos, videos and folders can each be allowed on mobile data, and then nothing held them back: one long video could use
a month's plan. So there is an amount, unlimited to start with, that no file is started over: at 99 MB of
100, a photo of 3 MB does not go, not by halves either, and one is told.

## Decision

**One limit a calendar month for everything the backup sends**, photos and folders together, kept on the phone. Not per
day, since plans are sold by the month; not per folder, since the bill is one. The day a plan starts again is not asked.

**A file's whole size is set aside before its first byte**, or it is not started. Several files go at once, so room taken
only as bytes go would let each of them think the rest is its own. Smaller files still go after one that did not fit. After
20 photos (or 20 videos) that did not fit, the rest of that kind are not opened in that run: a library has thousands.

**What went is counted, not what was planned**, after each part of a file (8 MB at most), also without a limit, so that the
page can say how much a month takes. An upload that goes on counts from where it goes on.

**It has one place on the Backup page,** always there, in the group of what counts for photos and folders together (ADR 0061).
(It first came and went with the switches for photos and videos, and was taken for two limits, or not found.)

**What did not fit waits for Wi-Fi** (`stopped: 'data'`), as photos that may not use mobile data do. Without Wi-Fi the photos
are looked through again after six hours and a folder at its own pace, not at every check: that would list thousands of
files every quarter of an hour for nothing. A higher limit, or none, lets them go at the next check.

**Told once a month for each limit** in a notification; the line about the backup says it for as long as it is so.

**The network is looked at before each part of a file, not only before the file** (K7208). Wi-Fi can end in the middle, and a
long video then went on over mobile data, whether that was allowed or not. Now a file that needs Wi-Fi stops there; one that
may use mobile data goes on if its rest fits, and only that rest counts. What is on the server stays, and the upload goes on
from it with the next Wi-Fi. A sealed file for the locked vault cannot go on later, so its half is taken off the server.

## Consequences

The count is of file contents. Pictures of videos, requests and parts sent twice over a bad line are not in it, so the
phone's own figure is somewhat higher.

A part already on its way when the network changes is not called back by this: it breaks with the Wi-Fi it went over, and
the next one asks first. That is by how Android treats connections of a network that is gone; it was not measured on a phone.
