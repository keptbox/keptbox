# Installing KeptBox

KeptBox is one program with no other services to run. A Raspberry Pi 4 or a 1 GB VPS
is enough. Your files are stored as normal files in the data folder.

- [1. Start it](#1-start-it): Docker, or the binary with systemd
- [2. First steps](#2-first-steps)
- [3. Reaching it from outside](#3-reaching-it-from-outside): Tailscale, Cloudflare Tunnel, Caddy, nginx
- [4. Connecting file managers and rclone (WebDAV)](#4-connecting-file-managers-and-rclone-webdav)
- [5. Backups](#5-backups)
- [6. Updating and rolling back](#6-updating-and-rolling-back)
- [7. Settings](#7-settings)
- [8. Troubleshooting](#8-troubleshooting)

## 1. Start it

### With Docker (recommended)

<!-- #region docker -->

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d        # or: podman compose up -d
```

Open `http://<this machine>:8080`. Files end up in `./data/files/<username>/`.

The server runs as the owner of `./data`, never as root. A new folder, which Docker makes as root,
is given to uid 1000 at the first start (`KEPT_UID` and `KEPT_GID` choose another). A `./data` that
belongs to root and already holds files is refused: give it to the right user with `sudo chown -R`.

With rootless Podman (Fedora and the like), add two things to the `kept` service: `:Z` at the end of
the volume (`- ./data:/data:Z`), or SELinux keeps the container out of `./data`; and
`userns_mode: keep-id`, so that the server runs as you and the files in `./data` stay yours rather
than belonging to a number only Podman knows. `podman-compose up -d` reads the same file.

compose.yml also mounts the machine's `/mnt` and `/media`, where Linux puts other disks: with more than
one disk, the setup's first page asks which one your files go on, and they go in a `keptbox` folder
there (`./data` keeps a small file that points to it). KeptBox needs to be able to write there: give
the disk's folder to the user KeptBox runs as (uid 1000 unless `KEPT_UID` says otherwise). With SELinux
(Fedora), the container sees those disks only with `security_opt: [label=disable]` on the `kept`
service; never put `:Z` on `/mnt`, which would relabel the whole disk. Remove the two lines to keep
everything in `./data`.

<!-- #endregion docker -->

### Without Docker (systemd)

<!-- #region systemd -->

This takes the newest [release](https://github.com/keptbox/keptbox/releases/latest) for your machine, a PC or a
Raspberry Pi with a 64-bit system, checks it and saves it as `kept`:

```sh
VERSION=$(curl -fsSLo /dev/null -w '%{url_effective}' https://github.com/keptbox/keptbox/releases/latest | sed 's|.*/v||')
FILE=kept-$VERSION-linux-$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/$FILE"
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/SHA256SUMS"
grep " $FILE\$" SHA256SUMS | sha256sum -c && mv "$FILE" kept && chmod +x kept
```

Then make it a service, with a user of its own:

```sh
curl -fO https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/systemd/keptbox.service
sudo useradd --system --home /srv/kept --create-home kept
sudo install -m 755 kept /usr/local/bin/kept
sudo cp keptbox.service /etc/systemd/system/
sudo systemctl enable --now keptbox
```

> [!IMPORTANT]
> The unit listens on `127.0.0.1:8080`, for use behind Tailscale or a reverse proxy. To open KeptBox from other
> machines on your network, change `KEPT_LISTEN` to `:8080`: run `sudo systemctl edit keptbox`, add the two lines
> below, and restart it.

```ini
[Service]
Environment=KEPT_LISTEN=:8080
```

The service is sandboxed: it can only write `/srv/kept`. To use other disks, see
[Disks and the systemd service](#disks-and-the-systemd-service).

<!-- #endregion systemd -->

### Which disk

<!-- #region which-disk -->

KeptBox keeps everything in one folder: your files, their old versions and the database. By default
that is `./data`, on the disk the program runs from. If that is a small disk or a memory card and a
bigger disk is attached, put the data on the bigger disk. It also saves the card from wear.

To move an existing server to the folder `/mnt/hdd/keptbox`, stop it and run, with Docker:

```sh
docker compose stop
docker compose run --rm kept move /mnt/hdd/keptbox
docker compose up -d
```

Or with the systemd service (the folder above must belong to the user `kept`, and the service must be
[allowed to write there](#disks-and-the-systemd-service)):

```sh
sudo systemctl stop keptbox
sudo -u kept kept move --data-dir /srv/kept /mnt/hdd/keptbox
sudo systemctl start keptbox
```

The command checks the room, copies everything, compares every byte, and only then switches over.
Your start command stays the same: `./data` now holds a small file that points to the new place. The
old copy stays until you delete it with `kept move --remove-old`. On a new server with several
disks, the first page of the web app asks where to keep the data, unless you already named the folder
with `--data-dir` or `KEPT_DATA_DIR`. `KEPT_ASK_DISK=true` asks even so, starting from the folder named:
the Docker image sets it, with `/data` to start from and the disks compose.yml mounts to choose from.

| File system | Use it? | What to know |
| --- | --- | --- |
| ext4, xfs, btrfs, ZFS | Yes, the best choice | Owners, permissions and a journal |
| NTFS | Yes | Good for a disk shared with Windows. It has no owners, so anyone who can sign in to the machine can read the files. Tested with both Linux drivers, `ntfs3` and `ntfs-3g` |
| exFAT | Only if you must | No owners and no journal: a power cut or pulling the disk out can damage it |
| FAT32 | No | Cannot hold a file over 4 GB |
| NFS, SMB and other network drives | No | The database cannot rely on locks there, so it could be damaged |

KeptBox tests the disk itself when it opens the database. If the disk cannot do the fast mode, a
slower one is used, and the log says so.

**Mount the disk at boot.** Add it to `/etc/fstab` with `nofail`, by `UUID=`, so that it keeps its
path. If the disk is missing, KeptBox will not start, and says why. It does not create an empty server
in its place. With the systemd service, it keeps trying and starts once the disk is there. If the disk
comes back under another path, run `kept move --found /new/path/keptbox`.

**If the disk goes away while the server runs**, nothing is lost. Apps and the web page show that
the disk is not available, nothing is written to the system disk, and everything works again when
the disk is back.

**An SSD for the database, a hard disk for the files (optional).** With one disk, or with all of KeptBox on a big one, leave this
out: everything stays in the data folder, as it is now. If you have both, name a folder on the SSD in `KEPT_FAST_DIR` and start the
server again. It takes its database there, and the small pictures of your photos after it, while your files stay where they are.
Lists, the search and looking through photos then come from the SSD, and the hard disk can sleep until somebody opens a file.

With Docker, in `compose.yml`:

```yaml
services:
  kept:
    volumes:
      - ./data:/data
      - /path/on/the/ssd/keptbox:/fast
    environment:
      KEPT_FAST_DIR: "/fast"
```

With the systemd service, make the folder and give it to the user with `sudo install -d -o kept -g kept /ssd/keptbox`, then run
`sudo systemctl edit keptbox` and add:

```ini
[Service]
Environment=KEPT_FAST_DIR=/ssd/keptbox
ReadWritePaths=/ssd/keptbox
```

The small pictures take about half a megabyte for each photo, some 5 GB for 10,000 of them. The daily copies of the database stay
with your files, so that one broken disk does not take the database and its copies together.

- The two folders belong together. For a copy made by hand, stop the server and copy both. A copy that runs beside the original
  needs `KEPT_FAST_DIR` naming its own copy of the fast folder; KeptBox does not start it on the original's database.
- The database stays there when you take the setting out again. `KEPT_FAST_DIR=off` brings it back into the data folder, and
  another folder takes it to that one.
- If the folder is missing, KeptBox does not start, and says why. It does not begin with an empty database.
- Before you go back to a version older than this setting, start once with `KEPT_FAST_DIR=off`.
- If the SSD is lost, your files and the daily copies of the database are on the other disk. Stop KeptBox, delete the file
  `.kept/fast` in the data folder, copy the newest file of `.kept/backups` to `.kept/db.sqlite`, and start again, with
  `KEPT_FAST_DIR` naming a folder on the new SSD or without it. Accounts, shares and settings are then as they were that day.
  With KeptBox's own PostgreSQL, delete `.kept/database` too and make the file from the copy with
  `kept database copy --from <copy> --to <data folder>/.kept/db.sqlite`. PostgreSQL can be chosen again on the admin page.

**Several disks as one.** KeptBox uses one folder, so let Linux join the disks: LVM, btrfs or ZFS.
Mirrored, one disk can die without losing anything, at the cost of half the room. Joined without
a mirror, losing one disk can lose everything. A mirror is not a backup. `mergerfs` and the shares of
Unraid (`/mnt/user`) hold the files well, but not the database: with your data on one, put the
database on the cache or an SSD with `KEPT_FAST_DIR`.

<!-- #endregion which-disk -->

## 2. First steps

<!-- #region first-steps -->

1. Open the address. The first visit asks you to **create the administrator account**, then how to find faces in
   photos (the one for the server's memory is chosen already).
2. Add the people who should have access under *Settings → Account → Administration → People → Add person*,
   with a storage limit if you like. Nobody can sign up on their own.
3. Optional: add a **passkey** (*Settings → Account → Passkeys*) to sign in with your fingerprint or
   phone. This needs HTTPS with a domain name: see [Reaching it from outside](#3-reaching-it-from-outside).

Files you copy into `data/files/<username>/` by other means (a file manager, rsync, SMB)
show up within seconds, and so does what is put on an added disk. Where the folder itself is a
network share (NFS, SMB), KeptBox looks for changes every 15 minutes.

<!-- #endregion first-steps -->

## 3. Reaching it from outside

<!-- #region outside -->

On your home network, plain `http://192.168.x.x:8080` works for everything except:

- **passkeys**: browsers allow them only with a domain name over HTTPS (or `localhost`);
- **WebDAV from Windows Explorer**: Windows only sends passwords over HTTPS.

Pick one of these for access from outside your home and for HTTPS:

> [!NOTE]
> Once a browser has reached KeptBox over HTTPS, KeptBox tells it (HSTS, for a year)
> to never use plain `http://` for that host name again. Moving the same host name back
> to plain HTTP later will not work in those browsers; use another name (or the IP address)
> for plain HTTP. Other names on your domain are not affected.

> [!WARNING]
> Every way below sets `KEPT_TRUST_PROXY=true`: KeptBox then believes what the proxy says about where a
> request comes from. Let nothing but the proxy reach it: `ports: ["127.0.0.1:8080:8080"]` in
> `compose.yml`, or `KEPT_LISTEN=127.0.0.1:8080` without Docker. Left open, anyone on the same network could
> write that header themselves, and get around the wait after wrong passwords.
> If your phone also uses the home address directly, the port has to stay open on your network: then this
> is about who is on that network.

### Tailscale (simplest, private)

Only your own devices can reach it, and no ports are opened. In the Tailscale admin console,
enable MagicDNS and HTTPS certificates, then on the server:

```sh
tailscale serve --bg 8080
```

KeptBox is now at `https://<machine>.<tailnet>.ts.net` on your devices, on the normal
HTTPS port: no `:8080` in the address, and not the Tailscale IP. (With a port, you reach
KeptBox's plain HTTP and browsers report `ERR_SSL_PROTOCOL_ERROR`.) `tailscale serve
status` shows what is served. Set:

```sh
KEPT_TRUST_PROXY=true
KEPT_PUBLIC_URL=https://<machine>.<tailnet>.ts.net
```

### Cloudflare Tunnel (public, no open ports)

Create a tunnel to `http://localhost:8080` with `cloudflared` and give it a hostname. Set
`KEPT_TRUST_PROXY=true` and `KEPT_PUBLIC_URL=https://your.hostname`.

> [!NOTE]
> On Cloudflare's free plan a single request can be at most 100 MB. Uploads from the web
> app are not affected: they are sent in 32 MB parts. A single WebDAV upload larger than
> 100 MB fails through the tunnel. Use the web app or Tailscale for those.

### Your own domain with Caddy

Caddy gets and renews the certificate itself. Point your domain's DNS at the server and open
ports 80 and 443. Then use [`deploy/caddy/Caddyfile`](../deploy/caddy/Caddyfile):

```
kept.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

Set `KEPT_TRUST_PROXY=true` and `KEPT_PUBLIC_URL=https://kept.example.com`.

### Your own domain with nginx

Use [`deploy/nginx/keptbox.conf`](../deploy/nginx/keptbox.conf). nginx's defaults do
not suit a file server, and these lines in that file matter:

| Setting | Why |
|---|---|
| `client_max_body_size 0` | The default (1 MB) refuses almost every upload |
| `proxy_request_buffering off` | Uploads stream through instead of being stored on the proxy first |
| `proxy_buffering off` | Live updates and downloads stream |
| `proxy_read_timeout 1h` | Long uploads and idle live-update connections |
| `proxy_set_header Host $host` | Passkeys and links need the real host name |
| `proxy_set_header X-Forwarded-Proto $scheme` | Secure cookies and passkeys need to know it is HTTPS |
| `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for` | KeptBox needs to know who asks: to slow down guessing, and to tell a phone at home from one far away |

Set `KEPT_TRUST_PROXY=true` and `KEPT_PUBLIC_URL=https://kept.example.com`.

Both configurations were tested in front of a running server: 200 MB uploads (web and
WebDAV), live updates, secure cookies, passkeys, and correct client addresses with a
spoofed `X-Forwarded-For`.

<!-- #endregion outside -->

## 4. Connecting file managers and rclone (WebDAV)

<!-- #region webdav -->

Under *Settings → Files → App passwords (WebDAV)*, create a password for each device. You get the
server address (`https://…/dav/`), your username and the password. Your account password
does not work for WebDAV.

- **Windows:** File Explorer → This PC → Map network drive → "Connect to a Web site…".
  HTTPS only.
- **macOS:** Finder → Go → Connect to Server (⌘K).
- **Linux:** Dolphin: `webdavs://host/dav/`; Nautilus, *Other Locations*: `davs://host/dav/`.
- **rclone:** `rclone config` → WebDAV → vendor **`owncloud`**. With this vendor, file times
  are kept and changed files are found reliably. With "other", rclone compares sizes only.

Deleting over WebDAV moves files to the trash, so a client's mistake can be undone.

<!-- #endregion webdav -->

## 5. Backups

<!-- #region backups -->

Back up the whole data folder. It holds your files (`files/`) and KeptBox's state
(`.kept/`: the database, old versions, the trash).

1. Make a consistent copy of the database, safe while KeptBox is running:
   ```sh
   docker compose exec kept kept backup          # Docker
   sudo -u kept kept backup --data-dir /srv/kept # systemd
   ```
   It prints the path of the copy (in `.kept/backups/`).
2. Then copy the data folder with any backup tool, e.g. restic:
   ```sh
   restic -r /mnt/backup/kept backup ./data
   ```

Files are plain files, so they can also be restored on their own with any tool. A restore of
everything is: stop KeptBox, put the data folder back, and replace `.kept/db.sqlite`
with the copy from step 1 (with `KEPT_FAST_DIR`, delete `.kept/fast` as well). On PostgreSQL the copy is a `.keptdump.gz` file: put it into an empty
database with `kept database copy --from <copy> --to postgres://…`.

<!-- #endregion backups -->

### Backups from the web app

<!-- #region backups-web -->

An administrator adds the places under *Administration → Storage and backup*: another disk on this server, or
any of the 70 or so cloud services of [rclone](https://rclone.org). Each person then turns on their own
backup under *Settings → Files → Backup* and chooses the place. Backups run each night at an hour the
administrator chooses (03:00 unless changed, in the server's own time), and send only what is new or
changed. The Backup window shows how much room each place has, and how a run is going.

**On a disk** the backup is ordinary files that open without KeptBox; deleted and changed files are kept for
30 days. Encrypting it is a choice. **On a cloud** it is always encrypted, with a passphrase only you know.

**Other clouds.** Run `rclone config` once on the server, as the user KeptBox runs as. The service then
appears under Administration → Storage and backup → A cloud service. rclone talks to the service directly, so
nothing has to be mounted as a disk. If the server has no web browser, answer `n` when rclone asks for one: it
then says what to run on a computer that has one.

**With Docker**, rclone is in the image. In the folder with `compose.yml`:

```sh
docker compose exec kept rclone config
```

Started another way (CasaOS, Umbrel, `docker run`), it is `docker exec -it <container> rclone config`. The
settings, with the sign-in to the service, are kept in `.kept/rclone` in the data folder, so a new image or
`kept move` does not lose them.

To use rclone settings you have already, mount their **folder**, not `rclone.conf` by itself, and say where the
file is:

```yaml
    volumes:
      - /path/to/rclone:/rclone
    environment:
      RCLONE_CONFIG: /rclone/rclone.conf
```

The user KeptBox runs as (uid 1000 unless `KEPT_UID` says otherwise) must be able to write in that folder. rclone
puts a new file in the place of the old one each time it renews a sign-in, and a file mounted by itself cannot be
replaced: the backup would stop once the sign-in runs out.

**Getting files back.** In the Backup window choose Bring back, and a date. Files come back as a new folder
in My files, and nothing that is there now changes. On a new server or after a reinstall: add the same
place, open the Backup window, choose Bring back an earlier backup and enter the passphrase. A
backup on a cloud can only be opened with its passphrase: keep it somewhere other than this server.
An ordinary copy on a disk needs none: after a reinstall its files are in the folder `<your username>/files` there,
to copy back by hand. KeptBox leaves that folder alone and puts the new account's copy beside it.

A backup of your files holds no accounts, shares, trash or old versions. For those, also keep a copy of
the database (`kept backup`).

<!-- #endregion backups-web -->

## 6. Updating and rolling back

<!-- #region updating -->

KeptBox asks GitHub once a day whether a newer release is out, unless you turned that off at
the setup or on the Administration page (or start it with `KEPT_UPDATE_URL=off`). Nothing about
your server is sent: GitHub only sees that some server asked, and from which address. An
administrator sees a new version as a quiet line beside the version at the foot of the sidebar, and
under *Administration → Server → Updates*. Only a fix for a security flaw shows as a strip at the top of every
page. Only a release signed with the key built into KeptBox is believed.

With Docker the image is updated, where `compose.yml` is:

```sh
docker compose pull && docker compose up -d
```

Without Docker, where the user KeptBox runs as may replace the program, **Update now** on the
Administration page installs it after your password and starts KeptBox again by itself. With the systemd
unit above it may not, on purpose: the program belongs to root and the service can only write its data.
There the page shows the command instead:

```sh
sudo kept update --check    # only say whether there is a newer release
sudo kept update
sudo systemctl restart keptbox
```

An update can skip any number of versions. Before changing the database, KeptBox saves a
copy in `.kept/backups/db-v<old version>-<time>.sqlite`. A database written by a newer
version is never opened by an older one: the server refuses to start instead.

To roll back with Docker: stop KeptBox, copy that backup over `.kept/db.sqlite`, and start the
previous image.

`kept update` installs only a newer release. The new build is tried before it replaces the old one,
and the old one stays next to it. The command does not restart the server for you. `--from` names
another manifest, also a local file, for a server without internet.

To go back without Docker, stop the server first:

```sh
sudo systemctl stop keptbox
sudo kept update --rollback --data-dir /srv/kept
sudo chown -R kept:kept /srv/kept/.kept    # what root put back belongs to the service again
sudo systemctl start keptbox
```

If the new version upgraded the database, this stops and explains. Add `--restore-database` to
put back the copy made before the upgrade: accounts, shares and settings changed since then go
back too. What was ended since then stays ended: devices that were signed out, app passwords and links
that were deleted, people taken out of a folder. Passwords are those of now. Photos put into the locked
folder since then are back where they were before, so put them in again. Files added since stay on disk
and the next scan finds them. The database of now is kept next to it as `.before-rollback-<time>`.

A copy of the database that you put in place by hand is as it was that day, with the devices, links and
passwords of then. Look through them after the start.

Two servers cannot run on one data folder: the second one refuses to start.

<!-- #endregion updating -->

## 7. Settings

<!-- #region settings -->

All settings have working defaults. Set them as environment variables (or `kept serve -h`
for flags).

A switch takes `on` and `off`, or `true`, `false`, `yes`, `no`, `1` and `0`. The server says at the start which setting it could not
read and what it uses instead. Only the two that decide when something is deleted, `KEPT_TRASH_DAYS` and `KEPT_VERSION_DAYS`, stop the
start until they are a number.

| Variable | Default | Meaning |
|---|---|---|
| `KEPT_DATA_DIR` | `./data` (`/data` in Docker) | Where files and state live |
| `KEPT_FAST_DIR` | — | A folder on a fast disk (SSD) for the database and the small pictures, while the files stay in the data folder. `off` brings them back (see [Which disk](#which-disk)) |
| `KEPT_LISTEN` | `:8080` | Address and port |
| `KEPT_TRUST_PROXY` | `false` | Trust `X-Forwarded-*` from a reverse proxy |
| `KEPT_PUBLIC_URL` | — | Outside address, e.g. `https://kept.example.com`: treated as HTTPS for cookies and passkeys |
| `KEPT_SCAN_INTERVAL` | `auto` | Look through everything for changes made outside KeptBox. `auto`: once a day, and every 15 minutes only what cannot be watched: network shares, and pools of disks while somebody uses KeptBox. Or a time, like `12h` (`0` = never) |
| `KEPT_WATCH` | `true` | See changes in the data folder and on added disks within seconds |
| `KEPT_PREVIEW_WORKERS` | up to 4, as many as there are CPUs; with under 4 GB of memory half the CPUs, 2 to 4 | Thumbnails and archive listings at once |
| `KEPT_VERSION_DAYS` | `90` | Keep old file versions this many days (the 3 newest per file are always kept; `0` = for ever) |
| `KEPT_TRASH_DAYS` | `30` | Delete items in the trash after this many days (`0` = never) |
| `KEPT_DISKS` | — | Other folders on the server, shown read-only to one account, e.g. `alice:Photos=/mnt/hdd/Photos;bob:Backup=/mnt/usb` (see [Other disks](#other-disks)) |
| `KEPT_DISK_ROOTS` | `/mnt:/media:/run/media:/srv:~` | Where disks and backup folders can be chosen in the web app. `~`: the home folder of the user KeptBox runs as |
| `KEPT_BACKUP_TARGETS` | — | Where users can send encrypted backups, e.g. `disk=/mnt/usb/backup;cloud=rclone:mycloud:KeptBox` (see [Backup](#backup)) |
| `KEPT_UPDATE_URL` | the release manifest on GitHub | Where the newest release is asked about once a day. `off`: never. Administrators can also turn it off in the web app |
| `KEPT_DROPBOX_APP_KEY` | — | A Dropbox app's key, to bring files in from Dropbox (Settings, Bring in files). Only the key: the sign-in is PKCE and the person pastes the code Dropbox shows, so no secret and no redirect address are set (ADR 0037). Register a scoped app with `files.content.read` and `files.metadata.read` |
| `KEPT_FACES` | on where Python and OpenCV are | `off` turns finding faces in photos off |
| `KEPT_DATABASE` | — | Empty: SQLite in the data folder. Or `postgres://user:password@host/name` (see [PostgreSQL](#postgresql-instead-of-sqlite)) |
| `KEPT_HELPERS` | on (Linux, x86-64) | `off`: fetch no ffmpeg, Python or OpenCV of its own (see [Faces](#faces-and-pictures-of-videos-and-pdfs)) |
| `KEPT_FACES_PYTHON` | the fetched one, else `python3` | The Python to find faces with |
| `KEPT_FRAMES` | on where ffmpeg/pdftoppm are | `off` turns pictures of videos and PDFs off |
| `KEPT_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `KEPT_LOG_FORMAT` | `text` | `text` or `json` |

<!-- #endregion settings -->

### PostgreSQL instead of SQLite

<!-- #region postgres -->

SQLite, the default, needs nothing and is enough for a family or a small office. PostgreSQL is for
many people at once, or where it is run already.

**KeptBox sets it up.** Where PostgreSQL is installed, choose PostgreSQL in the setup (or on the admin
page later) and leave "KeptBox sets it up" chosen: nothing to type. KeptBox makes the database in
`.kept/postgres` in the data folder, starts it with itself and stops it with itself, and reaches it
only through a socket in a folder no other user can open; nothing listens on the network. It is copied
every day with the other database backups in `.kept/backups/`. The Docker image has PostgreSQL 17; on
another machine install it with the system's package (`sudo apt install postgresql` on Debian and
Ubuntu, `sudo dnf install postgresql-server` on Fedora), then press "Look again". KeptBox does not run
as root, and neither does PostgreSQL: run KeptBox as a user of its own (the systemd unit and the image
do). Its messages go to `.kept/postgres.log`.

The database stays on the PostgreSQL major version it was made with: a system that brings a newer one
keeps the older beside it (Debian and Ubuntu do), or KeptBox says at the start which version it needs.
`KEPT_POSTGRES_BIN` names the folder of PostgreSQL's programs when they are somewhere unusual. To copy
the data folder to another machine, stop the server first: a database folder copied while it runs is
not a backup (the daily copies in `.kept/backups/` are).

**One that already runs.** Where PostgreSQL is already run and backed up, or the database should live
on another machine, give KeptBox an empty database of its own (the setup fills in the server when one
answers on this machine):

```sh
sudo -u postgres createuser -P kept && sudo -u postgres createdb -O kept kept
```

Then choose it in the web app: the setup asks, before the first account, with what each is good for;
KeptBox tries the address and keeps it in `.kept/database` (readable by its own user alone). Or name it
where the server starts, which wins and is then not asked about:

```sh
KEPT_DATABASE=postgres://kept:password@localhost/kept kept serve
```

The files stay in the data folder; only the accounts, shares and settings go to PostgreSQL. The data
folder and its database are tied together on the first start: another folder's database, or an empty
one where there was one, stops the start with a message (`--new-data` ties them anew).

Moving between the two later: on the admin page, under Server → Database, with your password. The server starts
again, copies everything while it serves nothing, checks every table, and only then works with the copy;
the database it leaves is not changed (SQLite's file goes to `.kept/backups/`). If it fails, the database
in use stays and the admin page says why. Where `KEPT_DATABASE` is set, change it there instead; or, the
server stopped (the source is not changed; every table is checked):

```sh
kept database copy --to postgres://kept:password@localhost/kept   # SQLite to PostgreSQL
KEPT_DATABASE=postgres://… kept database copy --to new.sqlite     # PostgreSQL to SQLite
```

Then start with (or without) `KEPT_DATABASE`; for SQLite put the new file at `.kept/db.sqlite`. Search
inside files is read again from the files on the next start. Backups before an upgrade, the daily copy and
`kept backup` are `.keptdump.gz` files on PostgreSQL, written by KeptBox itself (no `pg_dump` needed).

<!-- #endregion postgres -->

### Faces, and pictures of videos and PDFs

<!-- #region faces -->

Nothing to install. On Linux on x86-64 KeptBox fetches what it needs once, on its first start, into its
data folder (`.kept/helpers`, about 185 MB to fetch): its own Python with OpenCV and PDFium, and ffmpeg.
Each file is checked against a SHA-256 written in KeptBox (ADR 0041). Until then, and without the network,
the rest works as usual and it tries again every hour. The Docker image has them already.

On a Raspberry Pi (arm64) without Docker it fetches none: install the system's own, then restart KeptBox:
`sudo apt install ffmpeg poppler-utils python3-opencv`.

The setup asks how to find faces, and the admin page has the same choice under *Photos and search*, as has the Android app under Administration: *Off*, *Light (SFace)*,
free for any use, about 0.5 GB of memory while new photos are read, or *More accurate (ArcFace)*, better at telling people
apart, about 1.2 GB and 174 MB more to fetch, its weights for non-commercial use only. The one for the server's memory is
chosen already: off under 3 GB, Light under 8 GB, ArcFace from 8 GB. The memory is given back 5 minutes after the last new photo.

`KEPT_HELPERS=off` fetches nothing; then what the system has is used (`ffmpeg`, `pdftoppm`, `python3` with
OpenCV 4.8 or newer for the better face finder, 4.10 or newer for text), and `KEPT_FACES_PYTHON` can name another Python.

### Text in photos

Off until you turn it on: *Administration → Photos and search*. KeptBox then reads what is written in photos, such as receipts, signs and
screenshots, so that search finds them. It is read on your server, with the same Python and OpenCV as the faces; `KEPT_FACES=off` leaves
both out.

- It fetches 13 MB once, from Hugging Face, checked against a SHA-256 written in KeptBox.
- It uses 0.4 to 0.7 GB of memory while it reads, not at the same time as the faces, and gives it back after.
- A photo takes about a second on four processors, longer when it is full of text: a big library takes hours, or days on a small box. Whoever uses
  the server meanwhile goes first. New photos are read as they come.
- Languages written with Latin letters only. The vault and the locked folder are never read.
- Turned off again, nothing more is read; what was read before is still found.

<!-- #endregion faces -->

### Other disks

<!-- #region disks -->

The easiest way is in the web app: *Administration → Storage and backup → Attach a disk*. You choose a
disk and a folder on it, or make a new one: the main disk (the home folder of the user KeptBox runs as, without what is hidden
there), or anything below `/mnt`, `/media`, `/run/media` or `/srv` (set others with `KEPT_DISK_ROOTS`, separated by
`:`), how it shows (one shared folder with the disk's files as they are, or a folder each), who may reach
it and whether they read or also write, and a limit for those who write. Such a disk keeps a `.keptbox`
folder at its root while it is written to: the uploads on their way and its own trash. Its files are not in
the nightly backup. See [ADR 0044](adr/0044-disks-of-their-own.md). Backup places are chosen the same way.

The disk KeptBox's own data is on can be attached whole too, with everything already on it. The folder on it
that holds the data is left out: it is not shown, and nothing can be made, renamed or deleted in its place. A
backup place still may not hold the data folder, and no disk may be inside it.

#### A WebDAV server or a cloud as a disk

A disk is a folder on the server. A WebDAV server, another KeptBox, or one of the clouds
[rclone](https://rclone.org) knows becomes one when rclone mounts it there. Once, with the remote added by
`rclone config`, as the user KeptBox runs as:

```sh
sudo mkdir /mnt/remote && sudo chown "$USER" /mnt/remote
rclone mount myremote: /mnt/remote --vfs-cache-mode writes --daemon
```

Then attach `/mnt/remote` in *Administration → Storage and backup*. While the mount is down the folder is empty, so the disk
shows as not connected and nothing on it counts as deleted. Changes made on the other side are seen
within 15 minutes, not within seconds, and big folders list more slowly than on a disk of the server. To mount it at
every start, run the same `rclone mount` without `--daemon` from a systemd service that starts before KeptBox.

#### Disks and the systemd service

The service may write only `/srv/kept`. Allow each other disk it should write to, whether for the data, for an attached disk or
for backups: run `sudo systemctl edit keptbox`, add these lines with your disk's folder, and restart it.

```ini
[Unit]
RequiresMountsFor=/mnt/hdd

[Service]
ReadWritePaths=/mnt/hdd
```

#### Disks from the settings

`KEPT_DISKS` shows a folder that lives elsewhere, such as `/mnt/hdd/Photos`, as a
top-level folder of one account. You can browse, preview, download and share it, and it
does not count towards the quota. **A disk set there is read-only:** KeptBox never changes anything
there, so uploading, renaming, moving or deleting in it is refused. Changes made there
by other programs show within seconds. The first scan reads every file
to compute its hash, which can take hours on a large disk; the disk can be used meanwhile.
If the disk is not mounted, its folder stays listed and its files simply cannot be opened
until it is back. See [ADR 0014](adr/0014-attached-disks.md).

<!-- #endregion disks -->

### Backup

<!-- #region backup-targets -->

`KEPT_BACKUP_TARGETS` offers users a place for backups, under *Settings → Files → Backup*: a folder on
another disk, or a cloud through [rclone](https://rclone.org). On a disk the backup is a plain
copy of ordinary files in `<target>/<username>/files/`, with deleted and changed files
kept for 30 days in `.deleted/`; encrypting it is a choice. A cloud is always encrypted.

For a cloud, install rclone on the server (the Docker image has it), run `rclone config` once to add a remote
(here called `mycloud`) as the user KeptBox runs as (with Docker: `docker compose exec kept rclone config`), then set
`KEPT_BACKUP_TARGETS=cloud=rclone:mycloud:KeptBox`.

To restore an encrypted backup, even on a new machine, with only the target and the passphrase:

```sh
kept restore --target /mnt/usb/backup --to /some/empty/folder
kept restore --target rclone:mycloud:KeptBox --to /some/empty/folder
```

Files that are damaged or missing at the backup place do not stop a restore: all others come back, and `Not brought back.txt`
beside them names the rest. So that it does not come to that, each run reads some files back from the place, and sends again
what it lost. The Backup window says so when it happened.

A file the place cannot take is left out, and the Backup window names it: one over 4 GB on a FAT32 disk, or, in a plain
copy, a name with a sign like `:` or `?` on a disk formatted for Windows (exFAT, FAT32). An encrypted backup takes any name.

Trash, old versions and share links are not in a backup. See
[ADR 0019](adr/0019-encrypted-backup.md).

<!-- #endregion backup-targets -->

### Lost two-factor sign-in

<!-- #region lost-2fa -->

Someone who lost both their phone and their recovery codes: `kept reset-2fa <username>` on
the server (with `--data-dir`, or in the container).

<!-- #endregion lost-2fa -->

## 8. Troubleshooting

<!-- #region troubleshooting -->

**"the disk with the data is read-only".** On NTFS, Windows may have left the disk marked as in
use: turn off Fast Startup, shut Windows down fully, or run `chkdsk`. On ext4 and others, Linux does
this after disk errors: check the disk with `fsck`.

**"the database is damaged".** This usually follows a power cut. Your files are plain files and are
not affected. The message names the newest daily copy in `.kept/backups`: copy it over
`.kept/db.sqlite` and remove the `-wal` and `-shm` files beside it. Seven daily copies are kept.
Everything is then as it was that day: a device signed out since, a link or app password deleted since,
and a password changed since are valid again. Look through them.

**The disk is completely full.** You can still sign in: KeptBox keeps 80 MB aside for that and gives
it up when the disk fills. Delete files and empty the trash, and the room is set aside again.

- **"Passkeys need the server to be opened by its domain name over HTTPS"**: you are using
  an IP address or plain HTTP. Use one of the ways under [Reaching it from outside](#3-reaching-it-from-outside).
- **Signed out right after signing in, behind a proxy**: the proxy says HTTPS but the
  browser uses HTTP (or the other way round). Check `KEPT_PUBLIC_URL` and that the proxy
  sends `X-Forwarded-Proto`.
- **The Android app says Offline after the server was installed anew**: it is another server now, and the app
  sends nothing to a home address it does not know. Sign out in *Settings* and sign in again.
- **Uploads stop at 1 MB behind nginx**: `client_max_body_size 0` is missing.
- **Live updates do not arrive behind nginx**: `proxy_buffering off` is missing.
- **"cannot watch every folder" in the log**: very large trees reach the Linux limit on
  watched folders. Raise it (`sudo sysctl fs.inotify.max_user_watches=1048576`); until then
  KeptBox looks for changes there every 15 minutes.
- **"withholding removals" in the log**: many files disappeared at once, and KeptBox
  refused to forget them in case the disk was not mounted. If you really deleted them,
  the next scan after the storage is back confirms it. See
  [ADR 0004](adr/0004-changes-outside-keptbox.md).
- **"KeptBox has no permission for this on the server's disk"**: the file or folder belongs to another user on the
  server. That happens when another program puts files there, often a container that runs as root (a music
  downloader, for example). Give them to the user KeptBox runs as, uid 1000 with Docker unless `KEPT_UID` says
  otherwise: `sudo chown -R 1000:1000 /path/to/the/folder`. So that it does not come back, let that container run
  as the same user (`user: "1000:1000"` in its compose file, or its `PUID` and `PGID`).
- **A hard disk that never spins down**: with nobody using it, KeptBox leaves the disks in peace but for one look through everything
  a day. If `KEPT_SCAN_INTERVAL` is set to a short time, take it out. A pool of disks (Unraid's shares, mergerfs) does not say what
  changes on it, so it is looked through every 15 minutes, but only while somebody uses KeptBox. If all that changes there goes
  through the pool or through KeptBox, `KEPT_SCAN_INTERVAL=24h` is enough. When a disk sleeps is set in the system, with
  `hdparm -S` for example, and a backup or another program may keep it awake.
- **The hard disk wakes each time KeptBox is opened**: the database is on it. With an SSD in the machine, put the database there
  (`KEPT_FAST_DIR`, see [Which disk](#which-disk)).
- **"the server is running out of disk space"**: uploads are refused while less than
  512 MB would remain free, so the database can always be written.
- See the log with `docker compose logs -f`, or `journalctl -u keptbox -f`.

<!-- #endregion troubleshooting -->
