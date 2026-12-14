# Dateien importieren

Unter *Einstellungen → Dateien → Dateien importieren* holt KeptBox deine Dateien von ihrem bisherigen Ort ab. Alles landet in einem neuen
Ordner in Meine Dateien, und an der Quelle ändert sich nichts. Der Import läuft im Hintergrund weiter, du kannst die Seite also schließen.

<Shot name="bring-in" alt="Dateien importieren: wählen, wo sie liegen" />

## Von Nextcloud, ownCloud oder einem NAS {#from-nextcloud-owncloud-or-a-nas}

Gib die WebDAV-Adresse ein, wie sie dort in den Einstellungen steht, zusammen mit deinem Benutzernamen und Passwort. Sie werden nur für diesen Import verwendet
und nicht gespeichert.

## Von Google {#from-google}

1. Wähle auf [takeout.google.com](https://takeout.google.com) Drive und Google Fotos als `.zip`-Dateien aus.
2. Sobald Google die Zip-Dateien erstellt hat, lade sie herunter und anschließend in Meine Dateien hoch.
3. Wähle eine davon unter *Dateien importieren* aus. Fotos behalten ihr Aufnahmedatum.

## Von Immich {#from-immich}

Gib die Adresse ein, unter der du Immich öffnest, sowie einen API-Schlüssel: in Immich unter *Account settings → API keys → New API key*. Der Schlüssel muss Assets, Alben und den Benutzer lesen sowie Assets herunterladen dürfen; er wird nur für diesen Import verwendet und nicht gespeichert. Läuft Immich auf demselben Server wie KeptBox, verwende die Netzwerkadresse (zum Beispiel `http://192.168.1.20:2283`), nicht `localhost`.

Fotos und Videos landen in einem Ordner namens *From Immich*, je ein Ordner pro Jahr, mit dem Aufnahmedatum. Alben werden zu Alben mit denselben Namen, und Favoriten bleiben Favoriten. Archivierte Elemente werden ebenfalls übernommen; gelöschte Elemente im Papierkorb und der gesperrte Ordner nicht. Bei einem späteren Durchlauf wird nur Neues übernommen: Was mit demselben Namen und derselben Größe bereits vorhanden ist, wird nicht doppelt geholt.

Die Personen, die du in Immich benannt hast, erhalten dieselben Namen unter *Personen*, sobald KeptBox ihre Gesichter gefunden hat. In Immich ausgeblendete Personen werden nicht übernommen.

## Von Dropbox {#from-dropbox}

Diese Option erscheint nur, wenn die Person, die den Server betreibt, einen [Dropbox-App-Schlüssel](/run/settings) hinterlegt hat. Öffne Dropbox aus dem Fenster heraus, erlaube
KeptBox den Zugriff und füge den angezeigten Code ein.

## Von einer Festplatte {#from-a-disk}

Bei vielen Dateien geht es am schnellsten, wenn du sie direkt auf dem Server in `files/<username>/` im Datenordner kopierst. Sie erscheinen
von selbst. Wenn sie auf ihrer eigenen Festplatte bleiben sollen, [binde sie ein](/run/disks).
