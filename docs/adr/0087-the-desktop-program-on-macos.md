# ADR 0087: The desktop program on macOS

Status: accepted · 2026-12-23. Adds to ADR 0045 (the desktop program) and ADR 0086 (the same on Windows).

## Context

The desktop program ran on Linux and Windows. A Mac differs in what it tells of changes, in how it writes names, in what it asks people before a program may read
their folders, and in where a program lives. Apple's tools for building one run on a Mac only.

## Decision

**One engine**, as on Windows. What only macOS has is in the files ending in `_darwin.go`, in `mac_darwin.m` and in the package `internal/macfs`.

**One watch for a whole folder**, by FSEvents. A handle on each file, the other way macOS has, runs out in a folder of many thousands. The folder itself is looked for once a
second: renamed, deleted or its disk taken out, the watch ends, and nothing counts as deleted. FSEvents can tell of that too, but opens every folder
above for it, and macOS then asks the person whether the program may read all of *Documents*.

**Names.** A Mac may write `ü` as `u` with two dots after it, and takes both for the same name. The engine compares with the disk's own rule, and a name goes to the server as the
other systems write it, so that a file does not come back as a second one.

**What the system leaves in folders** (`.DS_Store`, `._*`, `Thumbs.db`, `desktop.ini`) is not synced, and no longer keeps a folder that was deleted on the server. On every system.

**The Mac's own window for choosing a folder.** A folder chosen there is one the person let the program into, and macOS asks nothing more, also not after a restart. The window the
toolkit draws reads the desktop, the downloads and the documents to list them, and macOS asks about each.

**It runs once.** The second start is told by the socket and asks the first to show its window. A lock on the settings tells it as well, on Linux too: a socket cannot
be made everywhere (its path is at most 103 bytes on macOS), and two programs on the same folders could lose files.

**In the Dock while its window is open, in the menu bar always.** Closing the window leaves the menu bar's icon: a click opens the window, a right click the menu. Opened again
from the Finder it shows its window. Asked to end, by the person or because the Mac shuts down, it finishes what it writes, for at most ten seconds.

**The language is the system's.** On macOS and Windows what a terminal says of the language does not count.

**It starts with the Mac** by a file in `~/Library/LaunchAgents`, when the person turns that on. The session is in the keychain, the settings in `~/Library/Application Support/KeptBox`.
Opened from the disk image it asks to be moved to the Applications folder first and ends: a start with the Mac would start nothing the next day.

**One program for Apple and Intel processors**, in `KeptBox.dmg` (`tools/desktop-macos.sh`, tried by `tools/desktop-macos_test.sh`). macOS 13 and newer.

**Built on GitHub's Macs** where there is no Mac: *Actions → "The desktop program for macOS" → Run workflow*, with the release's number. `tools/publish.sh --mac KeptBox.dmg` puts the
file into the release and into the signed list, as `desktop-darwin-arm64` and `desktop-darwin-amd64`. The program tells of a new version and opens the release's page; it does not replace itself.

## Not done

- **Not signed by Apple.** That costs money every year. macOS stops the first start; *System Settings → Privacy & Security → Open Anyway*, for each version downloaded.
- No files on demand and no marks in the Finder. Both need extensions that Apple only lets signed programs have.

## Checked

- On a Mac mini M4 with macOS 15.7: the whole suite of the engine and the client against a real server; the disk image, both processors' parts (Intel's by Rosetta), a second start,
  ending as at shut-down, a home folder with a long path.
- By hand there: signing in, files both ways with Turkish names, renaming, deleting, a folder in *Documents*, closing and opening, the menu bar, starting as at sign-in, a downloaded program stopped by macOS.
- **Not tried yet:** a Mac with an Intel processor, macOS 13 and 14, and a restart of the whole Mac.
