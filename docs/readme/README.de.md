<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="KeptBox-Logo">

# KeptBox

### Deine Dateien, zu Hause.

Ein schnelles, privates, selbst gehostetes Zuhause für deine Dateien und Fotos:<br>
eine Web-App und eine Android-App, ein kleiner Server, der dir gehört.

[![Neueste Version](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![Lizenz: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![Server: Go](https://img.shields.io/badge/server-Go-00add8)
![Apps: Web · Android](https://img.shields.io/badge/apps-web%20·%20Android-555)
[![Unterstützen](https://img.shields.io/badge/sponsor-♥-db61a2)](#keptbox-unterstützen)

[English](../../README.md) · [Türkçe](README.tr.md) · [Español](README.es.md) ·
**Deutsch** · [Français](README.fr.md) ·
[Português](README.pt.md) · [中文](README.zh.md) ·
[日本語](README.ja.md) · [Русский](README.ru.md) ·
[العربية](README.ar.md)

*Dies ist eine Übersetzung; maßgeblich ist die englische README.*

**[Dokumentation](https://keptbox.github.io/keptbox/de/)** ·
[Erste Schritte](#in-einer-minute-startklar) ·
[Funktionen](#was-du-bekommst) ·
[Apps](#apps) ·
[Sicherheit](#sicherheit-zum-nachprüfen) ·
[Roadmap](#wie-es-weitergeht) ·
[Unterstützen](#keptbox-unterstützen)

</div>

<p align="center">
  <img src="../../docs/assets/files.jpg" width="100%" alt="Dateien und Ordner in der Web-App">
</p>

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/document.jpg" alt="Ein im Browser geöffnetes Word-Dokument"></td>
    <td width="33%"><img src="../../docs/assets/search.jpg" alt="Suche nach Dateinamen und in Dokumenten"></td>
    <td width="33%"><img src="../../docs/assets/share.jpg" alt="Ein Freigabelink mit Passwort und Ablaufdatum"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/vault.jpg" alt="Der Tresor, den nicht einmal der Server lesen kann"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="Rewind: deine Dateien, wie sie waren"></td>
    <td><img src="../../docs/assets/photos.jpg" alt="Die Foto-Seite der KeptBox-Web-App: eine Zeitleiste mit Familienfotos nach Datum"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/map.jpg" alt="Fotos auf einer Karte"></td>
    <td><img src="../../docs/assets/music.jpg" alt="Musikwiedergabe im Browser"></td>
    <td><img src="../../docs/assets/administration.jpg" alt="Personen, Festplatten und Sicherungen"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="Startseite der Android-App: freier Speicherplatz, neueste Fotos und Dateien">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="Meine Dateien auf dem Smartphone">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="Die Seite „Sicherung“ in der App">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="Fotos in der Android-App">
</p>

<p align="center"><sub>Die Mediathek einer fiktiven Familie. Die Fotos stammen von Unsplash (siehe <a href="#danke">Danke</a>).</sub></p>

---

KeptBox bewahrt deine Dateien und Fotos bei dir zu Hause auf: deine
Dateien auf deiner eigenen Festplatte, deine Fotos direkt vom Smartphone gesichert, Teilen mit der
Familie – und niemand sonst dazwischen. Keine Werbung, keine Telemetrie, kein Konto bei uns.

Es ist für den kleinen Rechner unter dem Fernseher gebaut: **ein Programm, kein Datenbankserver,
kein Redis, kein Cron**. Ein Raspberry Pi 4 oder ein 1 GB VPS reicht aus.

## Warum KeptBox

| | |
|---|---|
| 🗂️ **Deine Dateien bleiben normale Dateien** | Jede Datei ist eine ganz normale Datei auf deiner Festplatte. Wenn du KeptBox nicht mehr nutzt, bleiben deine Ordner einfach da. Kopierst du Dateien per Dateimanager, rsync oder SMB hinein, erscheinen sie innerhalb weniger Sekunden. |
| ⚡ **Ein kleines Programm** | Eine einzelne Go-Binärdatei, in der die Web-App bereits enthalten ist. Nichts weiter zu installieren, zu aktualisieren oder am Laufen zu halten. |
| 🛡️ **Upgrades, die deine Daten nicht gefährden** | Jede neue Version erstellt vor Änderungen eine Kopie der Datenbank, aktualisiert von jeder früheren Version und weigert sich, eine Datenbank einer neueren Version anzufassen. Getestet gegen Datenordner aus echten älteren Builds. |
| 🗑️ **Nichts wird heimlich gelöscht** | Alles landet im Papierkorb, ältere Versionen bleiben erhalten und jeder Ordner lässt sich auf den Stand eines beliebigen Datums zurücksetzen. Eine nicht eingehängte Festplatte wird niemals so interpretiert, als sei alles gelöscht worden. |
| 🔄 **Synchronisation, die funktioniert** | Stabile Datei-IDs, Revisionen und ein Änderungsjournal auf dem Server. Umbenennungen werden nachverfolgt, bei Konflikten bleiben beide Versionen erhalten und unterbrochene Uploads werden fortgesetzt. |
| 🔒 **Von Grund auf privat** | Passkeys, Zwei-Faktor-Anmeldung, ein verschlüsselter Tresor, den der Server nicht lesen kann, sowie Freigabelinks mit Passwort und Ablaufdatum. |

## Was du bekommst

**Dateien**: Ordner, fortsetzbare Uploads beliebiger Größe, Papierkorb, Versionen, Rückkehr zu
einem früheren Datum, Favoriten, Suche nach Namen und in Dokumenten sowie Vorschauen für Bilder,
Videos, Audio, PDF, Text, Archive sowie Word-, Excel- und PowerPoint-Dateien – direkt im Browser.

**Fotos**: eine Zeitleiste nach Datum, eine Karte, gemeinsam mit anderen genutzte Alben sowie die
Erkennung und Gruppierung von Personen auf deinen Fotos – auf deinem eigenen Server.

**Smartphone-Backup**: Kamera und beliebige Ordner deiner Wahl (inklusive WhatsApp) im Hintergrund,
wobei die Alben vom Smartphone als Alben erhalten bleiben.

**Teilen**: Links mit Passwort und Ablaufdatum, für andere Konten freigegebene Ordner, Alben.

**Für die Familien-Administration**: Konten mit Speicherlimits, mehrere Festplatten (gemeinsam
genutzt oder eine pro Person), verschlüsseltes Backup auf eine zweite Festplatte, SQLite oder
PostgreSQL (das KeptBox selbst einrichten und betreiben kann), WebDAV für jeden Dateimanager und
rclone sowie Import aus Google Takeout, Dropbox, Immich und anderen WebDAV-Servern.

**Sprachen**: Englisch und Türkisch sowie Arabisch, Chinesisch, Deutsch, Französisch, Japanisch,
Portugiesisch, Russisch und Spanisch (maschinell übersetzt). [Hilf mit, eine Übersetzung zu verbessern](https://keptbox.github.io/keptbox/de/about/translating), oder füge deine hinzu.

## In einer Minute startklar

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

Öffne `http://<your server>:8080` und lege das Administratorkonto an. Deine Dateien landen in
`./data/files/<username>/`.

Für den Zugriff von unterwegs mit HTTPS: Tailscale (am einfachsten), Cloudflare Tunnel, Caddy oder
nginx – jeweils mit getesteter Konfiguration. **[Die Dokumentation](https://keptbox.github.io/keptbox/de/)** behandelt diese Optionen, jede
Funktion, Backups, Updates und Fehlerbehebung. [Die Installationsanleitung](../../docs/install.md) gibt es außerdem hier als einzelne Seite.

## Apps

| | |
|---|---|
| **Web** | Alles, in jedem Browser. Wird direkt mit dem Server ausgeliefert. |
| **Android** | Dateien, Fotos, Backup, Offline-Dateien, der Tresor, Teilen. Die APK findest du auf der [Releases](https://github.com/keptbox/keptbox/releases/latest)-Seite, und Obtainium hält sie aktuell. Google Play und F-Droid folgen. |
| **Desktop** *(bald verfügbar)* | Ordner werden auf deinem Computer und deinem Server in beide Richtungen synchron gehalten. Eine Linux-Vorschau befindet sich bereits im Test, bei der Dolphin direkt an jeder Datei anzeigt, ob sie gesichert ist; Windows und macOS folgen. Siehe [Wie es weitergeht](#wie-es-weitergeht). |
| **iOS** | In Arbeit. |
| **Alles andere** | WebDAV: Windows Explorer, macOS Finder, Dolphin, Nautilus, rclone. |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="Auf GitHub herunterladen" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Über Obtainium beziehen" height="40"></a>
</p>

Die App und der Server informieren dich, sobald eine neue Version erscheint, und akzeptieren
ausschließlich Releases, die mit dem KeptBox-Schlüssel signiert sind. Das Aktualisieren ist ein Befehl oder ein Klick in der Administration, wo KeptBox sein eigenes Programm ersetzen darf.

## Sicherheit zum Nachprüfen

Auf einem Dateiserver liegt das, was Menschen am wichtigsten ist. Deshalb ist alles, was hinter den
obigen Aussagen steckt, in diesem Repository offen einsehbar und selbst ausführbar:

- **Über 2.000 automatisierte Tests vor jedem Commit.** 889 Go-Tests für den Server (die gesamte
  Suite ein zweites Mal gegen PostgreSQL), 269 Browser-Tests, die sich durch die echte Web-App
  klicken, und 903 Tests für die Android-App. Eine Änderung wird erst übernommen, wenn jeder einzelne
  davon bestanden ist.
- **Tests, die selbst getestet werden.** Der Code zum Schutz von Dateien, Konten und Freigaben wird
  gezielt kaputtgemacht – eine Regel nach der anderen –, um nachzuweisen, dass ein Test auch
  tatsächlich fehlschlägt: bisher über hundert solcher Mutation-Checks, jeder einzelne dokumentiert
  mit dem, was er gebrochen hat.
- **Nicht nur getestet, sondern angegriffen.** Anmeldung, Freigabelinks, Uploads über Links, der
  Tresor und alles, was Dateien von Fremden liest, haben Tests, die gezielt versuchen, sie
  auszuhebeln – dazu schriftliche Reviews: [Freigaben](../../docs/reviews/2026-11-sharing-review.md),
  [der Tresor](../../docs/reviews/2026-11-vault-review.md),
  [der gesamte Quellcode, vor der ersten Veröffentlichung](../../docs/reviews/2026-12-before-release.md).
- **Jede Entscheidung dokumentiert.** 62 [Architecture Decision Records](../../docs/adr/) erklären,
  was gewählt wurde und welchen Preis diese Entscheidung hat.
- **Auch Fehler werden festgehalten.** [Erkenntnisse zur Sicherheit](../../docs/security-lessons.md)
  und ein [Bedrohungsmodell](../../docs/threat-model.md).
- **Schwachstelle melden:** siehe [SECURITY.md](../../SECURITY.md).

Version 0.9 ist die erste öffentliche Version, nach täglicher Nutzung auf einem echten Heimserver. Ein externes Audit wurde noch nicht durchgeführt und steht auf der Liste unten. Halte eine Sicherung bereit, wie bei jedem Speicher: KeptBox erstellt jede Nacht eine, wenn du ihm einen Ort dafür gibst.

**Etwas stimmt nicht oder fehlt?** [Melde ein Problem](https://github.com/keptbox/keptbox/issues/new?template=problem.yml) oder
[schlage eine Idee vor](https://github.com/keptbox/keptbox/issues/new?template=idea.yml). Jeder Bericht wird gelesen.

## Wie es weitergeht

- **Desktop-App**: der Linux-Client aus der Testphase heraus, mit Dateien auf Abruf (alles vom
  Server ist auf deinem Computer sichtbar und wird erst beim Öffnen heruntergeladen); danach Windows
  und macOS
- **iOS-App**
- **KeptNotes**: Notizen als einfache Markdown-Dateien in deinen eigenen Ordnern, damit Suche, Teilen,
  Backup und Tresor auch für sie gelten
- **Google Play**-Veröffentlichung der Android-App
- **Ein externes Sicherheitsaudit**
- Bearbeitung von Office-Dokumenten im Browser als optionale Integration

In der Reihenfolge, und wie du mitreden kannst: [die Roadmap](https://keptbox.github.io/keptbox/de/about/roadmap).

## Wie es entwickelt wird

KeptBox ist Teamarbeit zwischen einem Softwareentwickler und Claude, einer KI. Der Entwickler entscheidet, was
KeptBox ist und wie es sich anfühlen soll, nutzt es jeden Tag auf einem echten Heimserver und echten Smartphones, probiert jeden
Build aus und meldet zurück, was nicht gut genug ist. Claude schreibt den Großteil des Codes. Hunderte Runden davon, nicht ein
einziger Prompt, haben es hierher gebracht. Sicher wird das durch die Prüfungen, die jede Änderung durchläuft – egal, wer sie geschrieben
hat: die komplette Test-Suite oben, die Mutation-Checks und eine schriftliche Begründung für jede
Entscheidung ([ADRs](../../docs/adr/)). Du musst nichts davon einfach glauben: Die Tests, Reviews und Entscheidungsdokumente sind alle
hier zum Lesen und Ausführen.

```
api/       OpenAPI contract, the source of truth for all clients
server/    Go server (single binary, embeds the web app) and the desktop client
web/       SvelteKit web app
mobile/    Flutter app
desktop/   desktop notes and the Dolphin plugins
site/      the documentation site
deploy/    Dockerfile, compose file, Caddy, nginx and systemd configurations
docs/      decision records, guides
tools/     the checks and release scripts
```

Für den Build aus dem Quellcode werden Go 1.27+, Node.js 24+ und pnpm benötigt: `make build`
erzeugt `./bin/kept`, `tools/check.sh` führt alle Prüfungen aus. Siehe
[CONTRIBUTING.md](../../CONTRIBUTING.md).

## KeptBox unterstützen

KeptBox ist frei und Open Source und bleibt es auch: Funktionen, die Menschen brauchen, werden
niemals kostenpflichtig, und keine freie Funktion wandert hinter eine Bezahlschranke. Keine Werbung,
keine Telemetrie, keine Investoren – finanziert wird das Projekt von denen, die es nutzen. Wenn dir
KeptBox hilft, kannst du dazu beitragen, dass es weitergeht:

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Einen Kaffee spendieren" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Crypto" height="36"></a>
</p>

Krypto und wofür das Geld verwendet wird: [docs/funding.md](../../docs/funding.md). Vertraue
ausschließlich Adressen, die in dieser Datei in diesem Repository stehen.

## Lizenz

- Code: [GNU AGPL v3](../../LICENSE). Du darfst ihn frei nutzen, verändern und hosten. Wenn du ihn
  weitergibst oder als Netzwerkdienst anbietest, musst du deine Änderungen unter derselben Lizenz
  veröffentlichen.
- Der Name und das Logo von KeptBox sind Marken und nicht von der Code-Lizenz abgedeckt:
  [TRADEMARK.md](../../TRADEMARK.md).
- Beiträge werden unter dem [Contributor License Agreement](../../CLA.md) angenommen.

## Danke

Die Fotos in den Screenshots und im Promo-Video stammen von Fotografinnen und Fotografen auf
[Unsplash](https://unsplash.com) und werden über [Lorem Picsum](https://picsum.photos)
bereitgestellt. Wer welches Foto aufgenommen hat, listet
[promo/dataset/photos.py](../../promo/dataset/photos.py) in der erzeugten Datei `credits.txt` auf.
Wie das Video entsteht: [promo/README.md](../../promo/README.md).
Vielen Dank an sie und an die Open-Source-Projekte, auf denen KeptBox aufbaut: Go, SQLite,
PostgreSQL, Svelte, Flutter sowie die Bibliotheken in `go.mod`, `package.json` und `pubspec.yaml`.
