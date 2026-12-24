#!/bin/bash
# Run by tools/desktop-windows_test.sh inside the box of Containerfile. /src is the source, /out what was made.
set -uo pipefail
want=${*:-files program}; bad=0
export LC_ALL=C.UTF-8 WINEPREFIX=/tmp/wine WINEDLLOVERRIDES="mscoree,mshtml=" DISPLAY=:7
ok() { echo "ok    $1"; }
no() { echo "NOT   $1"; bad=1; }
is() { local what=$1; shift; if "$@"; then ok "$what"; else no "$what"; fi; }
until_() { for _ in $(seq "$1"); do "${@:2}" && return 0; sleep 0.5; done; return 1; } # half seconds
Xvfb :7 -screen 0 1280x800x24 >/dev/null 2>&1 &
wineboot -i >/dev/null 2>&1; wineserver -w

files() {
  cd /src/server || exit 1
  CGO_ENABLED=0 go build -o /tmp/kept ./cmd/kept || { no "a server to try against"; return; }
  for p in winfs desktop/onwindows; do GOOS=windows CGO_ENABLED=0 go test -c -o "/tmp/${p##*/}.exe" "./internal/$p" || { no "the tests of $p"; return; }; done
  /tmp/kept serve --listen 127.0.0.1:18095 --data-dir /tmp/kept-data >/tmp/kept.log 2>&1 &
  local server=$!
  until_ 40 curl -fsS -o /dev/null http://127.0.0.1:18095/api/v1/health 2>/dev/null
  curl -fsS -o /dev/null http://127.0.0.1:18095/api/v1/setup -H 'Content-Type: application/json' \
    -d '{"username":"alice","email":"alice@example.com","password":"correct horse battery"}' || { no "a server to try against"; tail -5 /tmp/kept.log; return; }
  # The Explorer's part (ADR 0091), and what asks it as the Explorer does.
  mkdir -p /tmp/marks; bash /src/desktop/windows/marks/make.sh /tmp/marks && x86_64-w64-mingw32-g++ -O2 -static -s -o /tmp/marks/try.exe /src/desktop/windows/marks/try.cpp -lole32 -luuid -lshell32 \
    || { no "the Explorer's part"; return; }
  cd /tmp || exit 1
  for t in winfs onwindows; do
    # shellcheck disable=SC2086
    if KEPT_TRY_SERVER=http://127.0.0.1:18095 KEPT_TRY_MARKS='Z:\tmp\marks' timeout 300 wine $t.exe -test.v ${ONLY:+-test.run $ONLY} >$t.log 2>&1; then ok "tests of $t: $(grep -c '^--- PASS' $t.log) passed, $(grep -c '^--- SKIP' $t.log) skipped"
    else no "tests of $t"; grep -v '^=== \|^--- PASS' $t.log | tail -40; fi
    grep -A2 '^--- SKIP' $t.log
  done
  kill $server
}

runs() { wine tasklist 2>/dev/null | grep -qi '^KeptBox\.exe'; }
gone() { ! runs; }
window() { xdotool search --name '^KeptBox$' >/dev/null 2>&1; }
program() {
  local home="$WINEPREFIX/drive_c/users/$(whoami)" ; local at="$home/AppData/Local/Programs/KeptBox"
  local key='HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\KeptBox'
  is "it installs without a question" timeout 120 wine /out/KeptBox-Setup.exe /S
  is "the program is in the person's own folder" cmp "$at/KeptBox.exe" /out/KeptBox.exe
  [ $bad = 0 ] || return
  is "it is in the start menu" test -f "$home/AppData/Roaming/Microsoft/Windows/Start Menu/Programs/KeptBox.lnk"
  local sendto="$home/AppData/Roaming/Microsoft/Windows/SendTo/KeptBox.lnk"
  is "and in Explorer's Send to" test -f "$sendto"
  is "Windows lists it" bash -c "wine reg query '$key' /v DisplayVersion >/dev/null 2>&1"
  wine "$at/KeptBox.exe" >/tmp/first.log 2>&1 &
  is "it starts and shows its window" until_ 60 window
  sleep 3; import -window root /out/window.png 2>/dev/null
  is "the second one hands over to the first" timeout 20 wine "$at/KeptBox.exe"
  is "and leaves one running" test "$(wine tasklist 2>/dev/null | grep -ci '^KeptBox\.exe')" = 1
  is "a new version installs over the one that runs" timeout 120 wine /out/KeptBox-Setup.exe /S
  is "which was ended for it" until_ 10 gone
  is "nothing is left beside it" test ! -e "$at/KeptBox.new.exe"
  wine "$at/KeptBox.exe" --hidden >/tmp/hidden.log 2>&1 &
  is "it starts without its window" until_ 60 runs
  sleep 3; is "which stays away" bash -c "! xdotool search --onlyvisible --name '^KeptBox\$' >/dev/null 2>&1"
  echo hello > "$home/a file.txt"
  is "it takes files from there" timeout 20 wine "$at/KeptBox.exe" send "$(winepath -w "$home/a file.txt" 2>/dev/null)"
  is "and shows what it does with them" until_ 10 xdotool search --onlyvisible --name '^KeptBox$'
  is "each once" bash -c "! ls '$home/AppData/Roaming/KeptBox/send/'* 2>/dev/null | grep -q ."
  mkdir -p "$home/KeptBox"; echo mine > "$home/KeptBox/mine.txt"; echo theirs > "$at/not-ours.txt"
  timeout 120 wine "$at/Uninstall.exe" /S
  is "it uninstalls" until_ 60 test ! -e "$at/KeptBox.exe"
  is "and was ended for that" until_ 10 gone
  is "what is not its own stays" cat "$home/KeptBox/mine.txt" "$at/not-ours.txt"
  is "Send to no longer has it" test ! -e "$sendto"
  is "Windows no longer lists it" bash -c "! wine reg query '$key' >/dev/null 2>&1"
  [ $bad = 0 ] || tail -n 5 /tmp/first.log /tmp/hidden.log
}
for w in $want; do $w; done
wineserver -k
[ $bad = 0 ] && echo "ALL PASSED" || echo "SOMETHING FAILED"
exit $bad
