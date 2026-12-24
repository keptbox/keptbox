#!/bin/bash
# KeptBoxMarks.dll, what marks the files in the Explorer (ADR 0091), into FOLDER.   make.sh FOLDER
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd); cd "${1:?FOLDER}"
bash "$here/signs.sh" "$PWD"; cp "$here/marks.rc" .
x86_64-w64-mingw32-windres marks.rc -O coff -o marks.o
x86_64-w64-mingw32-g++ -O2 -std=c++17 -Wall -Wextra -Werror -static -s -Wl,--no-insert-timestamp -shared -o KeptBoxMarks.dll "$here/marks.cpp" "$here/marks.def" marks.o -lole32 -luuid -ladvapi32 -lshell32
