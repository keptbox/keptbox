# Telefon-Sicherung

Die Android-App sendet deine Fotos, Videos und beliebige ausgewählte Ordner an deinen Server – auch wenn sie geschlossen ist.

<Shot phone name="phone-backup" alt="Die Sicherungsseite der App" />

## Einschalten {#turn-it-on}

1. Öffne in der App *Einstellungen → Sicherung*, tippe auf **Fotos und Videos** und schalte **Neue Fotos sichern** ein.
2. Wähle unter **Fotoalben**, welche Alben des Telefons gesichert werden sollen. Sie können auch in KeptBox zu Alben werden. Ein leeres Album wird weggelassen, es sei denn, du schaltest **Auch leere Alben erstellen** ein.
3. Erlaube der App, **im Hintergrund zu laufen**, wenn sie danach fragt. Viele Telefone stoppen Apps, um Akku zu sparen – dann
   laufen Sicherungen nur, solange die App geöffnet ist.

Fotos werden kurz nach der Aufnahme übertragen und warten auf WLAN. Mit **Auch über mobile Daten** werden sie auch ohne WLAN gesendet, und für Videos
gibt es dann einen eigenen Schalter.

Die App geht nicht jedes Mal deine Alben durch: Sie fragt das Telefon, was neu ist, und sendet nur das. Wenn nichts neu ist, startet das Öffnen der App
nichts. Einmal pro Woche, während das Telefon lädt, schaut sie sich jedes Foto an, um sicherzugehen, dass keines verloren ging.

Ein Foto, das du auf dem Telefon bearbeitest, geht noch einmal. Das zuvor gesendete bleibt auch auf deinem Server.

**Welche Fotos gesichert werden**: alle, nur die ab heute aufgenommenen oder die ab einem Datum, das du auswählst. Ältere bleiben nur auf dem Telefon. Ein Foto, das du selbst sendest, geht immer mit, egal wie alt es ist.

**Ordner auf dem Server**: Alles landet in einem Hauptordner, etwa *Photos*. Darin kannst du einen Ordner pro Album anlegen oder keinen, sowie Ordner nach Jahr, nach Monat oder nach Tag. Du wählst auch, was zuerst kommt: *Photos/Camera/2026* oder *Photos/2026/Camera*. Die Seite zeigt, wie es aussehen wird. Ein Album kann trotzdem einen eigenen Ordner woanders haben.

Wenn du das später änderst, fragt die App, ob die Fotos, die schon auf deinem Server liegen, auch verschoben werden sollen, und zeigt dir eines davon: wo es ist und wohin es kommt. Nichts wird gelöscht oder erneut gesendet, und was in deinen Alben und Favoriten ist, bleibt darin. Wenn du Nein sagst, kannst du es später auf derselben Seite noch tun.

**Fotoalben** zeigen außerdem an, wie viel von jedem Album gesichert ist. **Alle erneut prüfen** sucht dort jedes Foto auf deinem Server und sendet, was fehlt, auch was du dort gelöscht hast.

## Andere Ordner {#other-folders}

Mit **Ordner hinzufügen** auf der Sicherungsseite wählst du einen beliebigen Ordner des Telefons aus, etwa den mit den WhatsApp-Bildern. Jeder Ordner hat eine
eigene Karte und dahinter eigene Einstellungen: wohin er geht (**Meine Dateien** oder der [Tresor](/use/vault)), wann gesichert wird, ob auch über mobile Daten
und wie viele ältere Kopien behalten werden.
Wenn unter **Ab welchem Datum** ein Datum eingestellt ist, bleiben Dateien, die davor zuletzt geändert wurden, nur auf dem Telefon.

Ein Album oder ein Ordner kann auch in einen Ordner kommen, den jemand auf deinem Server mit dir teilt: Tippe auf das Ziel und wähle **Mit mir geteilt**. Wenn er nicht mehr mit dir geteilt wird, wartet dieser Teil und meldet es.

## Für alle zusammen {#for-all-of-them}

Diese Optionen stehen auf der Sicherungsseite unter den Ordnern und gelten für Fotos und Ordner zusammen:

- **Limit für mobile Daten pro Monat**: wie viel Sicherungen über mobile Daten senden dürfen. Eine Datei, die dieses Limit überschreiten würde, wird nicht gestartet und
  wartet auf WLAN. Wähle eine Menge oder gib eine eigene ein, in MB oder GB.
- **Nur beim Laden**: alles wartet auf das Ladegerät.
- **Akku**: Bei 15 Prozent oder weniger oder solange der Energiesparmodus des Telefons an ist, pausiert die Sicherung und läuft später von selbst weiter.
  Am Ladegerät oder wenn du sie selbst startest, läuft sie trotzdem.
- **Nächtliche Sicherung**: für die erste große Sicherung. Der Bildschirm wird dunkel und bleibt an, mehrere Dateien gehen auf einmal, und morgens sagt sie, was
  ging und was nicht. Leg das Telefon auf sein Ladegerät.
- **Wochenübersicht**, unter **Geschwindigkeit und Benachrichtigungen**: Einmal pro Woche sagt eine Benachrichtigung, was gesichert wurde und was nicht.

**Alles jetzt sichern**, unter deinen Ordnern, wartet nicht auf den nächsten Zeitpunkt. **Zuletzt gesendet**, ganz unten auf der Seite,
listet auf, was zuletzt übertragen wurde.

## Speicherplatz freigeben {#free-up-space}

**Speicher freigeben** zeigt, was auf dem Telefon und auch auf deinem Server liegt, die größten zuerst. Wähle aus, was weg darf, und tippe auf den Papierkorb: Es verlässt
das Telefon sofort und endgültig, damit der Platz frei wird, und bleibt auf deinem Server.
Die Liste richtet sich nach dem, was die App beim Senden jeder Datei notiert hat, deshalb ist sie ohne Wartezeit da. Beim Löschen verlässt sie sich nicht auf diese Notiz: Der Server
liest seine eigene Kopie und vergleicht sie Byte für Byte mit der auf dem Telefon, kurz bevor jede Datei geht. Was nicht gleich ist, bleibt auf dem Telefon, und
wenn der Server nicht erreichbar ist, wird nichts gelöscht.

Fotos, die auf einem anderen Weg auf den Server gekommen sind – etwa von einem Computer kopiert –, stehen noch nicht in der Liste. **Danach suchen**, darunter, findet sie.

::: warning
Danach liegt die einzige Kopie auf deinem Server. Richte zuerst eine [Sicherung des Servers](/run/backups) ein.
:::

## Wenn es nicht läuft {#if-it-does-not-run}

- **Wartet sie auf etwas?** Die Seite „Sicherung“ und **Aufgaben** (in den Einstellungen) sagen, worauf, und wie viele Dateien: WLAN, das Ladegerät, den Akku, das Abkühlen des Telefons oder etwas, das du beheben musst, etwa einen Server, dessen Festplatte voll ist.
- **Stoppt das Telefon die App?** Suche in den Einstellungen deines Telefons nach den Akku-Einstellungen für KeptBox und erlaube ihr,
  ohne Einschränkungen im Hintergrund zu laufen.
- *Einstellungen → Protokolle* zeigt, was wann passiert ist.
