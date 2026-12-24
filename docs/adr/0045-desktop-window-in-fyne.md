# ADR 0045: The desktop client's window is Fyne; its first engine syncs one folder both ways

Status: accepted · 2026-12-01. Builds on ADR 0033.

## Context

ADR 0033 chose Go for the desktop client and left its screens open: a local page, or a web view around it
if that proved too little. It should be a window, and look good. The development machine has GTK 3, OpenGL, X11
and Wayland's headers, and no WebKit; nothing may be installed on it.

## Decision

**The window is Fyne** (fyne.io/fyne/v2, BSD-3): a real window and a tray icon from Go, one tree for
Windows, macOS and Linux, drawn by Fyne itself with OpenGL, in KeptBox's colours (light and dark, from
web/src/app.css). Its pages: sign in; choose the folder here and the one on the server; how it goes (up to
date, syncing, paused, "needs you", cannot sync now), with Sync now, Pause, the folders opened, Sign out.
Closing the window leaves it in the tray; `--hidden` starts it there, for starting with the computer.

**It lives in the server's Go module**, `server/cmd/keptbox-desktop` with its engine in
`server/internal/desktop`, so that it uses the server's own rules (names, BLAKE3) and its tests start the
real server in the same process (ADR 0033's main reason).

**The first engine** keeps one folder the same both ways, in passes: both sides listed, compared with what
both were last (kept in a state file beside the settings), each difference sent the right way. Its rules
are the ways sync clients lose files: both changed keeps both (the computer's as a
numbered conflict copy, sent too); deleted here goes to the server's trash at the revision seen, deleted
there goes into `.keptbox/trash` here; many gone at once stops and asks; a file is written under a
temporary name and put in place only if what is there is what was seen; lock and temporary files are left
out, links not followed. A pass runs when the folder changes (fsnotify, two seconds after the last
change), when asked, and every 30 seconds for the server's side.

## What this costs

- **Fyne's look is its own**, close to Material, not each system's native controls. Good enough for a
  window of a few pages; the tray is the system's own.
- **CGO and OpenGL** to build, on each system; a release for Windows and macOS is built there (or with
  fyne-cross), not from Linux alone.
- **The server's module carries Fyne** in its go.mod; the server's own binary does not import it.
- **What the first engine does not do yet**: a rename is a deletion and an
  addition (the server's trash keeps the old one; identity should follow the file), whole-file uploads
  without resuming, a full listing of the server each pass (the change journal's cursor comes next), the
  session kept in a 0600 file rather than the system's keyring, one folder only. All five done since
  (K1805-K1807).
- **The keyring through go-keyring** (MIT, pure Go: the Secret Service over D-Bus, the macOS keychain
  through `security`, Windows' credential manager): the session out of the settings file when the system
  has a keyring, in it (0600) when not. Its tests use a keyring in memory, never the system's.

## Not chosen

- **Wails or another web view**: WebKit is not on the development machine to build or test, and each system's web view
  differs.
- **A local page in the browser**: a tab is not a program.
- **Gio**: fine, and lighter, but every widget made by hand.

*The window was made new on 2026-12-22, and big uploads go on after a restart: [ADR 0072](0072-the-desktop-window-made-new.md).*
