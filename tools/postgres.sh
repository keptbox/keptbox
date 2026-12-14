#!/bin/bash
# A PostgreSQL for the checks (ADR 0040): starts the Podman container kept-check-pg on 127.0.0.1:55433 if it
# is not running, waits until it answers, and prints the address the tests take as KEPT_TEST_POSTGRES.
# The tests make a database of their own in it for each test and drop it afterwards.
. "$(dirname "$0")/env.sh"
name=kept-check-pg
if ! host podman container exists $name 2>/dev/null; then
  host podman run -d --name $name -e POSTGRES_USER=kept -e POSTGRES_PASSWORD=kept -e POSTGRES_DB=kept \
    -p 127.0.0.1:55433:5432 docker.io/library/postgres:17-alpine >/dev/null || exit 1
elif [ "$(host podman inspect -f '{{.State.Running}}' $name)" != true ]; then
  host podman start $name >/dev/null || exit 1
fi
for i in $(seq 1 60); do
  host podman exec $name pg_isready -q -U kept 2>/dev/null && break
  sleep 1
done
host podman exec $name pg_isready -q -U kept || { echo "PostgreSQL did not start" >&2; exit 1; }
echo "postgres://kept:kept@127.0.0.1:55433/kept?sslmode=disable"
