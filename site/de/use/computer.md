---
description: "Halte die Ordner auf deinem Windows-, macOS- oder Linux-Computer mit denen auf deinem KeptBox-Server gleich: Installiere das Desktop-Programm, wähle Ordner aus, Dateien bei Bedarf."
---

# Auf deinem Computer

Das Desktop-Programm hält die Ordner auf deinem Computer mit denen auf deinem Server in beide Richtungen gleich. Es ist für Windows und Linux, auf PCs mit Intel- oder AMD-Prozessor,
und für Macs. Es gibt auch die Web-App und deine Dateien als [Netzlaufwerk](/use/webdav).

<Shot name="computer" alt="Das Desktop-Programm, während es Dateien gleich hält" />

## Installieren unter Windows {#install-it-on-windows}

Für Windows 10 und neuer.

1. Lade [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe) herunter und öffne sie.
2. Windows kennt den Installer noch nicht und sagt „Windows hat deinen PC geschützt“. Klicke auf **Weitere Informationen** und dann auf **Trotzdem ausführen**.
3. KeptBox wird für dein Konto installiert und öffnet sich. Es braucht keinen Administrator.

## Installieren auf einem Mac {#install-it-on-a-mac}

Für macOS 13 und neuer, auf Macs mit einem Apple- oder Intel-Prozessor.

1. Lade [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg) herunter, öffne sie und ziehe **KeptBox** in **Programme**.
2. Öffne KeptBox aus Programme. macOS kennt es noch nicht und sagt, dass es nicht geöffnet wurde. Klicke auf **Fertig**, nicht auf *In den Papierkorb legen*.
3. Öffne **Systemeinstellungen → Datenschutz & Sicherheit**, scrolle zu *„KeptBox“ wurde blockiert* und klicke auf **Trotzdem öffnen**. Das ist nur einmal nötig.

## Installieren unter Linux {#install-it}

| Dein System | Datei | So geht's |
|---|---|---|
| Beliebiges Linux | [KeptBox-x86_64.AppImage](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.AppImage) | Ausführbar machen und öffnen |
| Debian 12, Ubuntu 22.04, Mint 21 und neuer | [KeptBox-amd64.deb](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-amd64.deb) | `sudo apt install ./KeptBox-amd64.deb` |
| Fedora, RHEL 9 und neuer | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo dnf install ./KeptBox-x86_64.rpm` |
| openSUSE | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo zypper install --allow-unsigned-rpm ./KeptBox-x86_64.rpm` |
| Arch, Manjaro, EndeavourOS | [KeptBox-x86_64.pkg.tar.zst](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.pkg.tar.zst) | `sudo pacman -U KeptBox-x86_64.pkg.tar.zst` |

**Die AppImage** ist eine einzelne Datei, die ohne Installation läuft. Leg sie an einen Ort, an dem sie bleiben kann, etwa in einen Ordner *Applications* in deinem Home-Ordner. Klick mit der rechten Maustaste darauf, öffne die Eigenschaften und erlaube, dass sie als Programm ausgeführt wird (oder `chmod +x KeptBox-x86_64.AppImage`), und doppelklicke sie dann. Sie trägt sich selbst ins Menü ein. Steht dort, dass FUSE fehlt? Installiere `fuse3` oder starte sie mit `--appimage-extract-and-run`.

## Starten {#start}

1. Öffne KeptBox und melde dich mit der Adresse deines Servers und deinem Konto an.
2. Wähle aus, was synchronisiert werden soll: alle deine Dateien oder einige Ordner.
3. Schließe das Fenster. KeptBox läuft im Tray neben der Uhr weiter (auf einem Mac in der Menüleiste). Es startet ab jetzt mit dem Computer; du kannst das in
   den Einstellungen ausschalten.

**Mehr als eine Festplatte auf dem Server?** Wähle unter **Festplatte auf dem Server**, wohin der Ordner kommt. Solange eine Festplatte nicht verbunden ist, wartet ihr Ordner, und auf keiner Seite wird etwas gelöscht.

Was du am Computer änderst, ist etwa zwei Sekunden später auf dem Server – und umgekehrt. Unter **Folders** kannst du Unterordner auslassen: Sie bleiben auf dem Server und brauchen hier keinen Platz.

**Files on demand** (Linux) zeigt jede Datei an und lädt sie herunter, wenn du sie öffnest. Es braucht `fuse3`. Schalte es ein, wenn du einen Ordner hinzufügst, oder später unter **Folders**.

## Schreibtisch, Dokumente und Bilder {#own-folders}

**Diesen Computer sichern**, auf der ersten Seite und unter **Ordner**, hält diese drei sofort auf deinem Server. Sie bleiben, wo sie sind. Auf dem Server liegen sie
in einem Ordner, der nach dem Computer benannt ist. Ordner, die OneDrive verwaltet, bleiben außen vor, ebenso die Mediatheken von Fotos, Musik und TV auf einem Mac.

## Im Akkubetrieb {#on-battery}

**Einstellungen → Im Akkubetrieb pausieren**: Nichts wird gesendet oder geholt, bis der Computer wieder am Strom hängt. **Fortsetzen** macht sofort weiter.

## Im Dateimanager {#in-your-file-manager}

**Unter Windows und auf einem Mac** gibt es zwei Schalter in den Einstellungen:

- **Status-Symbole auf Dateien**: Ein grüner Haken heißt auf dem Server, blaue Pfeile heißen unterwegs dorthin, rot heißt, es kann nicht behalten werden. Auf einem Mac fragt macOS einmal in den Systemeinstellungen;
  auch das Rechtsklick-Menü hat ein KeptBox-Menü. Unter Windows stimmt ein Administrator einmal zu. Melde dich ab und wieder an, wenn die Symbole nicht erscheinen.
- **Wie eine Festplatte anzeigen**: Deine KeptBox-Ordner links im Datei-Explorer und in „Dieser PC“, oder in der Seitenleiste des Finders.

**In Dolphin**, dem Dateimanager von KDE, zeigt jede Datei an, ob sie auf dem Server ist, und beim Rechtsklick gibt es ein KeptBox-Menü. Schalte es unter **Settings → Show in Dolphin** ein. Es braucht KDE Plasma 6.

## Im Teilen-Menü {#in-the-share-menu}

Dateien, die in keinem deiner KeptBox-Ordner liegen, lassen sich direkt von dort hochladen, wo sie sind. Wähle sie aus, öffne das Teilen-Menü und wähle KeptBox. Ein kleines Fenster
zeigt die Dateien und fragt, in welchen Ordner auf deinem Server sie sollen; es merkt sich den letzten. Auf dem Server wird nichts ersetzt: Eine Datei, deren Name schon
vergeben ist, bekommt eine Nummer.

- **Linux, KDE**: Rechtsklick, **Teilen → In KeptBox hochladen**. Schalte vorher **Einstellungen → In Dolphin anzeigen** ein und melde dich einmal ab und wieder an. In Thunar steht es unter
  **Senden an**, in Nemo im Rechtsklick-Menü, in GNOME-Dateien unter **Skripte**.
- **Mac**: Rechtsklick, **Teilen → KeptBox**. Schalte vorher **Einstellungen → KeptBox im Teilen-Menü** ein.
- **Windows**: Rechtsklick, **Senden an → KeptBox**. Unter Windows 11 steht es unter **Weitere Optionen anzeigen**.

## Neue Versionen {#new-versions}

Einmal am Tag sucht KeptBox auf GitHub nach einer neuen Version und zeigt sie in seinem Fenster an. Du kannst das in den Einstellungen ausschalten oder dort auf **Jetzt nachsehen** klicken. Nichts wird von selbst installiert:

- Die AppImage wird ersetzt, wenn du auf **Install** klickst, nachdem ihre Signatur geprüft wurde. Klicke danach auf **Start again**. AppImageUpdate und ähnliche Programme können sie ebenfalls aktualisieren und dabei nur die geänderten Teile herunterladen.
- Unter Windows, auf einem Mac und bei einem Paket öffnet **Download** die Seite der Version. Installiere die neue wie die erste.

## Entfernen {#remove-it}

Unter Windows: **Einstellungen → Apps → Installierte Apps → KeptBox → Deinstallieren**.

Auf einem Mac: Schalte in den Einstellungen **Mit dem Computer starten** und **Wie eine Festplatte anzeigen** aus, beende KeptBox aus der Menüleiste und verschiebe es von Programme in den Papierkorb.

Unter Linux: `sudo apt remove keptbox-desktop`, `sudo dnf remove keptbox-desktop`, `sudo zypper remove keptbox-desktop` oder `sudo pacman -R keptbox-desktop`. Lösche die AppImage. Deine synchronisierten Ordner bleiben, wie sie sind, auf dem Computer und auf dem Server. Die Einstellungen liegen in `~/.config/KeptBox`, unter Windows in `%AppData%\KeptBox`, auf einem Mac in
`~/Library/Application Support/KeptBox`.
