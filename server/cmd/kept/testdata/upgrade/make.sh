#!/bin/sh
# Makes the data folders upgrade_test.go opens: for each stop below it builds KeptBox as it
# was at that commit, runs it, fills it through its API and packs what it left on disk.
# Usage, from the repository's root: sh server/cmd/kept/testdata/upgrade/make.sh <scratch dir>
# The web app is not part of what is tested, so the current build stands in for it.
set -eu
repo=$(pwd)
here=server/cmd/kept/testdata/upgrade
work=$1
port=18110
# The first ones before a migration each; then builds handed to the owner (K309). STOPS picks some.
for stop in ${STOPS:-4:8326437^ 6:f41f827^ 9:2525b47^ 12:80e4e01^ 22:d0830c7 28:66fa22e 34:c090915 35:5a9edb3}; do
	schema=${stop%%:*}
	commit=${stop#*:}
	src=$work/src-$schema
	data=$work/data-$schema
	rm -rf "$src" "$data"
	mkdir -p "$src" "$data"
	git archive "$commit" server | tar -x -C "$src"
	mkdir -p "$src/server/internal/web/dist"
	cp -r server/internal/web/dist/. "$src/server/internal/web/dist/"
	(cd "$src/server" && CGO_ENABLED=0 go build -o "$work/kept-$schema" ./cmd/kept)
	"$work/kept-$schema" serve --listen 127.0.0.1:$port --data-dir "$data" >"$work/log-$schema" 2>&1 &
	pid=$!
	for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
		curl -sf http://127.0.0.1:$port/api/v1/health >/dev/null && break
		sleep 0.25
	done
	python3 "$here/seed.py" http://127.0.0.1:$port "$data/manifest.json" || { kill $pid; exit 1; }
	sleep 1
	kill $pid
	wait $pid 2>/dev/null || true
	# Not the disk reserve (64 MB the server makes again at start) nor its daily copies: the data alone.
	tar -czf "$repo/$here/schema-$schema.tar.gz" --sort=name --owner=0 --group=0 --mtime=@1700000000 --exclude=./.kept/reserve --exclude=./.kept/backups -C "$data" .
	echo "schema $schema: $(du -k "$repo/$here/schema-$schema.tar.gz" | cut -f1) KB"
done
