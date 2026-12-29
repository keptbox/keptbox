---
description: "Keep folders on your Windows, macOS or Linux computer the same as on your KeptBox server: install the desktop program, choose folders, files on demand."
---

# On your computer

The desktop program keeps folders on your computer the same as on your server, or only backs them up. It is for Windows and Linux, on PCs with an Intel or AMD processor,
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
3. Open **System Settings → Privacy & Security**, scroll down to *"KeptBox" was blocked* and click **Open Anyway**. macOS can ask this again for each new version you download.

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

### New versions with your system's updates {#repository}

Add KeptBox's package repository once, and new versions of the computer program come with the other updates of your system. It is signed, so your system refuses packages that are not ours.
It does not matter whether KeptBox is installed already.

<!-- repository: apt -->
**Debian, Ubuntu, Mint**

```sh
sudo wget -O /etc/apt/keyrings/keptbox.asc https://keptbox.github.io/keptbox/apt/keptbox.asc
echo "deb [arch=amd64 signed-by=/etc/apt/keyrings/keptbox.asc] https://keptbox.github.io/keptbox/apt stable main" | sudo tee /etc/apt/sources.list.d/keptbox.list
sudo apt update
sudo apt install keptbox-desktop
```

<!-- repository: dnf -->
**Fedora, RHEL**

```sh
sudo curl -fo /etc/yum.repos.d/keptbox.repo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo dnf install keptbox-desktop
```

<!-- repository: zypper -->
**openSUSE**

```sh
sudo zypper addrepo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo zypper install keptbox-desktop
```

`dnf` and `zypper` ask once whether to trust the key of KeptBox's packages.

## Start

1. Open KeptBox and sign in with your server's address and your account.
2. Choose what to sync: all your files, or some folders.
3. Close the window. KeptBox goes on in the tray, by the clock (on a Mac in the menu bar). It starts with the computer from now on; you can turn that off in
   the settings.

**More than one disk on the server?** Choose under **Disk on the server** where the folder goes. While a disk is not connected its folder waits, and nothing is
deleted on either side.

What you change on the computer is on the server about two seconds later, and the other way round.

### Both ways, or only a backup {#backup-only}

You choose it for each folder when you add it, and can change it later under **Folders**:

| What happens | Keep both the same | Back up only |
| --- | --- | --- |
| A file is new or changed on the computer | It goes to the server | It goes to the server, and the old one stays in its [versions](/use/undo#old-versions) |
| A file is deleted on the computer | It goes to the trash on the server | It stays on the server |
| A file is new or changed on the server | It comes to the computer | It does not come |
| A file is deleted on the server | It goes from the computer too | It stays on the computer, and goes again only when you change it |

A third way, **Back up into the vault**, is [below](#into-the-vault).

Changing it deletes nothing. When you go back to **Keep both the same**, what is only on the server comes to the computer too.

### Only some folders or files {#only-some}

Under **Folders** you can leave sub-folders out:
they stay on the server and take no space here.

Under **Files to sync** (or **Files to back up**) you choose which files go, for each folder:

- **Only what I choose**: just photos, videos, music or documents, or files by the end of their name, such as `mp3, flac`.
- **All but what I choose**: everything except those, such as `iso, zip`.
- **Hidden files**: turn it off and files such as `.env` or `.git` stay where they are.

This never deletes a file. One that is no longer synced stays on the computer and on the server, and changes to it no longer go from one to the other.

**Files on demand** (Linux) shows every file and downloads one when you open it. It needs `fuse3`. Turn it on when you add a folder, or later under **Folders**.

### Into the vault {#into-the-vault}

A folder can be backed up into your [vault](/use/vault), where not even the server can read it. Choose **Back up into the vault** when you add the folder and
type the vault's password once. From then on it goes by itself, also while the vault is locked.

- Each file is encrypted on the computer before it is sent. The computer keeps neither the password nor a key that opens the vault, and cannot read what is in it.
- **The files on your computer stay as they are**, readable to whoever uses the computer. Encrypt the computer's disk too if it could be lost or stolen.
- What you delete or rename on the computer stays in the vault. When a file changes, the vault keeps the newer one.
- What you delete in the vault does not come back by itself. If all of a folder's files are deleted there, all go again.
- Lost the computer? Open the vault in a browser or in the app and take it off the list under **Devices**.

A folder that you already sync or back up is not moved into the vault by this. Stop syncing it first, add it again with **Back up into the vault**, and delete the copy
that is not encrypted from the server and its trash.

## Desktop, Documents and Pictures {#own-folders}

**Back up this computer**, on the first page and under **Folders**, keeps these three on your server at once. They stay where they are. On the server they are
in a folder named after the computer. They are only backed up, so what you delete on the computer stays on the server; choose **Keep both the same** if you want it otherwise. Do you also keep all of **My files** on this computer? Then that folder is left out there, so that nothing is on the computer twice. Folders that OneDrive keeps are left out, and so are the libraries of Photos, Music and TV on a Mac.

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
- A package for Linux comes with your system's updates if you added [the repository](#repository).
- On Windows, on a Mac and for a package without the repository, **Download** opens the page of the release. Install the new one like the first.

## Remove it

On Windows: **Settings → Apps → Installed apps → KeptBox → Uninstall**.

On a Mac: turn off **Start with the computer** and **Show like a disk** in the settings, quit KeptBox from the menu bar and move it from Applications to the trash.

On Linux: `sudo apt remove keptbox-desktop`, `sudo dnf remove keptbox-desktop`, `sudo zypper remove keptbox-desktop` or `sudo pacman -R keptbox-desktop`. Delete the AppImage. Your synced folders stay as
they are, on the computer and on the server. The settings are in `~/.config/KeptBox`, on Windows in `%AppData%\KeptBox`, on a Mac in
`~/Library/Application Support/KeptBox`.
