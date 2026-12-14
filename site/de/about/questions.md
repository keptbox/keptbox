# Fragen

### Ist es kostenlos? {#is-it-free}

Ja. KeptBox ist freie Software unter der AGPL-3.0. Funktionen, die Menschen brauchen, werden nie kostenpflichtig sein, und keine kostenlose Funktion wird hinter einer Bezahlschranke verschwinden. Wenn es dir hilft, kannst du es [unterstützen](https://github.com/keptbox/keptbox#support-keptbox).

### Gibt es eine App für das iPhone? Oder für meinen Computer? {#is-there-an-app-for-iphone-for-my-computer}

Noch nicht. Auf dem iPhone nutzt du die Web-App im Browser. Auf dem Computer nutzt du die Web-App oder bindest deine Dateien als [Netzlaufwerk](/use/webdav) ein. Ein Desktop-Programm und eine iOS-App stehen auf der [Roadmap](/about/roadmap).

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

Ein Senior-Softwareentwickler und Claude, eine KI, als Team. Der Entwickler entscheidet, was KeptBox ist und wie es sich anfühlen soll, nutzt es jeden Tag auf einem echten Heimserver und echten Telefonen, testet jeden Build und weist zurück, was nicht gut genug ist. Claude schreibt den Großteil des Codes. KeptBox ist das Ergebnis von Hunderten solcher Durchgänge.

Jede Änderung muss alle Tests bestehen, und jede Entscheidung ist [samt Begründung festgehalten](https://github.com/keptbox/keptbox/tree/main/docs/adr), damit du dir selbst ein Bild machen kannst.
