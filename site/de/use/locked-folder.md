# Der gesperrte Ordner

Der gesperrte Ordner ist für Fotos und Videos gedacht, die niemand zufällig sehen soll, während er etwas anderes auf deinem Telefon
ansieht. Was darin liegt, wird nirgendwo sonst in KeptBox gezeigt: nicht in Fotos, nicht in der Suche, nicht in Alben.

Es ist ein Schloss, keine Verschlüsselung. Wer den Server betreibt, kann diese Dateien lesen, genau wie deine anderen auch. Für
das, was niemand sonst je lesen darf, gibt es [den Tresor](/use/vault).

## Etwas hineinlegen {#put-something-in}

- **Im gesperrten Ordner selbst:** Drücke oben auf **+** und wähle. Auf dem Telefon kommen sie aus seiner eigenen Galerie, aus KeptBox oder aus
  einem Album von einem der beiden; im Browser aus KeptBox.
- **Auf dem Telefon:** Wähle Fotos oder Videos aus, öffne **⋮** und wähle **In den gesperrten Ordner verschieben**. Es steht auch
  im Menü eines einzelnen Fotos oder einer einzelnen Datei.
- **Im Browser:** Wähle sie in **Fotos** oder in **Meine Dateien** aus und wähle dasselbe.

Du wirst zuerst gefragt, denn es passiert mehr als nur ein Verschieben:

- Sie verlassen ihre Alben, und Links zu ihnen funktionieren nicht mehr. Beides kommt nicht zurück, wenn du sie wieder herausnimmst.
- Deine anderen synchronisierten Geräte entfernen ihre Kopien.
- Auf dem Telefon werden die Kopien in seiner Galerie endgültig gelöscht. Android bittet dich um Erlaubnis. KeptBox stellt zuerst
  sicher, dass der Server genau dieselbe Datei hat; wenn das nicht geht, bleibt die Kopie und du wirst informiert.
- Fotos und Videos, die nur auf diesem Telefon sind, werden nicht hochgeladen. KeptBox verschiebt sie in seinen eigenen Speicher
  auf dem Telefon, den keine Galerie und keine andere App sehen kann. Das braucht keine Verbindung, und du musst nicht warten: Sie
  verlassen den Bildschirm sofort. Bis Android dich gefragt hat, sind sie noch in der Galerie des Telefons.

Wenn du eine andere Kopie desselben Fotos in einem anderen Ordner hast, wird diese nicht gesperrt.

## Öffnen {#open-it}

- **Auf dem Telefon:** das Ordner-Symbol mit einem Schloss oben in **Fotos**, oder **Gesperrter Ordner** in den Einstellungen unter
  Sicherheit. Beim ersten Mal wird dein Kontopasswort abgefragt, danach öffnen dein Fingerabdruck oder die PIN des Telefons den
  Ordner. Ein Telefon ohne Bildschirmsperre kann ihn nicht öffnen.
- **Im Browser:** **Gesperrter Ordner** im Menü, unter **Fotos**, mit deinem Kontopasswort.

Er schließt sich, wenn du ihn verlässt, eine Minute nachdem du die App verlassen hast, und nach etwa zehn Minuten, in denen du nichts
tust. Screenshots sind aus, solange er offen ist, und was auf deinem Server ist, wird nicht auf dem Telefon gespeichert.

Ein Video darin läuft weiter, wenn du die App verlässt, in einem kleinen Fenster oder nur mit Ton. Wenn du das nicht willst,
schalte es im eigenen Menü des Videos aus; die Einstellung für deine anderen Videos zählt hier nicht.

## Sichern, was nur auf deinem Telefon ist {#back-up-what-is-only-on-your-phone}

Die Markierung in der Ecke jedes Fotos zeigt, wo es ist: eine durchgestrichene Wolke heißt nur auf diesem Telefon, eine Wolke
heißt in KeptBox, und ein Pfeil heißt unterwegs dorthin.

**Was nur auf diesem Telefon ist, ist verloren, wenn du KeptBox vom Telefon entfernst, seine Daten löschst oder das Telefon
verlierst.** Um es auch auf deinem Server zu haben, wähle es aus und wähle **Sichern**, oder tippe oben im Ordner auf die Wolke, um
alles auf einmal zu sichern. Es geht direkt in den gesperrten Ordner deines Servers, wo es auch niemand sieht. Die Kopie auf dem
Telefon geht, sobald der Server genau dieselbe Datei hat und du den Ordner verlassen hast.

Ohne Verbindung öffnet sich der gesperrte Ordner weiterhin mit der eigenen Sperre des Telefons und zeigt, was auf diesem Telefon ist. Was auf deinem
Server liegt, kommt von selbst dazu, sobald er erreichbar ist. Wenn du dich abmeldest, bleiben die Fotos auf dem Telefon und sind wieder da, wenn du
dich mit demselben Konto anmeldest.

## Bevor du die App entfernst {#before-you-remove-the-app}

Öffne **Einstellungen** und wähle ganz unten **Bevor du die App entfernst**. Dort steht, was nur auf diesem Telefon ist und mit der App gelöscht
würde. Du kannst es auf deinem Server sichern oder zurück in die Galerie des Telefons legen – dafür brauchst du keine Verbindung. Wenn nichts mehr
übrig ist, steht dort, dass du die App entfernen kannst. Eine neue Version, die über die alte installiert wird, löscht nichts.

## Herausnehmen oder löschen {#take-it-out-or-delete-it}

Wähle aus, was du willst, und wähle **Aus dem gesperrten Ordner herausnehmen**: Jedes geht in den Ordner zurück, in dem es war,
und was nur auf diesem Telefon ist, geht zurück in die Galerie des Telefons.
**Was du dort löschst, ist weg.** Es landet nicht im Papierkorb, wo es gesehen würde.

## Gut zu wissen {#good-to-know}

- Sicherungen deines Servers enthalten diese Dateien auch, in einem Ordner namens „Locked folder“. Was nur auf deinem Telefon
  ist, ist nicht darin.
- Dateien auf [angeschlossenen Festplatten](/run/disks) und Dateien, die andere mit dir geteilt haben, können nicht gesperrt werden.
- Wenn ein Computer den Ordner behält, in dem sie lagen, landen ihre Kopien dort im Papierkorb dieses Computers (`.keptbox/trash` im Ordner).
  Das Programm fragt, ob sie gelöscht werden sollen. Sie werden nicht von selbst gelöscht, und jede nur, wenn dein Server noch genau dieselbe Datei hat.
- Die Speicherübersicht sagt, wie viel Platz der gesperrte Ordner belegt.
