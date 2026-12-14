# Working on KeptBox

Your files and photos on your own server: a Go server (single binary, SQLite or PostgreSQL), a SvelteKit web app, a Flutter app for
Android, and a desktop client in Go (ADR 0033). Read README.md and docs/adr/ before changing behaviour: the decision records say why
things are the way they are. These notes are for people and AI assistants alike.

## Ground rules

1. **Never lose user data.** Code that deletes, moves or overwrites files needs tests, including failure cases. Removals only after the
   database commit; renames never overwrite (`Drive.rename`, `RENAME_NOREPLACE`); disk paths below `files/` go through
   `drive/safefs.go`, never plain `os` calls. The scanner's safety rules (ADR 0004) stay.
2. **Small steps, each verified.** Never delete or weaken a test to make it pass.
3. **Security-sensitive code** (auth, sessions, share links, uploads through links, anything parsing untrusted files) gets adversarial
   tests: try to break it. Where it matters, prove the test works by breaking the code on purpose once, then restore it.
4. **Migrations are append-only.** Never edit one in `server/internal/migrate/migrations/`; add `000N_name.sql`.
5. **The docs go with the code**: `api/openapi.yaml` (must pass Redocly lint), the documentation in `site/`, and a decision record for
   anything significant.
6. **Be honest in notes and commit messages**: what is tested, what is not, what is known to be missing.

## Checks

`tools/check.sh` runs all of them and ends with 0 only if every one passed; `tools/check.sh server web` runs some. tools/README.md says
what each needs: Go, Node.js with pnpm, podman or Docker for PostgreSQL, Playwright's Chromium, and Flutter with the Android SDK.

## Conventions

- Go: standard library first (net/http mux, slog). Errors carry plain messages meant for people; `api/errors.go` maps them to status
  codes and stable codes.
- Web: Svelte 5 runes, SvelteKit 3 (config in `vite.config.ts`, imports via `#lib/...` with explicit `.ts` extensions). Design tokens in
  `src/app.css`: neutral greys, one accent, no gradients or decorative effects. UI text goes through `t()`
  (`#lib/i18n/index.svelte.ts`) with the English text as the key. After adding, changing or removing a text run
  `python3 tools/i18n/texts.py` (ADR 0051); e2e/i18n.spec.ts fails if the list is not up to date.
- App: the same texts, through `t()` in `mobile/lib/i18n.dart`; those only the app has are in `mobile/i18n/`.
