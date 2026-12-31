#!/bin/sh
# The `kept` command in the container image: runs the real one (/usr/local/lib/keptbox/kept) as the owner of
# /data, never as root, for the server and for `docker compose exec kept kept backup` alike.
#
# Docker makes a missing ./data folder as root, and a server running as uid 1000 could not write it: the
# first start of a new install failed. So the container starts as root only to look at /data, and then:
#   - /data owned by a person (not root): run as that uid and gid, whoever it is (1000 or another);
#   - /data owned by root and empty (just made by Docker): give it to KEPT_UID:KEPT_GID (1000:1000, also when
#     those name root or are no numbers: the next start would refuse what root wrote);
#   - /data owned by root and not empty: refuse, rather than run as root or change owners of files.
# /data is what KEPT_DATA_DIR names, if that is there. Started as another user already (compose's `user:`,
# podman --userns=keep-id), it just runs.
#
# KEPT_FAST_DIR (the folder for the database) is made by Docker too where it is missing: empty and root's, it goes to the same user. One with
# something in it is never given away; the server says that it cannot write there.
set -eu
real=/usr/local/lib/keptbox/kept
if [ "$(id -u)" != 0 ]; then
	exec "$real" "$@"
fi
data=${KEPT_DATA_DIR:-/data}
[ -d "$data" ] || data=/data
person() {
	case $1 in
	'' | *[!0-9]* | 0*)
		echo "keptbox: $2=$1 is not the number of a person; it runs as 1000, never as root" >&2
		echo 1000
		;;
	*) echo "$1" ;;
	esac
}
uid=$(stat -c %u "$data")
gid=$(stat -c %g "$data")
if [ "$uid" = 0 ]; then
	if [ -n "$(ls -A "$data")" ]; then
		echo "keptbox: $data belongs to root and is not empty. Give it to the user that should own the files," >&2
		echo "keptbox: for example: sudo chown -R 1000:1000 ./data" >&2
		exit 1
	fi
	uid=$(person "${KEPT_UID:-1000}" KEPT_UID)
	gid=$(person "${KEPT_GID:-1000}" KEPT_GID)
	chown "$uid:$gid" "$data"
fi
case ${KEPT_FAST_DIR:-} in
/*)
	if [ -d "$KEPT_FAST_DIR" ] && [ "$(stat -c %u "$KEPT_FAST_DIR")" = 0 ] && [ -z "$(ls -A "$KEPT_FAST_DIR")" ]; then
		chown "$uid:$gid" "$KEPT_FAST_DIR" || :
	fi
	;;
esac
exec su-exec "$uid:$gid" "$real" "$@"
