# KeptBox installieren

KeptBox ist ein einzelnes Programm und benötigt keine weiteren Dienste. Ein Raspberry Pi 4 oder ein VPS mit 1 GB RAM
reicht aus. Deine Dateien liegen als ganz normale Dateien im Datenordner.

- [1. Starten](#1-start-it): Docker oder das Programm direkt mit systemd
- [2. Erste Schritte](#2-first-steps)
- [3. Von außen erreichbar machen](#3-reaching-it-from-outside): Tailscale, Cloudflare Tunnel, Caddy, nginx
- [4. Dateimanager und rclone verbinden (WebDAV)](#4-connecting-file-managers-and-rclone-webdav)
- [5. Sicherungen](#5-backups)
- [6. Aktualisieren und zurücksetzen](#6-updating-and-rolling-back)
- [7. Einstellungen](#7-settings)
- [8. Fehlerbehebung](#8-troubleshooting)

## 1. Starten {#_1-start-it}

### Mit Docker (empfohlen) {#with-docker-recommended}

<!-- #region docker -->

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d        # oder: podman compose up -d
```

Öffne `http://<this machine>:8080`. Deine Dateien landen in `./data/files/<username>/`.

Der Server läuft unter dem Eigentümer von `./data`, niemals als root. Ein neuer Ordner, den Docker als root anlegt,
wird beim ersten Start an die UID 1000 übergeben (mit `KEPT_UID` und `KEPT_GID` kannst du eine andere wählen). Ein `./data`-Ordner,
der root gehört und bereits Dateien enthält, wird abgelehnt: Übergib ihn mit `sudo chown -R` an den richtigen Benutzer.

Bei Rootless-Podman (Fedora und ähnliche Systeme) ergänze zwei Einträge beim Dienst `kept`: `:Z` am Ende des
Volumes (`- ./data:/data:Z`), da SELinux dem Container sonst den Zugriff auf `./data` verwehrt; sowie
`userns_mode: keep-id`, damit der Server unter deinem Benutzer läuft und die Dateien in `./data` dir gehören statt
einer Benutzer-ID, die nur Podman kennt. `podman-compose up -d` liest dieselbe Datei.

Die Datei compose.yml bindet auch `/mnt` und `/media` des Rechners ein, wo Linux weitere Festplatten einhängt: Bei mehr als
einer Festplatte fragt dich die erste Seite der Einrichtung, auf welcher deine Dateien liegen sollen, und legt sie dort in einem
Ordner `keptbox` ab (`./data` enthält dann nur eine kleine Datei, die dorthin verweist). KeptBox muss dort schreiben dürfen:
Übergib den Ordner auf der Festplatte an den Benutzer, unter dem KeptBox läuft (UID 1000, sofern `KEPT_UID` nichts anderes vorgibt).
Mit SELinux (Fedora) sieht der Container diese Festplatten nur mit `security_opt: [label=disable]` beim Dienst `kept`;
setze niemals `:Z` auf `/mnt`, da sonst die gesamte Festplatte neu gelabelt würde. Entferne die beiden Zeilen, wenn
alles in `./data` bleiben soll.

<!-- #endregion docker -->

### Ohne Docker (systemd) {#without-docker-systemd}

<!-- #region systemd -->

Diese Befehle laden die neueste [Version](https://github.com/keptbox/keptbox/releases/latest) für deinen Rechner – ob PC oder
Raspberry Pi mit 64-Bit-System –, prüfen sie und speichern sie als `kept`:

```sh
VERSION=$(curl -fsSLo /dev/null -w '%{url_effective}' https://github.com/keptbox/keptbox/releases/latest | sed 's|.*/v||')
FILE=kept-$VERSION-linux-$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/$FILE"
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/SHA256SUMS"
grep " $FILE\$" SHA256SUMS | sha256sum -c && mv "$FILE" kept && chmod +x kept
```

Richte es anschließend als Dienst mit eigenem Benutzer ein:

```sh
curl -fO https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/systemd/keptbox.service
sudo useradd --system --home /srv/kept --create-home kept
sudo install -m 755 kept /usr/local/bin/kept
sudo cp keptbox.service /etc/systemd/system/
sudo systemctl enable --now keptbox
```

> [!IMPORTANT]
> Der Dienst lauscht auf `127.0.0.1:8080`, gedacht für den Betrieb hinter Tailscale oder einem Reverse-Proxy. Um KeptBox von anderen
> Geräten im Netzwerk aus zu öffnen, ändere `KEPT_LISTEN` auf `:8080`: Führe `sudo systemctl edit keptbox` aus, füge die beiden
> folgenden Zeilen ein und starte den Dienst neu.

```ini
[Service]
Environment=KEPT_LISTEN=:8080
```

Der Dienst läuft in einer Sandbox: Er darf nur in `/srv/kept` schreiben. Wenn du weitere Festplatten nutzen möchtest, siehe
[Festplatten und der systemd-Dienst](#disks-and-the-systemd-service).

<!-- #endregion systemd -->

### Welche Festplatte {#which-disk}

<!-- #region which-disk -->

KeptBox bewahrt alles in einem Ordner auf: deine Dateien, ihre älteren Versionen und die Datenbank. Standardmäßig ist
das `./data` auf dem Datenträger, von dem das Programm läuft. Ist das eine kleine Festplatte oder eine Speicherkarte und
hängt eine größere Festplatte am Gerät, lege die Daten lieber auf die größere. Das schont außerdem die Speicherkarte.

Um einen bestehenden Server in den Ordner `/mnt/hdd/keptbox` umzuziehen, stoppe ihn und führe mit Docker aus:

```sh
docker compose stop
docker compose run --rm kept move /mnt/hdd/keptbox
docker compose up -d
```

Oder mit dem systemd-Dienst (der genannte Ordner muss dem Benutzer `kept` gehören und der Dienst muss
[dort schreiben dürfen](#disks-and-the-systemd-service)):

```sh
sudo systemctl stop keptbox
sudo -u kept kept move --data-dir /srv/kept /mnt/hdd/keptbox
sudo systemctl start keptbox
```

Der Befehl prüft den freien Speicherplatz, kopiert alles, vergleicht jedes einzelne Byte und schaltet erst danach um.
Dein Startbefehl bleibt gleich: In `./data` liegt nun eine kleine Datei, die auf den neuen Ort verweist. Die
alte Kopie bleibt erhalten, bis du sie mit `kept move --remove-old` löschst. Auf einem neuen Server mit mehreren
Festplatten fragt dich die erste Seite der Web-App, wo die Daten liegen sollen – es sei denn, du hast den Ordner bereits
mit `--data-dir` oder `KEPT_DATA_DIR` angegeben. Mit `KEPT_ASK_DISK=true` wird trotzdem gefragt, ausgehend vom genannten Ordner:
Das Docker-Image setzt diese Einstellung standardmäßig, mit `/data` als Ausgangspunkt und den über compose.yml eingebundenen Festplatten zur Auswahl.

| Dateisystem | Geeignet? | Was du wissen solltest |
| --- | --- | --- |
| ext4, xfs, btrfs, ZFS | Ja, die beste Wahl | Eigentümer, Berechtigungen und ein Journal |
| NTFS | Ja | Praktisch für Festplatten, die auch mit Windows genutzt werden. Es kennt keine Eigentümer – jeder, der sich am Rechner anmelden kann, kann die Dateien lesen. Getestet mit beiden Linux-Treibern, `ntfs3` und `ntfs-3g` |
| exFAT | Nur wenn es sein muss | Keine Eigentümer und kein Journal: Ein Stromausfall oder Abziehen im Betrieb kann das Dateisystem beschädigen |
| FAT32 | Nein | Kann keine Dateien über 4 GB speichern |
| NFS, SMB und andere Netzlaufwerke | Nein | Die Datenbank kann sich dort nicht auf Dateisperren verlassen und könnte beschädigt werden |

KeptBox testet die Festplatte selbst, sobald die Datenbank geöffnet wird. Unterstützt die Festplatte den schnellen Modus nicht,
wird automatisch ein langsamerer verwendet und im Protokoll vermerkt.

**Festplatte beim Systemstart einhängen.** Trage sie in `/etc/fstab` mit `nofail` und per `UUID=` ein, damit sie immer unter
demselben Pfad erscheint. Fehlt die Festplatte, startet KeptBox nicht und meldet den Grund. Es legt an ihrer Stelle keinen
leeren Server an. Der systemd-Dienst versucht es immer wieder und startet, sobald die Festplatte wieder da ist. Taucht die
Festplatte unter einem anderen Pfad wieder auf, führe `kept move --found /new/path/keptbox` aus.

**Wird die Festplatte im laufenden Betrieb getrennt**, geht nichts verloren. Apps und Weboberfläche zeigen an, dass
die Festplatte nicht verfügbar ist, auf die Systemplatte wird nichts geschrieben, und alles funktioniert wieder, sobald
die Festplatte wieder da ist.

**Eine SSD für die Datenbank, eine Festplatte für die Dateien (optional).** Hast du nur eine Festplatte oder liegt ganz KeptBox
auf einer großen Festplatte, überspringe diesen Schritt. Alles bleibt wie bisher im Datenordner. Hast du beides, gib in `KEPT_FAST_DIR`
einen Ordner auf der SSD an und starte den Server neu. Er verschiebt zuerst die Datenbank und dann die Vorschaubilder deiner Fotos
dorthin. Deine Dateien bleiben, wo sie sind. Für Listen, die Suche und das Blättern durch deine Fotos greift KeptBox dann auf die SSD zu. Die Festplatte kann im Ruhezustand bleiben, bis jemand eine Datei öffnet.

Mit Docker ergänze in `compose.yml` folgende Einträge:

```yaml
services:
  kept:
    volumes:
      - ./data:/data
      - /path/on/the/ssd/keptbox:/fast
    environment:
      KEPT_FAST_DIR: "/fast"
```

Beim systemd-Dienst legst du mit `sudo install -d -o kept -g kept /ssd/keptbox` den Ordner an und übergibst ihn dem Benutzer des Dienstes.
Führe dann `sudo systemctl edit keptbox` aus und füge diese Zeilen ein:

```ini
[Service]
Environment=KEPT_FAST_DIR=/ssd/keptbox
ReadWritePaths=/ssd/keptbox
```

Die Vorschaubilder brauchen etwa ein halbes Megabyte pro Foto, also rund 5 GB für 10.000 Fotos. Die täglichen Kopien der Datenbank
bleiben bei deinen Dateien. So gehen beim Ausfall einer Festplatte nicht gleichzeitig die Datenbank und ihre Kopien verloren.

- Die beiden Ordner gehören zusammen. Für eine Kopie von Hand stoppst du den Server und kopierst beide Ordner. Soll die Kopie neben dem Original laufen,
  muss `KEPT_FAST_DIR` auf ihre eigene Kopie des SSD-Ordners verweisen. KeptBox startet die Kopie nicht mit der Datenbank des Originals.
- Wenn du die Einstellung wieder entfernst, bleibt die Datenbank auf der SSD. Mit `KEPT_FAST_DIR=off` holst du sie in den Datenordner zurück.
  Gibst du einen anderen Ordner an, verschiebt KeptBox sie dorthin.
- Fehlt der Ordner, startet KeptBox nicht und meldet den Grund. Es legt keine leere Datenbank an.
- Bevor du zu einer Version zurückkehrst, die diese Einstellung noch nicht kennt, starte KeptBox einmal mit `KEPT_FAST_DIR=off`.
- Fällt die SSD aus, liegen deine Dateien und die täglichen Kopien der Datenbank auf der anderen Festplatte. Stoppe KeptBox, lösche die Datei
  `.kept/fast` im Datenordner und kopiere die neueste Datei aus `.kept/backups` nach `.kept/db.sqlite`. Gib in `KEPT_FAST_DIR` einen Ordner
  auf der neuen SSD an oder lass die Einstellung weg. Starte KeptBox neu. Konten, Freigaben und Einstellungen sind dann auf dem Stand der Sicherung.
  Nutzt du das von KeptBox eingerichtete PostgreSQL, lösche auch `.kept/database` und erstelle die Datei aus der Sicherung mit
  `kept database copy --from <copy> --to <data folder>/.kept/db.sqlite`. Auf der Verwaltungsseite kannst du wieder PostgreSQL wählen.

**Mehrere Festplatten als eine nutzen.** KeptBox verwendet einen einzigen Ordner – lass Linux die Festplatten also zusammenführen,
mit LVM, btrfs oder ZFS. Gespiegelt darf eine Festplatte ausfallen, ohne dass etwas verloren geht, allerdings zum Preis der halben Kapazität.
Ohne Spiegelung kann der Ausfall einer einzelnen Festplatte alles kosten. Ein Spiegel ersetzt kein Backup. `mergerfs` und die
Freigaben von Unraid (`/mnt/user`) eignen sich gut für deine Dateien, aber nicht für die Datenbank. Liegen deine Daten dort,
lege die Datenbank mit `KEPT_FAST_DIR` auf den Cache oder auf eine SSD.

<!-- #endregion which-disk -->

## 2. Erste Schritte {#_2-first-steps}

<!-- #region first-steps -->

1. Öffne die Adresse. Beim ersten Besuch wirst du aufgefordert, das **Administratorkonto zu erstellen**, und danach, wie Gesichter auf Fotos gefunden werden sollen (die passende Option für den Arbeitsspeicher des Servers ist bereits vorausgewählt).
2. Füge unter *Einstellungen → Konto → Verwaltung → Personen → Person hinzufügen* die Personen hinzu, die Zugang haben sollen –
   auf Wunsch mit einem Speicherkontingent. Niemand kann sich selbst registrieren.
3. Optional: Füge einen **Passkey** (*Einstellungen → Konto → Passkeys*) hinzu, um dich mit Fingerabdruck oder
   Telefon anzumelden. Dafür brauchst du HTTPS mit einem Domainnamen: siehe [Von außen erreichbar machen](#3-reaching-it-from-outside).

Dateien, die du auf anderem Weg in `data/files/<username>/` kopierst (Dateimanager, rsync, SMB),
erscheinen innerhalb weniger Sekunden – ebenso alles, was auf einer eingebundenen Festplatte abgelegt wird.
Ist der Ordner selbst eine Netzwerkfreigabe (NFS, SMB), schaut KeptBox alle 15 Minuten nach Änderungen.

<!-- #endregion first-steps -->

## 3. Von außen erreichbar machen {#_3-reaching-it-from-outside}

<!-- #region outside -->

In deinem Heimnetz funktioniert einfaches `http://192.168.x.x:8080` für alles außer:

- **Passkeys**: Browser erlauben sie nur mit einem Domainnamen über HTTPS (oder `localhost`);
- **WebDAV im Windows-Explorer**: Windows sendet Passwörter nur über HTTPS.

Wähle eine dieser Möglichkeiten für den Zugriff von unterwegs und für HTTPS:

> [!NOTE]
> Sobald ein Browser KeptBox einmal über HTTPS erreicht hat, weist KeptBox ihn an (HSTS, für ein Jahr),
> für diesen Hostnamen nie wieder einfaches `http://` zu verwenden. Diesen Hostnamen später wieder auf
> unverschlüsseltes HTTP umzustellen, klappt in diesen Browsern dann nicht mehr; nutze für einfaches HTTP
> einen anderen Namen (oder die IP-Adresse). Andere Namen deiner Domain sind davon nicht betroffen.

> [!WARNING]
> Alle folgenden Varianten setzen `KEPT_TRUST_PROXY=true`: KeptBox vertraut dann dem Proxy, woher eine
> Anfrage kommt. Lass nichts außer dem Proxy darauf zugreifen: `ports: ["127.0.0.1:8080:8080"]` in
> `compose.yml` oder `KEPT_LISTEN=127.0.0.1:8080` ohne Docker. Bleibt der Port offen, könnte jeder im selben
> Netzwerk diesen Header selbst setzen und die Wartezeit nach falschen Passwörtern umgehen.
> Wenn dein Telefon die Heimadresse auch direkt nutzt, muss der Port in deinem Netzwerk offen bleiben: Dann
> kommt es darauf an, wer in diesem Netzwerk ist.

### Tailscale (am einfachsten, privat) {#tailscale-simplest-private}

Nur deine eigenen Geräte können den Server erreichen, und du musst keine Ports öffnen. Aktiviere in der
Tailscale-Adminkonsole MagicDNS und HTTPS-Zertifikate und führe dann auf dem Server aus:

```sh
tailscale serve --bg 8080
```

KeptBox ist nun auf deinen Geräten unter `https://<machine>.<tailnet>.ts.net` erreichbar, über den normalen
HTTPS-Port: ohne `:8080` in der Adresse und nicht über die Tailscale-IP. (Mit Port landest du auf dem
unverschlüsselten HTTP von KeptBox, und Browser melden `ERR_SSL_PROTOCOL_ERROR`.) `tailscale serve
status` zeigt, was freigegeben ist. Setze außerdem:

```sh
KEPT_TRUST_PROXY=true
KEPT_PUBLIC_URL=https://<machine>.<tailnet>.ts.net
```

### Cloudflare Tunnel (öffentlich, keine offenen Ports) {#cloudflare-tunnel-public-no-open-ports}

Erstelle mit `cloudflared` einen Tunnel zu `http://localhost:8080` und weise ihm einen Hostnamen zu. Setze
`KEPT_TRUST_PROXY=true` und `KEPT_PUBLIC_URL=https://your.hostname`.

> [!NOTE]
> Im kostenlosen Tarif von Cloudflare darf eine einzelne Anfrage höchstens 100 MB groß sein. Uploads über die
> Web-App sind davon nicht betroffen, da sie in 32-MB-Teilen gesendet werden. Ein einzelner WebDAV-Upload über
> 100 MB schlägt durch den Tunnel jedoch fehl. Nutze dafür die Web-App oder Tailscale.

### Eigene Domain mit Caddy {#your-own-domain-with-caddy}

Caddy holt und erneuert das Zertifikat selbst. Richte das DNS deiner Domain auf den Server und öffne die
Ports 80 und 443. Verwende dann [`deploy/caddy/Caddyfile`](../deploy/caddy/Caddyfile):

```
kept.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

Setze `KEPT_TRUST_PROXY=true` und `KEPT_PUBLIC_URL=https://kept.example.com`.

### Eigene Domain mit nginx {#your-own-domain-with-nginx}

Verwende [`deploy/nginx/keptbox.conf`](../deploy/nginx/keptbox.conf). Die Standardwerte von nginx passen
nicht zu einem Dateiserver; diese Zeilen in der Datei sind entscheidend:

| Einstellung | Warum |
|---|---|
| `client_max_body_size 0` | Der Standardwert (1 MB) lehnt fast jeden Upload ab |
| `proxy_request_buffering off` | Uploads werden direkt durchgereicht, statt erst auf dem Proxy zwischengespeichert zu werden |
| `proxy_buffering off` | Live-Updates und Downloads fließen direkt durch |
| `proxy_read_timeout 1h` | Für lange Uploads und offene Verbindungen für Live-Updates |
| `proxy_set_header Host $host` | Passkeys und Links brauchen den echten Hostnamen |
| `proxy_set_header X-Forwarded-Proto $scheme` | Sichere Cookies und Passkeys müssen wissen, dass HTTPS genutzt wird |
| `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for` | KeptBox muss wissen, woher die Anfrage kommt, um das Erraten von Passwörtern zu bremsen und zu erkennen, ob ein Handy zu Hause oder unterwegs ist |

Setze `KEPT_TRUST_PROXY=true` und `KEPT_PUBLIC_URL=https://kept.example.com`.

Beide Konfigurationen wurden vor einem laufenden Server getestet: 200-MB-Uploads (Web und
WebDAV), Live-Updates, sichere Cookies, Passkeys sowie die korrekte Client-Adresse bei einem
gefälschten `X-Forwarded-For`.

<!-- #endregion outside -->

## 4. Dateimanager und rclone verbinden (WebDAV) {#_4-connecting-file-managers-and-rclone-webdav}

<!-- #region webdav -->

Erstelle unter *Einstellungen → Dateien → App-Passwörter (WebDAV)* für jedes Gerät ein eigenes Passwort. Du erhältst
die Serveradresse (`https://…/dav/`), deinen Benutzernamen und das Passwort. Dein Kontopasswort
funktioniert für WebDAV nicht.

- **Windows:** Explorer → Dieser PC → Netzlaufwerk verbinden → „Verbindung mit einer Website herstellen…“.
  Nur über HTTPS.
- **macOS:** Finder → Gehe zu → Mit Server verbinden (⌘K).
- **Linux:** Dolphin: `webdavs://host/dav/`; Nautilus, *Andere Orte*: `davs://host/dav/`.
- **rclone:** `rclone config` → WebDAV → Anbieter **`owncloud`**. Mit diesem Anbieter bleiben Dateizeiten
  erhalten und geänderte Dateien werden zuverlässig erkannt. Mit „other“ vergleicht rclone nur Dateigrößen.

Beim Löschen über WebDAV landen Dateien im Papierkorb, sodass sich ein Versehen im Client rückgängig machen lässt.

<!-- #endregion webdav -->

## 5. Sicherungen {#_5-backups}

<!-- #region backups -->

Sichere den gesamten Datenordner. Er enthält deine Dateien (`files/`) und den Zustand von KeptBox
(`.kept/`: die Datenbank, ältere Versionen und den Papierkorb).

1. Erstelle eine konsistente Kopie der Datenbank – das geht sicher im laufenden Betrieb:
   ```sh
   docker compose exec kept kept backup          # Docker
   sudo -u kept kept backup --data-dir /srv/kept # systemd
   ```
   Der Befehl gibt den Pfad der Kopie aus (in `.kept/backups/`).
2. Sichere anschließend den Datenordner mit einem beliebigen Backup-Tool, zum Beispiel restic:
   ```sh
   restic -r /mnt/backup/kept backup ./data
   ```

Deine Dateien sind ganz normale Dateien und lassen sich daher auch einzeln mit jedem Werkzeug wiederherstellen.
Um alles wiederherzustellen: Stoppe KeptBox, spiele den Datenordner zurück und ersetze `.kept/db.sqlite`
durch die Kopie aus Schritt 1 (wenn du `KEPT_FAST_DIR` nutzt, lösche auch `.kept/fast`). Bei PostgreSQL ist die Kopie eine `.keptdump.gz`-Datei: Spiele sie mit
`kept database copy --from <copy> --to postgres://…` in eine leere Datenbank ein.

<!-- #endregion backups -->

### Sicherungen über die Web-App {#backups-from-the-web-app}

<!-- #region backups-web -->

Ein Administrator legt unter *Verwaltung → Speicher und Sicherung* die Ziele fest: eine weitere Festplatte an diesem Server oder
einen der rund 70 Cloud-Dienste von [rclone](https://rclone.org). Danach schaltet jede Person ihre eigene Sicherung unter
*Einstellungen → Dateien → Sicherung* ein und wählt den Ort. Die Sicherungen laufen jede Nacht zu der vom Administrator
gewählten Uhrzeit (standardmäßig 03:00 Uhr in der Ortszeit des Servers) und übertragen nur, was neu ist oder sich
geändert hat. Im Fenster „Sicherung“ siehst du, wie viel Platz jeder Ort noch hat und wie ein Durchlauf vorankommt.

**Auf einer Festplatte** liegen die gesicherten Dateien ganz normal vor und lassen sich auch ohne KeptBox öffnen; gelöschte
und geänderte Dateien werden 30 Tage lang aufbewahrt. Eine Verschlüsselung ist optional. **In einer Cloud** wird die Sicherung
immer verschlüsselt – mit einer Passphrase, die nur du kennst.

**Andere Clouds.** Führe einmalig `rclone config` auf dem Server aus, und zwar als der Benutzer, unter dem KeptBox läuft.
Der Dienst erscheint dann unter Verwaltung → Speicher und Sicherung → Ein Cloud-Dienst. rclone spricht direkt mit dem Dienst,
sodass du nichts als Festplatte einbinden musst. Hat der Server keinen Browser, antworte mit `n`, wenn rclone danach fragt.
rclone zeigt dir dann, welchen Befehl du auf einem Rechner mit Browser ausführen musst.

**Mit Docker** ist rclone schon im Image enthalten. Führe im Ordner mit `compose.yml` diesen Befehl aus:

```sh
docker compose exec kept rclone config
```

Hast du KeptBox anders gestartet (CasaOS, Umbrel, `docker run`), lautet der Befehl `docker exec -it <container> rclone config`.
Die Einstellungen samt Zugangsdaten für den Dienst liegen unter `.kept/rclone` im Datenordner. So bleiben sie auch
bei einem neuen Image oder einem Umzug mit `kept move` erhalten.

Wenn du vorhandene rclone-Einstellungen nutzen möchtest, binde den ganzen **Ordner** ein, nicht nur die Datei
`rclone.conf`. Gib außerdem an, wo die Datei liegt:

```yaml
    volumes:
      - /path/to/rclone:/rclone
    environment:
      RCLONE_CONFIG: /rclone/rclone.conf
```

Der Benutzer, unter dem KeptBox läuft (UID 1000, sofern `KEPT_UID` nichts anderes vorgibt), muss in diesem Ordner schreiben
dürfen. Jedes Mal, wenn rclone die Anmeldung erneuert, ersetzt es die alte Datei durch eine neue. Bei einer einzeln
eingebundenen Datei geht das nicht. Sobald die Anmeldung abläuft, würde die Sicherung ausfallen.

**Dateien zurückholen.** Wähle im Fenster „Sicherung“ die Option „Wiederherstellen“ und ein Datum. Die Dateien erscheinen als
neuer Ordner in „Meine Dateien“, an deinen aktuellen Dateien ändert sich nichts. Auf einem neuen Server oder nach einer
Neuinstallation: Füge denselben Ort hinzu, öffne das Fenster „Sicherung“, wähle „Frühere Sicherung wiederherstellen“ und gib
die Passphrase ein. Eine Cloud-Sicherung lässt sich nur mit ihrer Passphrase öffnen: Bewahre sie getrennt von diesem Server auf.
Für eine normale Kopie auf der Festplatte brauchst du keine Passphrase. Nach einer Neuinstallation findest du die Dateien dort im Ordner `<your username>/files`.
Von dort kannst du sie von Hand zurückkopieren. KeptBox lässt den Ordner unverändert und legt die Kopie für das neue Konto daneben ab.

Eine Sicherung deiner Dateien enthält keine Konten, Freigaben, den Papierkorb oder ältere Versionen. Bewahre dafür zusätzlich
eine Kopie der Datenbank auf (`kept backup`).

<!-- #endregion backups-web -->

## 6. Aktualisieren und zurücksetzen {#_6-updating-and-rolling-back}

<!-- #region updating -->

KeptBox fragt einmal am Tag bei GitHub nach, ob eine neuere Version erschienen ist – außer du hast das bei der
Einrichtung oder auf der Verwaltungsseite abgeschaltet (oder startest mit `KEPT_UPDATE_URL=off`). Dabei werden keine
Daten über deinen Server übertragen: GitHub sieht lediglich, dass irgendein Server gefragt hat, und von welcher Adresse.
Administratoren sehen eine neue Version als dezenten Hinweis neben der Versionsnummer unten in der Seitenleiste sowie
unter *Verwaltung → Server → Updates*. Nur ein Sicherheitsupdate erscheint als Leiste oben auf jeder Seite. Akzeptiert werden
ausschließlich Versionen, die mit dem in KeptBox eingebauten Schlüssel signiert sind.

Mit Docker aktualisierst du das Image im Ordner deiner `compose.yml`:

```sh
docker compose pull && docker compose up -d
```

Ohne Docker – sofern der Benutzer, unter dem KeptBox läuft, das Programm ersetzen darf – installiert **Jetzt aktualisieren** auf
der Verwaltungsseite das Update nach Eingabe deines Passworts und startet KeptBox selbstständig neu. Mit dem systemd-Dienst
von oben darf er das ganz bewusst nicht: Das Programm gehört root und der Dienst darf nur in seinen Datenordner schreiben.
Dort zeigt die Seite stattdessen die Befehle an:

```sh
sudo kept update --check    # nur prüfen, ob es eine neuere Version gibt
sudo kept update
sudo systemctl restart keptbox
```

Ein Update kann beliebig viele Versionen überspringen. Bevor KeptBox die Datenbank anpasst, legt es eine Kopie unter
`.kept/backups/db-v<old version>-<time>.sqlite` an. Eine Datenbank, die von einer neueren Version geschrieben wurde,
wird von einer älteren niemals geöffnet: Der Server verweigert dann den Start.

Um mit Docker zurückzugehen: Stoppe KeptBox, kopiere diese Sicherung über `.kept/db.sqlite` und starte das
vorherige Image.

`kept update` installiert nur neuere Versionen. Die neue Version wird geprüft, bevor sie die alte ersetzt,
und die alte bleibt daneben erhalten. Der Befehl startet den Server nicht automatisch neu. Mit `--from` kannst du
ein anderes Manifest angeben – auch eine lokale Datei für Server ohne Internetzugang.

Um ohne Docker zurückzugehen, stoppe zuerst den Server:

```sh
sudo systemctl stop keptbox
sudo kept update --rollback --data-dir /srv/kept
sudo chown -R kept:kept /srv/kept/.kept    # was root zurückgespielt hat, gehört wieder dem Dienst
sudo systemctl start keptbox
```

Hat die neue Version die Datenbank aktualisiert, hält der Befehl an und erklärt das. Ergänze `--restore-database`, um
die Kopie von vor dem Update zurückzuspielen: Konten, Freigaben und seither geänderte Einstellungen werden dann ebenfalls
zurückgesetzt. Seither abgemeldete Geräte bleiben abgemeldet, gelöschte App-Passwörter und Links bleiben ungültig.
Wer aus einem Ordner entfernt wurde, hat weiterhin keinen Zugriff. Die aktuellen Passwörter gelten weiter. Fotos, die du
seither in den gesperrten Ordner verschoben hast, liegen wieder am alten Ort. Verschiebe sie erneut in den gesperrten Ordner.
Seither hinzugefügte Dateien bleiben auf der Festplatte und werden beim nächsten Scan gefunden. Die aktuelle Datenbank bleibt daneben als `.before-rollback-<time>` erhalten.

Spielst du eine Kopie der Datenbank von Hand zurück, gilt der Stand vom Tag der Kopie – auch für Geräte, Links und
Passwörter. Prüfe sie nach dem Start.

Zwei Server können nicht auf demselben Datenordner laufen: Der zweite verweigert den Start.

<!-- #endregion updating -->

## 7. Einstellungen {#_7-settings}

<!-- #region settings -->

Alle Einstellungen haben sinnvolle Standardwerte. Du setzt sie über Umgebungsvariablen (oder mit `kept serve -h`
für Kommandozeilen-Optionen).

Ein Schalter akzeptiert `on` und `off` oder `true`, `false`, `yes`, `no`, `1` und `0`. Beim Start sagt der Server, welche Einstellung er nicht
lesen konnte und was er stattdessen verwendet. Nur die beiden, die entscheiden, wann etwas gelöscht wird (`KEPT_TRASH_DAYS` und `KEPT_VERSION_DAYS`),
halten den Start an, bis sie eine Zahl sind.

| Variable | Standard | Bedeutung |
|---|---|---|
| `KEPT_DATA_DIR` | `./data` (`/data` in Docker) | Wo Dateien und Zustandsdaten liegen |
| `KEPT_FAST_DIR` | — | Ordner auf einer schnellen Festplatte (SSD) für die Datenbank und die Vorschaubilder. Deine Dateien bleiben im Datenordner. Mit `off` holst du die Datenbank und die Vorschaubilder zurück (siehe [Welche Festplatte](#which-disk)) |
| `KEPT_LISTEN` | `:8080` | Adresse und Port |
| `KEPT_TRUST_PROXY` | `false` | `X-Forwarded-*`-Headern eines Reverse-Proxys vertrauen |
| `KEPT_PUBLIC_URL` | — | Adresse von außen, z. B. `https://kept.example.com`: gilt für Cookies und Passkeys als HTTPS |
| `KEPT_SCAN_INTERVAL` | `auto` | Alles nach Änderungen außerhalb von KeptBox durchsuchen. Bei `auto` prüft KeptBox einmal am Tag alles und alle 15 Minuten nur, was sich nicht überwachen lässt. Das gilt für Netzwerkfreigaben und, solange jemand KeptBox nutzt, auch für Festplattenverbünde. Oder gib eine Zeit an, z. B. `12h` (`0` = nie) |
| `KEPT_WATCH` | `true` | Änderungen im Datenordner und auf eingebundenen Festplatten innerhalb weniger Sekunden erkennen |
| `KEPT_PREVIEW_WORKERS` | bis zu 4, so viele wie CPU-Kerne; bei unter 4 GB RAM die Hälfte der Kerne, 2 bis 4 | Gleichzeitige Erstellung von Vorschaubildern und Archivinhalten |
| `KEPT_VERSION_DAYS` | `90` | So viele Tage werden ältere Dateiversionen aufbewahrt (die 3 neuesten pro Datei bleiben immer erhalten; `0` = für immer) |
| `KEPT_TRASH_DAYS` | `30` | Elemente im Papierkorb nach so vielen Tagen löschen (`0` = nie) |
| `KEPT_DISKS` | — | Weitere Ordner auf dem Server, schreibgeschützt für ein Konto eingeblendet, z. B. `alice:Photos=/mnt/hdd/Photos;bob:Backup=/mnt/usb` (siehe [Weitere Festplatten](#other-disks)) |
| `KEPT_DISK_ROOTS` | `/mnt:/media:/run/media:/srv:~` | Wo in der Web-App Festplatten und Sicherungsordner ausgewählt werden können |
| `KEPT_BACKUP_TARGETS` | — | Wohin Benutzer verschlüsselte Sicherungen senden können, z. B. `disk=/mnt/usb/backup;cloud=rclone:mycloud:KeptBox` (siehe [Sicherung](#backup)) |
| `KEPT_UPDATE_URL` | das Release-Manifest auf GitHub | Wo einmal täglich nach der neuesten Version gefragt wird. `off`: nie. Administratoren können das auch in der Web-App ausschalten |
| `KEPT_DROPBOX_APP_KEY` | — | App-Schlüssel einer Dropbox-App, um Dateien aus Dropbox zu importieren (Einstellungen, Dateien importieren). Nur der Schlüssel: Die Anmeldung läuft per PKCE und die Person fügt den von Dropbox angezeigten Code ein, daher braucht es weder Secret noch Redirect-Adresse (ADR 0037). Registriere eine Scoped App mit `files.content.read` und `files.metadata.read` |
| `KEPT_FACES` | an, wenn Python und OpenCV vorhanden sind | `off` schaltet die Gesichtserkennung in Fotos aus |
| `KEPT_DATABASE` | — | Leer: SQLite im Datenordner. Oder `postgres://user:password@host/name` (siehe [PostgreSQL statt SQLite](#postgresql-instead-of-sqlite)) |
| `KEPT_HELPERS` | an (Linux, x86-64) | `off`: kein eigenes ffmpeg, Python oder OpenCV herunterladen (siehe [Gesichter und Vorschaubilder](#faces-and-pictures-of-videos-and-pdfs)) |
| `KEPT_FACES_PYTHON` | das heruntergeladene, sonst `python3` | Das Python, mit dem Gesichter erkannt werden |
| `KEPT_FRAMES` | an, wenn ffmpeg/pdftoppm vorhanden sind | `off` schaltet Vorschaubilder für Videos und PDFs aus |
| `KEPT_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `KEPT_LOG_FORMAT` | `text` | `text` oder `json` |

<!-- #endregion settings -->

### PostgreSQL statt SQLite {#postgresql-instead-of-sqlite}

<!-- #region postgres -->

SQLite ist der Standard, braucht keinerlei Einrichtung und reicht für eine Familie oder ein kleines Büro völlig aus.
PostgreSQL lohnt sich bei vielen gleichzeitigen Zugriffen – oder wenn es ohnehin schon läuft.

**KeptBox richtet sie ein.** Ist PostgreSQL installiert, wähle bei der Einrichtung (oder später auf der Verwaltungsseite)
PostgreSQL und belasse „KeptBox richtet sie ein“ ausgewählt: Du musst nichts eintippen. KeptBox legt die Datenbank in
`.kept/postgres` im Datenordner an, startet und stoppt sie mit sich selbst und spricht sie ausschließlich über einen Socket
in einem Ordner an, den kein anderer Benutzer öffnen darf; im Netzwerk lauscht nichts. Sie wird täglich zusammen mit den
anderen Datenbanksicherungen in `.kept/backups/` gesichert. Das Docker-Image bringt PostgreSQL 17 bereits mit; auf einem
anderen Rechner installierst du es über das Systempaket (`sudo apt install postgresql` unter Debian und Ubuntu,
`sudo dnf install postgresql-server` unter Fedora) und klickst dann auf „Erneut suchen“. KeptBox läuft nicht als root und
PostgreSQL ebenso wenig: Starte KeptBox unter einem eigenen Benutzer (die systemd-Unit und das Image tun das bereits). Die
Meldungen von PostgreSQL landen in `.kept/postgres.log`.

Die Datenbank bleibt auf der PostgreSQL-Hauptversion, mit der sie erstellt wurde: Ein System, das eine neuere Version
mitbringt, behält die ältere daneben (Debian und Ubuntu tun das), oder KeptBox meldet beim Start, welche Version es braucht.
Mit `KEPT_POSTGRES_BIN` gibst du den Ordner der PostgreSQL-Programme an, falls sie an einem ungewöhnlichen Ort liegen. Wenn
du den Datenordner auf einen anderen Rechner kopieren möchtest, stoppe den Server vorher: Ein im Betrieb kopierter
Datenbankordner ist keine gültige Sicherung (die täglichen Kopien in `.kept/backups/` hingegen schon).

**Eine bereits laufende Instanz nutzen.** Läuft bei dir schon ein PostgreSQL-Server samt Backup, oder soll die Datenbank auf
einem anderen Rechner liegen, richte KeptBox eine eigene leere Datenbank ein (die Einrichtung füllt den Server bereits vor,
wenn auf diesem Rechner einer antwortet):

```sh
sudo -u postgres createuser -P kept && sudo -u postgres createdb -O kept kept
```

Wähle sie dann in der Web-App aus: Die Einrichtung fragt vor dem ersten Konto danach und erklärt, wofür sich welche Option
eignet; KeptBox prüft die Adresse und speichert sie in `.kept/database` (nur für den eigenen Benutzer lesbar). Oder du gibst
sie beim Start des Servers mit – dann hat sie Vorrang und es wird nicht weiter gefragt:

```sh
KEPT_DATABASE=postgres://kept:password@localhost/kept kept serve
```

Die Dateien bleiben im Datenordner; nur Konten, Freigaben und Einstellungen wandern in PostgreSQL. Datenordner und Datenbank
werden beim ersten Start fest miteinander verknüpft: Eine Datenbank aus einem anderen Ordner – oder eine leere, wo zuvor eine
war – verhindert den Start mit einer Meldung (`--new-data` verknüpft beide neu).

Später zwischen beiden wechseln: Auf der Verwaltungsseite unter „Server → Datenbank“, bestätigt mit deinem Passwort. Der Server startet
neu, kopiert alle Daten, während keine Anfragen bedient werden, prüft jede Tabelle und arbeitet erst danach mit der Kopie; die
bisherige Datenbank bleibt unangetastet (die SQLite-Datei wandert nach `.kept/backups/`). Schlägt der Wechsel fehl, bleibt
die bisherige Datenbank aktiv und die Verwaltungsseite zeigt den Grund. Ist `KEPT_DATABASE` gesetzt, ändere es stattdessen
dort – oder führe den Wechsel bei gestopptem Server aus (die Quelle bleibt unverändert, jede Tabelle wird geprüft):

```sh
kept database copy --to postgres://kept:password@localhost/kept   # SQLite zu PostgreSQL
KEPT_DATABASE=postgres://… kept database copy --to new.sqlite     # PostgreSQL zu SQLite
```

Starte danach mit (oder ohne) `KEPT_DATABASE`; für SQLite lege die neue Datei unter `.kept/db.sqlite` ab. Die Volltextsuche
in Dateien wird beim nächsten Start aus den Dateien neu eingelesen. Sicherungen vor einem Update, die tägliche Kopie und
`kept backup` sind bei PostgreSQL `.keptdump.gz`-Dateien, die KeptBox selbst schreibt (`pg_dump` wird nicht benötigt).

<!-- #endregion postgres -->

### Gesichter sowie Vorschaubilder für Videos und PDFs {#faces-and-pictures-of-videos-and-pdfs}

<!-- #region faces -->

Du musst nichts installieren. Unter Linux auf x86-64 lädt KeptBox beim ersten Start einmalig alles Nötige in seinen
Datenordner (`.kept/helpers`, rund 185 MB): ein eigenes Python mit OpenCV und PDFium sowie ffmpeg. Jede Datei wird
gegen eine in KeptBox hinterlegte SHA-256-Prüfsumme verifiziert (ADR 0041). Bis dahin – und ohne Internetverbindung –
läuft alles Übrige normal weiter, und KeptBox versucht es jede Stunde erneut. Im Docker-Image ist alles bereits enthalten.

Auf einem Raspberry Pi (arm64) ohne Docker lädt KeptBox nichts selbst herunter: Installiere die Pakete des Systems und
starte KeptBox anschließend neu:
`sudo apt install ffmpeg poppler-utils python3-opencv`.

Die Einrichtung fragt, wie Gesichter gefunden werden sollen, und auf der Verwaltungsseite gibt es dieselbe Auswahl unter *Fotos und Suche*, ebenso in der Android-App unter Verwaltung: *Aus*, *Leicht (SFace)*, frei für jede Nutzung, etwa 0,5 GB Arbeitsspeicher beim Einlesen neuer Fotos, oder *Genauer (ArcFace)*, das Personen besser auseinanderhält, etwa 1,2 GB und 174 MB mehr zum Herunterladen, seine Gewichte sind nur für nichtkommerzielle Nutzung freigegeben. Die passende Option für den Arbeitsspeicher des Servers ist bereits vorausgewählt: Aus unter 3 GB, Leicht unter 8 GB, ArcFace ab 8 GB. Der Speicher wird 5 Minuten nach dem letzten neuen Foto wieder freigegeben.

Mit `KEPT_HELPERS=off` wird nichts heruntergeladen; dann nutzt KeptBox, was auf dem System vorhanden ist (`ffmpeg`, `pdftoppm`,
`python3` mit OpenCV 4.8 oder neuer für die bessere Gesichtserkennung, 4.10 oder neuer für Text), und mit `KEPT_FACES_PYTHON` lässt sich ein anderes
Python angeben.

### Text auf Fotos {#text-in-photos}

Aus, bis du es einschaltest: *Verwaltung → Fotos und Suche*. KeptBox liest dann, was auf Fotos geschrieben steht, etwa auf Belegen, Schildern und
Screenshots, damit die Suche sie findet. Gelesen wird auf deinem Server, mit demselben Python und OpenCV wie bei den Gesichtern; `KEPT_FACES=off` lässt
beides weg.

- Es lädt einmalig 13 MB von Hugging Face herunter, geprüft gegen eine in KeptBox hinterlegte SHA-256-Prüfsumme.
- Es braucht beim Lesen 0,4 bis 0,7 GB Arbeitsspeicher, nicht gleichzeitig mit den Gesichtern, und gibt ihn danach wieder frei.
- Ein Foto braucht auf vier Prozessoren etwa eine Sekunde, länger, wenn es voller Text ist: Eine große Mediathek dauert Stunden, auf einem kleinen Rechner auch Tage. Wer den Server in der Zeit nutzt, kommt zuerst dran. Neue Fotos werden gelesen, sobald sie da sind.
- Nur Sprachen mit lateinischen Buchstaben. Der Tresor und der gesperrte Ordner werden nie gelesen.
- Schaltest du es wieder aus, wird nichts weiter gelesen; was vorher gelesen wurde, wird weiterhin gefunden.

<!-- #endregion faces -->

### Weitere Festplatten {#other-disks}

<!-- #region disks -->

Am einfachsten geht das in der Web-App: *Verwaltung → Speicher und Sicherung → Festplatte einbinden*. Du wählst einen Ordner unter
`/mnt`, `/media`, `/run/media` oder `/srv` (weitere Pfade legst du mit `KEPT_DISK_ROOTS` fest, getrennt durch `:`), bestimmst,
wie er erscheint (als ein gemeinsamer Ordner mit den vorhandenen Dateien der Festplatte oder als je ein eigener Ordner pro
Person), wer darauf zugreifen darf, ob nur gelesen oder auch geschrieben werden darf, und ein Limit für Schreibberechtigte.
Wird auf eine solche Festplatte geschrieben, legt KeptBox im Stammverzeichnis einen Ordner `.keptbox` an: für laufende Uploads
und den eigenen Papierkorb. Dateien auf dieser Festplatte sind nicht Teil der nächtlichen Sicherung. Siehe
[ADR 0044](adr/0044-disks-of-their-own.md). Sicherungsorte werden auf dieselbe Weise ausgewählt.

Der Hauptdatenträger steht auch in der Liste: der persönliche Ordner (`~`) des Benutzers, unter dem KeptBox läuft, ohne versteckte Ordner. Einen neuen Ordner kannst du dort ebenfalls anlegen.

Auch die Festplatte, auf der die Daten von KeptBox selbst liegen, lässt sich ganz einbinden, mit allem, was schon darauf ist. Der Ordner darauf, der die Daten enthält, bleibt außen vor: Er wird nicht angezeigt, und an seiner Stelle kann nichts angelegt, umbenannt oder gelöscht werden. Ein Sicherungsort darf den Datenordner weiterhin nicht enthalten, und keine Festplatte darf darin liegen.

#### Ein WebDAV-Server oder eine Cloud als Festplatte {#a-webdav-server-or-a-cloud-as-a-disk}

Eine Festplatte ist ein Ordner auf dem Server. Ein WebDAV-Server, ein anderes KeptBox oder eine der Clouds, die [rclone](https://rclone.org) kennt, wird zu einer, wenn rclone sie dort einhängt. Einmal, nachdem die Gegenstelle mit `rclone config` angelegt ist, als der Benutzer, unter dem KeptBox läuft:

```sh
sudo mkdir /mnt/remote && sudo chown "$USER" /mnt/remote
rclone mount myremote: /mnt/remote --vfs-cache-mode writes --daemon
```

Dann binde `/mnt/remote` unter *Verwaltung → Speicher und Sicherung* ein. Solange die Einhängung fehlt, ist der Ordner leer: Die Festplatte gilt dann als nicht verbunden, und nichts darauf zählt als gelöscht. Änderungen auf der anderen Seite werden innerhalb von 15 Minuten gesehen, nicht binnen Sekunden, und große Ordner listen sich langsamer als auf einer Festplatte des Servers. Damit sie bei jedem Start eingehängt wird, starte dasselbe `rclone mount` ohne `--daemon` aus einem systemd-Dienst, der vor KeptBox startet.

#### Festplatten und der systemd-Dienst {#disks-and-the-systemd-service}

Der Dienst darf nur in `/srv/kept` schreiben. Erlaube ihm jede weitere Festplatte, auf die er schreiben soll – ob für die
Daten, eine eingebundene Festplatte oder Sicherungen: Führe `sudo systemctl edit keptbox` aus, ergänze diese Zeilen mit dem
Ordner deiner Festplatte und starte den Dienst neu.

```ini
[Unit]
RequiresMountsFor=/mnt/hdd

[Service]
ReadWritePaths=/mnt/hdd
```

#### Festplatten über die Einstellungen {#disks-from-the-settings}

`KEPT_DISKS` blendet einen Ordner von einem anderen Ort – etwa `/mnt/hdd/Photos` – als obersten Ordner in einem Konto ein.
Du kannst ihn durchsuchen, Vorschauen ansehen, Dateien herunterladen und teilen, und er zählt nicht auf dein Speicherkontingent.
**Eine dort eingerichtete Festplatte ist schreibgeschützt:** KeptBox verändert dort niemals etwas, sodass Hochladen, Umbenennen,
Verschieben oder Löschen abgelehnt werden. Änderungen durch andere Programme erscheinen innerhalb weniger
Sekunden. Der erste Scan liest jede Datei ein, um ihre Prüfsumme zu berechnen – bei einer großen Festplatte kann das Stunden
dauern, die Festplatte lässt sich aber währenddessen schon nutzen. Ist die Festplatte nicht eingehängt, bleibt ihr Ordner
sichtbar, die Dateien lassen sich aber erst wieder öffnen, wenn sie zurück ist. Siehe [ADR 0014](adr/0014-attached-disks.md).

<!-- #endregion disks -->

### Sicherung {#backup}

<!-- #region backup-targets -->

`KEPT_BACKUP_TARGETS` stellt Benutzern unter *Einstellungen → Dateien → Sicherung* ein Ziel für Sicherungen bereit: einen
Ordner auf einer anderen Festplatte oder eine Cloud über [rclone](https://rclone.org). Auf einer Festplatte ist die Sicherung
eine schlichte Kopie normaler Dateien in `<target>/<username>/files/`, wobei gelöschte und geänderte Dateien 30 Tage lang in
`.deleted/` aufbewahrt werden; Verschlüsselung ist optional. Eine Cloud wird immer verschlüsselt.

Installiere für eine Cloud rclone auf dem Server (im Docker-Image schon enthalten). Richte einmalig mit `rclone config` einen Remote ein
(hier `mycloud` genannt), und zwar als der Benutzer, unter dem KeptBox läuft (mit Docker: `docker compose exec kept rclone config`). Setze dann
`KEPT_BACKUP_TARGETS=cloud=rclone:mycloud:KeptBox`.

Eine verschlüsselte Sicherung lässt sich selbst auf einem neuen Rechner allein mit dem Ziel und der Passphrase wiederherstellen:

```sh
kept restore --target /mnt/usb/backup --to /some/empty/folder
kept restore --target rclone:mycloud:KeptBox --to /some/empty/folder
```

Fehlen am Sicherungsort Dateien oder sind sie beschädigt, stellt KeptBox alle anderen trotzdem wieder her. Welche fehlen,
steht in der Datei `Not brought back.txt` daneben. Damit es gar nicht erst so weit kommt, liest KeptBox bei jedem Durchlauf
einige Dateien vom Sicherungsort und überträgt fehlende oder beschädigte Dateien erneut. Das siehst du im Fenster „Sicherung“.

KeptBox überspringt Dateien, die der Sicherungsort nicht speichern kann, und nennt sie im Fenster „Sicherung“. Das gilt auf FAT32 für Dateien über 4 GB.
Bei unverschlüsselten Kopien auf Windows-Datenträgern (exFAT, FAT32) betrifft das auch Namen mit Zeichen wie `:` oder `?`. Bei verschlüsselten Sicherungen ist jeder Name möglich.

Papierkorb, ältere Versionen und Freigabelinks sind nicht Teil einer Sicherung. Siehe
[ADR 0019](adr/0019-encrypted-backup.md).

<!-- #endregion backup-targets -->

### Zwei-Faktor-Anmeldung verloren {#lost-two-factor-sign-in}

<!-- #region lost-2fa -->

Wenn jemand sowohl das Telefon als auch die Wiederherstellungscodes verloren hat: `kept reset-2fa <username>` auf
dem Server ausführen (mit `--data-dir` oder im Container).

<!-- #endregion lost-2fa -->

## 8. Fehlerbehebung {#_8-troubleshooting}

<!-- #region troubleshooting -->

**„Die Festplatte mit den Daten ist schreibgeschützt“.** Bei NTFS hat Windows die Festplatte möglicherweise noch als aktiv
markiert: Schalte den Schnellstart aus, fahre Windows vollständig herunter oder führe `chkdsk` aus. Bei ext4 und anderen
Dateisystemen macht Linux das nach Festplattenfehlern: Prüfe die Festplatte mit `fsck`.

**„Die Datenbank ist beschädigt“.** Das passiert meist nach einem Stromausfall. Deine Dateien sind normale Dateien und
bleiben unversehrt. Die Meldung nennt die neueste tägliche Kopie in `.kept/backups`: Kopiere sie über
`.kept/db.sqlite` und lösche die `-wal`- und `-shm`-Dateien daneben. Es werden sieben tägliche Kopien aufbewahrt.
Dann ist alles wie an diesem Tag. Seither abgemeldete Geräte sind wieder angemeldet, gelöschte Links und App-Passwörter
gelten wieder. Hast du dein Passwort seither geändert, gilt wieder das alte. Prüfe das alles.

**Die Festplatte ist komplett voll.** Du kannst dich trotzdem noch anmelden: KeptBox hält dafür 80 MB zurück und gibt sie
frei, sobald die Festplatte vollläuft. Lösche Dateien und leere den Papierkorb, dann wird die Reserve wieder angelegt.

- **„Passkeys erfordern, dass der Server über seinen Domainnamen mit HTTPS geöffnet wird“**: Du nutzt eine
  IP-Adresse oder einfaches HTTP. Verwende einen der Wege unter [Von außen erreichbar machen](#3-reaching-it-from-outside).
- **Direkt nach dem Anmelden wieder abgemeldet, hinter einem Proxy**: Der Proxy meldet HTTPS, der
  Browser nutzt aber HTTP (oder umgekehrt). Prüfe `KEPT_PUBLIC_URL` und ob der Proxy
  `X-Forwarded-Proto` sendet.
- **Die Android-App zeigt Offline, nachdem der Server neu installiert wurde**: es ist jetzt ein anderer Server, und die App
  sendet nichts an eine Heimadresse, die sie nicht kennt. Melde dich in den *Einstellungen* ab und wieder an.
- **Uploads brechen hinter nginx bei 1 MB ab**: `client_max_body_size 0` fehlt.
- **Live-Updates kommen hinter nginx nicht an**: `proxy_buffering off` fehlt.
- **„cannot watch every folder“ im Protokoll**: Sehr große Ordnerstrukturen erreichen das Linux-Limit für
  überwachte Ordner. Erhöhe es (`sudo sysctl fs.inotify.max_user_watches=1048576`); bis dahin schaut
  KeptBox dort alle 15 Minuten nach Änderungen.
- **„withholding removals“ im Protokoll**: Viele Dateien sind auf einmal verschwunden, und KeptBox hat
  sich geweigert, sie zu vergessen – falls die Festplatte gerade nicht eingehängt war. Hast du sie wirklich
  gelöscht, bestätigt der nächste Scan das, sobald der Speicher wieder da ist. Siehe
  [ADR 0004](adr/0004-changes-outside-keptbox.md).
- **„KeptBox hat dafür auf der Festplatte des Servers keine Berechtigung“**: Die Datei oder der Ordner gehört einem anderen
  Benutzer auf dem Server. Das passiert, wenn ein anderes Programm Dateien dort ablegt – oft ein Container, der als root
  läuft (etwa ein Musik-Downloader). Übergib sie an den Benutzer, unter dem KeptBox läuft (bei Docker ist das UID 1000, sofern
  `KEPT_UID` nichts anderes vorgibt): `sudo chown -R 1000:1000 /path/to/the/folder`. Damit das nicht wieder passiert, lass
  diesen Container unter demselben Benutzer laufen (`user: "1000:1000"` in seiner Compose-Datei oder über `PUID` und `PGID`).
- **Eine Festplatte, die nie in den Ruhezustand geht**: Wenn niemand KeptBox nutzt, lässt es die Festplatten in Ruhe –
  bis auf eine tägliche Prüfung aller Dateien. Hast du für `KEPT_SCAN_INTERVAL` eine kurze Zeit eingestellt, entferne die Einstellung.
  Ein Festplattenverbund (Unraid-Freigaben, mergerfs) meldet keine Änderungen. Deshalb prüft KeptBox ihn alle 15 Minuten,
  aber nur, solange jemand KeptBox nutzt. Laufen alle Änderungen über den Verbund oder über KeptBox, reicht `KEPT_SCAN_INTERVAL=24h`.
  Wann die Festplatte in den Ruhezustand geht, stellst du im System ein, etwa mit `hdparm -S`. Eine Sicherung oder ein anderes Programm kann sie wachhalten.
- **Die Festplatte wacht jedes Mal auf, wenn du KeptBox öffnest** – die Datenbank liegt auf dieser Festplatte. Hat der Rechner eine SSD, verschiebe die Datenbank dorthin
  (`KEPT_FAST_DIR`, siehe [Welche Festplatte](#which-disk)).
- **„Dem Server geht der Speicherplatz aus“**: Uploads werden abgelehnt, wenn weniger als
  512 MB frei blieben, damit die Datenbank jederzeit schreiben kann.
- Das Protokoll siehst du mit `docker compose logs -f` oder `journalctl -u keptbox -f`.

<!-- #endregion troubleshooting -->
