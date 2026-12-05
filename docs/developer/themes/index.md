---
title: Themes overview
description: Bundled Go themes versus theme packages, and what a theme can control.
weight: 10
section: themes
---

Pursae renders the site with Go `html/template` files. A theme is a set of those templates
plus assets, a description of the widget areas, menu locations and Customizer options it offers,
and the styles and scripts it loads. There are two kinds:

| | Bundled Go themes | Theme packages |
|---|---|---|
| Examples | Twenty Sixteen, Twenty Seventeen, Twenty Twenty, Twenty Twenty-One, Twenty Twenty-Five, Classic, Hello Pursae | anything you upload |
| Where | compiled into the binary (`web/themes/<slug>/` + a `theme_<slug>.go`) | `<data>/themes/<slug>/` (`PURSAE_THEMES_DIR`) |
| `functions.php` equivalent | Go code: a `*Theme` registered at start-up with hooks for `wp_head`, body classes, template data | `theme.json`: everything a Go theme registers in code, declared as data |
| Install | ship with Pursae | Appearance › Themes › Add Theme › Upload, or from the [marketplace](../hub/marketplace.md) |
| Code | yes (Go, reviewed with the core) | no Go code, but templates, CSS, images **and JavaScript that runs on the site**. Not signed; verified by SHA-256 |

This section is about **theme packages**: what you write to make a theme for Pursae.
The bundled themes (Twenty Twenty-Five, Twenty Twenty-Four, Twenty Twenty-Three) are block themes that render
from their block templates (`web/themes/<slug>/block-templates`); `examples/themes/starter` is the reference for a
package theme written with Go templates.

## What a theme controls

- the markup of every page kind: index, single, page, archive, search, 404 and the parts header,
  footer, sidebar, comments ([templates](templates.md));
- its stylesheets and scripts, editor styles and preloaded fonts ([styles and scripts](styles-and-scripts.md));
- widget areas and menu locations;
- Customizer sections and settings with live preview ([customizer](customizer.md));
- what the block editor knows about it: colour palette, wide alignment, supports
  ([block editor support](block-editor-support.md));
- how Pursae Forum looks: the forum page wrapper, the forum's colour tokens and any forum view
  ([forum themes](forum.md)).

## What the core does for every theme

The core builds the whole page model — the document title, `wp_head()` output, body classes,
the loop, pagination, comments, menus, widget areas, the admin bar — and the theme decides how
to print it. A theme never queries the database or sanitises input; it formats data the core
already prepared. Templates read only the site's **public** settings (`setting`, `settingStr`, …
answer the zero value for anything else, see [templates](templates.md#functions)).

That does not make a package harmless: its templates may print inline scripts and its `scripts[]`
run on every page of the site, in the visitors' and the logged-in administrators' browsers, with
the access any script on the site has. Themes are not signed (the Library and the installer only
check the SHA-256 the Manager lists), so **install only themes you trust**, from the Library or an
author you know. Live Preview runs the previewed theme in a sandboxed frame (an opaque origin,
without your login), so previewing an untrusted theme is safe; installing it is not.

## Pursae Web Builder pages and templates

A page published from Pursae Web Builder is served as a canvas document without the theme's
header, footer and stylesheet; while the plugin is off, or after the page was edited outside the
builder, the theme renders the page's content as usual ([Pursae Web Builder](../web-builder.md),
[contract](../web-builder-contract.md) section 10).

The builder's **Theme Builder** goes further: header, footer, single, archive, search and 404
templates designed in the builder replace the theme's own output — but only on the bundled
**Hello Pursae** theme, which the plugin activates when it is switched on
([Hello Pursae and the Theme Builder](hello-pursae.md)). A theme package needs nothing for the
builder and cannot receive Theme Builder parts: there are no builder templates, theme parts or kits
in the package format.

## Pursae Forum

Every Pursae Forum view (forums, topics, profiles, login, sign-up) renders inside the active theme,
so any theme shows the forum. A theme made for it declares `supports: {"pursae-forum": true}`, wraps
the views in `templates/forum.html`, sets the `--pf-*` tokens and may replace any view with
`templates/forum/<view>.html` ([forum themes](forum.md)).

## Editing on a live site

Appearance › **Theme File Editor** edits any theme's templates and CSS in place; saves are
validated and rolled back on error ([file editor](file-editor.md)).

Prefer designing in the builder over writing templates? See [themes with Pursae Web Builder](builder-themes.md).
To share a finished package, see [sharing your theme](publishing.md).

Start with [your first theme](your-first-theme.md).
