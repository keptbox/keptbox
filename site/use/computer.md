---
description: "Keep folders on your Windows, macOS or Linux computer the same as on your KeptBox server: install the desktop program, choose folders, files on demand."
---

# On your computer

The desktop program keeps folders on your computer the same as on your server, both ways. It is for Windows and Linux, on PCs with an Intel or AMD processor,
and for Macs. There is also the web app, and your files as a [network drive](/use/webdav).

<Shot name="computer" alt="The desktop program while it keeps files the same" />

## Install it on Windows

For Windows 10 and newer.

1. Download [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe) and open it.
2. Windows does not know the installer yet and says "Windows protected your PC". Click **More info**, then **Run anyway**.
3. KeptBox is installed for your account and opens. It needs no administrator.

## Install it on a Mac

For macOS 13 and newer, on Macs with an Apple or Intel processor.

1. Download [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg), open it and drag **KeptBox** to **Applications**.
2. Open KeptBox from Applications. macOS does not know it yet and says it was not opened. Click **Done**, not *Move to Trash*.
3. Open **System Settings → Privacy & Security**, scroll down to *"KeptBox" was blocked* and click **Open Anyway**. This is only needed once.

## Install it on Linux {#install-it}

| Your system | File | How |
|---|---|---|
| Any Linux | [KeptBox-x86_64.AppImage](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.AppImage) | Make it executable and open it |
| Debian 12, Ubuntu 22.04, Mint 21 and newer | [KeptBox-amd64.deb](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-amd64.deb) | `sudo apt install ./KeptBox-amd64.deb` |
| Fedora, RHEL 9 and newer | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo dnf install ./KeptBox-x86_64.rpm` |
| openSUSE | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo zypper install --allow-unsigned-rpm ./KeptBox-x86_64.rpm` |
| Arch, Manjaro, EndeavourOS | [KeptBox-x86_64.pkg.tar.zst](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.pkg.tar.zst) | `sudo pacman -U KeptBox-x86_64.pkg.tar.zst` |

**The AppImage** is one file that runs without being installed. Put it where it can stay, such as a folder *Applications* in your home folder. Right-click it, open
its properties and allow it to run as a program (or `chmod +x KeptBox-x86_64.AppImage`), then double-click it. It adds itself to the menu. Does it say
that FUSE is missing? Install `fuse3`, or start it with `--appimage-extract-and-run`.

## Start

1. Open KeptBox and sign in with your server's address and your account.
2. Choose what to sync: all your files, or some folders.
3. Close the window. KeptBox goes on in the tray, by the clock (on a Mac in the menu bar). It starts with the computer from now on; you can turn that off in
   the settings.

**More than one disk on the server?** Choose under **Disk on the server** where the folder goes. While a disk is not connected its folder waits, and nothing is
deleted on either side.

What you change on the computer is on the server about two seconds later, and the other way round. Under **Folders** you can leave sub-folders out:
they stay on the server and take no space here.

**Files on demand** (Linux) shows every file and downloads one when you open it. It needs `fuse3`. Turn it on when you add a folder, or later under **Folders**.

## Desktop, Documents and Pictures {#own-folders}

**Back up this computer**, on the first page and under **Folders**, keeps these three on your server at once. They stay where they are. On the server they are
in a folder named after the computer. Folders that OneDrive keeps are left out, and so are the libraries of Photos, Music and TV on a Mac.

## On battery

**Settings → Pause on battery**: nothing is sent or brought until the computer is plugged in again. **Resume** goes on at once.

## In your file manager

**On Windows and on a Mac** there are two switches in the settings:

- **Status icons on files**: a green tick is on the server, blue arrows are on the way there, red cannot be kept. On a Mac, macOS asks once in System Settings;
  right-click has a KeptBox menu too. On Windows, an administrator agrees once. Sign out and in if the icons do not show.
- **Show like a disk**: your KeptBox folders at the left of File Explorer and in This PC, or in the Finder's sidebar.

**In Dolphin**, KDE's file manager, each file shows whether it is on the server, and right-click has a KeptBox menu. Turn it on under **Settings → Show in
Dolphin**. It needs KDE Plasma 6.

## In the Share menu {#in-the-share-menu}

Files that are in none of your KeptBox folders can go up from where they are. Choose them, open the Share menu and pick KeptBox. A small window
shows the files and asks which folder on your server they go to; it remembers the last one. Nothing on the server is replaced: a file whose name is
taken gets a number.

- **Linux, KDE**: right-click, **Share → Upload to KeptBox**. Turn on **Settings → Show in Dolphin** first, and log out and in once. In Thunar it is under
  **Send To**, in Nemo in the right-click menu, in GNOME's Files under **Scripts**.
- **Mac**: right-click, **Share → KeptBox**. Turn on **Settings → KeptBox in the Share menu** first.
- **Windows**: right-click, **Send to → KeptBox**. On Windows 11 it is under **Show more options**.

## New versions

Once a day KeptBox looks on GitHub for a new version and shows it in its window. You can turn this off in the settings, or click **Look now** there. Nothing is installed by itself:

- The AppImage is replaced when you click **Install**, after its signature has been checked. Then click **Start again**. AppImageUpdate and similar programs can update it too, and download only what changed.
- On Windows, on a Mac and for a package, **Download** opens the page of the release. Install the new one like the first.

## Remove it

On Windows: **Settings → Apps → Installed apps → KeptBox → Uninstall**.

On a Mac: turn off **Start with the computer** and **Show like a disk** in the settings, quit KeptBox from the menu bar and move it from Applications to the trash.

On Linux: `sudo apt remove keptbox-desktop`, `sudo dnf remove keptbox-desktop`, `sudo zypper remove keptbox-desktop` or `sudo pacman -R keptbox-desktop`. Delete the AppImage. Your synced folders stay as
they are, on the computer and on the server. The settings are in `~/.config/KeptBox`, on Windows in `%AppData%\KeptBox`, on a Mac in
`~/Library/Application Support/KeptBox`.
