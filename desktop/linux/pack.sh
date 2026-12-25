#!/bin/bash
# Run by tools/desktop-packages.sh inside the box of Containerfile: the program, then everything made of it, into /out.
# /src is the source, read only; /plugins are Dolphin's. VERSION, PACKAGE_VERSION and LDFLAGS are given.
set -euo pipefail
runtime=https://github.com/AppImage/type2-runtime/releases/download/20251108/runtime-x86_64
runtime_sha=2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d
nfpm=github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2
export SOURCE_DATE_EPOCH
stage=$(mktemp -d); appdir=$(mktemp -d); trap 'rm -rf "$stage" "$appdir"' EXIT
here=/src/desktop/linux
home=https://github.com/keptbox/keptbox

cd /src/server
CGO_ENABLED=1 go build -buildmode=pie -trimpath -ldflags "$LDFLAGS" -o /out/keptbox-desktop ./cmd/keptbox-desktop
needs=$(objdump -T /out/keptbox-desktop | grep -o 'GLIBC_[0-9.]*' | sort -Vu | tail -1)
[ "$(printf '%s\n' GLIBC_2.34 "$needs" | sort -V | tail -1)" = GLIBC_2.34 ] || { echo "the program needs $needs: too new for the systems it is for" >&2; exit 1; }

install -D -m 755 /out/keptbox-desktop "$stage/usr/lib/keptbox-desktop/keptbox-desktop"
install -m 755 /plugins/keptboxoverlay.so /plugins/keptboxactions.so /plugins/keptboxshare.so "$stage/usr/lib/keptbox-desktop/"
mkdir -p "$stage/usr/bin" && ln -s ../lib/keptbox-desktop/keptbox-desktop "$stage/usr/bin/keptbox-desktop"
install -D -m 644 $here/app.keptbox.desktop.desktop -t "$stage/usr/share/applications"
install -D -m 644 cmd/keptbox-desktop/icon.svg "$stage/usr/share/icons/hicolor/scalable/apps/app.keptbox.desktop.svg"
install -D -m 644 /src/LICENSE "$stage/usr/share/licenses/keptbox-desktop/LICENSE"
mkdir -p "$stage/usr/share/metainfo"
sed -e "s/@VERSION@/$PACKAGE_VERSION/" -e "s/@DATE@/$(date -u -d "@$SOURCE_DATE_EPOCH" +%F)/" $here/app.keptbox.desktop.metainfo.xml > "$stage/usr/share/metainfo/app.keptbox.desktop.metainfo.xml"
desktop-file-validate "$stage/usr/share/applications/app.keptbox.desktop.desktop"

export VERSION=$PACKAGE_VERSION
cd "$stage"
GOBIN=/tmp go install "$nfpm"
/tmp/nfpm package -f $here/nfpm.yaml -p deb -t /out/KeptBox-amd64.deb
/tmp/nfpm package -f $here/nfpm.yaml -p rpm -t /out/KeptBox-x86_64.rpm
/tmp/nfpm package -f $here/nfpm.yaml -p archlinux -t /out/KeptBox-x86_64.pkg.tar.zst
sed -e "s/@VERSION@/$PACKAGE_VERSION/" -e "s/@SHA256@/$(sha256sum /out/KeptBox-amd64.deb | cut -d' ' -f1)/" $here/PKGBUILD.in > /out/PKGBUILD

# The AppImage: the same folder, the libraries a small system may lack, and in front of it the runtime that mounts it.
cp -a "$stage/usr" "$appdir/"
for lib in libXcursor.so.1 libXinerama.so.1 libXrandr.so.2 libXi.so.6 libXxf86vm.so.1 libXrender.so.1 libXfixes.so.3 libXext.so.6 \
	libxkbcommon.so.0 libwayland-cursor.so.0 libwayland-egl.so.1; do
	install -D -m 755 "$(readlink -f /lib64/$lib)" "$appdir/usr/lib/more/$lib/$lib"
	package=$(rpm -qf --qf '%{NAME}' "$(readlink -f /lib64/$lib)")
	for f in $(rpm -q --licensefiles "$package"); do install -D -m 644 "$f" "$appdir/usr/share/licenses/$package/${f##*/}"; done
done
install -m 755 $here/AppRun "$appdir/AppRun"
# What programs that look after AppImages read of it; a package has its own number and address.
entry="$appdir/usr/share/applications/app.keptbox.desktop.desktop"
sed -i "/^\[Desktop Entry\]\$/a X-AppImage-Name=KeptBox\nX-AppImage-Version=$PACKAGE_VERSION\nX-AppImage-Arch=x86_64\nX-AppImage-Homepage=$home\nX-AppImage-UpdateURL=$home" "$entry"
desktop-file-validate "$entry"
cp "$entry" "$stage/usr/share/icons/hicolor/scalable/apps/app.keptbox.desktop.svg" "$appdir/"
ln -s app.keptbox.desktop.svg "$appdir/.DirIcon"
r=/root/.cache/keptbox-runtime-$runtime_sha
[ -f "$r" ] || { curl -fsSL --proto '=https' "$runtime" -o "$r.new" && mv "$r.new" "$r"; }
echo "$runtime_sha  $r" | sha256sum -c --quiet || { rm -f "$r"; exit 1; }
mksquashfs "$appdir" /tmp/app.squashfs -root-owned -noappend -comp zstd -no-progress -quiet
image=KeptBox-x86_64.AppImage
cd /out
cat "$r" /tmp/app.squashfs > $image

# For AppImageUpdate and its like, which fetch only what changed: where the newest release's .zsync is, in the place the
# runtime keeps for it, and that .zsync, made of the finished file.
info="gh-releases-zsync|keptbox|keptbox|latest|$image.zsync"
read -r size at < <(objdump -h $image | awk '$2 == ".upd_info" { print "0x" $3, "0x" $6 }')
[ ${#info} -lt $((size)) ] || { echo "the runtime has no room for where updates are" >&2; exit 1; }
printf %s "$info" | dd of=$image bs=1 seek=$((at)) conv=notrunc status=none
chmod 755 $image
touch -d "@$SOURCE_DATE_EPOCH" $image # its time is written into the .zsync
zsyncmake -u $image -o $image.zsync $image
