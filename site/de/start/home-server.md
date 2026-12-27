---
description: Installiere KeptBox auf CasaOS, ZimaOS, umbrelOS, Portainer, Dockge und anderen Heimserver-Systemen.
---

# Auf einem Heimserver

Bei CasaOS, ZimaOS, umbrelOS und ähnlichen Systemen bekommt dein Server eine Seite mit Apps. Sie führen Docker-Apps aus – also läuft auch KeptBox darauf.

## CasaOS und ZimaOS {#casaos-and-zimaos}

1. Öffne den **App Store**, gehe zu **Custom Install** und klicke auf die Schaltfläche zum Importieren.
2. Füge diese Datei unter **Docker Compose** ein und bestätige:

<<< ../../../deploy/casaos/docker-compose.yml

3. Installiere die App und öffne KeptBox dann über die Startseite.

Deine Dateien liegen in `/DATA/AppData/keptbox/data/files/<username>/`. Willst du sie auf einer anderen Festplatte speichern, ersetze vor der Installation den Teil vor dem `:` in der Volume-Angabe – zum Beispiel `/DATA/AppData/keptbox/data` durch `/mnt/hdd/keptbox`.

## umbrelOS {#umbrelos}

1. Öffne den **App Store**, dann das Menü **⋯** und dort **Community App Stores**.
2. Füge diese Adresse hinzu: `https://github.com/keptbox/umbrel-app-store`
3. Öffne den KeptBox-Store, installiere KeptBox und erstelle das erste Konto.

Deine Dateien liegen auf dem Umbrel im Datenordner der App unter `data/keptbox/files/<username>/`.

## Portainer, Dockge und andere {#portainer-dockge-and-others}

KeptBox läuft auf jedem System, das eine Docker-Compose-Datei verarbeiten kann. Erstelle einen neuen Stack und füge diese Datei ein:

<<< ../../../deploy/compose.yml

Der Ordner `./data` liegt dann neben der Stack-Datei. Willst du deine Dateien woanders haben, trage an dieser Stelle einen vollständigen Pfad ein.

Weiter: [Erste Schritte](/start/first-steps).
