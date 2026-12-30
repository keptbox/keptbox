#!/bin/sh
# Says whether rclone has a newer release than the one in the image (deploy/Dockerfile, ADR 0124), and fails if so: nothing else
# brings a newer one into the image. Part of `make audit`.
set -eu
here=$(sed -n 's/^ARG RCLONE_VERSION=//p' "$(dirname "$0")/../deploy/Dockerfile")
there=$(curl -fsS -m 30 https://downloads.rclone.org/version.txt | sed -n 's/^rclone v//p')
[ -n "$here" ] && [ -n "$there" ] || { echo "rclone: could not tell the versions (image: $here, newest: $there)" >&2; exit 2; }
if [ "$here" != "$there" ]; then
	echo "rclone: the image has $here, the newest is $there. What it closes: https://github.com/rclone/rclone/security/advisories" >&2
	exit 1
fi
echo "rclone: the image has the newest, $here"
