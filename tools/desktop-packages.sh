#!/bin/bash
# The desktop program for Linux, in every form it is given out in (ADR 0083): an AppImage, a .deb, an .rpm, Arch's package,
# and the PKGBUILD for its user repository. Nothing but podman is needed: all of it is built in containers.
#
#   tools/desktop-packages.sh VERSION FOLDER     into FOLDER, from the files as they are now
#
# VERSION is a release number such as 0.9.0, or a commit: a build of no release never looks for new versions.
# UPDATE_KEYS as in the Makefile. tools/desktop-packages_test.sh installs and starts what came out.
. "$(dirname "$0")/env.sh"
set -euo pipefail
V=${1:?VERSION}; mkdir -p "${2:?FOLDER}"; OUT=$(cd "$2" && pwd)
[[ $V =~ ^[0-9A-Za-z.-]+$ ]] || { echo "$V is not a version" >&2; exit 2; }
KEYS=${UPDATE_KEYS:-}
LD="-s -w -X github.com/keptbox/keptbox/server/internal/version.Version=$V -X github.com/keptbox/keptbox/server/internal/version.Commit=$(git -C "$ROOT" rev-parse --short HEAD)${KEYS:+ -X github.com/keptbox/keptbox/server/internal/update.PublicKeys=$KEYS}"
EPOCH=$(git -C "$ROOT" log -1 --format=%ct)
# What the package managers compare: a build of no release is lower than any, and a later commit's is higher.
P=$V; [[ $V =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || P=0.0.0.$(date -u -d "@$EPOCH" +%Y%m%d%H%M).git${V//-/.}
box() { # image, its Containerfile
  host podman build -q -t "localhost/$1" -f "$ROOT/desktop/linux/$2" "$ROOT/desktop/linux" >/dev/null
}
run=(podman run --rm --security-opt label=disable --cpus "${CPUS:-4}")
PLUGINS="$WORK/dolphin-packages"; mkdir -p "$PLUGINS"
box keptbox-desktop-dolphin dolphin.Containerfile
host "${run[@]}" -v "$ROOT/desktop/dolphin:/src:ro" -v "$PLUGINS:/build" localhost/keptbox-desktop-dolphin \
  sh -c 'cmake -S /src -B /build -DCMAKE_BUILD_TYPE=Release >/dev/null && cmake --build /build -j4 && strip /build/bin/*.so' >&2
box keptbox-desktop-build Containerfile
host "${run[@]}" -v "$ROOT:/src:ro" -v "$PLUGINS/bin:/plugins:ro" -v "$OUT:/out" -v keptbox-desktop-go:/root/go -v keptbox-desktop-cache:/root/.cache \
  -e "PACKAGE_VERSION=$P" -e "LDFLAGS=$LD" -e "SOURCE_DATE_EPOCH=$EPOCH" localhost/keptbox-desktop-build bash /src/desktop/linux/pack.sh >&2
ls -la "$OUT"
