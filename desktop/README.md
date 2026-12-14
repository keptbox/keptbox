# desktop

The desktop client (ADR 0033, ADR 0045): folders on this computer each kept the same as a folder on a
KeptBox server, both ways, with a window and a tray icon. It lives in the server's Go module, so that it
uses the server's own rules and its tests start the real server in the same process:

- `server/internal/desktop`: the sync engine and the client that runs it (settings, passes, status).
- `server/cmd/keptbox-desktop`: the window (Fyne) and the tray.

Build it with `make desktop` (CGO and OpenGL; on Linux the GL and X11 headers), run `bin/keptbox-desktop`.
`--hidden` starts it in the tray only. Changes here go about two seconds after they are made; changes on
the server come at once, by the server's event stream, with a pass every 30 s as a net. Its settings are in the system's settings folder
(`~/.config/KeptBox` on Linux). An alpha: what it does not do yet is listed in docs/adr/0045-desktop-window-in-fyne.md.

**In Dolphin** (ADR 0046): each file and folder in a kept folder is marked (kept ✓, going ↻, paused, a
conflict copy ⚠, cannot be kept ✕) by `desktop/dolphin`, a KDE plugin that asks the program on its socket
(`$XDG_RUNTIME_DIR/keptbox/desktop.sock`), and right-click there has a KeptBox menu (what the file is, open
it on the web, share it, its versions, sync now). Build and try them with `tools/dolphin.sh` (a container:
nothing installed on the machine). For the person: put `keptboxoverlay.so` and `keptboxactions.so` beside
the program and turn on Settings → "Show in Dolphin"; the first time, log out and in once.
