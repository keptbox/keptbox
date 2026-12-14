# Telefon-Sicherung

Die Android-App sendet deine Fotos, Videos und beliebige ausgewählte Ordner an deinen Server – auch wenn sie geschlossen ist.

<Shot phone name="phone-backup" alt="Die Sicherungsseite der App" />

## Einschalten {#turn-it-on}

1. Öffne in der App *Einstellungen → Sicherung*, tippe auf **Fotos und Videos** und schalte **Neue Fotos sichern** ein.
2. Wähle unter **Fotoalben**, welche Alben des Telefons gesichert werden sollen. Sie können auch in KeptBox zu Alben werden.
3. Erlaube der App, **im Hintergrund zu laufen**, wenn sie danach fragt. Viele Telefone stoppen Apps, um Akku zu sparen – dann
   laufen Sicherungen nur, solange die App geöffnet ist.

Fotos werden kurz nach der Aufnahme übertragen und warten auf WLAN. Mit **Auch über mobile Daten** werden sie auch ohne WLAN gesendet, und für Videos
gibt es dann einen eigenen Schalter.

## Andere Ordner {#other-folders}

Mit **Ordner hinzufügen** auf der Sicherungsseite wählst du einen beliebigen Ordner des Telefons aus, etwa den mit den WhatsApp-Bildern. Jeder Ordner hat eine
eigene Karte und dahinter eigene Einstellungen: wohin er geht (**Meine Dateien** oder der [Tresor](/use/vault)), wann gesichert wird, ob auch über mobile Daten
und wie viele ältere Kopien behalten werden.

## Für alle zusammen {#for-all-of-them}

Diese Optionen stehen auf der Sicherungsseite unter den Ordnern und gelten für Fotos und Ordner zusammen:

- **Limit für mobile Daten pro Monat**: wie viel Sicherungen über mobile Daten senden dürfen. Eine Datei, die dieses Limit überschreiten würde, wird nicht gestartet und
  wartet auf WLAN. Wähle eine Menge oder gib eine eigene ein, in MB oder GB.
- **Nur beim Laden**: alles wartet auf das Ladegerät.

**Alles jetzt sichern**, unter deinen Ordnern, wartet nicht auf den nächsten Zeitpunkt. **Zuletzt gesendet**, ganz unten auf der Seite,
listet auf, was zuletzt übertragen wurde.

## Speicherplatz freigeben {#free-up-space}

**Speicherplatz freigeben** listet auf, was sowohl auf dem Telefon als auch auf deinem Server liegt, und löscht es auf Wunsch vom Telefon.
Dabei verlässt sich die App nicht auf Dateinamen: Der Server liest seine eigene Kopie und vergleicht sie Byte für Byte mit der auf dem Telefon – einmal für die Liste
und noch einmal kurz vor dem Löschen. Ist der Server nicht erreichbar, wird nichts gelöscht.

::: warning
Danach liegt die einzige Kopie auf deinem Server. Richte zuerst eine [Sicherung des Servers](/run/backups) ein.
:::

## Wenn es nicht läuft {#if-it-does-not-run}

- **Wartet sie auf etwas?** Auf der Seite „Sicherung“ steht worauf: WLAN, das Ladegerät oder darauf, dass das Telefon abkühlt.
- **Stoppt das Telefon die App?** Suche in den Einstellungen deines Telefons nach den Akku-Einstellungen für KeptBox und erlaube ihr,
  ohne Einschränkungen im Hintergrund zu laufen.
- *Einstellungen → Protokolle* zeigt, was wann passiert ist.
