# The documentation site

Made with [VitePress](https://vitepress.dev), for https://keptbox.github.io/keptbox/. Nothing is published by itself: a person starts
the workflow `.github/workflows/site.yml` by hand.

```sh
pnpm install
pnpm dev      # on this computer, with every change at once
pnpm build    # also checks every link, heading and picture (check.mjs)
```

- **The install guide is written once**, in `docs/install.md`. The pages that install, settle and repair take their text from it, by its
  `#region` marks. Change it there. The links between its sections are turned into links between pages in `.vitepress/config.mts`.
- **Pictures** are in `public/shots`, light and dark, made by `shoot.mjs` from a server with the promo library
  (`promo/dataset`), never from a real one.
- Say what the app does today, with the words on its buttons.
- **Other languages** have a folder each (`tr/`, `de/`…) with the same pages, the install guide as `_install.md`, and the words of the menus in
  `.vitepress/locales/`. Links are written as in English (`/start/linux`): the build adds the language. A page's name in the menu is its first heading.
  - A sentence: change it in its file. The end of a heading, `{#…}`, stays: it is the address in every language.
  - Whole pages from a translator: `python3 tools/i18n/site.py take LANGUAGE FOLDER`.
  - Which pages changed in English since they were translated: `python3 tools/i18n/site.py`.
- **Arabic is read from the right.** VitePress's styles say left and right; `config.mts` turns them into start and end while building.
- **The first page** is `.vitepress/theme/Home.vue`, its fading screens `Stage.vue`; its words are under `home:` in each language's `index.md`. The photos, the film and the code to scan are in `public/front`.
- **Texts for AI assistants** (`llms.txt`, `llms-full.txt`, `install.txt`) are made from the English pages by each build, in `config.mts`.
