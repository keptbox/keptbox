# Die Android-App

<Shot phone name="phone-home" alt="Die Startseite der App: freier Speicherplatz, die neuesten Fotos und Dateien" />

## Installieren {#install-it}

Die App braucht Android 7.0 oder neuer.

<p class="buttons">
<a class="kb-button big brand" href="https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.apk">Für Android herunterladen</a>
</p>

Öffne die Datei auf deinem Telefon. Android fragt einmal nach, ob du Installationen aus deinem Browser erlauben willst: Erlaube es. Auf einem Computer: [scanne den Code](/download) mit deinem Telefon.

[Obtainium](https://github.com/ImranR98/Obtainium) kann sie ebenfalls installieren und aktuell halten. Die App meldet sich außerdem selbst, sobald eine neue Version da ist.

## Anmelden {#sign-in}

Gib die Adresse deines Servers, deinen Benutzernamen und dein Passwort ein. Die Adresse ist dieselbe, die du im Browser
öffnest, mit `https://`, falls eingerichtet. Ist die Adresse nicht verschlüsselt, warnt dich die App: zu Hause in
Ordnung, unterwegs nicht.

## Zu Hause und unterwegs {#at-home-and-away}

Zu Hause erreicht das Telefon den Server direkt, was viel schneller ist. Oben unter *Einstellungen* kannst du beide
Adressen angeben: die im Heimnetz, zum Beispiel `http://192.168.1.20:8080`, und die für unterwegs. Mit *Automatisch*
nutzt die App die Heimadresse, wann immer es geht. Vorher muss der Server dort beweisen, dass er deiner ist – so meldet
sich die App in einem fremden Netzwerk nicht an einem fremden Rechner an.

Ist dein Server nur über [Tailscale](https://tailscale.com) erreichbar, aktiviere auf derselben Seite **Tailscale bei Bedarf einschalten**.
Antwortet der Server beim Öffnen von KeptBox nicht, bittet die App Tailscale, die Verbindung herzustellen. Sobald sie steht,
macht KeptBox von selbst weiter. KeptBox schaltet Tailscale nie aus. Für diese Funktion brauchst du die Tailscale-App auf deinem Telefon.

## Mehr in der App {#more-in-the-app}

- **Auf diesem Telefon** (*Einstellungen*): Dateien, die auf dem Telefon liegen und sich auch ohne Verbindung öffnen lassen.
- **App sperren** (*Einstellungen → Sicherheit*): fragt beim Öffnen nach deinem Fingerabdruck oder der Displaysperre.
- **Startseite** (*Einstellungen → Darstellung*): Wähle, was die App beim Öffnen zeigt. Zur Wahl stehen „Start“, „Meine Dateien“, alle Fotos und Videos,
  nur Fotos, nur Videos, Alben oder Musik. Ein Punkt bei „Start“ in der Leiste zeigt dir, dass dort etwas auf dich wartet.
- **Stil** und **Start** (*Einstellungen → Darstellung*): wie die App aussieht, welche Dateisymbole du verwenden möchtest (Buchstaben oder Bildzeichen) und was die Startseite zeigt.
- **Protokolle** (*Einstellungen*): was die App getan hat, falls eine Sicherung oder ein Upload nicht wie erwartet klappt.
