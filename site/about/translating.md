# Help translate

KeptBox speaks ten languages: English, Turkish, Spanish, German, French, Portuguese, Chinese, Japanese, Russian and Arabic. Apart from English and the Turkish of the app,
a machine made the translations. If something reads oddly in your language, you are the person who can put it right, and no programming is needed.

## A sentence on this site

Open the page in your language and choose **Suggest a change to this page** at its foot. GitHub opens the text. Change it, and send it with the green button.

## The web app and the Android app

Their words are in files with a line for each text, the English on the left and yours on the right:

```json
"Move to trash": "In den Papierkorb",
```

- [The web app and the words both apps share](https://github.com/keptbox/keptbox/tree/main/web/src/lib/i18n)
- [The words only the Android app has](https://github.com/keptbox/keptbox/tree/main/mobile/i18n)

Leave what is in braces as it is, such as `{n}` or `{name}`: numbers and names go there. Keep a text about as long as the English, so that it fits its button.

## A new language

[Open an issue](https://github.com/keptbox/keptbox/issues) and say which. We prepare the files, and you translate.
