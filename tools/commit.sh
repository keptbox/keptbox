#!/bin/bash
# Runs every check and commits everything only if all passed: tools/commit.sh <file with the message>
# It commits with `git add -A`: do not edit the repository while it runs, or the edit goes in under
# this message, unchecked.
. "$(dirname "$0")/env.sh"
[ -s "$1" ] || { echo "usage: tools/commit.sh <message file>"; exit 2; }
bash "$ROOT/tools/check.sh" || { echo NOT COMMITTED; exit 1; }
cd "$ROOT" && git add -A && git commit -q -F "$1" && git log --oneline | head -1
