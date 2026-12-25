# ADR 0102: A package repository for the desktop program

Status: accepted · 2026-12-25. Adds to ADR 0083.

## Context

The AppImage updates itself on a click. Whoever installed the `.deb` or `.rpm` had to download the next one by hand, although their system updates everything else by itself.

## Decision

**A repository for apt, dnf and zypper on the site of the documentation**: `keptbox.github.io/keptbox/apt` and `/rpm`. It is plain files, so it needs no server of its own. It
is added by hand once, with the commands of the documentation. The package adds nothing by itself: what a system trusts is its owner's to say.

**The same packages as the release's**, not built again. The newest version only. Older ones stay in their releases.

**Signed with a key of its own**, not the one of the updates (ADR 0049): this one is an OpenPGP key, which `apt` and `dnf` can read, and losing one must not cost the other. The lists are signed, and
they hold the checksum of each package, so the packages need no signature of their own. The key has no end date, because on that day everybody's updates would stop.
It stays with the owner, and `tools/package-repo.sh sign` is run by them. In `sources.list` it counts for this repository alone (`signed-by`).

**It goes with the release as one file**, `keptbox-repository.tar.gz`. The workflow that publishes the documentation takes it from the newest release that has one and puts it beside the pages. It
stops when there is none: the pages would otherwise go out without it, and every system that uses it would report a fault. The workflow holds no key.

**A list never fits another package.** A package has its version in its name, and apt fetches its lists by checksum (`Acquire-By-Hash`), so a copy kept on the way for some
minutes does no harm.

## Not done

- No end date in the lists (`Valid-Until`). Whoever could stand between a system and the site despite https could hold back a new version, but not put in another.
- Not for Arch: its repository would hold one package. The PKGBUILD is there for its user repository.
- Only amd64, as the packages.

## Checked

- `tools/package-repo_test.sh`: with the documentation's own commands, on Debian 12 and 13, Ubuntu 22.04, Fedora 45, AlmaLinux 9 and openSUSE Tumbleweed. An older version there is updated by the
  system. A package, a list or a signed file changed on the way is refused, and so is a repository signed with another key.
