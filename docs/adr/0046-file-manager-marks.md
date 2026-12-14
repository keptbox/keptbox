# ADR 0046: The file manager shows what is kept; on Linux, a socket and a Dolphin plugin

Status: accepted · 2026-12-05. Builds on ADR 0033 and ADR 0045.

## Context

The desktop alpha keeps folders the same both ways, and says so only in its own window. People look
at their files in a file manager, such as Dolphin (KDE), and there nothing says whether a file is on the server.
A mark on each file there, more than the window, is what makes a sync program feel like one. This comes
first, files on demand next.

## Decision

**The engine says what each path is**, cheaply, while a pass runs: after each pass it publishes a copy
of its base (what both sides were last), never changed after; a path's mark is that copy and one `lstat`.
Kept: in the base, with the size and time it had then. Going: anything else (new, changed since, not
looked at yet; a folder with something changed in it since the last pass, as the watcher heard). A
conflict copy, by its name. A problem: a link, a name the server refuses, and a folder holding one.
Paused: going, while the person has paused. Nothing: outside the kept folders, and what is never kept by
design (the `.keptbox` folder, office lock files).

**The program answers on a socket of the person's own**, `$XDG_RUNTIME_DIR/keptbox/desktop.sock`: the
folder 0700 and theirs (not through a link), the socket 0600, and each connection's other end checked to
be the same user (SO_PEERCRED). One JSON object a line: the kept folders sent first and when they change,
a mark asked for a path and answered, and "changed" said for a kept folder when its marks may have
changed. Paths outside the kept folders are answered "nothing"; nothing asked can change anything but
bring the window up. The program never waits for a connection: what changes only sets a flag its writer
reads, a writer waits at most 5 s, at most 32 connections at once.

**The socket is also the single-instance guard on Linux**: a second KeptBox finds the first there, asks it
to show its window, and ends; two would sync the same folders at once.

**Dolphin's marks are a KDE overlay icon plugin** (`desktop/dolphin`, C++, KF6's KOverlayIconPlugin), the
way Dolphin's own Git marks and Nextcloud's are made: Dolphin asks it for each item it shows; it answers
from what it was told and asks the program for the rest, and tells Dolphin which items to draw again when
an answer or a "changed" comes. The program gone, the marks come off; it looks again, up to every 30 s.
Breeze's own emblems: emblem-success (kept), vcs-update-required (going), emblem-pause, emblem-warning
(conflict), emblem-error (problem).

**The menu is a second plugin** (a KDE file item action): right-click in a kept folder shows a KeptBox
submenu with what the file is, Open on the web, Share…, Version history…, Sync now. The program makes the
web address from what it knows of the file (its node, its folder); the web's folder page opens the dialog
the address names (`?show=<id>&do=share|versions`). A static service menu could not be limited to the
kept folders.

**The program sets Dolphin up when asked** (Settings, "Show in Dolphin"): the plugins into
`~/.local/lib64/qt6/plugins`, a session file so that Dolphin looks there, each kept folder in Dolphin's
sidebar and with the cloud icon. Each thing marked as KeptBox's, and taken back only while it is as
KeptBox wrote it.

**It is built in a container** (`tools/dolphin.sh`, Fedora with KDE's headers), so nothing is installed on
this machine, and tried there against the program's real socket on the machine's own KDE: a probe loads
it as Dolphin does and the Go test drives it (TestDolphinsPlugin); `--look` draws a real Dolphin with it
in a nested KWin, with its own D-Bus and settings, to look at.

## What this costs

- **C++ beside Go**, about 200 lines, for one file manager. GNOME's Files would want its own extension
  (Python or C); Windows and macOS each have their own way (the Cloud Files API's states, a Finder Sync
  extension), with files on demand. Not yet.
- **The plugin is built against one KDE** (Fedora 45's, KF6 6.32, Qt 6.11): a release would build it for
  each distribution, or ask the distribution to. The gate does not build it (no KDE headers there);
  `tools/dolphin.sh` is run by hand, as the mobile checks are.
- **Dolphin finds plugins only in the system's folder or QT_PLUGIN_PATH**: put in the person's own
  folders, it needs that variable in their session (a file in `~/.config/plasma-workspace/env`), once,
  and a new session. The program sets that up when asked (K1818).
- **A folder is marked "kept" from what the watcher heard**: a change made while the program was not
  running is seen at its first pass, and until then the folder says "going" (no pass has ended yet).
- **The same-user check cannot be tested here** (it would need a second account); it is one comparison,
  read, and the socket's folder already keeps others out.
