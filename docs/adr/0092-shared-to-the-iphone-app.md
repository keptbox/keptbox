# ADR 0092: Sharing to KeptBox on an iPhone

Status: accepted · 2026-12-24.

## Context

On Android other apps can send files to KeptBox, which shows what came and asks where it goes. On an iPhone KeptBox was not in the share menu. iOS wants
a program of its own there, an extension, and gives it little memory and little time.

## Decision

**The extension only hands over; KeptBox uploads.** It puts the files into a folder both can reach (an App Group) and opens KeptBox, which asks and sends
them with the same code as on Android. An extension that uploaded by itself would need the sign-in, the ways to the server and the going on after a cut,
all a second time, and iOS would still end it in the middle of a long film.

**Whole or not at all.** A share gets its name only once all its files are there, so half of one is never taken. What was not finished goes after a day.
KeptBox moves a share into a folder of its own before it asks.

**The copy goes** once its file is on the server, or when the person says no. While a failed upload can be tried again it stays, until the next start.

**Files only.** Folders and bare links are refused, and KeptBox says how many could not be read.

**Opened through the responder chain.** iOS has no official way for a share extension to open its app. If it does not open, the card says to open KeptBox,
and the files wait there.

## Also decided here

Two files of one name sent together, with *Replace* chosen: only the first replaces what was there. The second would have become a new version of the first.

## Tried

In the simulator (iOS 26.3): from Photos one picture, and three with a film while KeptBox was closed; from Files a text, a file with no ending and a folder.
What arrived is the same, byte for byte. Not tried: a real iPhone, where the App Group depends on who signs the app (AltStore and SideStore rename it;
`SharedIn.common` looks for their name).
