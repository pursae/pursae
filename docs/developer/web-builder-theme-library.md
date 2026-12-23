---
title: Theme library in Pursae Web Builder
description: Import a ready-made full-site theme (header, footer, every page template, demo pages and menus) from the editor's Items panel, and make a library theme importable.
weight: 892
section: built-in-plugins
---

The **theme library** offers the themes of the theme market (the same packages as Appearance › Add Themes ›
Library, served by Pursae Manager) as ready-made designs for [Pursae Web Builder](web-builder.md). Open the
editor, switch to **Studio**, then **Items › Components › Browse theme library**. The market itself is
unchanged: the same theme can still be installed as a classic package theme.

## Importing a theme

There are two ways in, with the same gallery and the same import:

- **Web Builder › Theme Library** in the admin menu (needs `edit_theme_options`). The screen embeds the
  gallery in a frame (`themes?page=web-builder-library`; the frame document is `&frame=1`). The frame loads
  the editor bundle in library mode (`window.__WEB_BUILDER_LIBRARY__`, `builder/host/library-main.tsx`)
  because the browser draws and publishes every imported template (contract §4); the bundle's page reset
  is why it lives in a frame of its own. Links in the result leave the frame (`<base target="_top">`).
- the **Browse theme library** card in the editor's Items panel.

Pick a theme, read what it contains and press **Import theme**. One import creates:

- the Theme Builder [templates](web-builder-theme-builder.md): a Site Layout (the header and the footer
  around every page, contract §11.13), Front Page, Single Post, Single Page, Archive, Search Results and 404
  Page, each with display conditions;
- the theme's demo pages (for example "Our promise" and "Contact"), published, plus their images in the Media
  Library;
- the theme's menus, assigned to the Primary and Footer menu locations of Hello Pursae.

When the site already has published templates of the same types, the dialog asks:

| Choice | Result |
|--------|--------|
| **Replace them** | the theme's templates go live; yours are *disabled* (drafts, never deleted) and stay in the Theme Builder. A theme's Site Layout also disables your published Header and Footer templates, since it draws both regions |
| **Keep both** | the theme's templates are saved as drafts; nothing changes on the site until you publish them (no menus) |

Your posts, pages, categories, users and settings are never touched. Importing the same theme again is
idempotent: it finds its own templates and pages (post meta `_wb_theme`, `_wb_theme_key`) and updates them
instead of making copies; images already in the Media Library are reused. Shop pages of Pursae Commerce
(product, cart, checkout) use the store's own views unless a Single Product or Product Archive template
exists (the library themes do not ship one yet); the theme designs the header, footer and the pages around
them.

Needs `edit_theme_options`, plus `edit_pages` and `publish_pages` for the demo pages.

### Finding and previewing a theme

The gallery has a search field, a category filter, **Favorites** (the star on a card) and **Recently used**; both
lists are kept per user (`pursae-builder:theme-favorites`, `pursae-builder:theme-recent` in `web-builder/v2/prefs`).

**Preview** draws every template and demo page of the theme at desktop, tablet or phone width before anything is
imported. `GET themes/{slug}/preview` answers the theme's documents, checked without raw HTML; the browser draws them
with the editor's renderer, inside the theme's site layout. The demo images come from
`/wp-admin/themes?page=web-builder-library&media={slug}/{id}`, which serves only images the theme's demo lists. Menus
and post lists are empty in the preview.

### Choosing parts, updates and requirements

Each template and demo page has a checkbox, and so do the menus. A template that is left out is neither imported nor
replaced on the site.

Imported parts remember the theme version (`_wb_theme_version`). When the library has a newer one the card says
**Update available**; importing the parts again with **Replace** puts the new design over the old one, including your
own changes to those parts, and the dialog says so. A theme whose `requires_core` is newer than this Pursae cannot be
imported (409 `wb_theme_requires`).

## How an import runs

The front-end snapshot of a design is drawn by the editor in the browser (contract §4), so an import is a short
conversation:

1. `POST /web-builder/v2/themes/{slug}/import` `{mode: "replace" | "keep", pages: bool, parts?: {templates: [key], pages: [key]}}` (without `parts`: everything): the server imports the
   demo images and creates (or updates) the templates and pages as **drafts** with their docs. It answers
   `{mode, templates: [{id, key, type, title, rev}], pages: […], kept: […], media}`. A failure trashes what
   the call created. Importing the theme again leaves a demo page the owner edited since the last import
   as it is and lists it under `kept` (finish records each page's revision for this); the menus still
   link it.
2. The editor fetches each doc, draws it and publishes it through the ordinary publish route (`status:
   publish`; templates are skipped in *keep* mode).
3. `POST /web-builder/v2/themes/{slug}/finish` `{mode, templates: [ids], pages: [ids]}`: only posts of this
   theme that are published count. In *replace* mode the other published templates of the same types are set
   to draft; the demo menus are created and assigned; the template index and Pursae Cache are purged
   (`wbTemplatesChanged`). `broken: [{title, edit, links}]` lists the imported pages and templates whose
   buttons and links lead to an address of this site that answers "page not found" (at most 80 addresses are
   tried), and the finished screen shows them with a link to the editor.

Until step 3 the old templates stay live, so a stopped import changes nothing visible; running it again resumes.
Pursae MCP's `web_builder_import_theme_kit {slug, mode}` runs the same three steps without a browser: step 2
publishes each doc with `serverRender` (the editor's renderer inside the server, [contract §4.1](web-builder-contract.md)).
`GET /web-builder/v2/themes` lists the cards (`slug, name, description, screenshot, templates, pages, menus,
images, store, imported`) and `existing`, the number of published templates per type. All three routes need
the `X-WB-Api` handshake and the nonce like the other routes.

## Making a library theme importable

Add `"web_builder": "web-builder/parts.json"` to the package's `theme.json` and ship that file
(format `web-builder-theme`, version 1):

```json
{
  "format": "web-builder-theme", "version": 1,
  "templates": [
    {"key": "layout", "type": "layout", "title": "Site layout", "conditions": ["include/general"], "priority": 0, "doc": {"site": {}, "sections": []}}
  ],
  "pages": [
    {"key": "about", "slug": "about", "title": "Our promise", "doc": {}, "page": {"layout": "site"}}
  ]
}
```

- `doc` is a builder `DocState` (contract §8.1), validated like a publish. Strings `{{media:<id>}}` are replaced
  by the URL of the demo image with that id (`demo/demo.json` › `media`).
- Menus and images come from the package's `demo/demo.json` (`menus` for locations `primary` / `footer`, `media`):
  the market's demo import and the builder import share them.
- `type` is any template type except `single`; `key` is `a-z0-9-` and unique; conditions follow contract §11.3.
- Ship the header and footer as one `layout` template: the header's sections, one `slot` section (where the
  page goes), then the footer's. While a site-wide layout is live the editor's Site parts list shows it in place
  of Header and Footer, and activation does not add ready-made ones beside it.
- Bind the header and footer to the menus (`menu: "primary"`, `logoSource: "site"`) and use the dynamic widgets
  and loops for content, so one theme fits any site.
- The five builder themes (Kite & Crayon, Good Boy Supply, Fernwood, Guild Hall, Study Circle) are generated with the editor's own
  factories: `cd builder && npm run gen:themes` rewrites `library/themes/<slug>/web-builder/parts.json`.
  Bump the theme's `version` when you change the file.
- The ten site themes (Olive & Ember, Morning Crumb, Harbor & Vale Law, Clearwater Dental, Northbound Studio,
  Still Frame, Summit Week, Quiet Mat, Atelier Line, Taskline) are written whole from data: one spec per theme in
  `builder/test/gen/sitethemes/<slug>.ts` (palette, fonts, the design of every section, the copy, the demo
  pages and menus) and `builder/test/gen/sitethemes.gen.ts` makes the package: `theme.json`, the classic
  templates and `style.css` with the self-hosted fonts, `demo/demo.json`, `readme.md` and
  `web-builder/parts.json`. `SITE_THEME=<slug> npm run gen:themes` writes one theme.
  - The pictures are original SVG drawings in `sitethemes/art/<slug>/<id>.svg`;
    `node test/gen/sitethemes/render-art.mjs <slug>` renders them to `demo/images/<slug>-<id>.jpg`.
  - The generator fails when a field still holds the design library's sample (remote photos, placeholder
    names), when a `{{media:…}}` names no picture of the theme, and when the slug is a theme the repository
    already has. Fields the chosen design does not show are left out of the package.
  - `assets/screenshot.png` is the front page after a real import: import the theme on a local site, then
    `node test/gen/sitethemes/shoot.mjs <slug> <site URL>`.
  - A new theme is listed in `library/embed.go`.
- The quality gate. The generators refuse a palette whose text does not read (WCAG AA, 4.5:1) with the
  colours the builder actually uses: grey secondary text on the light bands, 82% white on the brand band,
  the brand colour as eyebrow and link text. Every page opens with a hero, the only section that writes an h1.
  On a live local site, `test/gen/sitethemes/audit.mjs` imports each theme and opens its front page, the
  pages its menu links, a search and a missing page at 1280 and 390 pixels wide. It reports text contrast
  against the colour behind it, pictures that do not load or have no alt, links, buttons and form fields
  without a name, the h1, a page wider than the screen, empty sections, the design library's sample text,
  console errors and failed requests, and fails on any of them (a skipped heading level is a warning):
  `WB_LOGIN_CMD='wpgo user login-link admin' node test/gen/sitethemes/audit.mjs http://localhost:8080 /tmp/audit fernwood …`.
  Turn Pursae Forum on first for the forum themes: their menus link the forum.

The package validator checks the manifest key (a `.json` file under `web-builder/`); the parts file is checked
when the theme is listed in the editor, and a theme whose file is invalid shows its error on its card.
