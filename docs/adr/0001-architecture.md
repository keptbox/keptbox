# ADR 0001: Overall architecture

Status: accepted · 2026-11-05

## Context

Self-hosters leave Nextcloud and ownCloud because of resource use, required companion services,
fragile upgrades and unreliable sync. Seafile is fast but stores files in an opaque format.
KeptBox must be easy to install, cheap to run and safe to upgrade, and the files must remain
the user's.

## Decision

- **Server: Go, one static binary** (`kept`). The web app is compiled into it with `go:embed`.
  Heavy jobs such as transcoding can run in a second process of the same binary (`kept worker`).
- **Database: SQLite by default** (pure-Go driver, WAL), PostgreSQL optional later. No Redis: the
  job queue is a table.
- **Storage: plain files.** The current version of each file lives at
  `files/<user>/<path>` exactly as named. Versions, trash and thumbnails live under `.kept/`.
  A watcher (fsnotify plus a periodic reconcile) picks up changes made outside KeptBox.
  Optional S3-compatible backends (the user's own B2/R2/S3) key objects by node ID.
- **Clients share one Rust core** for sync, transfers and crypto. Desktop uses Tauri. Mobile uses
  Flutter with the core through bindings. The web app uses the crypto compiled to WASM. Every
  platform gets the same sync behaviour and the same bugs fixed once.
- **Web app: SvelteKit (Svelte 5) SPA + Tailwind**, built with the static adapter.
- **API: `api/openapi.yaml` is the contract.** Clients are generated from it.
- **Migrations** are numbered SQL files applied at startup. Upgrades work from any earlier
  version, a backup is taken first, and the server refuses to run on a newer schema.

## Consequences

- Two main languages (Go and Rust), plus Dart for mobile UI. The Go server stays approachable for
  contributors. The Rust core earns its cost by removing per-platform sync implementations.
- Plain-file storage means block-level dedup is not available for the current version, and moving
  a folder moves real files. This is the price of "your files stay yours".
- Names are unique per folder case-insensitively (see 0003), which Linux users may notice.
