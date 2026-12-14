# Aider à traduire

KeptBox parle dix langues : anglais, turc, espagnol, allemand, français, portugais, chinois, japonais, russe et arabe. Hormis l'anglais et le turc de l'application,
les traductions ont été faites par une machine. Si une tournure sonne étrangement dans votre langue, vous pouvez la corriger, sans aucune connaissance en programmation.

## Une phrase sur ce site {#a-sentence-on-this-site}

Ouvrez la page dans votre langue et choisissez **Proposer une modification de cette page** en bas de page. GitHub ouvre le texte. Modifiez-le, puis envoyez-le avec le bouton vert.

## L'application web et l'application Android {#the-web-app-and-the-android-app}

Leurs textes se trouvent dans des fichiers contenant une ligne par libellé, l'anglais à gauche et votre langue à droite :

```json
"Move to trash": "In den Papierkorb",
```

- [L'application web et les textes partagés par les deux applications](https://github.com/keptbox/keptbox/tree/main/web/src/lib/i18n)
- [Les textes propres à l'application Android](https://github.com/keptbox/keptbox/tree/main/mobile/i18n)

Laissez intact ce qui se trouve entre accolades, comme `{n}` ou `{name}` : c'est là que vont les nombres et les noms. Gardez une longueur proche de l'anglais afin que le texte tienne dans son bouton.

## Une nouvelle langue {#a-new-language}

[Ouvrez un ticket](https://github.com/keptbox/keptbox/issues) en indiquant laquelle. Nous préparons les fichiers, et vous traduisez.
