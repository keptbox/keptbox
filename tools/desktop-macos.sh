#!/bin/bash
# The desktop program for macOS (ADR 0087): KeptBox.app for Apple and Intel processors in one, in KeptBox.dmg. Runs on a Mac with
# Xcode's command line tools and Go; Apple's tools run nowhere else. Not signed with an Apple account: macOS asks before the first start.
#
#   tools/desktop-macos.sh VERSION FOLDER      into FOLDER, from the files as they are now
#
# UPDATE_KEYS as in the Makefile. tools/desktop-macos_test.sh tries what came out.
set -euo pipefail
[ "$(uname)" = Darwin ] || { echo "only on a Mac" >&2; exit 2; }
ROOT=$(cd "$(dirname "$0")/.." && pwd); HERE=$ROOT/desktop/macos
V=${1:?VERSION}; mkdir -p "${2:?FOLDER}"; OUT=$(cd "$2" && pwd)
[[ $V =~ ^[0-9A-Za-z.-]+$ ]] || { echo "$V is not a version" >&2; exit 2; }
N=0.0.0; [[ $V =~ ^([0-9]+\.[0-9]+\.[0-9]+)(-.*)?$ ]] && N=${BASH_REMATCH[1]}
OLDEST=13.0 # what Go's own programs need
P=github.com/keptbox/keptbox/server/internal
LD="-s -w -X $P/version.Version=$V -X $P/version.Commit=${COMMIT:-$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo unknown)}${UPDATE_KEYS:+ -X $P/update.PublicKeys=$UPDATE_KEYS}"
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
export CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=$OLDEST
one() { # GOARCH, and Apple's name for it
  (cd "$ROOT/server" && GOARCH=$1 CC="clang -arch $2" CXX="clang++ -arch $2" go build -trimpath -ldflags "$LD" -o "$work/$1" ./cmd/keptbox-desktop)
}
one arm64 arm64 2> "$work/arm64.log" & a=$!
one amd64 x86_64 2> "$work/amd64.log" & b=$!
ok=1; wait $a || ok=0; wait $b || ok=0
[ $ok = 1 ] || { cat "$work"/*.log >&2; exit 1; }

APP=$work/dmg/KeptBox.app; mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
lipo -create "$work/arm64" "$work/amd64" -output "$APP/Contents/MacOS/KeptBox"
! grep -qaF "$HOME/" "$APP/Contents/MacOS/KeptBox" || { echo "the program names whoever built it" >&2; exit 1; }
# Only what every Mac has.
extra=$(otool -L "$APP/Contents/MacOS/KeptBox" | awk '/^\t/{print $1}' | grep -vE '^(/usr/lib/|/System/Library/)' || true)
[ -z "$extra" ] || { echo "the program needs files a Mac may lack: $extra" >&2; exit 1; }
sed -e "s/@VERSION@/$V/" -e "s/@NUMBERS@/$N/" -e "s/@OLDEST@/$OLDEST/" "$HERE/Info.plist.in" > "$APP/Contents/Info.plist"
plutil -lint -s "$APP/Contents/Info.plist"
plutil -lint -s "$HERE"/*.lproj/InfoPlist.strings
cp -R "$HERE/KeptBox.icns" "$HERE"/*.lproj "$APP/Contents/Resources/"; cp "$ROOT/LICENSE" "$APP/Contents/Resources/LICENSE.txt"
# What marks the files in the Finder (ADR 0091), a small program of its own inside: the Finder starts it, the person allows it.
extension() { # its name, its folder, the framework it needs
  local ext=$APP/Contents/PlugIns/$1.appex; mkdir -p "$ext/Contents/MacOS" "$ext/Contents/Resources"
  clang -arch arm64 -arch x86_64 -mmacosx-version-min=$OLDEST -Os -fobjc-arc -fapplication-extension -Wall -Werror -framework Cocoa ${3:+-framework $3} \
    -e _NSExtensionMain -o "$ext/Contents/MacOS/$1" "$HERE/$2/$1.m"
  sed -e "s/@NUMBERS@/$N/" -e "s/@OLDEST@/$OLDEST/" "$HERE/$2/Info.plist.in" > "$ext/Contents/Info.plist"
  cp "$HERE/KeptBox.icns" "$ext/Contents/Resources/"
  plutil -lint -s "$ext/Contents/Info.plist"
}
extension KeptBoxFinder finder FinderSync
extension KeptBoxShare share # KeptBox in the Share menu (ADR 0098)
xattr -cr "$APP"
codesign --force --sign - --identifier app.keptbox.desktop.finder --entitlements "$HERE/finder/box.entitlements" "$APP/Contents/PlugIns/KeptBoxFinder.appex" 2>/dev/null # from the inside out
codesign --force --sign - --identifier app.keptbox.desktop.share --entitlements "$HERE/share/box.entitlements" "$APP/Contents/PlugIns/KeptBoxShare.appex" 2>/dev/null
codesign --force --sign - --identifier app.keptbox.desktop "$APP" 2>/dev/null # by nobody, but Apple's processors start nothing without
codesign --verify --strict "$APP"
rm -rf "$OUT/KeptBox.app" "$OUT/KeptBox.dmg"; cp -R "$APP" "$OUT/"
ln -s /Applications "$work/dmg/Applications"
# hdiutil can fail for a moment, as with "Resource busy". It says why now, and is asked again: on 2026-12-26 this script
# ended on GitHub's Mac without a word, most likely here.
for i in 1 2 3 4; do
  hdiutil create -ov -volname KeptBox -srcfolder "$work/dmg" -fs APFS -format ULFO "$OUT/KeptBox.dmg" > "$work/image.log" 2>&1 && break
  cat "$work/image.log" >&2; [ $i -lt 4 ] || { echo "the disk image could not be made" >&2; exit 1; }
  sleep $((i * 10))
done
# For tools/publish.sh, which signs it on another computer and cannot look into it: what it was made from, by the names git has for the two folders.
from=$(git -C "$ROOT" rev-parse HEAD:server HEAD:desktop 2>/dev/null | tr '\n' ' ') || from=
[ -n "$from" ] && [ -z "$(git -C "$ROOT" status --porcelain -- server desktop)" ] || from="files not committed"
echo "$V $(shasum -a 256 < "$OUT/KeptBox.dmg" | cut -d' ' -f1) ${from% }" > "$OUT/KeptBox.dmg.txt"
ls -la "$OUT"
