# Der Tresor

Der Tresor ist für die wenigen Dateien gedacht, die niemand sonst lesen soll – nicht einmal die Person, die den Server betreibt. Sie werden in deinem
Browser oder auf deinem Telefon verschlüsselt, bevor sie übertragen werden. Der Server sieht weder ihre Namen noch ihren Inhalt.

<Shot name="vault" alt="Der geöffnete Tresor" />

## Tresor einrichten {#make-one}

1. Öffne **Tresor**. Im Browser brauchst du dafür die `https://`-Adresse deines Servers.
2. Wähle ein Passwort mit mindestens 10 Zeichen. Verwende ein anderes als für dein Konto.
3. **Speichere den Wiederherstellungsschlüssel.** Er wird nur einmal angezeigt und ist dein einziger Zugang, falls du das Passwort vergisst. Bewahre ihn an einem anderen
   Ort als auf diesem Server auf.

Verlierst du sowohl das Passwort als auch den Wiederherstellungsschlüssel, sind die Dateien für immer weg. Niemand kann sie für dich öffnen.

## Den Tresor nutzen {#use-it}

- Der Tresor öffnet sich mit seinem Passwort – oder mit einem Passkey oder deinem Fingerabdruck, sobald du das eingeschaltet hast.
- Fotos und Filme öffnen sich im selben Betrachter wie überall sonst. In der App läuft ein Film auch in einem kleinen Fenster oder im
  Hintergrund, und das Telefon sagt dann nur, dass etwas aus dem Tresor läuft, nicht was.
- **Was du dort löschst, ist weg.** Es landet nicht im Papierkorb, wo es niemand öffnen könnte.
- Wenn du eine Datei hineinverschiebst, wird sie verschlüsselt, und das Original samt seiner Versionen wird gelöscht. Ältere Kopien, etwa in einer Sicherung, bleiben wie sie
  waren: Die Datei ist ab jetzt geschützt, nicht rückwirkend.
- Ein Telefon kann [Ordner in den Tresor sichern](/use/phone-backup), während er gesperrt ist. Auf diese Weise kann es Dateien hinzufügen, aber nicht
  lesen. Geht das Telefon verloren, entferne es aus der Liste unter **Handys**. Steht das Telefon nicht auf der Liste oder ist darauf ein anderer Tresor
  eingerichtet als auf deinem Server, sendet es erst wieder etwas, wenn du den Tresor auf dem Telefon öffnest.
- In der App kannst du festlegen, dass sich der Tresor **nur in der App** öffnen lässt. Ein übernommener Server könnte die Webseite verändern,
  die nach deinem Passwort fragt – die App kommt dagegen nicht vom Server.

## Was der Server trotzdem sieht {#what-the-server-still-sees}

Wie viele Dateien es gibt, wie groß sie sind und wann sie sich geändert haben.

## Wie er geschützt ist {#how-it-is-protected}

Jede Datei hat ihren eigenen Schlüssel und ist mit AES-256-GCM verschlüsselt. Der Schlüssel zu allen öffnet sich nur mit deinem Tresorpasswort (Argon2id) oder deinem Wiederherstellungsschlüssel, und
beide bleiben bei dir. [Das gesamte Konzept](https://github.com/keptbox/keptbox/blob/main/docs/adr/0017-vault.md) und
[unsere eigene Prüfung davon](https://github.com/keptbox/keptbox/blob/main/docs/reviews/2026-11-vault-review.md) sind öffentlich, sodass jede und jeder sie nachlesen kann.

Wie bei allem, was du nicht ersetzen könntest, bewahre eine zweite Kopie von dem auf, was im Tresor liegt.
