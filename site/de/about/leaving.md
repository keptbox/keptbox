# KeptBox verlassen

Du solltest jederzeit aufhören können, KeptBox zu nutzen, ohne etwas zu verlieren. Es gibt nichts zu kündigen.

## Deine Dateien sind schon da {#your-files-are-already-there}

Es sind ganz normale Dateien in ganz normalen Ordnern, mit ihren eigenen Namen, unter `files/<username>/` im Datenordner. Stoppe KeptBox und kopiere diesen Ordner, wohin du möchtest. Zum Lesen brauchst du kein besonderes Programm.

## Ohne Zugriff auf den Server {#without-access-to-the-server}

Über *Einstellungen → Dateien → Alle meine Dateien exportieren* erhältst du alles als eine Zip-Datei.

## Was nicht mitkommt {#what-does-not-come-along}

- **Der Tresor.** Seine Dateien liegen verschlüsselt auf der Festplatte. Hole sie also vorher heraus: Wähle sie im Tresor aus und lade sie herunter oder wähle **In Meine Dateien verschieben**.
- **Alben, Namen von Personen, Freigaben und Links** stehen in der Datenbank, nicht in den Dateien. Die Fotos eines Albums bleiben in ihren Ordnern.
- **Alte Versionen und der Papierkorb** liegen unter `.kept/` im Datenordner, mit Namen, die nur KeptBox kennt. Stelle vorher wieder her, was du noch brauchst.

## Entfernen {#removing-it}

Führe mit Docker im Ordner der `compose.yml` den Befehl `docker compose down` aus. Mit systemd führst du `sudo systemctl disable --now keptbox` aus. Beides lässt den Datenordner unberührt. Lösche ihn erst selbst, wenn du sicher bist, dass du alle deine Dateien hast.
