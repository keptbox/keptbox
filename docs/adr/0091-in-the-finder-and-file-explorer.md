# ADR 0091: KeptBox in the Finder and in File Explorer

Status: accepted · 2026-12-24. Brings ADR 0046 (Dolphin) to macOS and Windows.

## Context

On Linux, Dolphin shows whether each kept file is on the server. On macOS and Windows one had to open KeptBox to know. A kept folder was also hard to
find there: a folder like any other, somewhere in the person's own.

## Decision

**Two settings, each off until the person wants it.** *Status icons on files* and *Show like a disk*. Turning one off takes away all it did.

**The program says what a file is; the file manager's part only asks.** The marks are those of ADR 0046. A part of the file manager's is told which
folders are kept only while the icons are wanted, and asks about files in them alone. With no program running nothing is marked.

**macOS: a Finder Sync extension inside KeptBox.app.** The Finder runs it in a sandbox. Its one way out is the program's own socket; it has no network and
can read no file. The person allows it once in System Settings, and KeptBox opens that page. It also brings the right-click menu that Dolphin has. The
sidebar is changed with `LSSharedFileList`: Apple calls it old and offers nothing else. What the person takes out of the sidebar is not put back.

**Windows: icon overlays from a small DLL.** The Explorer loads it into itself, so it does little: it looks whether a path is in a kept folder, and only
then asks the program on a named pipe that belongs to the person alone, for at most a quarter of a second. Windows reads the list of overlays from the
computer's part of the registry, so an administrator has to agree, once. The DLL is carried inside the program and put into Program Files, where nothing
that runs as the person can change what the Explorer loads. The Cloud Files API needs no administrator, but it turns every kept file into a placeholder of
its own kind; the person's files stay plain files.

**Windows: a place of its own for each kept folder**, at the left of File Explorer and in This PC. It is made of entries in the person's own part of the
registry. The uninstaller takes these and the DLL away.

**KeptBox starts with the computer** from the first folder on. It turns this on once; whoever turns it off is not overruled.

## Consequences

- Windows shows the overlays of the first fifteen names only. With several such programs installed, some may not be shown.
- Windows may show the icons only after the person has signed out and in once.
- Windows has no right-click menu yet.
