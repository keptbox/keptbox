# ADR 0013: The name is KeptBox

Status: accepted · 2026-11-06

## Context

The project was called KeptCloud, shortened to "Kept" in the web app. A different project
called Kept already exists on GitHub, and KeptCloud was long. The first logo
and accent colour also looked too much like Kaspersky's.

## Decision

- The product is **KeptBox**, written in full wherever people read it. The short form
  "Kept" is no longer used as a name.
- Names that an installation depends on **stay as they are**: the `kept` binary, the
  `KEPT_*` settings, the `.kept/` folder, the `kept_*` cookies, `kept-*` browser storage
  and the `Kept-*` HTTP headers. Renaming them would mean moving data or breaking existing
  setups and clients, for a name most people never see.
- Released migrations keep their old comments (migrations are append-only). The folder of
  the development repository also keeps its name.
- Passkeys keep working: their relying party ID is the host name, not the product name.
- The WebDAV realm changes to `KeptBox`. Clients that store a password per realm, such as
  KDE's, may ask for it once.

## Not checked

A web search on 2026-11-06 found no project called KeptBox; the nearest is Keepbox, an
iPhone app for children's art. That is not a trademark or domain name check, which has to
be done before publishing.
