# Toutes les commandes

KeptBox est un seul programme, `kept`. Vous avez rarement besoin d'autre chose que `serve`, qui démarre le serveur. Le reste sert à l'entretenir.

::: tip Où les exécuter
Avec **Docker**, exécutez-les dans le dossier contenant `compose.yml`. Avec **systemd**, exécutez-les sous l'utilisateur `kept` et indiquez le dossier de données avec `--data-dir`. Chaque commande affiche son aide avec `-h`, par exemple `kept move -h`.
:::

| Commande | Ce qu'elle fait | Le serveur |
|---|---|---|
| [`kept serve`](#start-the-server) | Démarre le serveur | |
| [`kept backup`](#copy-the-database) | Copie la base de données | Peut tourner |
| [`kept restore`](#bring-back-an-encrypted-backup) | Restaure des fichiers depuis une sauvegarde chiffrée | Pas nécessaire |
| [`kept move`](#move-the-data-to-another-disk) | Déplace les données vers un autre disque | Arrêté |
| [`kept database copy`](#change-the-database) | Copie entre SQLite et PostgreSQL | Arrêté |
| [`kept update`](#update-and-go-back) | Installe une nouvelle version ou revient en arrière | Peut tourner, ou arrêté pour revenir en arrière |
| [`kept reset-2fa`](#help-someone-who-cannot-sign-in) | Désactive la connexion à deux facteurs pour une personne | Peut tourner |
| [`kept version`](#which-version) | Indique la version installée | Peut tourner |

## Démarrer le serveur {#start-the-server}

Le service ou le conteneur s'en charge pour vous. À la main, pour faire un essai :

```sh
kept serve --data-dir ./data --listen 127.0.0.1:8080
```

Toutes ses options existent aussi comme [paramètres](/run/settings).

## Copier la base de données {#copy-the-database}

Sans risque pendant que le serveur tourne. La commande affiche où se trouve la copie.

::: code-group

```sh [Docker]
docker compose exec kept kept backup
```

```sh [systemd]
sudo -u kept kept backup --data-dir /srv/kept
```

:::

Cela ne copie que la base de données, sans vos fichiers : voir [Sauvegardes](/run/backups).

## Restaurer une sauvegarde chiffrée {#bring-back-an-encrypted-backup}

Il suffit de la sauvegarde et de sa phrase secrète, même sur une machine qui n'a jamais eu KeptBox. Le dossier de destination doit être vide.

```sh
kept restore --target /mnt/usb/backup --to ./restored
kept restore --target rclone:mycloud:KeptBox --to ./restored
```

## Déplacer les données vers un autre disque {#move-the-data-to-another-disk}

La commande vérifie l'espace disponible, copie, compare chaque octet, puis bascule seulement ensuite. L'ancienne copie reste en place jusqu'à ce que vous la supprimiez.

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

Une fois que tout fonctionne, supprimez l'ancienne copie :

::: code-group

```sh [Docker]
docker compose run --rm kept move --remove-old
```

```sh [systemd]
sudo -u kept kept move --data-dir /srv/kept --remove-old
```

:::

Si le disque a réapparu sous un autre chemin, indiquez où se trouvent désormais les données avec `--found /new/path/keptbox` à la place du dossier. Plus de détails dans [Quel disque](/start/disk).

## Changer de base de données {#change-the-database}

Le plus simple passe par *Administration → Serveur → Base de données* dans l'application web. À la main, serveur arrêté :

```sh
sudo -u kept kept database copy --data-dir /srv/kept --to postgres://kept:password@localhost/kept
```

La base source n'est pas modifiée. La page [PostgreSQL](/run/database) explique tout en détail, y compris le retour en arrière.

## Mettre à jour et revenir en arrière {#update-and-go-back}

Avec Docker, c'est l'image qui est mise à jour :

```sh
docker compose pull && docker compose up -d
```

Sans Docker :

```sh
sudo kept update --check    # indique seulement s'il existe une version plus récente
sudo kept update
sudo systemctl restart keptbox
```

Pour revenir à la version précédente, voir [Mises à jour et retour en arrière](/run/updates).

## Aider une personne qui ne peut plus se connecter {#help-someone-who-cannot-sign-in}

Pour une personne qui a perdu son téléphone et ses codes de récupération :

::: code-group

```sh [Docker]
docker compose exec kept kept reset-2fa alice
```

```sh [systemd]
sudo -u kept kept reset-2fa --data-dir /srv/kept alice
```

:::

## Connaître la version {#which-version}

::: code-group

```sh [Docker]
docker compose exec kept kept version
```

```sh [systemd]
kept version
```

:::

## Consulter le journal {#look-at-the-log}

::: code-group

```sh [Docker]
docker compose logs -f
```

```sh [systemd]
journalctl -u keptbox -f
```

:::
