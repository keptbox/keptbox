# All commands

KeptBox is one program, `kept`. You rarely need more than its `serve`, which starts the server. The rest is for looking after it.

::: tip Where to run them
With **Docker**, run them in the folder with `compose.yml`. With **systemd**, run them as the user `kept`, and name the data folder with `--data-dir`. Every command
says what it knows with `-h`, such as `kept move -h`.
:::

| Command | What it does | The server |
|---|---|---|
| [`kept serve`](#start-the-server) | Starts the server | |
| [`kept backup`](#copy-the-database) | Copies the database | May run |
| [`kept restore`](#bring-back-an-encrypted-backup) | Brings files back from an encrypted backup | Not needed |
| [`kept move`](#move-the-data-to-another-disk) | Takes the data to another disk | Stopped |
| [`kept database copy`](#change-the-database) | Copies between SQLite and PostgreSQL | Stopped |
| [`kept update`](#update-and-go-back) | Installs a new version, or goes back | May run, or stopped to go back |
| [`kept reset-2fa`](#help-someone-who-cannot-sign-in) | Turns off two-factor sign-in for a person | May run |
| [`kept version`](#which-version) | Says which version this is | May run |

## Start the server

The service or the container does this for you. By hand, to try something:

```sh
kept serve --data-dir ./data --listen 127.0.0.1:8080
```

All its flags are also [settings](/run/settings).

## Copy the database

Safe while the server runs. It prints where the copy is.

::: code-group

```sh [Docker]
docker compose exec kept kept backup
```

```sh [systemd]
sudo -u kept kept backup --data-dir /srv/kept
```

:::

This is the database alone, without your files: see [Backups](/run/backups).

## Bring back an encrypted backup

Needs only the backup and its passphrase, also on a machine that never had KeptBox. The folder to restore into must be empty.

```sh
kept restore --target /mnt/usb/backup --to ./restored
kept restore --target rclone:mycloud:KeptBox --to ./restored
```

## Move the data to another disk

It checks the room, copies, compares every byte, and only then switches over. The old copy stays until you delete it.

::: code-group

```sh [Docker]
docker compose stop
docker compose run --rm kept move /mnt/hdd/keptbox
docker compose up -d
```

```sh [systemd]
sudo systemctl stop keptbox
sudo -u kept kept move --data-dir /srv/kept /mnt/hdd/keptbox
sudo systemctl start keptbox
```

:::

When everything works, delete the old copy:

::: code-group

```sh [Docker]
docker compose run --rm kept move --remove-old
```

```sh [systemd]
sudo -u kept kept move --data-dir /srv/kept --remove-old
```

:::

If the disk came back under another path, say where the data is now, with `--found /new/path/keptbox` in place of the folder. More in [Which disk](/start/disk).

## Change the database

The easy way is *Administration → Server → Database* in the web app. By hand, with the server stopped:

```sh
sudo -u kept kept database copy --data-dir /srv/kept --to postgres://kept:password@localhost/kept
```

The database you copy from is not changed. [PostgreSQL](/run/database) has the whole story, also the way back.

## Update and go back

With Docker, the image is what gets updated:

```sh
docker compose pull && docker compose up -d
```

Without Docker:

```sh
sudo kept update --check    # only say whether there is a newer release
sudo kept update
sudo systemctl restart keptbox
```

To go back to the version before, see [Updates and going back](/run/updates).

## Help someone who cannot sign in

For a person who lost their phone and their recovery codes:

::: code-group

```sh [Docker]
docker compose exec kept kept reset-2fa alice
```

```sh [systemd]
sudo -u kept kept reset-2fa --data-dir /srv/kept alice
```

:::

## Which version

::: code-group

```sh [Docker]
docker compose exec kept kept version
```

```sh [systemd]
kept version
```

:::

## Look at the log

::: code-group

```sh [Docker]
docker compose logs -f
```

```sh [systemd]
journalctl -u keptbox -f
```

:::
