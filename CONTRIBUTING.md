# Contributing

Thanks for your interest! The most helpful contributions are
[reports](https://github.com/keptbox/keptbox/issues/new/choose) of real problems and real needs.

## Ground rules

- **Never lose user data.** Any change that deletes, moves or overwrites files needs tests,
  including failure cases (crash mid-operation, full disk, network drop).
- **Migrations are append-only.** Never edit a migration that has been released; add a new one.
  `server/internal/migrate` explains the guarantees.
- **No new required services.** Anything beyond the single binary must be optional.
- **The API contract comes first.** Change `api/openapi.yaml` in the same pull request as the server.
- Keep the UI within the design system (`/design` in the web app): neutral colours, one accent,
  no gradients or decorative effects.

## Translating

No programming is needed. The words of the web app are in `web/src/lib/i18n/`, those only the Android app has in `mobile/i18n/`:
a JSON file for each language, the English on the left and the translation on the right. The documentation is in `site/`, with a folder for each language.
Change a file on GitHub and open a pull request, or [read how](https://keptbox.github.io/keptbox/about/translating).

- Keep what is in braces (`{n}`, `{name}`), and about the length of the English.
- A text you are not sure of: leave it out. It is then shown in English.
- `mobile/assets/i18n` is a copy and is made by `python3 tools/i18n/texts.py`. Do not change it by hand.
  The desktop program has a copy of the server's messages too: `KEPT_UPDATE=1 go test -run ServersMessages ./cmd/keptbox-desktop`, in `server/`.

## Before you open a pull request

```sh
make test
```

The first pull request asks you to sign the [CLA](CLA.md) through a bot comment.
