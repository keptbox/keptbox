# Moving to another machine

Everything KeptBox knows is in its data folder: the files, accounts, shares, versions and settings. Take the folder along, and the new machine is the
old one again.

::: tip Only another disk?
On the same machine, `kept move` does it for you, and checks every byte: [Which disk](/start/disk).
:::

## 1. Stop the old server

Never copy the folder of a running server: its database could be copied half written.

::: code-group

```sh [Docker]
docker compose down
```

```sh [systemd]
sudo systemctl disable --now keptbox
```

:::

## 2. Copy the data folder

This is `./data` with Docker and `/srv/kept` with the systemd service. If it holds a file named `location`, your data was moved to another disk: that
file says where, and it is that folder you copy.

On the new machine, with your own names in the address:

::: code-group

```sh [Docker]
mkdir keptbox && cd keptbox
rsync -aH --info=progress2 you@old-server:keptbox/data/ ./data/
rsync you@old-server:keptbox/compose.yml .
```

```sh [systemd]
sudo rsync -aH --info=progress2 you@old-server:/srv/kept/ /srv/kept/
sudo chown -R kept:kept /srv/kept
```

:::

Mind the `/` at the end of both folders. With systemd, [install KeptBox](/start/linux) on the new machine before this, and stop it again. The account you
sign in with on the old machine must be allowed to read the folder.

## 3. Start the new one

::: code-group

```sh [Docker]
docker compose up -d
```

```sh [systemd]
sudo systemctl enable --now keptbox
```

:::

Use the same version of KeptBox or a newer one. Sign in as before, with the same password.

## 4. Point everything to it

- If the address changed, set `KEPT_PUBLIC_URL` to the [new one](/start/outside), and change the address in the app at the top of *Settings*.
  You can also sign in again at the new address: with the same account, the phone keeps its files and does not send everything again.
- Passkeys belong to a host name. If that is another one, sign in with your password and add them again.
- Links you shared earlier work only if the address stays the same.

Keep the old folder until you have opened a few files and photos on the new machine.

::: warning One at a time
Do not go on using both. They know nothing of each other, and what you add to one is missing from the other.
:::
