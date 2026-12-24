#!/bin/bash
# The three signs as icons for Windows, into FOLDER: at the lower left, where the Explorer's own are.   signs.sh FOLDER
set -euo pipefail
out=${1:?FOLDER}
sign() { # name colour path
  local n part pngs=()
  for n in 16 20 24 32 40 48 64 96 256; do
    part=$((n <= 24 ? n * 5 / 8 : n * 7 / 16)) # of a small icon more, or nothing is to be seen
    cat > "$out/$1.svg" <<S
<svg xmlns="http://www.w3.org/2000/svg" width="$n" height="$n"><svg x="0" y="$((n - part))" width="$part" height="$part" viewBox="0 0 32 32">
<circle cx="16" cy="16" r="16" fill="#fff"/><circle cx="16" cy="16" r="14" fill="$2"/><path d="$3" fill="none" stroke="#fff" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/></svg></svg>
S
    rsvg-convert "$out/$1.svg" -o "$out/$1-$n.png"; pngs+=("$out/$1-$n.png")
  done
  icotool -c -o "$out/$1.ico" "${pngs[@]:0:8}" --raw="${pngs[8]}"
}
sign problem '#d92d20' 'M11 11l10 10M21 11l-10 10'
sign going '#1570ef' 'M9 14a7.5 7.5 0 0 1 13-2.5M23 8v4h-4M23 18a7.5 7.5 0 0 1-13 2.5M9 24v-4h4'
sign kept '#12a150' 'M9.5 16.5l4.5 4.5 8.5-9'
