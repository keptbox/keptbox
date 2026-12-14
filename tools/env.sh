# Sourced by the other tools: where the repository is, where logs go, and the toolchains of
# tools/README.md on PATH when they are where the lines below look. Set the variables yourself to use others.
ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
WORK=${KEPT_WORK:-$HOME/.cache/keptbox}
mkdir -p "$WORK"
for d in "$HOME/.local/opt/go/bin" "$HOME/go/bin" "$HOME/.local/opt/node/bin" "$HOME/.cargo/bin"; do
  [ -d "$d" ] && PATH=$d:$PATH
done
export PATH ROOT WORK
ADB=${ADB:-$HOME/Android/Sdk/platform-tools/adb}
# What the mobile checks need, as one line a host shell can take.
MOBILE_ENV='export PATH=$(ls -d $HOME/Android/Sdk/ndk/*/toolchains/llvm/prebuilt/linux-x86_64/bin 2>/dev/null | tail -1):$HOME/.local/opt/flutter/bin:$HOME/.local/opt/node/bin:$PATH ANDROID_HOME=${ANDROID_HOME:-$HOME/Android/Sdk} JAVA_HOME=${JAVA_HOME:-$HOME/.local/apps/android-studio/jbr}'
# Inside a Flatpak (VS Code's terminal) the browsers, Flutter and adb are on the host.
host() { if [ -f /.flatpak-info ] && command -v flatpak-spawn >/dev/null; then flatpak-spawn --host "$@"; else "$@"; fi; }
