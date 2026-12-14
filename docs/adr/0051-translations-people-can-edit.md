# ADR 0051: Translations people can edit

Status: accepted · 2026-12-07

## Context

People should be able to add and correct languages once the project is public, also through a site made for that. The
translations were in TypeScript and Dart files, which such sites cannot read. And every language had to have every text, so
new texts were copied in English: in eight languages two thirds of the texts were English and looked translated.

## Decision

- **Plain JSON, the English text as the key**: `web/src/lib/i18n/*.json` for the web app and all both apps share,
  `mobile/i18n/*.json` for the texts only the Android app has. `en.json` in each is the list of texts translators work from.
- **A text a language does not have is left out**, and shown in English. So what is missing can be seen, by people and by such a site.
- **One tool**, `tools/i18n/texts.py`, finds the texts in the code, updates both lists, drops what is gone, and copies the web app's catalogues into the
  Android app.
- **Tests**: the lists have every text and no other; no language has a text that is not there, an empty one, or other variables than the
  English; the copies are up to date.
- **The documentation site** has a folder for each language, with the install guide as `_install.md`. Headings keep the addresses they have in English.
  `site/translated.json` keeps which English each page was made from, so `tools/i18n/site.py` can say what is out of date.
- **Weblate** is the site for it: it is free software, hosts public free projects without cost, and reads this format. It needs the public repository,
  so it is set up after the first release, by the owner's account:

  | | Web app | Android app |
  |---|---|---|
  | File mask | `web/src/lib/i18n/*.json` | `mobile/i18n/*.json` |
  | Monolingual base language file | `web/src/lib/i18n/en.json` | `mobile/i18n/en.json` |
  | File format | JSON file | JSON file |

  Its changes come as pull requests, through the same checks as any other. After one, `texts.py` brings the Android app's copies up to date: until then
  its test fails, on purpose. The desktop program's copy of the server's messages is the same:
  `KEPT_UPDATE=1 go test -run ServersMessages ./cmd/keptbox-desktop`, in `server/`.

## Where the translations come from

English and Turkish are the project's. The other eight were made by a machine (Gemini, through the owner's Antigravity), from texts with rules and the words already
there. A program checked that code, links, headings and variables are the same as in English; nobody who speaks the languages has read them
all. The site says so, and how to correct them.

## Read from the right

VitePress is made for languages read from the left. Its own advice is another package that doubles every style. Here twenty lines in `config.mts` turn its left
and right into start and end while building, which mean the same as before in the other nine languages. Commands in a sentence are always shown from the
left: without that, `./data` was shown as `data/.` in Arabic.
