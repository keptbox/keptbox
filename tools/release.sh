#!/bin/bash
# The server and the release APKs (arm64 for phones, x86-64 for the emulator) of the commit checked out.
# Close the emulator first: with it and an editor open the build does not fit in 16 GB, and a build
# the kernel killed leaves the old APK looking fresh. Look for the "Built" lines.
. "$(dirname "$0")/env.sh"
cd "$ROOT" && make build > "$WORK/build.log" 2>&1 && bin/kept version | head -1 || { tail -5 "$WORK/build.log"; exit 1; }
host sh -c "$MOBILE_ENV; cd '$ROOT/mobile' && flutter build apk --release --split-per-abi --target-platform android-arm64,android-x64 > '$WORK/release.log' 2>&1; r=\$?; (cd android && ./gradlew --stop >/dev/null 2>&1); exit \$r"
echo "build=$?"; grep -E '✓ Built|^e: |What went wrong' -A1 "$WORK/release.log" | head -6 | cut -c1-150
echo "Keep mobile/build/app/outputs/mapping/release/mapping.txt with each build handed out: crash reports need it."
