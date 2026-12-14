---
layout: home
title: Selbstgehostete Dateien und Fotos auf deinem eigenen Server
titleTemplate: KeptBox
description: "KeptBox ist ein kostenloses, quelloffenes Zuhause für deine Dateien und Fotos: eine Web-App, eine Android-App mit Fotosicherung und ein kleiner Server, der dir gehört. Eine Alternative zu Nextcloud, wenn es dir vor allem um Dateien und Fotos geht."
home:
  badge: Kostenlos und Open Source
  title: Deine Dateien,
  accent: zu Hause.
  lead: Alle deine Dateien und Fotos auf deinem eigenen kleinen Server. Im Web, auf dem Smartphone und geteilt mit den Menschen, die du auswählst.
  actions:
    - icon: download
      text: Loslegen
      link: /de/start/docker
    - icon: smartphone
      text: Android-App
      link: /de/download
    - icon: sparkles
      text: Mit einer KI einrichten
      link: /de/start/ai
  webAlt: Die Seite Meine Dateien der Web-App
  phoneAlt: Die Seite „Start“ der Android-App
  facts:
    - icon: scale
      text: Open Source, dauerhaft kostenlos
    - icon: eye-off
      text: Keine Werbung, kein Tracking
    - icon: folder
      text: Normale Dateien auf deiner Festplatte
    - icon: cpu
      text: Läuft auf einem Raspberry Pi
  featuresTitle: Alles an einem Ort – und dieser Ort gehört dir
  features:
    - icon: camera
      title: Fotos sofort in Sicherheit
      text: Die Android-App sichert deine Kamera und ausgewählte Ordner – auch wenn sie geschlossen ist.
      link: /de/use/phone-backup
    - icon: image
      title: Jedes Foto im Handumdrehen gefunden
      text: Nach Tag, auf einer Karte, in Alben und nach den abgebildeten Personen.
      link: /de/use/photos
    - icon: undo-2
      title: Fehler lassen sich rückgängig machen
      text: Ein Papierkorb, ältere Versionen und Rewind, das einen ganzen Ordner wieder so herstellt, wie er war.
      link: /de/use/undo
    - icon: users
      title: Wie gemacht für die Familie
      text: Ein eigenes Konto für jeden, gemeinsame Ordner und Alben – und Links für alle anderen.
      link: /de/use/sharing
    - icon: lock
      title: Ein Tresor für ganz Privates
      text: Wird schon auf deinem Gerät verschlüsselt. Nicht einmal dein eigener Server kann es lesen.
      link: /de/use/vault
    - icon: hard-drive
      title: Jederzeit frei zu gehen
      text: Jede Datei ist eine ganz normale Datei in einem normalen Ordner. Wenn du KeptBox nicht mehr nutzt, bleibt alles einfach da.
      link: /de/about/leaving
  film:
    title: KeptBox in 72 Sekunden
    text: Echte Bildschirme, eine erfundene Familie.
    play: Film ansehen
  screensTitle: Schau dich um
  android:
    title: Auf deinem Smartphone, wie jede andere App
    text: Deine ganze Mediathek in der Tasche – und jedes neue Foto ist vor dir zu Hause.
    points:
      - Sichert Kamera, WhatsApp und jeden anderen Ordner im Hintergrund
      - Hält ausgewählte Dateien auf dem Smartphone bereit, falls du mal offline bist
      - Öffnet sich auf Wunsch mit deinem Fingerabdruck
    apk: https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.apk
    download: Für Android herunterladen
    how: So installierst du die App
    link: /de/start/android
    scan: "Am Computer? Scanne diesen Code mit deinem Smartphone."
    photosAlt: Fotos in der Android-App
    backupAlt: Die Seite „Sicherung“ in der App
  install:
    title: In wenigen Minuten einsatzbereit
    text: "Ein einziges Programm, mit Web-App und Datenbank direkt an Bord. Mit Docker reicht das hier:"
    copy: Kopieren
    ways:
      - icon: container
        title: Docker
        text: Der einfachste Weg auf jedem Linux-Server.
        link: /de/start/docker
      - icon: terminal
        title: Linux und Raspberry Pi
        text: Eine Datei und ein Dienst, ganz ohne Docker.
        link: /de/start/linux
      - icon: server
        title: CasaOS und andere
        text: Direkt über den App-Store deines Heimservers.
        link: /de/start/home-server
      - icon: sparkles
        title: Mit einer KI an deiner Seite
        text: Sie fragt nach, erklärt und führt dich Schritt für Schritt.
        link: /de/start/ai
  trust:
    title: Gemacht, um ihm Wichtiges anzuvertrauen
    text: Entwickelt von einem Senior-Software-Ingenieur und einer KI im Team. KeptBox läuft jeden Tag auf einem echten Heimserver und echten Smartphones – und alles, was es tut, ist offen einsehbar.
    numbers:
      - number: "1.600+"
        text: automatisierte Tests laufen vor jeder Änderung erfolgreich durch
      - number: "2"
        text: vollständige Testläufe des Servers, auf SQLite und auf PostgreSQL
      - number: "50+"
        text: dokumentierte Entscheidungen samt Begründung
      - number: "0"
        text: Werbung, Tracker oder Konten bei uns
  feedback:
    title: Stimmt etwas nicht, oder fehlt dir etwas?
    text: Sag es uns. KeptBox wird mit jeder Rückmeldung besser – und du musst dafür kein Technikprofi sein.
    actions:
      - icon: bug
        text: Problem melden
        link: https://github.com/keptbox/keptbox/issues/new?template=problem.yml
      - icon: lightbulb
        text: Idee vorschlagen
        link: https://github.com/keptbox/keptbox/issues/new?template=idea.yml
      - icon: milestone
        text: Was als Nächstes kommt
        link: /de/about/roadmap
  support:
    title: Kostenlos für alle, getragen von denen, die es mögen
    text: Keine Werbung und keine Investoren. Wenn dir KeptBox hilft, unterstütze die Weiterentwicklung. Auch ein Stern oder eine Empfehlung zählt.
    actions:
      - icon: heart
        text: KeptBox unterstützen
        link: /de/about/support
      - icon: share-2
        text: Weiterempfehlen
        link: /de/about/support#share-it
gallery:
  - name: my-files
    text: Meine Dateien
  - name: document
    text: Ein im Browser geöffnetes Word-Dokument
  - name: phone-files
    text: Meine Dateien auf dem Smartphone
    phone: true
  - name: photos
    text: Jedes Foto, sortiert nach Aufnahmetag
  - name: map
    text: Fotos auf der Karte
  - name: share
    text: Teilen per Link oder mit Personen
  - name: phone-map
    text: Die Karte auf dem Smartphone
    phone: true
  - name: rewind
    text: "Rewind: deine Dateien, wie sie waren"
  - name: search
    text: Suche, auch innerhalb von Dokumenten
  - name: vault
    text: Der Tresor, den nicht einmal der Server lesen kann
  - name: administration
    text: Personen, Festplatten und Sicherungen
---
