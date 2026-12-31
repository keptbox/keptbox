<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="KeptBox-Logo">

# KeptBox

### Deine Dateien, bei dir zu Hause.

Deine eigene private Cloud für Dateien, Fotos, Musik und Handy-Backups.<br>
Ein kleiner Server auf deinem eigenen Computer mit Apps fürs Web, für Android, Windows, macOS und Linux.<br>
Kostenlos und Open Source.

[![Neueste Version](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![Lizenz: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![Server: Go](https://img.shields.io/badge/server-Go-00add8)
![Apps: Web · Android · Windows · macOS · Linux](https://img.shields.io/badge/apps-web%20·%20Android%20·%20Windows%20·%20macOS%20·%20Linux-555)
[![Unterstützen](https://img.shields.io/badge/sponsor-♥-db61a2)](#keptbox-unterstützen)

[English](../../README.md) · [Türkçe](README.tr.md) · [Español](README.es.md) ·
**Deutsch** · [Français](README.fr.md) ·
[Português](README.pt.md) · [中文](README.zh.md) ·
[日本語](README.ja.md) · [Русский](README.ru.md) ·
[العربية](README.ar.md)

*Dies ist eine Übersetzung; die englische README dient als Referenz.*

**[Dokumentation](https://keptbox.github.io/keptbox/de/)** ·
[Erste Schritte](#in-einer-minute-startklar) ·
[Funktionen](#was-du-bekommst) ·
[Apps](#apps) ·
[Sicherheit](#sicherheit-die-du-prüfen-kannst) ·
[Roadmap](#wie-es-weitergeht) ·
[Unterstützen](#keptbox-unterstützen)

</div>

<p align="center">
  <img src="../../docs/assets/hero.jpg" width="100%" alt="Dateien und Ordner in der Web-App">
</p>

<table align="center">
  <tr>
    <td align="center"><b>~60 MB</b><br>Arbeitsspeicher im Leerlauf</td>
    <td align="center"><b>1 Programm</b><br>keine Datenbank einzurichten</td>
    <td align="center"><b>10 Sprachen</b><br>und deine ist willkommen</td>
    <td align="center"><b>3.800+ Tests</b><br>vor jeder Änderung</td>
    <td align="center"><b>0</b><br>Werbung, Tracker, Bezahltarife</td>
  </tr>
</table>

## Warum KeptBox

- 📱 **Dein Handy sichert sich selbst.** Kamera, WhatsApp und beliebige Ordner deiner Wahl – automatisch im Hintergrund auf deine eigene Festplatte.
- 🖼️ **Jedes Foto ist leicht zu finden.** Eine Zeitleiste, die abgebildeten Personen, eine Karte, Alben, Erinnerungen und die Suche nach Wörtern im Bild helfen dir dabei.
- 💻 **Auch auf deinem Computer.** Ein Programm für Windows, macOS und Linux hält Ordner auf Computer und Server auf demselben Stand oder sichert sie nur.
- 🗂️ **Deine Dateien bleiben ganz normale Dateien.** Gewöhnliche Ordner auf deiner Festplatte, offen für jedes Programm. Auch wenn du KeptBox nicht mehr nutzt, bleibt alles erhalten.
- 🪶 **Leicht genug für einen alten Computer.** Etwa 60 MB Arbeitsspeicher im Leerlauf. Ein Raspberry Pi 4 oder ein Server mit 1 GB reicht völlig aus.
- ⏪ **Versehentlich gelöscht? Geh zurück.** Papierkorb, ältere Versionen und Rewind, das einen ganzen Ordner in den Zustand eines früheren Datums zurückversetzt.
- 🔒 **Wirklich privat.** Passkeys, Zwei-Faktor-Anmeldung und ein verschlüsselter Tresor, den nicht einmal dein eigener Server lesen kann.
- 👨‍👩‍👧 **Für die ganze Familie gemacht.** Ein eigenes Konto und Speicherlimit pro Person, geteilte Ordner und Alben sowie Freigabelinks mit Passwort und Ablaufdatum.
- 🚚 **Der Umzug ist einfach.** Übernimm alles aus Nextcloud, ownCloud, Immich, Dropbox, Google Takeout oder von einem NAS.

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/photos.jpg" alt="Die Fotos-Seite der KeptBox-Web-App: eine Zeitleiste der Familienfotos nach Datum"></td>
    <td width="33%"><img src="../../docs/assets/map.jpg" alt="Fotos auf einer Karte"></td>
    <td width="33%"><img src="../../docs/assets/my-files-dark.jpg" alt="Meine Dateien"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/share.jpg" alt="Ein Freigabelink mit Passwort und Ablaufdatum"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="Rewind: deine Dateien, wie sie früher waren"></td>
    <td><img src="../../docs/assets/vault.jpg" alt="Der Tresor, den der Server nicht lesen kann"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="Startseite der Android-App: freier Speicherplatz, neueste Fotos und Dateien">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="Meine Dateien auf dem Handy">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="Die Backup-Seite der App">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="Fotos in der Android-App">
</p>

<p align="center"><sub>Die Mediathek einer fiktiven Familie. Die Fotos stammen von Unsplash (siehe <a href="#danksagung">Danksagung</a>).</sub></p>

## In einer Minute startklar

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

Öffne `http://<your server>:8080` und erstelle dein Konto. Das war's schon: Deine Dateien liegen unter `./data/files/<username>/`.

Kein Docker, oder du möchtest auch von unterwegs zugreifen? **[Die Dokumentation](https://keptbox.github.io/keptbox/de/)** zeigt jeden Weg Schritt für Schritt.

## Was du bekommst

| | |
|---|---|
| **Fotos und Videos** | Eine Zeitleiste nach Tag, Monat und Jahr, die abgebildeten Personen, eine Karte, Alben, Erinnerungen an diesen Tag in früheren Jahren, Bewegungsfotos, eine Diashow sowie Drehen und Zuschneiden. Die Suche findet Wörter im Bild. Wenn du die Erkennung einschaltest, erkennt dein eigener Server Gesichter und Wörter. Das braucht mehr Arbeitsspeicher. |
| **Aufräumen** | Fast gleiche und unscharfe Fotos, Screenshots, identische Dateien sowie die größten und ältesten Dateien. Du entscheidest, was wegkommt. |
| **Handy-Backup** | Neue Fotos, Videos und beliebige Ordner werden im Hintergrund gesichert. Nichts wird doppelt gesendet, unterbrochene Uploads laufen weiter. Nur WLAN, ein Limit für mobile Daten und Ordner nach Album oder Datum. Nach dem Abgleich mit der Kopie auf dem Server kannst du auf dem Handy Speicher freigeben. |
| **Dateien** | Uploads beliebiger Größe, die nach einer Unterbrechung weiterlaufen, Suche nach Dateinamen und in Dokumenten, Favoriten. PDF, Word, Excel, PowerPoint, Videos, Musik, Markdown, Archive und 3D-Modelle öffnen sich direkt im Browser. |
| **Computer** | Unter Windows, macOS und Linux kannst du Ordner abgleichen oder nur sichern. Symbole an den Dateien zeigen den Status an. Unter Linux gibt es auch Dateien auf Abruf. Für alles andere gibt es WebDAV. |
| **Musik** | Deine Lieder nach Album, Künstler und Ordner, mit Coverbildern, Warteschlange und Einschlaftimer. Auf dem Handy kannst du Lieder auch offline speichern. |
| **Teilen** | Links mit Passwort, Ablaufdatum und Downloadlimit, Upload-Links für andere sowie Ordner und Alben, die du mit anderen auf deinem Server teilst. |
| **Privates** | Ein verschlüsselter Tresor, ein gesperrter Ordner, Passkeys, Anmeldung in zwei Schritten und ein eigenes App-Passwort für jedes Programm. |
| **Rückgängig** | Papierkorb, alte Versionen und „Zurückspulen“ für einen ganzen Ordner. |
| **Betrieb** | Ein Konto mit Speicherlimit pro Person, mehrere Festplatten (auch mit vorhandenen Dateien), jede Nacht ein Backup auf einer anderen Festplatte oder verschlüsselt in der Cloud, signierte Updates. Integriertes SQLite oder auf Wunsch PostgreSQL. |

Die ganze Liste mit einer Seite zu jeder Funktion findest du unter **[Alles, was KeptBox kann](https://keptbox.github.io/keptbox/start/features)**.

## Apps

Die neueste Version ist **0.10.10** ([Was ist neu?](../releases/0.10.10.md)).

| | |
|---|---|
| **Web** | Alles in jedem Browser. Wird direkt mit dem Server ausgeliefert. |
| **Android** | Die APK findest du auf der [Releases](https://github.com/keptbox/keptbox/releases/latest)-Seite, und Obtainium hält sie aktuell. F-Droid und Google Play folgen. |
| **Linux** | Hält die Ordner auf deinem Computer gleich oder sichert sie nur, mit Dateien auf Abruf: AppImage, .deb, .rpm und Arch auf der [Releases](https://github.com/keptbox/keptbox/releases/latest)-Seite. [So installierst du es](https://keptbox.github.io/keptbox/use/computer) |
| **Windows** | Das Synchronisierungs- und Sicherungsprogramm für Windows 10 und neuer, mit Status-Symbolen auf deinen Dateien: [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe). |
| **macOS** | Das Synchronisierungs- und Sicherungsprogramm für macOS 13 und neuer, Apple und Intel: [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg). |
| **iPhone, iPad** | Die Web-App im Browser. Eine eigene App ist in Arbeit. |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="Auf GitHub herunterladen" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Über Obtainium beziehen" height="40"></a>
</p>

## Sicherheit, die du prüfen kannst

- **Über 3.800 automatisierte Tests** für Server, Web-App und Android-App laufen, bevor irgendeine Änderung übernommen wird.
- **Auch die Tests werden getestet.** Der Code, der Dateien, Konten und Freigaben schützt, wird absichtlich fehlerhaft gemacht, um sicherzustellen, dass ein Test das erkennt.
- **Wir greifen es selbst an.** Für Anmeldung, Freigabelinks, Uploads und den Tresor gibt es Tests, die versuchen einzubrechen, und die
  [schriftlichen Prüfberichte](../../docs/reviews/) dokumentieren, was gefunden und behoben wurde.
- **Updates sind signiert,** sichern zuerst die Datenbank und fassen niemals eine Datenbank aus einer neueren Version an.
- **Nichts wird versteckt.** Das [Bedrohungsmodell](../../docs/threat-model.md), die [Lehren aus Sicherheitsvorfällen anderer](../../docs/security-lessons.md)
  und die [Begründung für jede Entscheidung](../../docs/adr/) liegen in diesem Repository.

Bewahre wie bei jedem Speicher eine zweite Kopie auf. Wenn du einen Speicherort angibst, erstellt KeptBox jede Nacht ein Backup. Eine Schwachstelle gefunden? Siehe [SECURITY.md](../../SECURITY.md).

## Hilf KeptBox, deine Sprache zu sprechen

KeptBox spricht Englisch, Türkisch, Arabisch, Chinesisch, Französisch, Deutsch, Japanisch, Portugiesisch, Russisch und Spanisch. Acht davon wurden
maschinell übersetzt, sodass Muttersprachler sofort erkennen, was natürlicher klingen könnte. **Du musst nicht programmieren können:**
[Hier erfährst du, wie du einen Satz verbesserst oder deine Sprache hinzufügst](https://keptbox.github.io/keptbox/de/about/translating).

Funktioniert etwas nicht oder fehlt dir etwas? [Melde ein Problem](https://github.com/keptbox/keptbox/issues/new?template=problem.yml) oder
[schlage eine Idee vor](https://github.com/keptbox/keptbox/issues/new?template=idea.yml). Jede Rückmeldung wird gelesen.

## Wie es weitergeht

Dateien auf Abruf unter Windows · eine iOS-App · F-Droid und Google Play · ein externes Sicherheitsaudit ·
Notizen als normale Dateien. Die Reihenfolge und wie du mitbestimmen kannst: [die Roadmap](https://keptbox.github.io/keptbox/de/about/roadmap).

## Wer dahintersteckt

Ein erfahrener Softwareentwickler entscheidet, was KeptBox ist und wie es sich anfühlen soll, und betreibt es jeden Tag auf einem echten Heimserver und echten Handys. Jede Änderung durchläuft dieselben Tests und Reviews, und alle davon sind hier zum Nachlesen und Ausführen verfügbar.

Möchtest du es selbst kompilieren? Mit Go 1.27+, Node.js 24+ und pnpm erzeugt `make build` `./bin/kept`. Wenn du etwas ändern möchtest: [CONTRIBUTING.md](../../CONTRIBUTING.md).

## KeptBox unterstützen

KeptBox ist kostenlos und bleibt es auch: keine Bezahltarife, keine Werbung, keine Investoren. Wenn es dir nützlich ist, kannst du helfen, das Projekt weiterzuführen:

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Spendier mir einen Kaffee" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Krypto" height="36"></a>
</p>

Vertraue nur Zahlungswegen, die in [docs/funding.md](../../docs/funding.md) in diesem Repository aufgeführt sind.

## Lizenz

- Code: [GNU AGPL v3](../../LICENSE). Du darfst ihn frei nutzen, verändern und hosten. Wenn du ihn weitergibst oder
  als Netzwerkdienst anbietest, musst du deine Änderungen unter derselben Lizenz veröffentlichen.
- Der Name und das Logo von KeptBox sind Marken und nicht durch die Code-Lizenz abgedeckt:
  [TRADEMARK.md](../../TRADEMARK.md).
- Beiträge werden im Rahmen des [Contributor License Agreement](../../CLA.md) angenommen.

## Danksagung

Die Fotos in den Screenshots und im Promo-Video stammen von Fotografinnen und Fotografen auf
[Unsplash](https://unsplash.com), bereitgestellt über [Lorem Picsum](https://picsum.photos). Wer welches Foto aufgenommen hat,
listet [promo/dataset/photos.py](../../promo/dataset/photos.py) in der erzeugten Datei `credits.txt` auf.
Wie das Video entsteht: [promo/README.md](../../promo/README.md).
Vielen Dank dafür – und vielen Dank an die Open-Source-Projekte, auf denen KeptBox aufbaut: Go, SQLite, PostgreSQL,
Svelte, Flutter sowie die in `go.mod`, `package.json` und `pubspec.yaml` aufgeführten Bibliotheken.
