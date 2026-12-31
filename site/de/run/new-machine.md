# Auf einen anderen Rechner umziehen

Alles, was KeptBox weiß, steckt in seinem Datenordner: Dateien, Konten, Freigaben, Versionen und Einstellungen. Nimmst du den Ordner mit, ist der neue Rechner wieder ganz wie der alte.

::: tip Nur eine andere Festplatte?
Auf demselben Rechner erledigt `kept move` das für dich und prüft jedes Byte: [Welche Festplatte](/start/disk).
:::

## 1. Den alten Server stoppen {#_1-stop-the-old-server}

Kopiere niemals den Ordner eines laufenden Servers: Die Datenbank könnte halb geschrieben kopiert werden.

::: code-group

```sh [Docker]
docker compose down
```

```sh [systemd]
sudo systemctl disable --now keptbox
```

:::

## 2. Den Datenordner kopieren {#_2-copy-the-data-folder}

Bei Docker ist das `./data`, beim systemd-Dienst `/srv/kept`. Liegt darin eine Datei namens `location`, wurden deine Daten auf eine andere Festplatte verschoben: In dieser Datei steht wohin, und genau diesen Ordner kopierst du.

Auf dem neuen Rechner, mit deinen eigenen Namen in der Adresse:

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

Achte auf den `/` am Ende beider Ordner. Bei systemd [installiere KeptBox](/start/linux) vorher auf dem neuen Rechner und stoppe es wieder. Das Konto, mit dem du dich auf dem alten Rechner anmeldest, muss den Ordner lesen dürfen.

## 3. Den neuen Server starten {#_3-start-the-new-one}

::: code-group

```sh [Docker]
docker compose up -d
```

```sh [systemd]
sudo systemctl enable --now keptbox
```

:::

Nutze dieselbe Version von KeptBox oder eine neuere. Melde dich wie gewohnt mit demselben Passwort an.

## 4. Alles darauf umstellen {#_4-point-everything-to-it}

- Hat sich die Adresse geändert, stelle `KEPT_PUBLIC_URL` auf die [neue Adresse](/start/outside) um und ändere sie in der App oben unter *Einstellungen*.
  Du kannst dich auch unter der neuen Adresse erneut anmelden. Verwendest du dasselbe Konto, behält dein Telefon seine Dateien und lädt nicht alles noch einmal hoch.
- Passkeys gehören zu einem Hostnamen. Hat sich dieser geändert, melde dich mit deinem Passwort an und füge sie neu hinzu.
- Früher geteilte Links funktionieren nur weiter, wenn die Adresse gleich bleibt.

Behalte den alten Ordner, bis du auf dem neuen Rechner ein paar Dateien und Fotos geöffnet hast.

::: warning Immer nur einer
Nutze nicht beide weiter. Sie wissen nichts voneinander, und was du auf dem einen hinzufügst, fehlt auf dem anderen.
:::
