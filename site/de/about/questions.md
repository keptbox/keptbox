# Fragen

### Ist es kostenlos? {#is-it-free}

Ja. KeptBox ist freie Software unter der AGPL-3.0. Funktionen, die Menschen brauchen, werden nie kostenpflichtig sein, und keine kostenlose Funktion wird hinter einer Bezahlschranke verschwinden. Wenn es dir hilft, kannst du es [unterstützen](https://github.com/keptbox/keptbox#support-keptbox).

### Auf welchen Geräten läuft KeptBox? {#which-devices-does-it-work-on}

Der Server läuft unter Linux. Du kannst KeptBox über die Web-App in jedem Browser, über die Android-App oder über ein [Programm für Windows, macOS und Linux](/use/computer) nutzen.

### Funktioniert KeptBox auf dem iPhone? {#does-it-work-on-an-iphone}

Ja, im Browser. Öffne die Adresse deines Servers in Safari. Dort siehst du deine Dateien, Fotos, Alben und Musik und kannst Dateien teilen und hochladen. Neue Fotos gelangen
noch nicht automatisch auf den Server. Dafür braucht es eine App, die auf der [Roadmap](/about/roadmap) steht. Auf Android geht das schon heute.

### Ist KeptBox für Fotos oder für Dateien gedacht? {#is-it-for-photos-or-for-files}

Für beides, an einem Ort. Für Fotos gibt es eine Zeitleiste, eine Personenübersicht, eine Karte, Alben und Erinnerungen. Du kannst nach Wörtern im Bild suchen und doppelte Fotos
finden und aussortieren. Dateien kannst du in Ordnern ablegen und teilen, Dokumente durchsuchen, alte Versionen aufrufen und WebDAV nutzen. [Alles, was KeptBox kann](/start/features)

### Kann ich meine bisherigen Fotos und Dateien mit KeptBox nutzen? {#can-it-use-the-photos-and-files-i-already-have}

Ja. Wähle [Datenträger anhängen](/run/disks) oder kopiere einen Ordner nach `files/<username>/`. Der Inhalt erscheint so, wie er ist. KeptBox kann auch
[Dateien von anderen Diensten übernehmen](/use/bring-in). Bei Immich kommen Alben, Favoriten und die Namen der Personen mit.

### Sind meine Dateien bei KeptBox sicher? {#is-it-safe-to-keep-my-files-in-it}

Deine Dateien bleiben ganz normale Dateien auf deiner Festplatte. Du kannst das Löschen und Ersetzen rückgängig machen und sogar ganze Ordner wiederherstellen. Vor jeder Änderung
laufen über 3.800 automatisierte Tests erfolgreich durch. Der Code, der Dateien, Konten und Links schützt, wird gezielt angegriffen. [So wird das geprüft](/about/security)

Bewahre wie bei jedem Speicher eine zweite Kopie auf. Wenn du einen Speicherort angibst, erstellt KeptBox [jede Nacht eine Sicherung](/run/backups).

### Kann ich den Ordner weiterhin mit anderen Programmen nutzen? {#can-i-keep-using-the-folder-with-other-programs}

Ja. Ändere Dateien in `files/<username>/` nach Belieben, und KeptBox zieht nach. Dateien, die du dort änderst, behalten allerdings keine alten Versionen, weil KeptBox die Änderung erst danach bemerkt.

### Worauf läuft es? {#where-can-it-run}

Auf einem Linux-Server mit 64-Bit-Prozessor: Ubuntu, Debian, Fedora oder einer anderen Distribution – auf einem PC, einem Raspberry Pi oder einem gemieteten Server. Auf einem NAS mit Docker und 64-Bit-Prozessor sollte das Image ebenfalls laufen.

### Funktioniert es ohne Internet? {#does-it-work-without-the-internet}

Ja, zu Hause läuft alles in deinem eigenen Netz. Nur die Kartenbilder brauchen Internet.

### Können mehrere Personen es nutzen? {#can-several-people-use-it}

Ja. Jede bekommt ein eigenes [Konto](/run/people) mit eigenen Dateien, und ihr könnt Ordner und Alben [teilen](/use/sharing).

### Was passiert, wenn die Festplatte voll ist? {#what-happens-when-the-disk-is-full}

Uploads werden abgelehnt, noch bevor die Festplatte ganz voll ist. So bleibt die Datenbank beschreibbar, und du kannst dich weiter anmelden und Dinge löschen.

### Wer macht es? {#who-makes-it}

Ein Senior-Softwareentwickler und Claude, eine KI, als Team. Der Entwickler entscheidet, was KeptBox ist und wie es sich anfühlen soll, nutzt es jeden Tag auf einem echten Heimserver und echten Telefonen, testet jeden Build und weist zurück, was nicht gut genug ist. KeptBox ist das Ergebnis von Hunderten solcher Durchgänge.

Jede Änderung muss alle Tests bestehen, und jede Entscheidung ist [samt Begründung festgehalten](https://github.com/keptbox/keptbox/tree/main/docs/adr), damit du dir selbst ein Bild machen kannst.
