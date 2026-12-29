---
description: "Halte die Ordner auf deinem Windows-, macOS- oder Linux-Computer mit denen auf deinem KeptBox-Server gleich: Installiere das Desktop-Programm, wähle Ordner aus, Dateien bei Bedarf."
---

# Auf deinem Computer

Das Desktop-Programm hält Ordner auf deinem Computer genauso wie auf deinem Server oder sichert sie nur. Es ist für Windows und Linux, auf PCs mit Intel- oder AMD-Prozessor,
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
3. Öffne **Systemeinstellungen → Datenschutz & Sicherheit**, scrolle zu *„KeptBox“ wurde blockiert* und klicke auf **Trotzdem öffnen**. macOS kann bei jeder neuen Version, die du herunterlädst, erneut danach fragen.

## Installieren unter Linux {#install-it}

| Dein System | Datei | So geht's |
|---|---|---|
| Beliebiges Linux | [KeptBox-x86_64.AppImage](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.AppImage) | Ausführbar machen und öffnen |
| Debian 12, Ubuntu 22.04, Mint 21 und neuer | [KeptBox-amd64.deb](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-amd64.deb) | `sudo apt install ./KeptBox-amd64.deb` |
| Fedora, RHEL 9 und neuer | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo dnf install ./KeptBox-x86_64.rpm` |
| openSUSE | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo zypper install --allow-unsigned-rpm ./KeptBox-x86_64.rpm` |
| Arch, Manjaro, EndeavourOS | [KeptBox-x86_64.pkg.tar.zst](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.pkg.tar.zst) | `sudo pacman -U KeptBox-x86_64.pkg.tar.zst` |

**Die AppImage** ist eine einzelne Datei, die ohne Installation läuft. Leg sie an einen Ort, an dem sie bleiben kann, etwa in einen Ordner *Applications* in deinem Home-Ordner. Klick mit der rechten Maustaste darauf, öffne die Eigenschaften und erlaube, dass sie als Programm ausgeführt wird (oder `chmod +x KeptBox-x86_64.AppImage`), und doppelklicke sie dann. Sie trägt sich selbst ins Menü ein. Steht dort, dass FUSE fehlt? Installiere `fuse3` oder starte sie mit `--appimage-extract-and-run`.

### Neue Versionen mit den Updates deines Systems {#repository}

Füge das Paket-Repository von KeptBox einmal hinzu, dann kommen neue Versionen des Computerprogramms zusammen mit den anderen Updates deines Systems. Es ist signiert, sodass dein System Pakete ablehnt, die nicht von uns sind.
Es spielt keine Rolle, ob KeptBox bereits installiert ist.

**Debian, Ubuntu, Mint**

```sh
sudo wget -O /etc/apt/keyrings/keptbox.asc https://keptbox.github.io/keptbox/apt/keptbox.asc
echo "deb [arch=amd64 signed-by=/etc/apt/keyrings/keptbox.asc] https://keptbox.github.io/keptbox/apt stable main" | sudo tee /etc/apt/sources.list.d/keptbox.list
sudo apt update
sudo apt install keptbox-desktop
```

**Fedora, RHEL**

```sh
sudo curl -fo /etc/yum.repos.d/keptbox.repo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo dnf install keptbox-desktop
```

**openSUSE**

```sh
sudo zypper addrepo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo zypper install keptbox-desktop
```

`dnf` und `zypper` fragen einmal, ob dem Schlüssel der Pakete von KeptBox vertraut werden soll.

## Starten {#start}

1. Öffne KeptBox und melde dich mit der Adresse deines Servers und deinem Konto an.
2. Wähle aus, was synchronisiert werden soll: alle deine Dateien oder einige Ordner.
3. Schließe das Fenster. KeptBox läuft im Tray neben der Uhr weiter (auf einem Mac in der Menüleiste). Es startet ab jetzt mit dem Computer; du kannst das in
   den Einstellungen ausschalten.

**Mehr als eine Festplatte auf dem Server?** Wähle unter **Festplatte auf dem Server**, wohin der Ordner kommt. Solange eine Festplatte nicht verbunden ist, wartet ihr Ordner, und auf keiner Seite wird etwas gelöscht.

Was du auf dem Computer änderst, ist etwa zwei Sekunden später auf dem Server – und umgekehrt.

### In beide Richtungen oder nur als Sicherung {#backup-only}

Du wählst das für jeden Ordner beim Hinzufügen aus und kannst es später unter **Folders** ändern:

| Was passiert | Keep both the same | Back up only |
| --- | --- | --- |
| Eine Datei ist auf dem Computer neu oder geändert | Sie geht an den Server | Sie geht an den Server, und die alte bleibt in ihren [Versionen](/use/undo#old-versions) |
| Eine Datei wird auf dem Computer gelöscht | Sie kommt in den Papierkorb auf dem Server | Sie bleibt auf dem Server |
| Eine Datei ist auf dem Server neu oder geändert | Sie kommt auf den Computer | Sie kommt nicht |
| Eine Datei wird auf dem Server gelöscht | Sie wird auch auf dem Computer entfernt | Sie bleibt auf dem Computer und wird erst wieder gesendet, wenn du sie änderst |

Die dritte Möglichkeit, **Back up into the vault**, findest du [weiter unten](#into-the-vault).

Wenn du das änderst, wird nichts gelöscht. Wenn du zu **Keep both the same** zurückwechselst, kommt alles, was nur auf dem Server ist, auch auf den Computer.

### Nur bestimmte Ordner oder Dateien {#only-some}

Unter **Folders** kannst du Unterordner auslassen: Sie bleiben auf dem Server und brauchen hier keinen Platz.

Unter **Files to sync** (oder **Files to back up**) wählst du für jeden Ordner aus, welche Dateien mitgehen:

- **Only what I choose**: nur Fotos, Videos, Musik oder Dokumente, oder Dateien nach ihrer Dateiendung, zum Beispiel `mp3, flac`.
- **All but what I choose**: alles außer diesen, zum Beispiel `iso, zip`.
- **Hidden files**: Schalte es aus, und Dateien wie `.env` oder `.git` bleiben, wo sie sind.

Dadurch wird nie eine Datei gelöscht. Eine Datei, die nicht mehr synchronisiert wird, bleibt auf dem Computer und auf dem Server, und Änderungen an ihr gehen nicht mehr von einem zum anderen.

**Files on demand** (Linux) zeigt jede Datei an und lädt sie herunter, wenn du sie öffnest. Es braucht `fuse3`. Schalte es ein, wenn du einen Ordner hinzufügst, oder später unter **Folders**.

### In den Tresor {#into-the-vault}

Du kannst einen Ordner in deinem [Tresor](/use/vault) sichern. Dort kann nicht einmal der Server ihn lesen. Wähle beim Hinzufügen des Ordners **Back up into the vault** und
gib einmal dein Tresorpasswort ein. Danach läuft die Sicherung automatisch, auch wenn der Tresor gesperrt ist.

- Dein Computer verschlüsselt jede Datei vor dem Senden. Er speichert weder das Passwort noch einen Schlüssel, der den Tresor öffnet. Er kann den Inhalt des Tresors nicht lesen.
- **Die Dateien auf deinem Computer bleiben, wie sie sind.** Wer den Computer benutzt, kann sie lesen. Wenn dein Computer verloren gehen oder gestohlen werden könnte, verschlüssele auch seine Festplatte.
- Was du auf dem Computer löschst oder umbenennst, bleibt im Tresor. Änderst du eine Datei, behält der Tresor die neuere Version.
- Was du im Tresor löschst, kommt nicht von selbst zurück. Löschst du dort alle Dateien eines Ordners, werden sie alle erneut gesichert.
- Computer verloren? Öffne den Tresor im Browser oder in der App und entferne den Computer unter **Geräte** aus der Liste.

Ein Ordner, den du schon synchronisierst oder sicherst, wird dadurch nicht in den Tresor verschoben. Beende zuerst die Synchronisierung für diesen Ordner, füge ihn mit **Back up into the vault** erneut hinzu und lösche die unverschlüsselte Kopie
vom Server und aus seinem Papierkorb.

## Schreibtisch, Dokumente und Bilder {#own-folders}

**Diesen Computer sichern**, auf der ersten Seite und unter **Ordner**, hält diese drei sofort auf deinem Server. Sie bleiben, wo sie sind. Auf dem Server liegen sie
in einem Ordner, der nach dem Computer benannt ist. Sie werden nur gesichert. Was du auf dem Computer löschst, bleibt also auf dem Server. Wähle **Keep both the same**, wenn du es anders möchtest. Hast du auch den gesamten Inhalt von **Meine Dateien** auf diesem Computer? Dann wird der nach dem Computer benannte Ordner dort ausgelassen, damit du auf dem Computer nichts doppelt hast. Ordner, die OneDrive verwaltet, bleiben außen vor, ebenso die Mediatheken von Fotos, Musik und TV auf einem Mac.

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
- Ein Paket für Linux kommt mit den Updates deines Systems, wenn du [das Repository](#repository) hinzugefügt hast.
- Unter Windows, auf einem Mac und bei einem Paket ohne das Repository öffnet **Download** die Seite der Version. Installiere die neue wie die erste.

## Entfernen {#remove-it}

Unter Windows: **Einstellungen → Apps → Installierte Apps → KeptBox → Deinstallieren**.

Auf einem Mac: Schalte in den Einstellungen **Mit dem Computer starten** und **Wie eine Festplatte anzeigen** aus, beende KeptBox aus der Menüleiste und verschiebe es von Programme in den Papierkorb.

Unter Linux: `sudo apt remove keptbox-desktop`, `sudo dnf remove keptbox-desktop`, `sudo zypper remove keptbox-desktop` oder `sudo pacman -R keptbox-desktop`. Lösche die AppImage. Deine synchronisierten Ordner bleiben, wie sie sind, auf dem Computer und auf dem Server. Die Einstellungen liegen in `~/.config/KeptBox`, unter Windows in `%AppData%\KeptBox`, auf einem Mac in
`~/Library/Application Support/KeptBox`.
