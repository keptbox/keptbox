#!/bin/bash
# Makes a release to put on GitHub (ADR 0049): the server for linux-amd64 and linux-arm64 (a Raspberry Pi with
# a 64-bit system), the Android app and the desktop program for Linux (tools/desktop-packages.sh) and Windows (tools/desktop-windows.sh), the one for macOS made on a Mac before (tools/desktop-macos.sh), all with the release's number, and keptbox.json, signed with the owner's key, which every KeptBox reads once a
# day to hear of it. Everything lands in dist/VERSION, to upload as the release's files.
#
#   tools/publish.sh VERSION KEY_FILE [--important] [--no-app] [--no-desktop] [--mac KeptBox.dmg] [--repository KEY_FOLDER]
#
# VERSION is a release number such as 0.9.0 (the tag is vVERSION). KEY_FILE is the private key from
# kept update keygen: it is only read by kept update sign, never copied. --important marks a security
# fix (administrators see it in red). The app must be signed with its own key (tools/app-key.sh): with the debug
# key this stops, because phones that installed such a release could never be updated. Close the emulator first, as for tools/release.sh.
# --repository: KEY_FOLDER is the packages' own key (tools/package-repo.sh key); their repository for apt, dnf and zypper goes with the release.
set -euo pipefail
. "$(dirname "$0")/env.sh"
V=${1:?VERSION}; KEY=${2:?KEY_FILE}; shift 2
IMPORTANT=(); APP=1; DESKTOP=1; MAC=; REPO=
while [ $# -gt 0 ]; do
  a=$1; shift
  case $a in
    --mac) MAC=$(realpath -- "${1:?--mac: which file}"); shift ;;
    --repository) REPO=$(realpath -- "${1:?--repository: which key folder}"); shift ;;
    --important) IMPORTANT=(--important) ;;
    --no-app) APP=0 ;;
    --no-desktop) DESKTOP=0 ;;
    *) echo "unknown: $a" >&2; exit 2 ;;
  esac
done
[[ $V =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "$V is not a release number like 1.2.3" >&2; exit 2; }
[ -f "$KEY" ] || { echo "no key at $KEY" >&2; exit 2; }
[ -z "$REPO" ] || { [ -d "$REPO" ] && [ $DESKTOP = 1 ]; } || { echo "--repository wants a key folder, and the packages for Linux" >&2; exit 2; }
# All of it is made from the files as they are committed: those the tag will be put on.
changed=$(git -C "$ROOT" status --porcelain) && [ -z "$changed" ] || { echo "not committed:"$'\n'"$changed" >&2; exit 2; }
# The disk image cannot be looked into here: what made it wrote beside it its version, its checksum and the source it is of.
[ -z "$MAC" ] || [ "$(cat "$MAC.txt" 2>/dev/null)" = "$V $(sha256sum < "$MAC" | cut -d' ' -f1) $(git -C "$ROOT" rev-parse HEAD:server) $(git -C "$ROOT" rev-parse HEAD:desktop)" ] ||
  { echo "$MAC is not of $V and of this source, as $MAC.txt says it: both come from tools/desktop-macos.sh $V" >&2; exit 2; }
[ $APP = 0 ] || [ -f "$ROOT/mobile/android/key.properties" ] || { echo "the app has no signing key of its own yet: run tools/app-key.sh once (or --no-app)" >&2; exit 2; }
[ "$(grep -cF -e "keptbox/keptbox:$V" -e "version: \"$V\"" "$ROOT/deploy/casaos/docker-compose.yml")" = 2 ] || { echo "deploy/casaos/docker-compose.yml names another release than $V: change both numbers and commit" >&2; exit 2; }
IFS=. read -r MA MI PA <<<"$V"
CODE=$((MA * 10000 + MI * 100 + PA)) # Android's version code: each release higher than the last
BASE="https://github.com/keptbox/keptbox/releases/download/v$V"
NOTES="https://github.com/keptbox/keptbox/releases/tag/v$V"
OUT="$ROOT/dist/$V"
rm -rf "$OUT" && mkdir -p "$OUT"

cd "$ROOT" && make build VERSION="$V" > "$WORK/publish-build.log" 2>&1 || { tail -5 "$WORK/publish-build.log"; exit 1; }
[ "$(bin/kept version | head -1 | awk '{print $2}')" = "$V" ] || { bin/kept version; echo "the build does not say $V" >&2; exit 1; }
cp bin/kept "$OUT/kept-$V-linux-amd64"
# The web app is built already: the same program once more, for the other processor.
make build-arm64 VERSION="$V" >> "$WORK/publish-build.log" 2>&1 || { tail -5 "$WORK/publish-build.log"; exit 1; }
cp bin/kept-arm64 "$OUT/kept-$V-linux-arm64"
for P in linux-amd64 linux-arm64; do
  bin/kept update sign --key "$KEY" --binary "$OUT/kept-$V-$P" --version "$V" --platform $P \
    --url "$BASE/kept-$V-$P" --notes "$NOTES" "${IMPORTANT[@]}" --manifest "$OUT/keptbox.json"
done

if [ $APP = 1 ]; then
  # Built in a folder of its own: Dart writes the path it was built at into the app, and that of a home folder
  # names its owner. Only what git knows goes there, and a link to key.properties.
  B=/var/tmp/keptbox
  host sh -c "rm -rf $B && mkdir -m 700 $B"
  git -C "$ROOT" archive HEAD mobile | host tar -x -C $B
  host ln -s "$ROOT/mobile/android/key.properties" $B/mobile/android/key.properties
  host sh -c "$MOBILE_ENV; cd $B/mobile && flutter build apk --release --split-per-abi --target-platform android-arm64 \
    --build-name $V --build-number $CODE --dart-define=KEPT_VERSION=$V > '$WORK/publish-app.log' 2>&1; r=\$?; (cd android && ./gradlew --stop >/dev/null 2>&1); exit \$r" \
    || { tail -20 "$WORK/publish-app.log"; exit 1; }
  APK="$WORK/publish-$V.apk"
  host cp $B/mobile/build/app/outputs/flutter-apk/app-arm64-v8a-release.apk "$APK"
  host cp $B/mobile/build/app/outputs/mapping/release/mapping.txt "$WORK/mapping-$V.txt" # for crash reports; not published
  host rm -rf $B
  CERT=$(host sh -c "$MOBILE_ENV; \$(ls -d \$ANDROID_HOME/build-tools/* | tail -1)/apksigner verify --print-certs '$APK'") || { echo "the app is not signed" >&2; exit 1; }
  ! grep -q "CN=Android Debug" <<<"$CERT" || { echo "the app came out signed with the debug key: not released" >&2; exit 1; }
  # A phone takes an update only from the key of the app it has. With another one nobody could update: whoever makes an app of their own puts their key's sum there.
  grep -qF "certificate SHA-256 digest: $(cat "$ROOT/mobile/android/signing-certificate.sha256")" <<<"$CERT" ||
    { echo "the app is signed with another key than mobile/android/signing-certificate.sha256 names: not released" >&2; exit 1; }
  mv "$APK" "$OUT/KeptBox.apk" # without the number: releases/latest/download/KeptBox.apk is then always the newest
  bin/kept update sign --key "$KEY" --binary "$OUT/KeptBox.apk" --version "$V" --platform android \
    --url "$BASE/KeptBox.apk" --manifest "$OUT/keptbox.json"
fi

# Nothing of whoever builds it goes out: not the name, not the home folder, also not inside the app's archive and the packages.
ME=$(id -un); L=$(mktemp -d); trap 'rm -rf "$L"' EXIT
if [ $DESKTOP = 1 ]; then
  D="$WORK/publish-desktop"; rm -rf "$D"
  { tools/desktop-packages.sh "$V" "$D" && tools/desktop-packages_test.sh "$D"; } > "$WORK/publish-desktop.log" 2>&1 || { tail -20 "$WORK/publish-desktop.log"; exit 1; }
  cp "$D"/KeptBox-* "$OUT/" # without the number, as the app: releases/latest/download/... is then always the newest
  cp "$D/keptbox-desktop" "$WORK"/dolphin-packages/bin/*.so "$L/" # what is in them, not packed: looked through below
  bin/kept update sign --key "$KEY" --binary "$OUT/KeptBox-x86_64.AppImage" --version "$V" --platform desktop-linux-amd64 \
    --url "$BASE/KeptBox-x86_64.AppImage" --manifest "$OUT/keptbox.json"
  if [ -n "$REPO" ]; then
    rm -rf "$WORK/publish-repository"; tools/package-repo.sh make "$OUT" "$WORK/publish-repository"
    tools/package-repo.sh sign "$WORK/publish-repository" "$REPO" "$OUT/keptbox-repository.tar.gz"
  fi
  W="$WORK/publish-windows"; rm -rf "$W"
  { tools/desktop-windows.sh "$V" "$W" && tools/desktop-windows_test.sh "$W"; } > "$WORK/publish-windows.log" 2>&1 || { tail -20 "$WORK/publish-windows.log"; exit 1; }
  cp "$W/KeptBox-Setup.exe" "$OUT/"; cp "$W/KeptBox.exe" "$L/"
  bin/kept update sign --key "$KEY" --binary "$OUT/KeptBox-Setup.exe" --version "$V" --platform desktop-windows-amd64 \
    --url "$BASE/KeptBox-Setup.exe" --manifest "$OUT/keptbox.json"
fi
if [ -n "$MAC" ]; then
  cp "$MAC" "$OUT/KeptBox.dmg"
  for P in arm64 amd64; do # one file for both processors
    bin/kept update sign --key "$KEY" --binary "$OUT/KeptBox.dmg" --version "$V" --platform desktop-darwin-$P \
      --url "$BASE/KeptBox.dmg" --manifest "$OUT/keptbox.json"
  done
fi
[ $APP = 0 ] || (cd "$L" && python3 -I -m zipfile -e "$OUT/KeptBox.apk" .)
if grep -rlaiE "/home/|/$ME/|$ME@" "$L" "$OUT" | while read -r f; do grep -aoiE "/home/$ME|/$ME/[ -~]{0,60}|$ME@[ -~]{0,40}" "$f" | head -3 | sed "s|^|${f##*/}: |"; done | grep .; then
  echo "the files above name whoever built them: not released" >&2; rm -r "$OUT"; exit 1
fi

(cd "$OUT" && sha256sum -- * > SHA256SUMS)
echo "Release $V is in $OUT:"; ls -la "$OUT"
cat <<NEXT

To publish it (the tag must be v$V, so that the links in keptbox.json work):
  gh release create v$V $OUT/* --title "KeptBox $V" --notes-file docs/releases/$V.md
The Docker image, for both processors: on GitHub, Actions → "Publish the Docker image" → Run workflow, with $V.
$([ -n "$MAC" ] || echo "WITHOUT the program for macOS: the site and the notes link to KeptBox.dmg. On GitHub, Actions → \"The desktop program for macOS\" → Run workflow, with $V; then again with --mac.")
$([ -n "$REPO" ] || echo "WITHOUT the package repository (--repository): apt, dnf and zypper go on offering the version of the last release that had one.")
The documentation, once the release is out: Actions → "Publish the documentation" → Run workflow. It takes the package repository from the release.
$([ $DESKTOP = 1 ] && echo "For Arch's user repository, once the release is out: $WORK/publish-desktop/PKGBUILD")
$([ $APP = 1 ] && echo "Keep $WORK/mapping-$V.txt: crash reports from this app need it.")
NEXT
