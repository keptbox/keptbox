# ADR 0024: `kept update`

Status: accepted · 2026-11-06

## Context

The rule: updates must never break an install. People also fall behind on updates,
which is how most of the NAS attacks in docs/security-lessons.md worked, so updating should be one
command. But a command that replaces the server with something downloaded is the most dangerous
thing the binary can do: whoever controls that download controls every server.

## Decision

- **Only a signature counts.** A release is signed with Ed25519, and the public key is built into
  the binary (`make build UPDATE_KEYS=...`). The address, the connection and the manifest are not
  trusted. A build without a key refuses to update. Several keys can be built in, so a key
  can be replaced over two releases.
- **The signature covers the version, the platform, the hash and the size.** So an old build with a
  known flaw cannot be offered as a new one, and one platform's build cannot be offered as another's.
  Only a higher version is installed. Someone who controls the address can still hold updates back
  by serving an old manifest; a signature cannot show that something newer exists.
- **Checked before anything is downloaded, and nothing unverified is run.** The download goes to a
  temporary file next to the binary and must match the signed hash and size exactly. Then it is
  run once with `version`, as proof it starts on this machine. Only then is it put in place, in one
  rename. Until that rename the installed binary is untouched.
- **https, or a local file.** A local manifest serves servers that are not on the internet.
- **It does not restart the server.** `kept update` says to restart it. Starting and stopping is the
  job of whatever runs the server, and the administrator should choose the moment.
- **Containers are refused:** there the image is what gets updated.
- **The manifest extends the update notice's answer** (ADR 0021), so one address serves both.
- **Going back:** the previous binary stays as `kept.previous`, with a record of its version and the
  schema it knew. `kept update --rollback` tries that it runs, then swaps. The newer one stays as
  `kept.rolled-back`.
- **Going back when the database was upgraded.** An older build refuses a newer database, on purpose.
  So rollback finds the copy that the migration made, and stops unless `--restore-database` is
  given, because that undoes changes to accounts, shares and settings made since. It only uses a
  copy made after the update: an older one would lose much more. The database of now is kept as
  `.before-rollback-<time>`. Files added since stay on disk and the scanner finds them again.
  What was moved or deleted since comes back as it was in the database, and the scanner then
  reconciles that with the disk.
- **A lock on the data folder** (`.kept/server.lock`, `flock`): rollback must not run beside a server,
  and two servers on one folder are now refused too. The kernel drops it when a process ends, so a
  crash leaves nothing to clean up. A file system without locks does not stop the server.
- **Signing tools are in the binary:** `kept update keygen` never replaces a key, because a lost key
  means nobody can be updated. `kept update sign` writes or adds to a manifest.

## The key

Nothing is signed yet: the key is the owner's and no release exists. Until then `kept update` says
this build has no key. The private key belongs off the server, with a copy kept elsewhere.

## Tested

`internal/update/install_test.go`, `cmd/kept/update_test.go`: manifests changed after signing or
signed with the wrong thing (none is downloaded), downloads changed, cut short or too long, a
build that does not run, nothing newer, plain http, a folder that cannot be written, going back,
a server running, a copy from before the update. Each critical check was broken on purpose. That
found one gap: every changed download also had another size, so nothing tested the hash. There is
now a test with a changed build of the same size, which checks it never runs. Removing the size
check alone fails no test, and cannot: a different size means a different hash.

With real binaries, two versions, the second adding a migration: update, a file uploaded on the
new version, rollback refused beside a running server and without `--restore-database`, then going
back. The old version started on its database, the file from the new version was found by the
scanner with its content, and updating again worked. There was no real https download in that
run; the https path was tested against a local TLS server.

`cmd/kept/upgrade_test.go` opens real data folders made by builds from old commits, schemas 4, 6, 9
and 12, with today's code. No release exists, so those commits stand in for releases. When there
are releases, each one's folder belongs in `testdata/upgrade`.
