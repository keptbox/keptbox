#!/bin/bash
# Dolphin's plugin (K1816, ADR 0046): built in a container, so that KDE's headers are never installed on
# this machine, then tried against the program's real socket on this machine's own KDE libraries.
#
#   tools/dolphin.sh          build, and run TestDolphinsPlugin with it
#   tools/dolphin.sh --look D also draw Dolphin with it into D/dolphin.png (a nested KWin, nothing shown)
#
# The plugins (the marks, the menu) and the probe end up in desktop/dolphin/build/bin. Needs podman and KDE on the machine; from
# VS Code's Flatpak it reaches them with flatpak-spawn --host.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
host() { if [ -e /.flatpak-info ]; then flatpak-spawn --host "$@"; else "$@"; fi; }
image=localhost/keptbox-dolphin-build
host podman build -q -t "$image" -f "$root/desktop/dolphin/Containerfile" "$root/desktop/dolphin" >/dev/null # at once when nothing of it changed
host podman run --rm -v "$root/desktop/dolphin:/src:Z" -w /src "$image" \
	sh -c 'cmake -S . -B build -DCMAKE_BUILD_TYPE=Release >/dev/null && cmake --build build -j4'
bin=$root/desktop/dolphin/build/bin
spawn=""
[ -e /.flatpak-info ] && spawn="flatpak-spawn --host"
export PATH=$HOME/.local/opt/go/bin:$PATH
cd server
if [ "$spawn" ]; then
	probe="$spawn --env=XDG_RUNTIME_DIR=\$KEPT_RUN --env=QT_QPA_PLATFORM=offscreen --env=LANG=C.UTF-8 --env=LC_ALL=C.UTF-8 --env=LANGUAGE= $bin/keptbox-probe $bin/keptboxoverlay.so $bin/keptboxactions.so"
else
	probe="env XDG_RUNTIME_DIR=\$KEPT_RUN QT_QPA_PLATFORM=offscreen LANG=C.UTF-8 LC_ALL=C.UTF-8 LANGUAGE= $bin/keptbox-probe $bin/keptboxoverlay.so $bin/keptboxactions.so"
fi
KEPT_DOLPHIN_PROBE="$probe" go test ./internal/desktop -count=1 -run 'TestDolphinsPlugin$' -v
# The Share menu: found as KDE's menu finds it, called what it should be, and the program started with the files, whatever their names.
share=$(mktemp -d "$HOME/.cache/keptbox-share-XXXXXX"); trap 'rm -rf "$share"' EXIT
mkdir -p "$share/plugins/kf6/purpose" "$share/data/applications"
cp "$bin/keptboxshare.so" "$share/plugins/kf6/purpose/"
printf '#!/bin/sh\nprintf "%%s\\n" "$@" > "%s/got"\n' "$share" > "$share/program"; chmod +x "$share/program"
printf '[Desktop Entry]\nType=Application\nName=KeptBox\nExec=%s/program send %%F\n' "$share" > "$share/data/applications/app.keptbox.desktop.desktop"
touch "$share/a b.txt" "$share/ğüş & \$x.jpg"
host env QT_QPA_PLATFORM=offscreen LANG=tr_TR.UTF-8 LC_ALL=tr_TR.UTF-8 LANGUAGE=tr QT_PLUGIN_PATH="$share/plugins" XDG_DATA_HOME="$share/data" XDG_CACHE_HOME="$share/cache" \
	"$bin/keptbox-share-probe" "$share/a b.txt" "$share/ğüş & \$x.jpg" | grep keptboxshare
[ "$(cat "$share/got")" = "$(printf 'send\n%s\n%s' "$share/a b.txt" "$share/ğüş & \$x.jpg")" ] || { echo "the program was not started with the files:"; cat "$share/got"; exit 1; } >&2
echo "PASS the Share menu"
if [ "${1:-}" = "--look" ]; then
	out=$(realpath "${2:?the folder the picture goes to}")
	mkdir -p "$out"
	if [ "$spawn" ]; then
		look="$spawn --env=KEPT_RUN=\$KEPT_RUN --env=KEPT_FOLDER=\$KEPT_FOLDER --env=KEPT_PLUGIN=$bin/keptboxoverlay.so --env=KEPT_LOOK=$out $root/desktop/dolphin/look.sh"
	else
		look="env KEPT_PLUGIN=$bin/keptboxoverlay.so KEPT_LOOK=$out $root/desktop/dolphin/look.sh"
	fi
	KEPT_DOLPHIN_LOOK="$look" go test ./internal/desktop -count=1 -run 'TestDolphinLook$'
fi
