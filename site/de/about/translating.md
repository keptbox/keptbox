# Beim Übersetzen helfen

KeptBox spricht zehn Sprachen: Englisch, Türkisch, Spanisch, Deutsch, Französisch, Portugiesisch, Chinesisch, Japanisch, Russisch und Arabisch. Abgesehen vom Englischen und dem Türkischen der App wurden die Übersetzungen maschinell erstellt. Wenn sich in deiner Sprache etwas holprig liest, kannst genau du das in Ordnung bringen – ganz ohne Programmieren.

## Ein Satz auf dieser Website {#a-sentence-on-this-site}

Öffne die Seite in deiner Sprache und wähle ganz unten **Änderung für diese Seite vorschlagen**. GitHub öffnet den Text. Ändere ihn und schicke ihn mit der grünen Schaltfläche ab.

## Die Web-App und die Android-App {#the-web-app-and-the-android-app}

Ihre Texte stehen in Dateien mit einer Zeile pro Text – links das Englische, rechts deine Sprache:

```json
"Move to trash": "In den Papierkorb",
```

- [Die Web-App und die Texte, die beide Apps teilen](https://github.com/keptbox/keptbox/tree/main/web/src/lib/i18n)
- [Die Texte, die nur die Android-App hat](https://github.com/keptbox/keptbox/tree/main/mobile/i18n)

Lass alles in geschweiften Klammern stehen, wie `{n}` oder `{name}`: Dort werden Zahlen und Namen eingesetzt. Halte einen Text ungefähr so lang wie das englische Original, damit er auf seine Schaltfläche passt.

## Eine neue Sprache {#a-new-language}

[Eröffne ein Issue](https://github.com/keptbox/keptbox/issues) und sag Bescheid, welche. Wir bereiten die Dateien vor, und du übersetzt.
