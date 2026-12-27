# Was KeptBox ist

KeptBox bewahrt deine Dateien und Fotos auf deinem eigenen Rechner auf: einem alten PC, einem kleinen Server oder einem
Raspberry Pi. Du öffnest sie im Browser, in der Android-App oder in einem Ordner auf deinem Computer – zu Hause oder von überall, wo du es erlaubst.

<Shot name="files" alt="Ein Ordner mit Dokumenten in der Web-App" />

## Was du bekommst {#what-you-get}

- **Dateien**: Ordner, Uploads beliebiger Größe, die nach einer Unterbrechung weiterlaufen, Suche nach Namen und im Text
  von Dokumenten sowie Vorschauen für Bilder, Videos, Musik, PDF- und Office-Dateien im Browser. [Mehr](/use/files)
- **Fotos**: alle nach Datum, auf einer Karte, in Alben und nach den abgebildeten Personen. Mit der Suche findest du Wörter auf Fotos, mit *Aufräumen* findest du Fotos,
  die du doppelt hast. [Mehr](/use/photos)
- **Telefon-Sicherung**: die Kamera und jeden Ordner deiner Wahl, im Hintergrund. [Mehr](/use/phone-backup)
- **Dein Computer**: Ein Programm für Windows, macOS und Linux hält deine Ordner auf Computer und Server auf demselben Stand oder sichert sie nur. [Mehr](/use/computer)
- **Musik**: deine Lieder nach Album und Künstler, im Web und auf dem Telefon. [Mehr](/use/music)
- **Teilen**: Links mit Passwort und Ablaufdatum sowie Ordner und Alben, die du mit anderen Konten teilst. [Mehr](/use/sharing)
- **Ein Weg zurück**: ein Papierkorb, alte Versionen und Rewind, das deine Dateien so zeigt, wie sie an einem früheren
  Tag waren. [Mehr](/use/undo)

Noch mehr findest du unter [Alles, was KeptBox kann](/start/features).

## Wie es funktioniert {#how-it-works}

Der Server ist ein einziges Programm, `kept`. Die Web-App und die Datenbank stecken direkt darin, es muss also nichts
weiter laufen. Deine Dateien sind ganz normale Dateien unter `files/<username>/` im Datenordner. Dateien, die du auf
anderem Weg dorthin kopierst, erscheinen innerhalb weniger Sekunden.

## Was du brauchst {#what-you-need}

- Einen Rechner, der durchläuft, mit Linux auf einem 64-Bit-PC- oder ARM-Prozessor. Ein Raspberry Pi 4 oder 1 GB
  Arbeitsspeicher reichen aus.
- Eine Festplatte mit Platz für deine Dateien und eine zweite für eine Kopie davon.
- Etwa zehn Minuten Zeit.

## Kann ich ihm meine Dateien anvertrauen? {#can-i-trust-it-with-my-files}

Es läuft jeden Tag auf einem echten Heimserver und auf echten Telefonen, und vor jeder Änderung laufen mehr als 3.800
automatisierte Tests durch. Deine Dateien bleiben einfache Dateien auf deiner Festplatte, du bist also nie an etwas
gebunden. Halte eine [Sicherung](/run/backups) bereit, wie bei jeder Festplatte: KeptBox legt jede Nacht eine an, wenn
du ihr einen Ort dafür zuweist. Wie es deine Dateien schützt und wie du das selbst prüfen kannst:
[Datenschutz und Sicherheit](/about/security). Stimmt etwas nicht? [Sag es uns](/about/help).

Als Nächstes: [mit Docker installieren](/start/docker) oder [ohne Docker](/start/linux).
