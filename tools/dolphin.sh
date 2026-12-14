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
if ! host podman image exists "$image"; then
	host podman build -t "$image" -f "$root/desktop/dolphin/Containerfile" "$root/desktop/dolphin"
fi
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
