#!/bin/sh
# Draws Dolphin with the plugin, for tools/dolphin.sh --look: a nested KWin with no window on the screen,
# its own D-Bus and its own settings folders, Dolphin in it, a screenshot from inside. Nothing of the
# person's session or settings is touched. Runs on the machine itself; KEPT_FOLDER and KEPT_RUN come from
# the Go test (TestDolphinLook), KEPT_PLUGIN and KEPT_LOOK (the folder the picture goes to) from the script.
set -u
L=$KEPT_LOOK
rm -rf "$L/home"; mkdir -p "$L/home/config" "$L/home/data" "$L/home/state" "$L/home/cache" "$L/plugins/kf6/overlayicon"
cp "$KEPT_PLUGIN" "$L/plugins/kf6/overlayicon/"
printf '[Icons]\nTheme=breeze\n\n[General]\nColorScheme=BreezeLight\n' > "$L/home/config/kdeglobals"
printf '[General]\nShowFullPath=true\nVersion=202\nGlobalViewProps=true\n\n[MainWindow]\nMenuBar=Disabled\n' > "$L/home/config/dolphinrc"
mkdir -p "$L/home/state" "$L/home/data/dolphin/view_properties/global"
printf '[State]\n1400x800 screen: Height=800\n1400x800 screen: Width=1400\n' > "$L/home/state/dolphinstaterc"
printf '[Dolphin]\nViewMode=1\nVisibleRoles=Details_text,Details_size,Details_modificationtime\nVersion=4\n' > "$L/home/data/dolphin/view_properties/global/.directory"
export XDG_RUNTIME_DIR="$KEPT_RUN" XDG_CONFIG_HOME="$L/home/config" XDG_DATA_HOME="$L/home/data" \
  XDG_STATE_HOME="$L/home/state" XDG_CACHE_HOME="$L/home/cache" QT_PLUGIN_PATH="$L/plugins" \
  QT_QPA_PLATFORMTHEME=kde KDE_FULL_SESSION=true XDG_CURRENT_DESKTOP=KDE
unset WAYLAND_DISPLAY DISPLAY DBUS_SESSION_BUS_ADDRESS
dbus-run-session -- sh -c '
  kwin_wayland --virtual --width 1400 --height 800 --socket kept-look --no-lockscreen >"$1/kwin.log" 2>&1 &
  k=$!
  for i in $(seq 50); do [ -S "$XDG_RUNTIME_DIR/kept-look" ] && break; sleep 0.2; done
  export WAYLAND_DISPLAY=kept-look QT_QPA_PLATFORM=wayland
  dolphin --new-window "$KEPT_FOLDER" >"$1/dolphin.log" 2>&1 &
  d=$!
  sleep 6
  spectacle -b -n -f -o "$1/dolphin.png" >"$1/spectacle.log" 2>&1
  kill $d; sleep 0.5; kill $k
' sh "$L"
rm -rf "$L/home" "$L/plugins"
ls -la "$L/dolphin.png"
