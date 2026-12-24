# Alle Befehle

KeptBox ist ein einziges Programm, `kept`. Meist brauchst du nicht mehr als `serve`, das den Server startet. Der Rest ist für die Pflege da.

::: tip Wo du sie ausführst
Mit **Docker** führst du sie im Ordner mit der `compose.yml` aus. Mit **systemd** führst du sie als Benutzer `kept` aus und gibst den Datenordner mit `--data-dir` an. Jeder Befehl zeigt mit `-h`, was er kann, zum Beispiel `kept move -h`.
:::

| Befehl | Was er tut | Der Server |
|---|---|---|
| [`kept serve`](#start-the-server) | Startet den Server | |
| [`kept backup`](#copy-the-database) | Kopiert die Datenbank | Darf laufen |
| [`kept restore`](#bring-back-an-encrypted-backup) | Stellt Dateien aus einer verschlüsselten Sicherung wieder her | Nicht nötig |
| [`kept move`](#move-the-data-to-another-disk) | Verschiebt die Daten auf eine andere Festplatte | Gestoppt |
| [`kept database copy`](#change-the-database) | Kopiert zwischen SQLite und PostgreSQL | Gestoppt |
| [`kept update`](#update-and-go-back) | Installiert eine neue Version oder geht zurück | Darf laufen, zum Zurückgehen gestoppt |
| [`kept reset-2fa`](#help-someone-who-cannot-sign-in) | Schaltet die Zwei-Faktor-Anmeldung für eine Person aus | Darf laufen |
| [`kept version`](#which-version) | Zeigt, welche Version das ist | Darf laufen |

## Den Server starten {#start-the-server}

Das übernimmt der Dienst oder der Container für dich. Von Hand, um etwas auszuprobieren:

```sh
kept serve --data-dir ./data --listen 127.0.0.1:8080
```

Alle seine Optionen gibt es auch als [Einstellungen](/run/settings).

## Die Datenbank kopieren {#copy-the-database}

Sicher, während der Server läuft. Der Befehl gibt aus, wo die Kopie liegt.

::: code-group

```sh [Docker]
docker compose exec kept kept backup
```

```sh [systemd]
sudo -u kept kept backup --data-dir /srv/kept
```

:::

Das ist nur die Datenbank, ohne deine Dateien: siehe [Sicherungen](/run/backups).

## Eine verschlüsselte Sicherung wiederherstellen {#bring-back-an-encrypted-backup}

Braucht nur die Sicherung und ihre Passphrase, auch auf einem Rechner, auf dem noch nie KeptBox lief. Der Zielordner muss leer sein.

```sh
kept restore --target /mnt/usb/backup --to ./restored
kept restore --target rclone:mycloud:KeptBox --to ./restored
```

## Die Daten auf eine andere Festplatte verschieben {#move-the-data-to-another-disk}

Der Befehl prüft den freien Platz, kopiert, vergleicht jedes Byte und stellt erst dann um. Die alte Kopie bleibt liegen, bis du sie löschst.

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

Wenn alles läuft, lösche die alte Kopie:

::: code-group

```sh [Docker]
docker compose run --rm kept move --remove-old
```

```sh [systemd]
sudo -u kept kept move --data-dir /srv/kept --remove-old
```

:::

Wenn die Festplatte unter einem anderen Pfad zurückgekehrt ist, gib statt des Ordners mit `--found /new/path/keptbox` an, wo die Daten jetzt liegen. Mehr unter [Welche Festplatte](/start/disk).

## Die Datenbank wechseln {#change-the-database}

Am einfachsten geht es über *Verwaltung → Server → Datenbank* in der Web-App. Von Hand, bei gestopptem Server:

```sh
sudo -u kept kept database copy --data-dir /srv/kept --to postgres://kept:password@localhost/kept
```

Die Datenbank, aus der du kopierst, bleibt unverändert. Unter [PostgreSQL](/run/database) steht alles dazu, auch der Weg zurück.

## Aktualisieren und zurückgehen {#update-and-go-back}

Mit Docker wird das Image aktualisiert:

```sh
docker compose pull && docker compose up -d
```

Ohne Docker:

```sh
sudo kept update --check    # nur prüfen, ob es eine neuere Version gibt
sudo kept update
sudo systemctl restart keptbox
```

Wie du zur vorigen Version zurückkehrst, steht unter [Updates und zurückkehren](/run/updates).

## Jemandem helfen, der sich nicht anmelden kann {#help-someone-who-cannot-sign-in}

Für eine Person, die ihr Telefon und ihre Wiederherstellungscodes verloren hat:

::: code-group

```sh [Docker]
docker compose exec kept kept reset-2fa alice
```

```sh [systemd]
sudo -u kept kept reset-2fa --data-dir /srv/kept alice
```

:::

## Welche Version {#which-version}

::: code-group

```sh [Docker]
docker compose exec kept kept version
```

```sh [systemd]
kept version
```

:::

## Das Protokoll ansehen {#look-at-the-log}

::: code-group

```sh [Docker]
docker compose logs -f
```

```sh [systemd]
journalctl -u keptbox -f
```

:::
