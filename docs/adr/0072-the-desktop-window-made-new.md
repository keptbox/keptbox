# ADR 0072: The desktop window made new, and big uploads that go on

Status: accepted · 2026-12-22. Builds on ADR 0045; the engine's rules there and in ADR 0033 stay.

## Context

The desktop program kept folders safely and looked like a trial. One narrow window with three tabs said "Syncing" and
no more: not which file, how far, how fast or how long still. Its grey text could hardly be read, and it did not look like the
web app or the phone's. A big file cut off by the end of the program began again at the next start, though the server
had kept what came.

## Decision

**A window like the web app**, still in Fyne, with no new dependency: a side menu (overview, activity, folders,
settings) with the account and its storage at the bottom, in the web app's colours, icons (Lucide, ISC) and file pictures, and the phone
app's font (Instrument Sans, SIL OFL). Fyne's widgets that did not fit (buttons, switches, rows, text that is cut or wrapped)
are the program's own, small ones, in `widgets.go`; they keep the keyboard: Tab, Space, Enter.

**What is going is said**: the files on their way with how much of each, all of the pass's work, the speed over the last five
seconds and about how long still. The engine counts the bytes as they pass; the client tells it three times a second. A pass that only looks, every half a
minute, is not shown: "Syncing" flashing up without a reason worries people.

**A big upload goes on in the next run.** From 8 MB up, the place of an unfinished upload is kept beside the state, by path, with what it
is of: the hash, size and time of the file, the folder it goes to and the revision it replaces. It is used only when all of these are the
same; else the server is told to let the half go, and the file is sent from its beginning. A server that does not answer is not
taken for one that has let go: the place stays for the next pass. After seven days the server lets go itself.

**A pause stops at once**, in the middle of a file too, for that file goes on later. It can end by itself, after 2, 8 or 24 hours,
by the clock on the wall: a laptop asleep does not make it longer.

**Limits** for what is sent and what is brought, for all files together.

**The activity is kept** between starts: the last 200 things done, in a file of the person's own (0600), gone when they sign out.

## What this costs

- The program's own widgets are ours to keep right. Screen readers get nothing from them, as from Fyne's own.
- Not there yet: packages for Windows and macOS. (One file at a time and no choice of folders were on this list too, until
  [ADR 0073](0073-folders-left-out-and-four-files-at-once.md).)
- The window speaks English and Turkish.
