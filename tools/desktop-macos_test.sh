#!/bin/bash
# Tries the desktop program for macOS on this Mac (ADR 0087): its files against a real KeptBox server, the watch, and what
# tools/desktop-macos.sh made: opening the disk image, starting, starting twice, opening again, ending as at shut-down.
#
#   tools/desktop-macos_test.sh FOLDER                 the FOLDER tools/desktop-macos.sh filled
#   tools/desktop-macos_test.sh FOLDER files|program   only some
#
# The program runs in a home folder of its own, so that nothing of whoever runs this is touched. Somebody has to be signed in
# at the Mac's screen. How it looks is for a person's eye.
set -uo pipefail
[ "$(uname)" = Darwin ] || { echo "only on a Mac" >&2; exit 2; }
ROOT=$(cd "$(dirname "$0")/.." && pwd); OUT=$(cd "${1:?FOLDER}" && pwd); shift
WHAT=${*:-files program}; W=$(mktemp -d /tmp/kb.XXXXXX); bad=0 # short: a socket's path has at most 103 bytes
end() { hdiutil detach -quiet "$W/image" 2>/dev/null; for p in ${P:-} ${two:-}; do kill "$p" 2>/dev/null; done; sleep 1; rm -rf "$W"; }
trap end EXIT
ok() { echo "ok    $1"; }
no() { echo "FAIL  $1"; bad=1; }
is() { local say=$1; shift; if "$@" >/dev/null 2>&1; then ok "$say"; else no "$say"; fi; }
alive() { if kill -0 "$2" 2>/dev/null; then ok "$1"; else no "$1"; grep -v '^$' "$3" | head -12 | sed 's/^/      /'; fi; } # why it ended, in its own words
until_() { local n=$1; shift; for _ in $(seq "$((n * 5))"); do "$@" >/dev/null 2>&1 && return 0; sleep 0.2; done; return 1; }

files() { # each package's tests in parts, at the same time
  cd "$ROOT/server" || exit 1
  export TMPDIR; TMPDIR=$(cd "$W" && pwd -P) # /tmp and /var are links here, and the program keeps a folder by its real path
  for p in macfs desktop; do go test -c -o "$W/$p.test" "./internal/$p" 2> "$W/$p.log" || { cat "$W/$p.log"; no "$p builds"; return; }; done
  N=6
  "$W/desktop.test" -test.list . | grep ^Test > "$W/all"
  (cd internal/macfs && "$W/macfs.test" -test.timeout 2m > "$W/macfs.out" 2>&1; echo $? > "$W/macfs.rc") &
  for i in $(seq 0 $((N - 1))); do
    names=$(awk -v n=$N -v i="$i" 'NR % n == i' "$W/all" | paste -sd'|' -)
    (cd internal/desktop && "$W/desktop.test" -test.timeout 5m -test.run "^($names)\$" > "$W/desktop$i.out" 2>&1; echo $? > "$W/desktop$i.rc") &
  done
  wait
  for r in "$W"/*.rc; do
    n=$(basename "$r" .rc)
    if [ "$(cat "$r")" = 0 ]; then ok "tests of $n"; else no "tests of $n"; grep -E -- '--- FAIL|_test.go:|^panic' "$W/$n.out" | head -10; fi
  done
}

program() {
  mkdir -p "$W/image" "$W/home/Library/Application Support" "$W/Applications"
  is "the disk image opens" hdiutil attach -nobrowse -quiet -readonly -mountpoint "$W/image" "$OUT/KeptBox.dmg"
  is "it leads to the Applications folder" test "$(readlink "$W/image/Applications")" = /Applications
  is "the program is copied out" ditto "$W/image/KeptBox.app" "$W/Applications/KeptBox.app"
  app=$W/Applications/KeptBox.app/Contents/MacOS/KeptBox
  is "its signature holds" codesign --verify --strict "$W/Applications/KeptBox.app"
  for a in arm64 x86_64; do is "it has a part for $a" lipo "$app" -verify_arch $a; done
  local ext name box
  for name in KeptBoxFinder KeptBoxShare; do
    ext="$W/Applications/KeptBox.app/Contents/PlugIns/$name.appex"
    is "$name is signed" codesign --verify --strict "$ext"
    for a in arm64 x86_64; do is "and has a part for $a" lipo "$ext/Contents/MacOS/$name" -verify_arch $a; done
    box=$(codesign -d --entitlements - --xml "$ext" 2>/dev/null)
    is "it is in a box, with the program's socket as its one way out" bash -c 'grep -q "app-sandbox.*run/desktop" <<< "$1" && ! grep -q "network.client\|read-write" <<< "$1"' - "$box"
  done
  is "it says its version" bash -c "'$app' version | grep -q '^keptbox-desktop '"
  if arch -x86_64 /usr/bin/true 2>/dev/null; then is "the Intel part runs" arch -x86_64 "$app" version; else echo "      no Rosetta here: the Intel part is not tried"; fi
  export HOME=$W/home
  sock="$HOME/Library/Application Support/KeptBox/run/desktop.sock"
  "$app" --hidden > "$W/one.log" 2>&1 & P=$!
  is "it starts" until_ 20 test -S "$sock"
  sleep 2
  # A virtual Mac without a graphics card (GitHub's) cannot open any window: nothing more to try there.
  if ! kill -0 $P 2>/dev/null && grep -q 'NSGL: Failed to find a suitable pixel format' "$W/one.log"; then
    echo "      no graphics card here: starting, staying and ending are NOT tried"; P=; return
  fi
  alive "and stays" $P "$W/one.log"
  "$app" > "$W/two.log" 2>&1 & two=$!
  is "a second start ends by itself" until_ 10 bash -c "! kill -0 $two"
  alive "and leaves the first" $P "$W/one.log"
  is "settings are the person's alone" bash -c "[ \"\$(stat -f %Lp '$HOME/Library/Application Support/KeptBox/run')\" = 700 ]"
  # What the Share menu's part says to it.
  echo hello > "$W/shared.txt"
  is "it takes files to send" bash -c '(printf "{\"op\":\"send\",\"paths\":[\"%s\"]}\n" "$1"; sleep 1) | nc -U "$2" | grep -q "\"op\":\"ok\""' - "$W/shared.txt" "$sock"
  alive "and goes on" $P "$W/one.log"
  # As macOS does when it shuts down or somebody signs out: it asks, and waits for the program to end.
  cat > "$W/quit.swift" <<'S'
import AppKit
let p = pid_t(CommandLine.arguments[1])!
exit(NSRunningApplication(processIdentifier: p)?.terminate() == true ? 0 : 1)
S
  is "it can be asked to end" swift "$W/quit.swift" $P
  is "and does" until_ 15 bash -c "! kill -0 $P"
  wait $P 2>/dev/null; P=
  is "nothing is left behind it" test ! -e "$sock"
  # A home folder whose path is too long for a socket: still only one program keeps the folders.
  export HOME=$W/$(printf 'a%.0s' $(seq 90))
  mkdir -p "$HOME/Library/Application Support"
  "$app" --hidden > "$W/three.log" 2>&1 & P=$!
  is "it starts with a long home path" until_ 20 test -e "$HOME/Library/Application Support/KeptBox/desktop.json.lock"
  sleep 2
  alive "and stays" $P "$W/three.log"
  "$app" --hidden > "$W/four.log" 2>&1 & two=$!
  is "a second start there ends too" until_ 10 bash -c "! kill -0 $two"
}

for w in $WHAT; do $w; done
[ $bad = 0 ] && echo "ALL PASSED" || { echo "NOT ALL PASSED"; exit 1; }
