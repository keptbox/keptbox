# 0098: KeptBox in the system's Share menu

2026-12-24. Accepted.

## Why

The desktop program keeps folders the same on both sides. A single file from anywhere else had to be copied into one of them, or sent
through the web app. The owner wants what every other program has: choose files, Share, KeptBox.

## What

**One way in.** `keptbox-desktop send FILE...` leaves the files' paths in a folder of the person's own beside the settings and asks the
program that runs to look, or starts it. This works the same on the three systems. Paths left for over two minutes are thrown away, so that
nothing is asked about days later.

**A small window** says what was chosen, asks for the folder on the server (the last one is remembered), and sends. Nothing goes before the
person says so.

**What sending does** (`desktop/send.go`):

- Nothing on the server is replaced. A file of a name that is there is numbered beside it; a folder's files go into the folder of its name.
- Nothing on the computer is changed, and nothing is kept the same afterwards.
- Links inside a folder are not followed: they may lead anywhere. A link the person chose is what it leads to. How many were left out is said.
- What did not go is listed with the reason, and can be sent again alone.
- A file written to while it was sent is said not to have gone, though a copy of it is there: it may be neither the old nor the new one.

**Where the menu is:**

- KDE: a plugin of the Share menu (`keptboxshare.so`), set up with "Show in Dolphin" as the marks are. It starts the program by its menu entry.
- Thunar (Send To), Nemo (its menu), Nautilus (Scripts): a small file each, only where they are installed. GNOME has no Share menu a program can
  join.
- macOS: a share extension. macOS keeps it turned off until the person wants it: a switch in the settings turns it on.
- Windows: Explorer's Send to. The Share window of Windows 11 takes only programs packaged and signed with a certificate the computer trusts,
  which KeptBox does not have.

## Not done

- Pictures shared by a program that keeps them itself (Photos on macOS) are first copied into the extension's own folder; macOS may ask whether
  KeptBox may read them there.
