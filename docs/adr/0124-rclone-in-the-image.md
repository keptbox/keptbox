# ADR 0124: rclone in the Docker image

- Status: accepted
- Date: 2026-12-29

## Context

Backups go to cloud services through rclone (ADR 0005, ADR 0027). The Docker image did not have it. The web app said that rclone is missing and
how to install it on Debian, which does nothing for a container. Whoever added rclone by themselves then met two more traps, one of which a user
reported:

- `rclone.conf` mounted as a single file cannot be replaced ("device or resource busy"). rclone replaces it each time it renews a sign-in.
- The server runs as the owner of the data and not as root, so it looks for rclone's settings in another home folder than a command typed into
  the container does. A service set up there was not seen by the server.

## Decision

- The image has rclone's own release, fetched by its version and its sum. Alpine's package stays at the version it had when that Alpine came out
  (1.69.3), without the repairs rclone made since. The image becomes about 90 MB bigger.
- `make audit`, which is run before each release, says when rclone has a newer version than the image.
- `rclone` in the image is a small script before the real one (`deploy/rclone.sh`). Started as root, as `docker compose exec` does, it becomes the
  owner of the data first. So a service added with `docker compose exec kept rclone config` is one the server sees, and may write to.
- The settings are in `.kept/rclone/` in the data folder, a folder of its own that only that user may open. It is where the data really is, also
  after `kept move`, and it moves along. A new image keeps it. Nobody reaches `.kept` through KeptBox.
- Settings somebody has already win: `RCLONE_CONFIG`, or a file where rclone looks by itself. Nothing changes for those who added rclone to the
  image or mounted a folder.
- The web app says which command to type, and in a container that is the one above.

## Consequences

- The settings hold the key to the cloud service, beside the database. Whoever can read the data folder can use it, as before with the home
  folder. What a backup holds there stays encrypted with a passphrase that is not on the server.
- The names of remotes that the web app accepts are those `rclone config` accepts.
- A new rclone comes with a new image, not by itself. Its version and both sums in `deploy/Dockerfile` are changed together.
- `rclone mount` is not possible in the container without further rights, and is not needed for backups.
