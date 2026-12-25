#!/bin/bash
# Uses the package repository that tools/package-repo.sh made as people do, on the systems it is for, in containers of their own:
# an older KeptBox is there, the repository is added by the commands of site/use/computer.md, and the system's own update brings the new one.
#
#   tools/package-repo_test.sh REPOSITORY.tar.gz OLD_FOLDER [NAME...]    all, or some: debian12 debian13 ubuntu2204 fedora almalinux9 opensuse
#                                                                        forged stranger
#
# OLD_FOLDER holds the .deb and .rpm of an earlier release. "forged" changes what is served, "stranger" signs it with another key: both must be refused.
. "$(dirname "$0")/env.sh"
set -uo pipefail
TAR=$(realpath -- "${1:?REPOSITORY.tar.gz}"); OLD=$(cd "${2:?OLD_FOLDER}" && pwd); shift 2
T=$(mktemp -d "$WORK/package-repo-test.XXXXXX"); chmod 755 "$T"; server=
trap '[ -z "$server" ] || host kill "$server" 2>/dev/null; rm -rf "$T"' EXIT
mkdir "$T/site" "$T/site/keptbox" && tar -xzf "$TAR" -C "$T/site/keptbox" || exit 1
PORT=${KEPT_REPO_PORT:-18377}; AT=http://127.0.0.1:$PORT/keptbox; SITE=https://keptbox.github.io/keptbox
new=$(sed -n 's/^Version: //p' "$T/site/keptbox/apt/dists/stable/main/binary-amd64/Packages"); new=${new%-*} # the program does not say the package's own number
[ -n "$new" ] || { echo "FAIL the list of packages names no version"; exit 1; }
# As people read them on the site, with this address in the place of the real one.
commands() { sed -n "/^<!-- repository: $1 -->/,/^\`\`\`\$/p" "$ROOT/site/use/computer.md" | sed '1,/^```/d; /^```$/d; s/\bsudo //g' | sed "s#$SITE#${2:-$AT}#g"; }
for k in apt dnf zypper; do [ -n "$(commands $k)" ] || { echo "FAIL the documentation has no commands for $k"; exit 1; }; done
host sh -c "echo \$\$ > '$T/pid'; exec python3 -I -m http.server $PORT --bind 127.0.0.1 -d '$T/site'" > "$T/http.log" 2>&1 &
for _ in $(seq 50); do [ -s "$T/pid" ] && curl -fso /dev/null "$AT/apt/keptbox.asc" && break; sleep 0.1; done; server=$(cat "$T/pid")
was=$(host podman run --rm --security-opt label=disable -v "$OLD:/old:ro" docker.io/library/debian:12 dpkg-deb -f /old/KeptBox-amd64.deb Version); was=${was%-*}
[ -n "$was" ] && [ "$was" != "$new" ] || { echo "FAIL $OLD is not an older release than $new"; exit 1; }
try() { # name, image, commands
  if host podman run --rm --network host --security-opt label=disable -v "$OLD:/old:ro" "$2" bash -c "set -ex; $3" > "$WORK/package-repo-$1.log" 2>&1; then echo "PASS $1"
  else echo "FAIL $1  ($WORK/package-repo-$1.log)"; tail -12 "$WORK/package-repo-$1.log" | cut -c1-200; return 1; fi
}
is="is() { [ \"\$(keptbox-desktop version)\" = \"keptbox-desktop \$1\" ]; }"
deb="$is; export DEBIAN_FRONTEND=noninteractive; apt-get update -qq; apt-get install -y -qq --no-install-recommends wget /old/KeptBox-amd64.deb; is $was"
# The address in the .repo is the real one, so only that is changed once it is fetched.
here="sed -i 's#$SITE#$AT#' /etc/yum.repos.d/keptbox.repo"
want=${*:-debian12 debian13 ubuntu2204 fedora almalinux9 opensuse forged stranger}
one() { case $1 in
  debian12)   try $1 docker.io/library/debian:12 "$deb; $(commands apt | grep -v 'apt install'); apt-get upgrade -y -qq; is $new" ;;
  debian13)   try $1 docker.io/library/debian:13 "$deb; $(commands apt | grep -v 'apt install'); apt-get upgrade -y -qq; is $new" ;;
  # Nothing there before: installed by its name.
  ubuntu2204) try $1 docker.io/library/ubuntu:22.04 "$is; export DEBIAN_FRONTEND=noninteractive; apt-get update -qq; apt-get install -y -qq wget; $(commands apt | sed 's/apt install/& -y/'); is $new" ;;
  fedora)     try $1 registry.fedoraproject.org/fedora:45 "$is; dnf -y -q install --setopt=install_weak_deps=False /old/KeptBox-x86_64.rpm; is $was
                $(commands dnf | grep -v 'dnf install'); $here; dnf -y upgrade keptbox-desktop; is $new" ;;
  almalinux9) try $1 docker.io/library/almalinux:9 "$is; dnf -y -q install --setopt=install_weak_deps=False /old/KeptBox-x86_64.rpm; is $was
                $(commands dnf | grep -v 'dnf install'); $here; dnf -y upgrade keptbox-desktop; is $new" ;;
  opensuse)   try $1 registry.opensuse.org/opensuse/tumbleweed "$is; zypper -n -q install --no-recommends --allow-unsigned-rpm /old/KeptBox-x86_64.rpm; is $was
                $(commands zypper | grep -v 'zypper install'); sed -i 's#$SITE#$AT#' /etc/zypp/repos.d/*.repo; zypper -n --gpg-auto-import-keys update -r keptbox; is $new" ;;
  # What is served is not what was signed: the package itself, the list of packages with it, or the signed file. The old one stays.
  forged)     (cd "$T/site" && for f in package list signed; do cp -r keptbox $f; done
                for r in package list; do echo x >> $r/apt/pool/*.deb; echo x >> $r/rpm/*.rpm; done
                h=$(sha256sum < list/apt/pool/*.deb | cut -d' ' -f1); n=$(stat -c %s list/apt/pool/*.deb); d=list/apt/dists/stable/main/binary-amd64
                sed -i "s/^SHA256: .*/SHA256: $h/; s/^Size: .*/Size: $n/" $d/Packages; gzip -kf $d/Packages; rm -rf $d/by-hash
                sed -i 's/^Codename: .*/Codename: other/' signed/apt/dists/stable/{In,}Release; echo '<!-- -->' >> signed/rpm/repodata/repomd.xml)
              r=0; for f in package list signed; do refused $1-$f-apt "$(commands apt "http://127.0.0.1:$PORT/$f" | grep -v 'apt ')" || r=1
                [ $f = list ] || refused $1-$f-dnf "$(commands dnf "http://127.0.0.1:$PORT/$f" | grep -v 'dnf '); sed -i 's#$SITE#http://127.0.0.1:$PORT/$f#' /etc/yum.repos.d/keptbox.repo" || r=1; done; return $r ;;
  stranger)   mkdir -m 700 "$T/other" && gpg -q --homedir "$T/other" --batch --passphrase '' --quick-gen-key other rsa3072 sign never 2>/dev/null
              cp -r "$T/site/keptbox" "$T/site/other"; for d in apt rpm; do gpg --homedir "$T/other" --armor --export > "$T/site/other/$d/keptbox.asc"; done; gpgconf --homedir "$T/other" --kill all
              r=0; refused $1-apt "$(commands apt "http://127.0.0.1:$PORT/other" | grep -v 'apt ')" || r=1
              refused $1-dnf "$(commands dnf "http://127.0.0.1:$PORT/other" | grep -v 'dnf '); sed -i 's#$SITE#http://127.0.0.1:$PORT/other#' /etc/yum.repos.d/keptbox.repo" || r=1; return $r ;;
  *) echo "unknown: $1"; return 1 ;;
  esac; }
refused() { case $1 in # name, how the repository is added
  *-apt) try $1 docker.io/library/debian:13 "$deb; $2; apt-get update || true; apt-get upgrade -y || true; apt-get install -y keptbox-desktop || true; is $was" ;;
  *-dnf) try $1 registry.fedoraproject.org/fedora:45 "$is; dnf -y -q install --setopt=install_weak_deps=False /old/KeptBox-x86_64.rpm; $2; dnf -y upgrade keptbox-desktop || true; is $was" ;;
  esac; }
n=0; for name in $want; do { one "$name" || touch "$T/bad"; } & tries[n++]=$!; [ $((n % 4)) != 0 ] || wait "${tries[@]: -4}"; done; wait "${tries[@]}"
[ ! -e "$T/bad" ]
