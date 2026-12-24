# ADR 0089: A backup looks at what changed

Status: accepted · 2026-12-23. Changes what a run looks at in ADR 0031 (Android) and ADR 0088 (iOS).

## Context

The owner, 2026-12-23: "it checks all the time in the background, each time I open the app, goes through all albums again." It did:

- opening the app went through every chosen album, new photos or not;
- so did each new photo, also one that came into an album that is not backed up, such as a picture in a chat;
- and with nothing new at all, so did a run every six hours.

A look is a list of every photo of every album, compared with what was sent. With thousands of them that is seconds to minutes of work and of
"Looking for new photos", nearly always for nothing.

## Decision

**The phone counts its changes, and a run asks for those after the last one it saw.** Written down is a mark: how far the count was.

- Android 11 and up: the gallery's own version and, for each volume, its generation (`PhotoNews.java`). A photo that is new, edited or moved to
  another album has a higher one. Before Android 11: a higher number than any before, or changed between the two looks by its own time.
- iPhone, iOS 16 and up: the library's list of changes (`PhotoNews.swift`).

**The mark moves only when nothing was left behind.** It is taken before the look begins. A run that is stopped, waits for Wi-Fi, reached the limit on
mobile data, could not read an album or lost the server leaves it where it was, so that what it did not send is among the changes the next time.
A single file that cannot be read, or that the server refuses, would hold the mark for good: it is written down by itself and tried again.

**All photos are looked at when the changes do not say enough:** the first time; the albums, their places or "videos too" chosen otherwise; another account;
the gallery made anew, or a card that was not there; more than 2000 changes; only some photos shown to the app; the folder on the server gone (then all
go again); Back up now; and once a week in the background, on the charger, as a net under all of this.

**Edited since it went, a photo goes again**, on Android too now (ADR 0088 had it for the iPhone). An editor that saves over the photo keeps the phone's number for
it, and what counts as sent is that number: the edit stayed on the phone alone. A photo among the changes whose length is not the one that went is looked at by
its bytes, and sent if the server does not have them. What was sent before stays, as a file of its own. An edit that leaves the length exactly as it was is not seen.

**Opening the app** asks the phone whether anything changed. If not, and nothing was left, there is no run: nothing is shown and the server is not asked.

**In the background** (Android) the same question is asked without waking Flutter, and only of the albums that are backed up. What changed elsewhere is passed
over. The look every six hours is gone. In its place, after six hours with no run, only the server is asked, quietly, whether a backup of its own failed or
files came through a link: those notices came with the runs before.

## Consequences

- A new photo is backed up as soon as before: what notices it is the same (ADR 0031). It is now asked for by itself.
- A folder deleted on the server is noticed with the next new photo, by Back up now or within a week, and not by opening the app.
- On Android 10 and before, a photo moved to another album with its number and its time kept is found by the weekly look only.
- Folders (ADR 0005) are still listed whole at their set times: Android gives no count of changes for them.
