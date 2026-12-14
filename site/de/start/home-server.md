---
description: Installiere KeptBox mit einer Compose-Datei auf CasaOS, ZimaOS, Portainer, Dockge und anderen Heimserver-Systemen.
---

# Auf einem Heimserver

Bei CasaOS, ZimaOS und ähnlichen Systemen bekommt dein Server eine Seite mit Apps. Sie führen Docker-Apps aus – also läuft auch KeptBox darauf.

## CasaOS und ZimaOS {#casaos-and-zimaos}

1. Öffne den **App Store**, gehe zu **Custom Install** und klicke auf die Schaltfläche zum Importieren.
2. Füge diese Datei unter **Docker Compose** ein und bestätige:

<<< ../../../deploy/casaos/docker-compose.yml

3. Installiere die App und öffne KeptBox dann über die Startseite.

Deine Dateien liegen in `/DATA/AppData/keptbox/data/files/<username>/`. Willst du sie auf einer anderen Festplatte speichern, ersetze vor der Installation den Teil vor dem `:` in der Volume-Angabe – zum Beispiel `/DATA/AppData/keptbox/data` durch `/mnt/hdd/keptbox`.

::: tip Im Store selbst
KeptBox ist noch nicht in deren App-Stores. Nach der ersten Veröffentlichung ist es dort erhältlich.
:::

## Portainer, Dockge und andere {#portainer-dockge-and-others}

KeptBox läuft auf jedem System, das eine Docker-Compose-Datei verarbeiten kann. Erstelle einen neuen Stack und füge diese Datei ein:

<<< ../../../deploy/compose.yml

Der Ordner `./data` liegt dann neben der Stack-Datei. Willst du deine Dateien woanders haben, trage an dieser Stelle einen vollständigen Pfad ein.

Weiter: [Erste Schritte](/start/first-steps).
