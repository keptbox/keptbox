# Dateien

<Shot name="files" alt="Ein Ordner in Meine Dateien" />

## Dateien hinzufügen {#adding-files}

Ziehe Dateien oder Ordner auf die Seite oder klicke auf **Hochladen**. Eine Datei kann beliebig groß sein. Bricht die Verbindung ab, füge
dieselbe Datei einfach noch einmal hinzu – der Upload läuft dort weiter, wo er aufgehört hat.

Gibt es schon eine Datei mit diesem Namen, fragt KeptBox nach. **Ersetzen** behält die alte als Version, **Beide behalten**
legt die neue unter einem anderen Namen ab.

Dateien, die du auf anderem Weg in `files/<username>/` im Datenordner kopierst, erscheinen ebenfalls.

## Mit Dateien arbeiten {#working-with-them}

Klicke mit der rechten Maustaste auf eine Datei oder einen Ordner – oder auf die drei Punkte –, um alle Möglichkeiten zu sehen.

<Shot name="file-menu" alt="Das Menü eines Ordners" />

| Taste | Wirkung |
|---|---|
| Pfeiltasten, Enter | Durch die Liste gehen, öffnen |
| Leertaste | Auswählen |
| Strg A | Alle auswählen |
| Esc | Auswahl aufheben |
| Strg C, Strg X, Strg V | Kopieren, ausschneiden und im nächsten geöffneten Ordner einfügen |
| Strg Z | Letzte dieser Aktionen rückgängig machen |
| Entf | In den Papierkorb verschieben |
| Umschalt Entf | Nach Rückfrage endgültig löschen |
| Strg K | Suchen |

Auf einem Mac verwendest du ⌘ statt Strg.

Ein Kopiervorgang oder das Verschieben auf eine andere Festplatte kann eine Weile dauern. Ein Balken zeigt an, wie weit der Vorgang ist, und dort kannst du ihn auch stoppen: Was noch nicht erledigt ist, bleibt dort, wo es war. Er läuft weiter, wenn du die Seite oder die App schließt.

## Dateien ansehen {#looking-at-them}

Bilder, Videos, Musik, PDF-, Text- und Zip-Dateien sowie Word-, Excel- und PowerPoint-Dateien öffnen sich direkt im Browser. Sie werden dort nur angezeigt,
nicht bearbeitet: Um ein Dokument zu ändern, lade es herunter oder öffne es über [WebDAV](/use/webdav).

Auch 3D-Modelle öffnen sich (`.glb`, `.gltf`, `.obj`, `.stl`): Drehe sie mit der Maus oder einem Finger, zoome hinein und spiele ihre Animationen ab.
Dein Browser zeichnet sie selbst, daher belasten sie deinen Server nicht. Lass die Bilder eines Modells in dem Ordner, in dem es danach sucht.
Eine `.blend`-Datei zeigt das kleine Bild, das Blender darin gespeichert hat.

Dateien sehen aus wie kleine Blätter Papier. Die Farbe hängt vom Dateityp ab. Unter *Einstellungen → Darstellung* wählst du, was auf den Blättern zu sehen ist (Buchstaben wie PDF und XLS oder Bildzeichen) und wie deine Ordner aussehen.

Eine Markdown-Notiz (`.md`), auch eine in Obsidian geschriebene, wird formatiert angezeigt: Ihre Bilder, Tabellen, Hinweisboxen und Links zu anderen Notizen funktionieren.

## Dateien finden {#finding-them}

<Shot name="search" alt="Suchergebnisse nach Namen und innerhalb von Dateien" />

Die Suche schaut auf Dateinamen sowie in Textdateien, Word- und OpenDocument-Dateien und in PDFs, die Text enthalten. Eine gescannte Seite oder
ein Foto ist ein Bild: Seine Wörter werden gefunden, sobald der Administrator [das Lesen von Text auf Fotos](/run/faces#text-in-photos) eingeschaltet hat. Akzente spielen keine Rolle: `cicek` findet `çiçek`. Dateien im
[Tresor](/use/vault) werden vom Server nie durchsucht, weil er sie nicht lesen kann.

## Wo der Speicherplatz bleibt {#where-the-room-goes}

**Speicher** ganz unten im Menü zeigt deine größten Ordner und Dateien und hilft dir beim Aufräumen. Gelöschtes zählt weiter mit, bis es
den Papierkorb verlässt.
