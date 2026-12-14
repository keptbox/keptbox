# ADR 0012: HTTP security headers

Status: accepted · 2026-11-05

## Context

KeptBox serves its web app and user files from one origin. Anything a user uploads
that a browser could run as a page on that origin would act with the session of whoever
opens it. ADR 0006 keeps content inert (attachments, `nosniff`, a `sandbox` CSP); the
security review of 2026-11-05 found one path where that was missing (WebDAV `GET`,
ADR 0009), which shows the page policy itself must not allow inline script either.

## Decision

- **Every response:** `X-Content-Type-Options: nosniff`, `X-Frame-Options: SAMEORIGIN`,
  `Referrer-Policy: same-origin` (`no-referrer` and `X-Robots-Tag: noindex, nofollow` on
  `/s/...` and `/api/v1/public/...`, whose URLs hold link tokens).
- **App pages:** `script-src 'self'` plus the SHA-256 hashes of the inline scripts in the
  built `index.html` (the theme script and SvelteKit's bootstrap), computed when the
  server starts (`web.InlineScriptHashes`). No `'unsafe-inline'` for scripts: HTML that
  reaches our origin by some other mistake cannot run inline script. `style-src` keeps
  `'unsafe-inline'` (Svelte sets inline styles; styles cannot run code).
  `frame-ancestors 'self'`, `base-uri 'self'`, `form-action 'self'`.
- **User content** (files, versions, thumbnails, text, archive entries, WebDAV `GET`):
  its own CSP with `sandbox`, and `attachment` unless the type is on the inline list
  (images except SVG, PDF, plain text, audio, video). **PDF is the one exception without
  `sandbox`:** Chrome refuses to show a PDF in a sandboxed document. PDFs are rendered by
  the browser's own viewer, whose scripts do not run in the page's origin; they keep the
  app's CSP.
- **HSTS:** `Strict-Transport-Security: max-age=31536000` whenever the request came over
  HTTPS (directly, through a trusted proxy's `X-Forwarded-Proto`, or at an `https://`
  `KEPT_PUBLIC_URL`; the same rule as the `Secure` cookie flag). Without
  `includeSubDomains`, so other services on the domain are not affected, and not preloaded.
  The cost: that host name cannot go back to plain HTTP for a year in browsers that saw
  it (docs/install.md says so).

## Tests

`TestAppAllowsOnlyItsOwnInlineScripts` hashes the inline scripts of the page the server
actually serves and checks each is allowed and nothing else inline is;
`web.TestScriptHashes`; `TestHSTSOnlyOverHTTPS`; the content-type tests of ADR 0006 and
0009; and `e2e/security.spec.ts` runs the app in Chromium and fails on any CSP violation
(it also checks the inline theme script ran).

## Custom CSS (2026-11-06)

An administrator's stylesheet is served as its own file, `/custom.css`, after the app's
styles. The policy above does not change for it: `style-src` already allows `'self'`, and
its `url()`s and `@import`s stay under `img-src`, `font-src` and `style-src`, so it cannot
load anything from another site. It is shown to everyone, sign-in and share pages
included, and only administrators can set it (at most 64 KiB).
