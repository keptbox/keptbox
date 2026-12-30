#!/bin/sh
# The `rclone` command in the container image: the real one (/usr/bin/rclone) as the user the server runs as, with
# its settings in KeptBox's data folder. So `docker compose exec kept rclone config` sets up a service that the
# server then sees, the sign-in it renews can be written, and a new image keeps it (ADR 0124).
#
# Settings that are there already are used as they are: RCLONE_CONFIG, or a file where rclone looks by itself (a
# folder mounted at /home/kept/.config/rclone).
set -eu
data=${KEPT_DATA_DIR:-/data}
[ -d "$data" ] || data=/data
if [ "$(id -u)" = 0 ]; then
	uid=$(stat -c %u "$data")
	if [ "$uid" = 0 ]; then
		echo "keptbox: $data belongs to root. Start KeptBox once, then try again" >&2
		exit 1
	fi
	# What follows is read and written as that user, never as root.
	exec su-exec "$uid:$(stat -c %g "$data")" "$0" "$@"
fi
if [ -z "${RCLONE_CONFIG:-}" ] && [ ! -e "${XDG_CONFIG_HOME:-${HOME:-}/.config}/rclone/rclone.conf" ]; then
	# After `kept move` a small file says where the data is (ADR 0025).
	if [ -f "$data/location" ]; then
		data=$(cat "$data/location")
	fi
	if [ ! -d "$data/.kept" ]; then
		echo "keptbox: there is no KeptBox data in $data yet. Open KeptBox and set it up first" >&2
		exit 1
	fi
	RCLONE_CONFIG=$data/.kept/rclone/rclone.conf
	export RCLONE_CONFIG
	# A folder of its own: rclone writes a new file beside the old one and puts it in its place.
	[ -d "$data/.kept/rclone" ] || mkdir -m 700 "$data/.kept/rclone"
fi
exec /usr/bin/rclone "$@"
