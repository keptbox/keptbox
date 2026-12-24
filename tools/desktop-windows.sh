#!/bin/bash
# The desktop program for Windows (ADR 0086): KeptBox.exe on its own, and KeptBox-Setup.exe, which installs it for one person.
# Nothing but podman is needed. Neither is signed: Windows warns before the first start.
#
#   tools/desktop-windows.sh VERSION FOLDER      into FOLDER, from the files as they are now
#
# VERSION and UPDATE_KEYS as for tools/desktop-packages.sh. tools/desktop-windows_test.sh tries what came out, in Wine.
. "$(dirname "$0")/env.sh"
set -euo pipefail
V=${1:?VERSION}; mkdir -p "${2:?FOLDER}"; OUT=$(cd "$2" && pwd)
[[ $V =~ ^[0-9A-Za-z.-]+$ ]] || { echo "$V is not a version" >&2; exit 2; }
KEYS=${UPDATE_KEYS:-}
LD="-s -w -X github.com/keptbox/keptbox/server/internal/version.Version=$V -X github.com/keptbox/keptbox/server/internal/version.Commit=$(git -C "$ROOT" rev-parse --short HEAD)${KEYS:+ -X github.com/keptbox/keptbox/server/internal/update.PublicKeys=$KEYS}"
N=0.0.0.0; [[ $V =~ ^([0-9]+\.[0-9]+\.[0-9]+)(-.*)?$ ]] && N=${BASH_REMATCH[1]}.0
host podman build -q -t localhost/keptbox-desktop-windows -f "$ROOT/desktop/windows/Containerfile" "$ROOT/desktop/windows" >/dev/null
host podman run --rm --security-opt label=disable --cpus "${CPUS:-4}" -v "$ROOT:/src:ro" -v "$OUT:/out" -v keptbox-desktop-go:/root/go \
  -v keptbox-desktop-wincache:/root/.cache -e "VERSION=$V" -e "NUMBERS=$N" -e "LDFLAGS=$LD" -e "SOURCE_DATE_EPOCH=$(git -C "$ROOT" log -1 --format=%ct)" \
  localhost/keptbox-desktop-windows bash /src/desktop/windows/pack.sh >&2
ls -la "$OUT"
