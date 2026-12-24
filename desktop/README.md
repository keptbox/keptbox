# desktop

The desktop client (ADR 0033, ADR 0045): folders on this computer each kept the same as a folder on a
KeptBox server, both ways, with a window and a tray icon. It lives in the server's Go module, so that it
uses the server's own rules and its tests start the real server in the same process:

- `server/internal/desktop`: the sync engine and the client that runs it (settings, passes, status).
- `server/cmd/keptbox-desktop`: the window (Fyne) and the tray.

Build it with `make desktop` (CGO and OpenGL; on Linux the GL and X11 headers), run `bin/keptbox-desktop`.
`make desktop-packages` makes the AppImage, the .deb, the .rpm and Arch's package in containers (`desktop/linux`, `tools/desktop-packages.sh`,
[ADR 0083](../docs/adr/0083-the-desktop-program-for-every-linux.md)); `tools/desktop-packages_test.sh` installs them on eight systems.
For Windows `tools/desktop-windows.sh` builds the program and its installer in a container (`desktop/windows`,
[ADR 0086](../docs/adr/0086-the-desktop-program-on-windows.md)) and `tools/desktop-windows_test.sh` tries them in Wine; what only Windows has is in
`server/internal/winfs` and the files ending in `_windows.go`.
For macOS `tools/desktop-macos.sh` builds `KeptBox.dmg` on a Mac (`desktop/macos`, [ADR 0087](../docs/adr/0087-the-desktop-program-on-macos.md)) and
`tools/desktop-macos_test.sh` tries it there; what only macOS has is in `server/internal/macfs`, `mac_darwin.m` and the files ending in `_darwin.go`.
`--hidden` starts it in the tray only. Changes here go about two seconds after they are made; changes on
the server come at once, by the server's event stream, with a pass every 30 s as a net. Its settings are in the system's settings folder
(`~/.config/KeptBox` on Linux, `%AppData%\KeptBox` on Windows, `~/Library/Application Support/KeptBox` on macOS). What it does not do
yet is listed in docs/adr/0073-folders-left-out-and-four-files-at-once.md.

**In Dolphin** (ADR 0046): each file and folder in a kept folder is marked (kept ✓, going ↻, paused, a
conflict copy ⚠, cannot be kept ✕) by `desktop/dolphin`, a KDE plugin that asks the program on its socket
(`$XDG_RUNTIME_DIR/keptbox/desktop.sock`), and right-click there has a KeptBox menu (what the file is, open
it on the web, share it, its versions, sync now). Build and try them with `tools/dolphin.sh` (a container:
nothing installed on the machine). For the person: put `keptboxoverlay.so`, `keptboxactions.so` and `keptboxshare.so` beside
the program and turn on Settings → "Show in Dolphin"; the first time, log out and in once.

**In the Share menu** ([ADR 0098](../docs/adr/0098-the-systems-share-menu.md)): `keptbox-desktop send FILE...` asks which folder on the server the
files go to and sends them. KDE's Share menu, Thunar, Nemo, Nautilus, the Finder (`desktop/macos/share`) and Explorer's Send to start it.

**Folders to sync** ([ADR 0073](../docs/adr/0073-folders-left-out-and-four-files-at-once.md)). When adding a folder, or later on the
**Folders** page, **Choose folders…** shows the folders in it as a tree. One you untick stays on the server only. Its files go from this
computer once the server has checked that it has the same ones; new and changed files are sent first. Tick it again and it comes back. A folder you
make here under the name of one that was left out is not synced until you give it another name.

**Files on demand on Linux** ([ADR 0063](../docs/adr/0063-files-on-demand-on-linux.md)).
Choose **Files on demand** when adding a folder, or later on the **Folders** page.
It starts off. You need fuse3, access to `/dev/fuse` and a running desktop client.
Existing files stay on disk. The cloud in Dolphin means a file is online only,
or a folder has some online files. Opening a file downloads it. Previews and
search tools can open files too. While the view is on, only your account can
access the folder, even if you normally share it with other computer users.

In **Folders**, open the folder's **⋯** menu, choose **Manage files…** and select a path or **Whole folder**. The same actions
are in Dolphin's KeptBox menu.

- **Keep on this device** downloads a copy for offline use. A folder includes future files.
- **Free up space** leaves the name in place. Close the file first. KeptBox checks
  the contents against the server before removing a copy.

Deleted and replaced files can still take up space in `.keptbox/trash`.
KeptBox keeps local safety copies until it can verify the same file in the
server trash. The server reads its trash copy from its disk before a copy goes. Unsent files always
stay here unless you remove them yourself.

In **Folders**, **Show** lists the local copies and their paths. To recover one,
close files, quit KeptBox from the tray and show hidden files in the folder
(**Ctrl+H** in Dolphin). Copy the file out of `.keptbox/trash`. **Remove** asks
before permanently deleting the listed copies. They may be your only copies.

Offline, the last listing and downloaded files are available. Opening an online file
needs a connection. Closing the window keeps the client in the tray. Quitting
unmounts the view and leaves downloaded files and local edits in place. Close files
before quitting or switching modes. To return to full sync, turn off **Files on
demand** and let the downloads finish before running an older client.
