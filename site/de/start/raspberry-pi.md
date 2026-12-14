# Auf einem Raspberry Pi

Ein Raspberry Pi 4 oder neuer ist ein gutes Zuhause für KeptBox: klein, leise und sparsam im Dauerbetrieb. Verwende ein
**64-Bit**-System: `uname -m` muss `aarch64` ausgeben.

::: tip Neu
Die Version für den Pi lief bisher im Emulator, aber noch nicht auf vielen echten Geräten. Wenn auf deinem etwas nicht
funktioniert, [sag uns bitte Bescheid](https://github.com/keptbox/keptbox/issues).
:::

1. **Schließe eine Festplatte an** und nutze sie für deine Dateien. Eine Speicherkarte ist klein und nutzt sich ab; eine
   USB-Festplatte oder SSD ist besser. Unter [Welche Festplatte](/start/disk) steht, welches Dateisystem sich eignet und
   wie du sie beim Start einbindest.
2. **Installiere KeptBox** [mit Docker](/start/docker) – das ist auf einem Pi am einfachsten – oder
   [ohne Docker](/start/linux), mit der Datei, die auf `linux-arm64` endet.
3. Ohne Docker brauchen Gesichter in Fotos sowie Vorschaubilder von Videos und PDFs ein paar Systempakete:

   ```sh
   sudo apt install ffmpeg poppler-utils python3-opencv
   ```

   Starte KeptBox danach neu.

Wenn KeptBox zum ersten Mal eine große Fotosammlung einliest, hat ein Pi eine Weile zu tun. Du kannst KeptBox
währenddessen weiter nutzen.
