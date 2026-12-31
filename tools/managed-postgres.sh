#!/usr/bin/env bash
# KeptBox's own PostgreSQL (ADR 0048), tested for real: the tests that need PostgreSQL's programs are built
# here and run in PostgreSQL's container, as its user, where the programs are. Each must have run, not
# skipped for want of them.
set -eo pipefail
. "$(dirname "${BASH_SOURCE[0]}")/env.sh"
out=$WORK/managed-pg
mkdir -p "$out"
cd "$ROOT/server"
CGO_ENABLED=0 go test -c -o "$out/pgrun.test" ./internal/pgrun
CGO_ENABLED=0 go test -c -o "$out/kept.test" ./cmd/kept
CGO_ENABLED=0 go test -c -o "$out/api.test" ./internal/api
run() {
  host podman run --rm -v "$out:/t:Z" --user postgres -w /tmp -e PATH=/usr/local/bin:/usr/bin:/bin \
    docker.io/library/postgres:17-alpine "/t/$1" -test.v -test.count=1 -test.run "$2" > "$out/$1.log" 2>&1 \
    || { tail -30 "$out/$1.log"; exit 1; }
  for name in $3; do
    grep -q -- "--- PASS: $name " "$out/$1.log" || { echo "$name did not run"; tail -30 "$out/$1.log"; exit 1; }
  done
}
run pgrun.test 'TestARealOne' 'TestARealOne'
run kept.test 'TestTheMoveIntoKeptBoxsOwnPostgreSQL|TestKeptBoxsOwnPostgreSQLGoesToTheFastFolder' 'TestTheMoveIntoKeptBoxsOwnPostgreSQL TestKeptBoxsOwnPostgreSQLGoesToTheFastFolder'
run api.test 'TestKeptBoxsOwnPostgreSQL' 'TestKeptBoxsOwnPostgreSQLIsChosenOnlyWhereItRuns TestKeptBoxsOwnPostgreSQLChosenAtSetup'
echo "KeptBox's own PostgreSQL: the real tests passed"
