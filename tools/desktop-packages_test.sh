#!/bin/bash
# Installs what tools/desktop-packages.sh made on the systems it is for, in containers of their own, and starts it there.
#
#   tools/desktop-packages_test.sh FOLDER [NAME...]    all of them, or some: debian12 debian13 ubuntu2204 fedora opensuse almalinux9 arch pkgbuild
#                                                      appimage appimage-fuse window tray
#
# "window" opens the installed program and the AppImage on a screen of its own (Xvfb) and leaves FOLDER/window-*.png to look at.
. "$(dirname "$0")/env.sh"
set -uo pipefail
IN=$(cd "${1:?FOLDER}" && pwd); shift
all="debian12 debian13 ubuntu2204 fedora opensuse almalinux9 arch pkgbuild appimage appimage-fuse window tray"
want=$("$IN/keptbox-desktop" version 2>/dev/null || host "$IN/keptbox-desktop" version)
bad=0
# After each install: the program says its version by its own name, finds every library, is in the menu once, and goes whole.
check='set -e
[ "$(keptbox-desktop version)" = "$WANT" ]
if LD_TRACE_LOADED_OBJECTS=1 /usr/bin/keptbox-desktop | grep "not found"; then exit 1; fi
grep -qx "Exec=keptbox-desktop send %F" /usr/share/applications/app.keptbox.desktop.desktop
if grep X-AppImage /usr/share/applications/app.keptbox.desktop.desktop; then exit 1; fi
for f in /usr/share/icons/hicolor/scalable/apps/app.keptbox.desktop.svg /usr/share/metainfo/app.keptbox.desktop.metainfo.xml /usr/lib/keptbox-desktop/keptboxoverlay.so /usr/lib/keptbox-desktop/keptboxshare.so; do [ -s $f ]; done
[ "$(stat -c "%U %a" /usr/lib/keptbox-desktop/keptbox-desktop)" = "root 755" ]'
# What other programs update an AppImage by: where to look, a .zsync made of this very file, and the version in its menu entry.
delta='set -x; image=/in/KeptBox-x86_64.AppImage
[ "$($image --appimage-updateinformation)" = "gh-releases-zsync|keptbox|keptbox|latest|KeptBox-x86_64.AppImage.zsync" ]
sed "/^\$/q" $image.zsync | tr -d "\0" > zsync.head; cat zsync.head
grep -qx "Filename: KeptBox-x86_64.AppImage" zsync.head; grep -qx "URL: KeptBox-x86_64.AppImage" zsync.head
grep -qx "Length: $(stat -c %s $image)" zsync.head; grep -qx "SHA-1: $(sha1sum < $image | cut -d" " -f1)" zsync.head
sed -n "/^\[Desktop Entry\]/,/^\$/p" squashfs-root/app.keptbox.desktop.desktop > entry; cat entry
for l in Name=KeptBox Arch=x86_64 Homepage=https://github.com/keptbox/keptbox UpdateURL=https://github.com/keptbox/keptbox; do grep -qx "X-AppImage-$l" entry; done
v=$(sed -n "s/^X-AppImage-Version=//p" entry); [ -n "$v" ]; grep -q "<release version=\"$v\"" squashfs-root/usr/share/metainfo/app.keptbox.desktop.metainfo.xml
case $WANT in *.*.*) [ "$v" = "${WANT#* }" ] ;; esac'
gone='! [ -e /usr/lib/keptbox-desktop ] && ! [ -e /usr/bin/keptbox-desktop ] && ! [ -e /usr/share/applications/app.keptbox.desktop.desktop ]'
try() { # name, image, commands
  local log="$WORK/packages-$1.log"
  if host podman run --rm --security-opt label=disable -v "$IN:/in:ro" -v "$WORK/packages-out:/out" -e "WANT=$want" "$2" bash -c "$3" > "$log" 2>&1; then echo "PASS $1"
  else echo "FAIL $1  ($log)"; tail -12 "$log" | cut -c1-200; bad=1; fi
}
apt='export DEBIAN_FRONTEND=noninteractive; set -e; apt-get update -qq; apt-get install -y -qq --no-install-recommends'
mkdir -p "$WORK/packages-out"
for name in ${*:-$all}; do case $name in
  debian12)   try $name docker.io/library/debian:12 "$apt /in/KeptBox-amd64.deb; $check; apt-get purge -y -qq keptbox-desktop; $gone" ;;
  debian13)   try $name docker.io/library/debian:13 "$apt /in/KeptBox-amd64.deb; $check; apt-get purge -y -qq keptbox-desktop; $gone" ;;
  ubuntu2204) try $name docker.io/library/ubuntu:22.04 "$apt /in/KeptBox-amd64.deb; $check; apt-get purge -y -qq keptbox-desktop; $gone" ;;
  fedora)     try $name registry.fedoraproject.org/fedora:45 "set -e; dnf -y -q install --setopt=install_weak_deps=False /in/KeptBox-x86_64.rpm; $check; dnf -y -q remove keptbox-desktop; $gone" ;;
  almalinux9) try $name docker.io/library/almalinux:9 "set -e; dnf -y -q install --setopt=install_weak_deps=False /in/KeptBox-x86_64.rpm; $check; dnf -y -q remove keptbox-desktop; $gone" ;;
  # zypper asks about a package nobody signed; --allow-unsigned-rpm is what a person answers. While openSUSE's mirrors are
  # being filled, a list names files that are not there yet: asked again a little later.
  opensuse)   try $name registry.opensuse.org/opensuse/tumbleweed "set -e; for i in 1 2 3 4; do zypper -n -q refresh && break; sleep 60; done; zypper -n -q install --no-recommends --allow-unsigned-rpm /in/KeptBox-x86_64.rpm; $check; zypper -n -q remove keptbox-desktop; $gone" ;;
  arch)       try $name docker.io/library/archlinux:latest "set -e; pacman -Sy --noconfirm --needed >/dev/null; pacman -U --noconfirm /in/KeptBox-x86_64.pkg.tar.zst; $check; pacman -R --noconfirm keptbox-desktop; $gone" ;;
  # As a person of the AUR builds it, with the .deb already beside it: the address is that of a release not out yet.
  pkgbuild)   try $name docker.io/library/archlinux:latest "set -e; pacman -Sy --noconfirm --needed fakeroot binutils debugedit sudo >/dev/null; useradd -m ada; echo 'ada ALL=(ALL) NOPASSWD: ALL' > /etc/sudoers.d/ada
                cd /home/ada; cp /in/PKGBUILD .; . ./PKGBUILD; cp /in/KeptBox-amd64.deb keptbox-desktop-\$pkgver.deb; chown -R ada: .; sudo -u ada makepkg -si --noconfirm; $check; pacman -R --noconfirm keptbox-desktop-bin; $gone" ;;
  # A system with a screen and none of the small libraries, nor FUSE: those it brings along are taken, and only they.
  appimage)   try $name docker.io/library/debian:12 "$apt libgl1 libx11-6 libwayland-client0; if ldconfig -p | grep -E 'libXcursor|libxkbcommon'; then exit 1; fi
                [ \"\$(/in/KeptBox-x86_64.AppImage --appimage-extract-and-run version)\" = \"\$WANT\" ]
                cd /tmp; /in/KeptBox-x86_64.AppImage --appimage-extract >/dev/null; $apt libxcursor1
                [ \"\$(sh -x squashfs-root/AppRun version 2>&1 >/dev/null | grep -c '+ LD_LIBRARY_PATH=.*libXcursor.so.1\$')\" = 0 ]
                [ \"\$(sh -x squashfs-root/AppRun version 2>&1 >/dev/null | grep -c '+ LD_LIBRARY_PATH=.*libxkbcommon.so.0\$')\" = 1 ]
                $delta" ;;
  # On this machine, mounted as everywhere with FUSE.
  appimage-fuse) if [ "$(host "$IN/KeptBox-x86_64.AppImage" version)" = "$want" ]; then echo "PASS $name"; else echo "FAIL $name"; bad=1; fi ;;
  window)     try $name docker.io/library/debian:12 "$apt /in/KeptBox-amd64.deb xvfb xauth x11-utils imagemagick libgl1-mesa-dri procps dbus >/dev/null
                shot() { xvfb-run -a -s '-screen 0 1100x760x24' sh -c \"\$1 & sleep 9; import -window root /out/\$2.png; xprop -root _NET_CLIENT_LIST >/dev/null; pkill -x keptbox-desktop; sleep 1\"
                  [ \"\$(identify -format %k /out/\$2.png)\" -gt 20 ]; }
                shot keptbox-desktop window-deb; APPIMAGE_EXTRACT_AND_RUN=1 shot /in/KeptBox-x86_64.AppImage window-appimage" ;;
  # The icon beside the clock, asked over D-Bus as the desktop does: the left button opens the window, and the menu is left for the right one.
  tray)       try $name docker.io/library/debian:12 "$apt /in/KeptBox-amd64.deb xvfb xauth x11-utils libgl1-mesa-dri procps dbus libglib2.0-bin >/dev/null
                cat > /tmp/tray.sh <<'EOF'
set -e
keptbox-desktop --hidden & sleep 7
item=org.kde.StatusNotifierItem-\$(pgrep -x keptbox-desktop)-1
ask() { gdbus call --session --dest \$item --object-path /StatusNotifierItem --method \"\$@\"; }
windows() { for w in \$(xwininfo -root -tree | grep '\"KeptBox\"' | grep -o '0x[0-9a-f]*'); do xwininfo -id \$w | grep 'Map State: IsViewable'; done | wc -l; }
[ \"\$(ask org.freedesktop.DBus.Properties.Get org.kde.StatusNotifierItem ItemIsMenu)\" = '(<false>,)' ]
[ \"\$(windows)\" = 0 ]
if ask org.kde.StatusNotifierItem.ContextMenu 1 1; then exit 1; fi # not ours: the desktop shows the menu
[ \"\$(windows)\" = 0 ]
ask org.kde.StatusNotifierItem.Activate 1 1; sleep 2
[ \"\$(windows)\" = 1 ]
pkill -x keptbox-desktop
EOF
                xvfb-run -a -s '-screen 0 1100x760x24' dbus-run-session -- bash -x /tmp/tray.sh || exit 1" ;; # not the last word: as process 1 xvfb-run never hears its screen
  *) echo "unknown: $name"; bad=1 ;;
esac; done
exit $bad
