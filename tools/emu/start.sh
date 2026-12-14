#!/bin/sh
# Starts an emulator named k33 (Android 13), waits for it,
# and installs the x86-64 release APK. Run it on the host, not inside the Flatpak.
A=${ADB:-$HOME/Android/Sdk/platform-tools/adb}
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
export DISPLAY=${DISPLAY:-:0} WAYLAND_DISPLAY=${WAYLAND_DISPLAY:-wayland-1} XDG_RUNTIME_DIR=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}
[ -n "$XAUTHORITY" ] || export XAUTHORITY=$(ls $XDG_RUNTIME_DIR/.mutter-Xwaylandauth.* $XDG_RUNTIME_DIR/xauth_* 2>/dev/null | head -1)
CUDA_VISIBLE_DEVICES= setsid nohup $HOME/Android/Sdk/emulator/emulator -avd k33 -no-audio -gpu host -feature -HardwareDecoder > /tmp/kept-emu.log 2>&1 < /dev/null &
for i in $(seq 1 60); do [ "$(timeout 5 $A shell getprop sys.boot_completed </dev/null 2>/dev/null | tr -d '\r')" = 1 ] && break; sleep 3; done
echo "booted after $i tries"; sleep 8
timeout 90 $A install -r "$ROOT/mobile/build/app/outputs/flutter-apk/app-x86_64-release.apk" </dev/null | grep -c Success
timeout 10 $A shell am start -n app.keptbox.keptbox/.MainActivity </dev/null | tail -1
# Close it with: adb emu kill
