# ADR 0083: The desktop program for every Linux

Status: accepted · 2026-12-23. Adds to ADR 0033 and ADR 0045 (the desktop program), ADR 0046 (Dolphin) and ADR 0049 (releases).

## Context

The desktop program was one file, built on the machine of whoever built it. Built on a new Fedora it needs a C library of 2023, so it did not start on
Debian 12, Ubuntu 22.04 or RHEL 9. Nobody but its builder could have it in the menu, be told of a new version, or remove it cleanly. Somebody asked for an AppImage.

## Decision

**Five forms from one build**, `tools/desktop-packages.sh`: an AppImage, a `.deb`, an `.rpm`, a package for Arch, and a PKGBUILD for Arch's user
repository. All are built in containers, so that the result does not depend on the machine.

**Built on AlmaLinux 9.** It needs glibc 2.34 (2021), which every distribution still looked after has. The build fails if the program needs a newer one.
Dolphin's plugins are built on Debian 13: a plugin loads only where Qt is at least as new as the one it was built with, and Debian 13 has the oldest KDE 6 of those looked after.

**One layout.** The program and Dolphin's plugins are in `/usr/lib/keptbox-desktop`, the command is `keptbox-desktop`, and the entry in the menu is the package's.
The program writes its own entry only when it is a file on its own, and takes that one away once the package runs: a person's entry goes before
the system's and would go on starting the old file. The entry that starts it with the computer follows the KeptBox opened last. An entry changed by hand stays.

**The AppImage needs nothing installed for it.** Its runtime is the static one of the AppImage project (a fixed release, checked by its checksum), so the old
libfuse2 that newer systems lack is not needed. Without FUSE it starts with `--appimage-extract-and-run`. It brings eleven small libraries for X11, the keyboard and
Wayland, and uses one only when the system does not have it. OpenGL, X11 and Wayland's client library are always the system's: they
belong to the graphics driver. What it sets for its libraries is not passed on to the browser and file manager it opens.

**New versions.** Once a day the program reads the signed list the server reads (ADR 0049); the desktop program has an entry of its own in it,
`desktop-linux-amd64`, so a server's build cannot be put in its place. It is a switch in the settings, and on at first: a program that syncs
files should not stay behind on a fix unnoticed. The request carries nothing about the person or the server.
**Nothing is installed by itself.** A card in the window offers it. An AppImage is replaced on a click: fetched beside the old one, signature and
checksum checked, started once to see that it runs, then one rename; from any failure the old file is as it was. A package or a file on its own is not
touched: the button opens the release's page, because the package manager owns those files. A build of no release does not ask at all.

**Other programs may update the AppImage too** (issue 2). AppImageUpdate, Gear Lever and the like read in the file itself where the next one is
(`gh-releases-zsync|keptbox|keptbox|latest|KeptBox-x86_64.AppImage.zsync`, in the runtime's `.upd_info`) and fetch only the parts that changed, by the `.zsync` published
beside it. `pack.sh` writes both; the `.zsync` is made of the finished file, so nothing may change the AppImage after it. Its menu entry says the version (`X-AppImage-Version`
and four more), the packages' does not. Such a program checks the file against the `.zsync`, which came over https from GitHub, and not against KeptBox's signature: that is the choice of whoever uses it.

## Not done

- Only amd64. An arm64 build needs a machine or an emulator to be tried on.
- No repository of our own for apt or dnf, so a package is updated by installing the next one. The packages are not signed; the AppImage's entry in the list is, and the
  release has SHA256SUMS.
- Not in Arch's user repository, on Flathub or in the Snap store yet. In Flatpak and Snap a program sees little of the home folder and cannot mount
  files on demand; that would need thought first.

## Checked

- The packages installed, started and removed again in containers of Debian 12 and 13, Ubuntu 22.04, Fedora 45, openSUSE Tumbleweed, AlmaLinux 9 and Arch,
  the PKGBUILD with `makepkg` (`tools/desktop-packages_test.sh`). The AppImage on a Debian without FUSE and without the small libraries, and mounted
  on Fedora. The window of the `.deb` and of the AppImage opened on a virtual screen on Debian 12, under X11.
- An AppImage of 1.0.0 replaced itself with 1.1.0 by two clicks, over https with a release signed by a key made for the trial, and was started again
  from its place. That trial showed the old one staying mounted as long as the new one ran; it no longer does.
- zsync made a 0.10.2 out of a 0.10.1 of almost the same code: 134 KB fetched of 13.7 MB, the same file byte for byte.
- By tests: lists and files that are not signed, changed, older, without the desktop program or sent on to an open connection; a new build that does not
  run or says another version; what stays when an install fails; the switch.
- Dolphin's plugins of the packages, on Fedora 45, against the program's socket.
- **Not tried:** AppImageUpdate itself, which needs a release on GitHub with a `.zsync`; a real desktop other than KDE on Fedora, the packages' plugins inside a Dolphin older than Fedora's, a real release on GitHub.
