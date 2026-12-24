#!/bin/bash
# Run by tools/desktop-windows.sh inside the box of Containerfile: KeptBox.exe and its installer, into /out.
# /src is the source, read only. VERSION, NUMBERS and LDFLAGS are given.
set -euo pipefail
export SOURCE_DATE_EPOCH
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
here=/src/desktop/windows
for n in 16 20 24 32 40 48 64 256; do rsvg-convert -w $n -h $n /src/server/cmd/keptbox-desktop/icon.svg -o "$work/$n.png"; done
icotool -c -o "$work/keptbox.ico" "$work"/{16,20,24,32,40,48,64}.png --raw="$work/256.png"
cp $here/keptbox.exe.manifest "$work/"
sed -e "s/@VERSION@/$VERSION/" -e "s/@NUMBERS@/${NUMBERS//./,}/" $here/keptbox.rc.in > "$work/keptbox.rc"
# What marks the files in the Explorer (ADR 0091), carried inside the program.
mkdir "$work/marks"; bash $here/marks/make.sh "$work/marks"; cp "$work/marks/KeptBoxMarks.dll" "$work/"
echo 'KEPTBOXMARKS RCDATA "KeptBoxMarks.dll"' >> "$work/keptbox.rc"
(cd "$work" && x86_64-w64-mingw32-windres keptbox.rc -O coff -o keptbox.o)

cd /src/server
export GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc CXX=x86_64-w64-mingw32-g++
go build -trimpath -ldflags "$LDFLAGS -H windowsgui -extldflags '-static $work/keptbox.o'" -o /out/KeptBox.exe ./cmd/keptbox-desktop
# Only what every Windows brings with it.
needs=$(x86_64-w64-mingw32-objdump -p /out/KeptBox.exe | sed -n 's/.*DLL Name: //p' | tr A-Z a-z | sort -u)
extra=$(grep -vxE '(kernel32|user32|gdi32|shell32|opengl32|advapi32|ws2_32|winmm|ole32|oleaut32|comdlg32|imm32|setupapi|version|ntdll|msvcrt|api-ms-win-.*|ucrtbase)\.dll' <<< "$needs" || true)
[ -z "$extra" ] || { echo "the program needs files a Windows may lack: $extra" >&2; exit 1; }
makensis -V2 -DOUT=/out/KeptBox-Setup.exe -DPROGRAM=/out/KeptBox.exe -DVERSION="$VERSION" -DNUMBERS="$NUMBERS" -DICON="$work/keptbox.ico" -DLICENSE=/src/LICENSE $here/installer.nsi
