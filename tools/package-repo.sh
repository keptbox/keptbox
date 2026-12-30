#!/bin/bash
# The package repository of the desktop program for Linux (ADR 0102): with it, new versions come with the updates of the system.
#
#   tools/package-repo.sh key KEY_FOLDER              once: makes the key the repository is signed with
#   tools/package-repo.sh make FOLDER REPO            lists the KeptBox-amd64.deb and KeptBox-x86_64.rpm of a release's FOLDER in REPO, a folder; no key
#   tools/package-repo.sh sign REPO KEY_FOLDER OUT    signs those lists and packs all of it as OUT, a .tar.gz, which goes with the release
#
# The key is only read by gpg, here, and never goes into a container. Lost, everybody who uses the repository must add the next one
# by hand: keep a copy of KEY_FOLDER where the key of the updates is kept.
. "$(dirname "$0")/env.sh"
set -euo pipefail
do=${1:?key, make or sign}; shift
pgp() { gpg --homedir "$KEYS" --batch --no-tty --quiet --pinentry-mode loopback --passphrase '' --digest-algo SHA512 "$@"; }
# gpg leaves a helper running for each key folder.
rest() { gpgconf --homedir "$KEYS" --kill all 2>/dev/null || true; }

case $do in
key)
  KEYS=${1:?KEY_FOLDER}; [ ! -e "$KEYS" ] || { echo "$KEYS is there already: left alone" >&2; exit 1; }
  mkdir -m 700 "$KEYS"; KEYS=$(realpath -- "$KEYS"); trap rest EXIT
  # RSA, which the oldest systems it is for know as well; for good, because an end date would one day stop everybody's updates.
  pgp --quick-gen-key "KeptBox packages" rsa4096 sign never
  echo "The key is in $KEYS. Keep a copy of the folder in a safe place, and give it to nobody." ;;

make)
  IN=$(cd "${1:?FOLDER}" && pwd); OUT=${2:?REPO}; [ ! -e "$OUT" ] || { echo "$OUT is there already" >&2; exit 1; }
  mkdir -p "$OUT/apt/pool" "$OUT/rpm"; OUT=$(cd "$OUT" && pwd)
  host podman image exists localhost/keptbox-package-repo || host podman build -q -t localhost/keptbox-package-repo -f - . < "$ROOT/desktop/linux/repo.Containerfile" > /dev/null
  # Each version under a name of its own: a list still kept somewhere on the way never fits another package.
  host podman run --rm --network none --security-opt label=disable -v "$IN:/in:ro" -v "$OUT:/out" localhost/keptbox-package-repo bash -c '
    set -euo pipefail
    v=$(dpkg-deb -f /in/KeptBox-amd64.deb Version)
    cp /in/KeptBox-amd64.deb "/out/apt/pool/keptbox-desktop_${v}_amd64.deb"; cp /in/KeptBox-x86_64.rpm "/out/rpm/keptbox-desktop-$v.x86_64.rpm"
    cd /out/apt; d=dists/stable/main/binary-amd64; mkdir -p $d
    apt-ftparchive packages pool > $d/Packages; gzip -9nk $d/Packages
    mkdir -p $d/by-hash/SHA256; for f in Packages Packages.gz; do cp $d/$f $d/by-hash/SHA256/$(sha256sum < $d/$f | cut -d" " -f1); done
    apt-ftparchive -oAPT::FTPArchive::Release::{Origin=KeptBox,Label=KeptBox,Suite=stable,Codename=stable,Architectures=amd64,Components=main,Acquire-By-Hash=yes} \
      release dists/stable > /tmp/Release; mv /tmp/Release dists/stable/Release
    createrepo_c -q --general-compress-type=gz /out/rpm'
  cp "$ROOT/desktop/linux/keptbox.repo" "$OUT/rpm/"
  echo "$OUT" ;;

sign)
  REPO=$(cd "${1:?REPO}" && pwd); KEYS=$(realpath -- "${2:?KEY_FOLDER}"); OUT=$(realpath -m -- "${3:?OUT}"); trap rest EXIT
  D=$REPO/apt/dists/stable; M=$REPO/rpm/repodata/repomd.xml
  rm -f "$D/InRelease" "$D/Release.gpg" "$M.asc"
  pgp --clearsign -o "$D/InRelease" "$D/Release"; pgp --armor --detach-sign -o "$D/Release.gpg" "$D/Release"; pgp --armor --detach-sign -o "$M.asc" "$M"
  # The same key as always: whoever has the repository knows that one, and refuses all others. Whoever makes one of their own puts their public key in its place.
  PUB=$ROOT/desktop/linux/keptbox-packages.asc
  [ "$(pgp --export | sha256sum)" = "$(gpg --dearmor < "$PUB" | sha256sum)" ] || { echo "$KEYS is not the key of ${PUB#"$ROOT"/}: nothing is made" >&2; exit 1; }
  for f in apt rpm; do cp "$PUB" "$REPO/$f/keptbox.asc"; done
  # By the public key alone, as everybody else has it.
  V=$(sed -n 's/^Version: //p' "$REPO/apt/dists/stable/main/binary-amd64/Packages")
  python3 -I "$ROOT/tools/package-repo-check.py" "$REPO" "${V%-*}" >&2
  tar -C "$REPO" --owner=0 --group=0 --numeric-owner --sort=name -czf "$OUT" apt rpm
  echo "$OUT" ;;
*) echo "unknown: $do" >&2; exit 2 ;;
esac
