---
title: Hello Pursae and the Theme Builder
description: The bundled blank theme of Pursae Web Builder, and how Theme Builder templates replace a theme's header, content and footer.
weight: 80
section: themes
---

**Hello Pursae** (`hello-pursae`) is a bundled Go theme made for
[Pursae Web Builder](../web-builder.md): a blank canvas whose header, footer, single, archive,
search and 404 views are designed in the builder's **Theme Builder**
([guide](../web-builder-theme-builder.md)). Without templates it is a plain, usable theme on its
own: a minimal header, the content and a footer.

## What it offers

| | |
|---|---|
| Menu locations | `primary` (Primary Menu), `footer` (Footer Menu) |
| Supports | `custom-logo`, `title-tag`, `post-thumbnails`, `menus`, `html5`, `align-wide`, `responsive-embeds`, `editor-styles`, `automatic-feed-links` |
| Files | `web/themes/hello-pursae/templates/header.html`, `pages.html`, `content.html`; `assets/style.css` (a few KB), `editor-style.css`, `screenshot.png` |
| Code | `internal/server/theme_hellopursae.go` |
| Body classes | `hello-pursae`, plus `wb-site` when at least one Theme Builder part renders |

Store pages (shop, product, cart, checkout, account) print their content like any page, as in
Twenty Twenty-Five.

## When it becomes active

Activating Pursae Web Builder switches the site to Hello Pursae and stores the previous theme in
`web_builder_previous_theme`; deactivating the plugin switches back while the site is still on
Hello Pursae (the default theme when the previous one is gone). If the user picked another theme in
between, nothing changes. Sites that had the builder on before Hello Pursae existed get a one-time
"Switch to Hello Pursae" notice instead of a silent switch. Appearance › Themes can activate it at
any time like any theme.

## How templates replace the theme's output

Theme Builder templates are used **only while Hello Pursae is the active theme** (or the theme
being previewed). The check is on the slug, so a theme package or another bundled theme never
receives template parts: there, builder pages keep the full-page canvas
([contract §10](../web-builder-contract.md#10-front-end-page-for-reference)) and templates are
ignored.

For each request the core picks the templates by their display conditions and hands the finished
markup to the theme in `.Data.wb` (`wbThemePartsView`):

| Field | What | Without it |
|-------|------|------------|
| `.Data.wb.Header` | the header template (or the top region of the site layout), filled | Hello Pursae's header: custom logo or site title, tagline, the `primary` menu |
| `.Data.wb.Main` | the page's own builder design, else the matching Single Post, Single Page, Single, Front Page, Archive, Search Results or 404 template, filled | the theme's default view (the post, the loop with pagination, the 404 message) |
| `.Data.wb.HasMain` | `Main` carries its own `<main>` landmark | — |
| `.Data.wb.Canvas` | a builder page set to canvas: print no header and no footer (neither part nor default) | — |
| `.Data.wb.NoHeader`, `.Data.wb.NoFooter` | the page chose no header / footer (`PageSettings.header` / `footer` = `none`), or the site layout that fills the page has nothing above / below its slot: print neither that part nor its default | — |
| `.Data.wb.HeaderClass` | the site layout's header region settings: `wb-part-sticky`, `wb-part-overlay`, added to the header wrapper's classes | — |
| `.Data.wb.Footer` | the footer template (or the bottom region of the site layout), filled | the `footer` menu, copyright and privacy link |

`.Data.wb` is absent when the plugin is off; then every view prints the theme's own markup. The
templates wrap each part:

```html
{{define "site-header"}}{{$wb := .Data.wb}}{{if and $wb (or $wb.Canvas $wb.NoHeader)}}{{else if and $wb $wb.Header}}<div class="wb-part wb-part-header">{{$wb.Header}}</div>{{else}}<header id="site-header" class="site-header">…</header>{{end}}{{end}}

{{define "main-open"}}{{$wb := .Data.wb}}{{if and $wb $wb.Main}}{{if $wb.HasMain}}<div id="content" class="site-main wb-main-part">{{else}}<main id="content" class="site-main wb-main-part">{{end}}{{else}}<main id="content" class="site-main">{{end}}{{end}}
```

so the page always has exactly one `<main>` and the skip link's `#content` target. A builder page
set to **This page only (canvas)** gets no header or footer part: only its own document is printed
between Hello Pursae's `<head>` and the footer hooks.

The core, not the theme, does the rest: it merges the fonts of all parts, prints each part's CSS
as `<style id="wb-css-<post id>">`, adds the builder's base CSS and the runtime script once (see
[below](#two-stylesheets-on-one-page)), adds
**Edit Header / Edit Template / Edit Footer** to the admin bar, and tags the cached page so a
template change or a post save refreshes it. `wp_head`, body classes, the admin bar and every
plugin's head and footer output work as on any theme.

## Two stylesheets on one page

The builder's base CSS (`/wp-content/web-builder/site/wb.<hash>.css`) starts with a reset of the
whole document: no margins, no heading sizes, no list marks, bare inputs and buttons. That is right
for a page made of builder parts only, and such a page links that file.

Every other page has content the builder did not make: a post, an archive, a form, the search
results or the 404 page between a header and a footer template, the theme's own header above a
builder page, an imported design, or a popup on any of them. Those pages link
`wb-parts.<hash>.css`, a copy the server derives from the same file on first use
(`webbuilder_partscss.go`, `webbuilder.ScopeCSS`). Each selector of the copy ends with
`:where(.wb-page, .wb-page *, .wb-popup, …)`, so its rules reach only the builder's own markup.
`:where()` adds no specificity and the cascade layers stay, so a part looks the same with either
file.

**A design's header and footer on other pages.** An HTML design imported with its header and footer
as templates shows them on every page, and its CSS (`header{…}`, `.grid{…}`, `body{…}`) was written
for the design's own pages. On those it loads as it is. On every other page (a builder page, a post, the
search results, another design) the parts sit in `<div data-wb-design="…">`, an element without a
box, and bring copies of their CSS that reach only their own markup (`webbuilder_designscope.go`,
`webbuilder.ScopeMarkup`): `<style>` elements in place, a kit's stylesheets as
`…/style.css?v=3&wb-scope=1`, served scoped by the uploads route. The font, colors and custom
properties of the design's `html` and `body` rules go to the part, and so do their classes. A
stylesheet on another host cannot be scoped and still reaches the whole page, so upload it with the
design. The other way round, a design's page under a header, footer or popup made in the builder
loads its CSS with a guard that passes those parts by (`wb-scope=page`).

Hello Pursae's stylesheet sits in the lowest cascade layer (`hello-pursae`): inside a part the
builder's rules win, outside of it the theme's are the only ones. It sets posts, pages, archives,
comments and search in a column of 840 px like the block editor's canvas; store and forum pages
keep the width of 1140 px, and wide and full-width blocks leave the column.

## Editing Hello Pursae

The templates can be changed in Appearance › Theme File Editor like any bundled theme
([file editor](file-editor.md)); keep the `.Data.wb` branches, or the Theme Builder parts no
longer show. To change the look of a site built with the Theme Builder, edit the templates in the
builder rather than the theme.
