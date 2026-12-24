#!/bin/bash
# A fresh server to try things on, never the owner's data: port 18080, user robin, password
# "correct horse battery", a few demo files. The emulator reaches it at http://10.0.2.2:18080, the iOS
# simulator at http://127.0.0.1:18080. macOS has no setsid: there it starts without one.
# It runs a copy of bin/kept, since `make build` replaces that one. Stop it: kill $(cat $WORK/demo.pid)
. "$(dirname "$0")/../env.sh"
cd "$WORK" || exit 1
[ -f demo.pid ] && kill "$(cat demo.pid)" 2>/dev/null; sleep 1
[ -d demo ] || python3 "$ROOT/tools/emu/demo-data.py"
cp "$ROOT/bin/kept" kept-demo && rm -rf demo-data && mkdir demo-data
$(command -v setsid) nohup ./kept-demo serve --listen 127.0.0.1:18080 --data-dir "$WORK/demo-data" > demo.log 2>&1 < /dev/null & echo $! > demo.pid
sleep 2
curl -s -o /dev/null -w 'setup %{http_code}\n' -X POST localhost:18080/api/v1/setup -H 'Content-Type: application/json' -d '{"username":"robin","email":"b@example.com","password":"correct horse battery"}'
sleep 1; cp -r demo/* demo-data/files/robin/; sleep 3; ls demo-data/files/robin
