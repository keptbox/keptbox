# ADR 0050: The documentation site

Status: accepted · 2026-12-07

## Context

The first release needs a documentation site. The install guide was one long file, and nothing
told a person how to use KeptBox after installing it.

## Decision

- **VitePress, in `site/`**, for GitHub Pages at https://keptbox.github.io/keptbox/. Search runs in the reader's browser, the font is
  in the site, and a page asks nothing of anyone else.
- **The install guide is written once.** `docs/install.md` stays the whole guide on one page; the site's pages take their parts from it by
  `#region` marks. Its links between sections become links between pages. A mark that is missing stops the build, as VitePress
  itself would quietly take the whole file.
- **Every link, heading and picture is checked after each build** (`site/check.mjs`), also links to files of the repository. The build is part of
  `tools/check.sh` and of CI.
- **Pictures come from the promo library**, in light and dark, made by a script that refuses a page with a home folder's path on it.
- **Published by hand**, as the Docker image is: a workflow that someone has to start.
- **English first.** Other languages when the texts have settled (the same day: ADR 0051).

VitePress 1.6 asks for Vite 5, whose last version has known flaws in its development server. Vite 6 is put in its place
(`site/pnpm-workspace.yaml`); `pnpm audit` is clean with it.

## Found while writing it

- *Update now* was offered under the systemd unit, where it could only fail: the program belongs to root and the service cannot write
  beside it. The server now tries whether it can, and shows the command where it cannot.
- Going back with `--restore-database` as root leaves a database that belongs to root. The guide now gives it back to the service.
- The threat model said that previews use no outside programs, which ADR 0038 and 0041 had changed.

## Not tested here

The workflow itself, and the site at its real address: nothing is published yet.

## The first page, and being found (2026-12-07, later)

The owner found the first page flat and the warnings frightening, and wants people who do not read guides to get in as well.

- **The first page has the film's look** (`Home.vue`, `home.css`): photos in the dark and one blue light, the same in both themes. Its words are in the
  page's front matter, so that each language has its own. The film is in the site, in a size for the web (7 MB, and 6 MB upright for phones); nothing of it is fetched
  before a click, and no other service is asked.
- **No "alpha" and "experimental" boxes.** The pages say what is tested and how, and lead to the forms for problems and ideas. That no outside party has
  audited KeptBox stays written, once, on the pages on security and on the vault, in SECURITY.md and in the README.
- **An AI as the guide** (`start/ai.md`): a question to copy, or to open in an assistant. It sends the assistant to `install.txt`, which the build makes from the same
  pages, with directions: one step at a time, never ask for a password, never delete without asking. `llms.txt` and `llms-full.txt` have the whole site.
- **Search engines**: a site map, one address for each page with its languages, descriptions, a picture for links, and what KeptBox is as data (schema.org).
  A page says for whom KeptBox is an alternative to Nextcloud, and for whom it is not.
- **The app's file is called `KeptBox.apk` in every release**, so `releases/latest/download/KeptBox.apk` is always the newest. The code to scan leads there.
- **CasaOS and ZimaOS**: `deploy/casaos/docker-compose.yml`, to paste today and to offer to their store once the image is public. With its settings the image was started in
  Podman; a real CasaOS has not been tried.

Not tried: an assistant reading `install.txt` (it has no address yet), and the search engines.
