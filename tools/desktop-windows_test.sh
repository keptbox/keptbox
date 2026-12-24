#!/bin/bash
# Tries the desktop program for Windows in Wine (ADR 0086): its files against a real KeptBox server, and what
# tools/desktop-windows.sh made: installing, starting, starting twice, installing over it, uninstalling.
#
#   tools/desktop-windows_test.sh FOLDER          the FOLDER tools/desktop-windows.sh filled
#   tools/desktop-windows_test.sh FOLDER files    only some: files, program
#
# ONLY=TestName runs only those of the file tests.
# Wine is not Windows. How it looks, the tray, the sign-in kept by Windows and a real NTFS are for a real one.
. "$(dirname "$0")/env.sh"
set -euo pipefail
OUT=$(cd "${1:?FOLDER}" && pwd); shift
host podman build -q -t localhost/keptbox-desktop-windows -f "$ROOT/desktop/windows/Containerfile" "$ROOT/desktop/windows" >/dev/null
host podman run --rm --security-opt label=disable --cpus "${CPUS:-4}" --memory "${MEMORY:-4g}" --shm-size 512m -e "ONLY=${ONLY:-}" -v "$ROOT:/src:ro" -v "$OUT:/out" -v keptbox-desktop-go:/root/go \
  -v keptbox-desktop-wincache:/root/.cache localhost/keptbox-desktop-windows bash /src/desktop/windows/try.sh "$@"
