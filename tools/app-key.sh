#!/bin/bash
# Makes the Android app's signing key, once, and tells the app's build where it is. For whoever hands the app
# out: every later version must be signed with the same key, or phones refuse it as an update.
#
#   tools/app-key.sh [KEY_FILE]      (~/keptbox-app.jks unless said)
#
# It makes KEY_FILE and mobile/android/key.properties (its password; git ignores it), both for you alone to read.
# Never overwrites either. The certificate, which anyone can read in the APK, says only "KeptBox": keytool by hand
# asks for a name, a town and a country, and they end up there. This is not the key updates are signed with
# (kept update keygen, ADR 0049).
set -euo pipefail
. "$(dirname "$0")/env.sh"
KEY=$(realpath -m "${1:-$HOME/keptbox-app.jks}")
PROPS=${KEPT_KEY_PROPERTIES:-$ROOT/mobile/android/key.properties}
case $KEY in "$ROOT"/*) echo "Keep the key outside the repository: $KEY" >&2; exit 2 ;; esac
for f in "$KEY" "$PROPS"; do
  [ ! -e "$f" ] || { echo "$f is there already, and was left as it is. A new key would lock out every phone that has the app." >&2; exit 1; }
done
KEYTOOL=$(host sh -c "$MOBILE_ENV; ls \"\$JAVA_HOME/bin/keytool\" 2>/dev/null || command -v keytool") || { echo "keytool is missing: it comes with Java (Android Studio has one)" >&2; exit 1; }
umask 077
PASS=$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')
# The password goes in by standard input, not on the command line, where other programs could read it.
printf '%s\n%s\n' "$PASS" "$PASS" | host "$KEYTOOL" -genkeypair -keystore "$KEY" -storetype PKCS12 -alias keptbox \
  -keyalg RSA -keysize 4096 -validity 10950 -dname "CN=KeptBox" > "$WORK/app-key.log" 2>&1 || { cat "$WORK/app-key.log" >&2; exit 1; }
chmod 600 "$KEY"
printf 'storeFile=%s\nstorePassword=%s\nkeyAlias=keptbox\nkeyPassword=%s\n' "$KEY" "$PASS" "$PASS" > "$PROPS"
echo "The app's signing key:    $KEY"
echo "Its password, for builds: $PROPS"
echo
echo "Copy both files to two places that are not this computer (a USB stick, a password manager), now."
echo "Without them no update can ever be made for the phones that have the app. Show them to nobody."
echo "Phones with the app signed with the debug key must remove it once, then install the new one and sign in."
