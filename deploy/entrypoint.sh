#!/bin/sh
# The `kept` command in the container image: runs the real one (/usr/local/lib/keptbox/kept) as the owner of
# /data, never as root, for the server and for `docker compose exec kept kept backup` alike.
#
# Docker makes a missing ./data folder as root, and a server running as uid 1000 could not write it: the
# first start of a new install failed. So the container starts as root only to look at /data, and then:
#   - /data owned by a person (not root): run as that uid and gid, whoever it is (1000 or another);
#   - /data owned by root and empty (just made by Docker): give it to KEPT_UID:KEPT_GID (1000:1000);
#   - /data owned by root and not empty: refuse, rather than run as root or change owners of files.
# Started as another user already (compose's `user:`, podman --userns=keep-id), it just runs.
set -eu
real=/usr/local/lib/keptbox/kept
if [ "$(id -u)" != 0 ]; then
	exec "$real" "$@"
fi
uid=$(stat -c %u /data)
gid=$(stat -c %g /data)
if [ "$uid" = 0 ]; then
	if [ -n "$(ls -A /data)" ]; then
		echo "keptbox: /data belongs to root and is not empty. Give it to the user that should own the files," >&2
		echo "keptbox: for example: sudo chown -R 1000:1000 ./data" >&2
		exit 1
	fi
	uid=${KEPT_UID:-1000}
	gid=${KEPT_GID:-1000}
	chown "$uid:$gid" /data
fi
exec su-exec "$uid:$gid" "$real" "$@"
