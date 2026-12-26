# Teilen

Klicke mit der rechten Maustaste auf eine Datei oder einen Ordner und wähle **Link teilen…**. Im Fenster findest du beides: Links für alle und Personen mit einem
Konto auf deinem Server.

<Shot name="share" alt="Einen Ordner teilen: über einen Link oder mit einer Person auf diesem Server" />

## Über einen Link {#with-a-link}

Alle, die den Link haben, können ihn öffnen – ganz ohne Konto. Du kannst ihn einschränken:

- **Ansehen und herunterladen** oder **Nur Hochladen**: ein Briefkasten, in den andere Dateien legen können, ohne etwas darin zu sehen.
- ein **Ablaufdatum**,
- ein **Passwort**, das du auf einem anderen Weg als den Link weitergibst,
- ein **Download-Limit** oder eine Obergrenze dafür, wie viel hochgeladen werden darf (hochgeladene Dateien belegen deinen Speicherplatz),
- die **Dateitypen**, die andere hochladen dürfen – Fotos und Videos, Musik, Dokumente, nur PDF oder Dateien mit Endungen, die du selbst eingibst, etwa zip und stl.

Änderst du das später, bleibt die Adresse gleich. Deaktivierst du den Link, funktioniert er sofort nicht mehr. **Geteilte Links**
im Menü zeigt alle deine Links und wie oft jeder geöffnet wurde. Deine eigenen Besuche zählen nicht, und es wird nichts darüber aufbewahrt, wer
gekommen ist.

Wenn Dateien über einen Link **Nur Hochladen** kommen, sagt dir KeptBox Bescheid: oben auf der Seite im Web, in der App auf der Startseite und in einer Benachrichtigung. **Öffnen** bringt dich zum Ordner.

Wer den Link bekommt, muss deinen Server erreichen können. Ist er nur in deinem Heimnetz oder in Tailscale erreichbar,
klappt das nicht – siehe [Zugriff von außen](/start/outside).

### Dateien von Leuten, die du nicht kennst {#files-from-people-you-do-not-know}

KeptBox speichert hochgeladene Dateien und führt sie nie aus. Wenn du nur PDF zulässt, prüft KeptBox auch den Inhalt der Datei.
Archive oder Programme, denen jemand die Endung .pdf gegeben hat, lehnt KeptBox ab. Einen Virenscanner ersetzt das aber nicht.
Öffne Dateien von Fremden genauso vorsichtig wie einen E-Mail-Anhang.

## Mit Personen auf deinem Server {#with-people-on-your-server}

Tippe einen Namen ein und klicke auf **Teilen**. Eine Datei können sie ansehen und herunterladen. Bei einem Ordner wählst du zusätzlich aus, ob sie
**hinzufügen**, **bearbeiten** oder **löschen** dürfen. Sie finden alles unter **Mit mir geteilt**. Was sie löschen, landet in deinem Papierkorb, nicht in ihrem –
du kannst es also zurückholen. Was sie hinzufügen, belegt deinen Speicherplatz, nicht ihren.

In der App legt **+** Dinge direkt in Ordnern oder Alben ab, die jemand mit dir teilt – auch ein neues Foto aus der Kamera: Wähle oben im Menü, wohin sie sollen.

## Alben {#albums}

Wenn du Fotos teilen willst, ohne einen ganzen Ordner freizugeben, teile ein [Album](/use/photos#albums).

## Dateien im Tresor {#files-in-the-vault}

Ein Link zu einer Datei im [Tresor](/use/vault) trägt den Schlüssel in dem Teil der Adresse nach dem `#`, den Browser
nicht an den Server senden. Wer den vollständigen Link hat, kann die Datei öffnen.
