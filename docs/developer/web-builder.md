---
title: Pursae Web Builder
description: The built-in visual page builder — how editing and publishing work, the Theme Builder and Hello Pursae, where the data lives, the web-builder/v2 REST API, how the editor is built, and what it does not do yet.
weight: 890
section: built-in-plugins
---

Pursae Web Builder is a section-based visual page builder that ships inside the binary as a
built-in plugin (slug `golementor`, option `native_golementor`). The editor is a React app built
from [`github.com/pursae/Builder`](https://github.com/pursae/Builder); visitors never load React:
a published page is a static HTML/CSS snapshot with a small optional script. With the
**Theme Builder** it also designs the site's header, footer and content templates, shown by the
bundled **Hello Pursae** theme ([user guide](web-builder-theme-builder.md)). The field-by-field
specification is the [integration contract](web-builder-contract.md); this page is the overview.

## For site owners

### Switching it on

It is **off on a fresh install**, offered under Plugins › Add Plugin › Pursae.
Plugins › Add Plugin › Pursae › Pursae Web Builder › **Activate** turns it on and switches the site to **Hello Pursae**,
the blank theme the Theme Builder designs on; the theme it leaves is remembered
(`web_builder_previous_theme`) and a notice on the Dashboard, Plugins and Themes screens offers
**Switch back**. **Deactivate** puts that theme back (or the default theme when it is gone) while
the site is still on Hello Pursae; if you picked another theme in between, it stays (leaving Hello Pursae
forgets the remembered theme, so choosing Hello Pursae again later is your own choice and stays too). Sites that had
the plugin on before the Theme Builder existed are not switched: they get a one-time **Switch to
Hello Pursae** notice instead ([upgrading](getting-started/upgrading.md#release-notes)). The first
activation opens **Web Builder › Get Started**, where **Set it up step by step** is an optional setup (see
[below](#setup-step-by-step)). While the plugin is off there are no menu entries, "Edit with" links, routes,
assets or front-end output, and built pages show their readable fallback inside the theme.

**Web Builder › Settings** (`manage_options`) picks the post types the builder edits — pages and
posts by default; Theme Builder templates are always editable by users with `edit_theme_options` —
and lists the pages whose published markup came from an older renderer
("Regenerate pages"; each one is refreshed by opening it in the builder and publishing again).

### Setup step by step

**Web Builder › Get Started › Set it up step by step** (`webbuilder_setup.go`) can be left at any step and opened again:

1. **Name and style**: site name, tagline, logo, and, when ticked, the site style (main color, fonts, corners).
2. **Design**: the [Theme Library](web-builder-theme-library.md), or a blank page.
3. **Header, footer and pages**: which site parts are ready, a draft or missing, with a link to each, and short
   explanations of the Theme Builder, dynamic content, ready-made pages and widgets.

Only the fields you change are saved. Posts, pages, menus and templates stay as they are; importing a theme asks before
it replaces a template.

### Design library

**Design library** in the editor has section designs and, under **Ready-made pages**, twenty whole pages (About,
Services, Team, Contact, Careers, Pricing, landing pages, Event, Portfolio, Case study, FAQ, Support, Coming soon,
Maintenance and more). A page is made of section designs, so it takes the site's colors and fonts. **Replace the page
content** keeps the header and footer; **Add below the content** keeps everything. Both can be undone.

- Desktop, tablet and phone previews, and a large preview of a design or a whole page.
- **Favorites** and **Recently used**, kept per user.
- **Save this page as a template** keeps the open page under **Your page templates**. It is stored with the saved
  sections (`web-builder/v2/library`), as a container marked `savedPage` with one section per cell, and is available on
  every page. Header and footer are not part of it.

The Coming soon and Maintenance pages are designs only: they do not close the site to visitors.

### Tabs, conditions and list layouts

- **Tabs.** A Flexbox or Grid container has **Show the cells as tabs** (Layout tab). Each cell becomes a tab with its
  own **Tab name**; put a container in a cell for more than one element, or for tabs inside a tab. Without JavaScript
  every panel shows, one under the other.
- **Show only when.** The Advanced tab of a section or container can show it only when a custom field has a value, is
  empty, equals, contains, or is greater or less than a value, or when the post has a featured image or categories, or
  the archive a description. The site checks it for the post being viewed; in a container of a post card, for each
  post. The hidden part is not in the page's HTML at all. The editor always shows it.
- **Post list layouts.** The post list section (loop) has **Grid**, **List**, **Carousel** and **Timeline**.
- **Widgets**: icon box (with hover effects), toggle, logo carousel, content carousel and breadcrumbs. Breadcrumbs
  follow Pursae SEO's names and primary category, and the store's own trail on store pages.
- **Reuse.** A post list with its card can be saved to **Your sections** like any section, and used in every template.

Archives of public Pursae Custom Fields taxonomies answer at `/<taxonomy slug>/<term>/` (with paging and feeds), use the
Archive template, and match its display conditions. A published page at the same address keeps it.

### Editing flow

1. Open a page with **Edit with Pursae Web Builder**: the button in the block editor's toolbar or
   under the classic editor's title (a new or changed post is saved first), the row action on the
   Pages/Posts list, **Add New** followed by that button, or the toolbar node on the site. A built
   page is marked "Pursae Web Builder" in the list. The editor URL is
   `/wp-admin/post?post={id}&action=web-builder`; it needs `edit_post`, refuses trashed posts and
   takes the WordPress post lock (another user's live lock is shown, and can be taken over).
2. Build the page from sections — navigation, hero, banner, features, media, steps, quote, FAQ,
   call to action, footer, text, image, form, layout and custom — or a saved section from the
   library, and switch between desktop, tablet and mobile views. Images come from the Media
   Library (uploads go through `/wp/v2/media`); Google Fonts are downloaded once and served from
   the site.
   A click on a widget adds that one element: into the selected container cell (after it when the cell is
   filled), into a new one-cell container when nothing is selected. A form field goes into the selected
   custom form, else it starts a new one. Whole sections (FAQ, pricing, call to action …) are under **Ready
   blocks** and **Components**. The panel says where the next element goes.
3. Changes **autosave** every few seconds as your own draft. The live page is untouched; reopening
   the editor offers the draft when it is newer than what is published.
4. **Publish** renders the page in the browser, sends the document plus the snapshot to the
   server, and the server validates and sanitizes both. Users who may not publish get **Pending
   Review** instead. If someone else published in the meantime the editor shows a conflict instead
   of overwriting it.
5. Every publish is also a core revision, and the server keeps the builder document of each one
   (REST `revisions`). **Revisions** in the editor's menu lists them; restoring one writes it as
   your draft to review and publish.
6. **Sample photos** of ready-made sections come from Unsplash. Publishing downloads the ones a page uses
   once into `uploads/web-builder/photos/` and the page shows those copies, so visitors never load
   anything from Unsplash. If Unsplash cannot be reached the page is published all the same and the hourly
   job `wb_photos` tries again; the same job brings the photos of pages published by older versions.
7. **Preview** (`?preview=true`) shows your own draft, drawn on the server, with a line on top that says
   so; without a newer draft it shows the last published snapshot.

**Imported designs (code pages).** A page imported 1:1 as code sections opens in the element editor,
whose canvas is the published page: in **Live** mode the design's own scripts run (three.js / WebGL
scenes, theme toggles, sliders, script-drawn content), the **Interact** button (or holding Alt / ⌥)
sends clicks to the design to try them, and edits change the running page without reloading it. The
first time, the editor asks whether to run the design's scripts with your admin access — **Always for
this design** (remembered for you, revocable from the bottom bar), **This session only** or **Not now**
(Safe mode: nothing runs; the only mode for users without `unfiltered_html`). In **Basic** mode a code
section is a set of named blocks (headings, texts, buttons, links, images, repeated cards) with their
fields, never HTML; in **Studio** the navigator names every element (Menu, Slider, 3D / Canvas …) and
**Edit code** changes the selected element's own markup. Details:
[code sections › Editing](web-builder-code-sections.md#editing).

Editing a built page somewhere else (block or classic editor, Quick Edit, REST) **detaches** it: the
site then shows that edited content inside the theme, and the builder warns "Edited outside the
builder" with two choices — publish again from the builder (discarding the outside edits) or leave
the page to the other editor.

**Search everything** (Cmd / Ctrl + K) finds sections of the page, every widget, the rows of the builder
menu (Site settings, Revisions, Schedule publish, Light mode …) and settings, also by other names: "photo"
finds Image, "carousel" finds Slider, and accents do not matter. The editor opens in the mode (Simple or
Studio) you used last; the choice is kept per user (`mode`).

**On a phone** (narrower than 768 px) the page and the panel take turns, with a switch at the bottom of the
screen; the page switcher, the edit history and Publish stay in the top bar. The page starts at phone width, where style changes apply to phones
only, as the switch says; **Desktop** next to it shows the wide page. The structure panel, the list of
site parts and dragging are for larger screens.

The editor UI is English; Turkish is included, picked from the user's language. Other languages
follow later.

### Site settings

While the builder is on, the Customizer is hidden (Appearance menu, toolbar, Dashboard panel;
`/wp-admin/customize` and every "Customize" button lead to Web Builder › Theme Builder). Its
settings are managed in the editor: open the **Pursae Web Builder** menu in the top bar and choose
**Site settings**. The dialog edits the site title and tagline, the logo (when the theme supports
one), the site icon, what the homepage shows (latest posts or a static page and the posts page) and
Additional CSS. Values are validated and stored exactly like the Customizer does, so switching the
builder off shows the same settings there. Needs `edit_theme_options`. Menus and widgets are still
managed under Appearance. REST: [contract §3.6](web-builder-contract.md).

### Theme Builder

**Web Builder › Theme Builder** (`edit_theme_options`) lists the site's templates: Header, Footer,
Single Post, Single Page, Single (a custom post type), Front Page, Archive, Search Results and 404
Page. A template is a builder document like a page, designed with **dynamic widgets** (site logo,
title, menu, search form, post title, content, featured image, post info, terms, author box,
comments, archive title, pagination…) and **post loops** (a card designed once and repeated for
the request's posts, a custom query or related posts). The editor draws them with the site's real
content, picked with **Preview as**. **Display conditions** (include/exclude rules from "Entire
Site" down to one entry, term or author) choose one template per place and request; the most
specific rule wins, then the priority. Published = active, draft = disabled.

While Hello Pursae is the active theme every front-end page is assembled from three parts: the
header template, the main content (the page's own builder design, else the matching main
template, else the theme's default) and the footer template; a place without a template shows
Hello Pursae's minimal header, content or footer. A builder page chooses **Header & footer: Site
templates** or **This page only (canvas)** in its page settings. With any other theme templates
are not used and pages keep the canvas below.

The [Theme Builder guide](web-builder-theme-builder.md) shows how to design each template and
gives condition examples; the rules are in [contract §11](web-builder-contract.md#11-theme-builder).

### What visitors get

With Hello Pursae, a page is the theme's document with the header, main and footer parts above;
each part's CSS is inlined as its own `<style>`, fonts and runtime features are merged, and the
runtime loads once. With any other theme a published page is a canvas document: no theme header,
footer or stylesheet. Either way SEO, analytics, cookie-consent and plugin heads are kept. The
page CSS is inlined up to 24 KiB (a cached file above that), fonts are local `@font-face`, images
go through the core image filters (sizes, `srcset`, lazy loading). The runtime (`runtime.<hash>.js`, under 8 KB gzipped) is loaded only when
the page uses menus, FAQ/accordions, tabs, dismissible bars, forms, motion or embeds, and the
content is readable with JavaScript off. Builder pages are cached by Pursae Cache and purged on
publish; publishing, disabling or trashing a template, or changing its conditions, purges the whole
cache, and pages with post loops are purged whenever a public post is saved.

Dynamic widgets and loops are placeholders in the published snapshot; the server fills them on each
request from the data the page already computed (escaped text, HTML only from the core's own
generators, URL attributes scheme-checked), so a published template never needs republishing when
posts, menus or the logo change.

Forms post to the site itself (`web-builder/v2/forms/{page}/{section}`): the fields come from the
stored page, not the request; a honeypot, a minimum fill time, a per-IP rate limit and the Pursae
Contact Form captcha (when one is configured) filter spam, and the message goes to the site's admin
e-mail through the core mailer.

Everywhere else — REST `content.rendered`, Pursae Headless, feeds, search, sitemaps, exports, and
the theme when the plugin is off or the page is detached — the page is the readable fallback HTML
the server generates from the document into `posts.content`.

### Popups

A template of type `popup` (Web Builder › Theme Builder (Advanced) › Add New › Popup) is a modal dialog. Its display
conditions pick the pages exactly like any template, but several popups can match one page (up to five
are printed, best match first). **Popup Settings** in the template's row actions (also
`GET/PUT web-builder/v2/templates/{id}/popup`) set:

| Setting | Values |
|---------|--------|
| Opens | page load (after a delay), scroll depth, exit intent (the pointer leaves through the top; touch screens use the delay), click on `#id` / `.class` |
| Shown | every page view, once per session, once per visitor, again after N days; raise **Version** to show it again to everyone |
| Layout | a window (center, top or bottom), a panel sliding in from the left or the right, full screen, or a notification in the corner |
| Look | width, entrance animation (none, fade, slide, zoom; never for visitors who prefer reduced motion), close on backdrop click, no close button (Esc always works, and the button stays when nothing else visible closes the popup) |
| Cookie banner | wait until the visitor has answered the Pursae Cookie banner (while Pursae Cookie is on) |

The markup is the same for every visitor, so Pursae Cache keeps serving the page: the dialog is
printed hidden before `</body>` with one inline script, and the visitor's choice is kept in the browser
(`localStorage` / `sessionStorage`, key `wb-popup:<id>`), not in a cookie. The dialog traps focus, closes
on Esc and gives focus back; a notification is not modal, so it takes no focus and the page stays usable. A click trigger always opens the popup. While previewing a popup
(`?wb_template_preview=<id>`) only that popup shows, at once.

A link can open a popup too: the link field of a button lists the published popups and stores
`#wb-popup-<id>`. A page with such a link prints the popup even when its display conditions name other
pages (up to five more, in the order of the links); there it opens only from the link. A popup published
with the place **Only from a button or link** has no display condition at all. A link to a popup that is
not published does nothing, and the field says so.

### Design tokens

Variables for your own CSS and for the color and font fields. Ready-made sections do not read them: their
color is the design's brand color (**Studio › Globals**, see Site style). While `primary` has no value of its
own, `--wb-color-primary` is the site style's brand color, so a site has one brand color and not two.

Settings › Web Builder › Design tokens (and `tokens` in `web-builder/v2/site-settings`) define five
colours (`primary`, `secondary`, `accent`, `text`, `background`) and two fonts (`heading`, `body`) as CSS
custom properties on `:root` (`--wb-color-primary`, `--wb-font-heading`, …) in one
`<style id="wb-tokens">` of every page with builder parts. Published snapshots are static, so a snapshot
or a part's CSS that reads `var(--wb-color-primary)` follows a change at once, without publishing the
pages again. Values are validated (hex, `rgb()/hsl()` functions, CSS colour names; plain font-family
lists). A value that is none is refused with the name of its field: the REST route answers **400**
`rest_invalid_param` and stores nothing of the request, the settings screen keeps the old value of that
field and saves the others, and the editor says so before it sends anything.

The editor's **Site settings** adds more groups to the same tokens (`palette`, `values`, `breakpoints`):

| Group | Variables |
|---|---|
| Color palette (up to 24 own colours) | `--wb-color-<name>` |
| Text sizes, spacing, widths | `--wb-text-sm…2xl`, `--wb-space-xs…xl`, `--wb-size-narrow / content / wide` |
| Corner radius, shadows | `--wb-radius-sm / md / lg`, `--wb-shadow-sm / md / lg` |
| All headings, paragraphs, links, buttons | `--wb-h-*`, `--wb-p-*`, `--wb-a-*`, `--wb-btn-*`: applied to every page |
| Breakpoints | the widest tablet (768 to 1439) and mobile (390 to 767) |

A colour field has a link button that follows a site colour instead of storing a copy; the value field of a style
suggests the tokens that fit its property. An element's own style wins over a global one. The heading size factor,
weight, line height and letter spacing are read by snapshots published from this version on (publish an older page
again, or use Regenerate pages); every other group applies at once. Recolouring an uploaded SVG needs a fixed colour.

### Site style

The Site Editor's global styles: one brand colour, font pair, heading and body fonts and corner style for
the whole site. In the editor, **Items › Globals › Site style**:

- **Save as site style** (administrators, `edit_theme_options`) stores this design's colours, fonts and
  corners as the site style; the design then follows it.
- **Follow the site style** switches a page or template to the site style (or back to its own look).
  New pages and templates start with the site style once one is saved. Changing a colour, font or
  corner of a design that follows the style gives it its own look again.

Published pages are static HTML, so a design that follows the style shows a new style once it is
published again: after saving, the editor says how many pages and templates are waiting, and
Settings › Web Builder › Regenerate pages lists them and publishes them all with one button. The
design tokens (below) stay the way to reach the site's colours and fonts from custom CSS and code
sections without publishing again.

### Menus and custom fields

A navigation section bound to a menu location, and the **Menu** widget, show sub-menus as drop-downs:
a top-level item with sub-items opens a list of them on hover or keyboard focus, in the section's own
colours, with the third level indented in it; in the mobile menu (and a Menu widget laid out as a
column) the sub-items sit indented under their parent. Pages published before this release keep the
flat list until they are published again. Footers list the menu flat.

A plain `data-wb-menu-loc` list (code widgets, older snapshots) repeats its card per menu item, depth
first: each sub-menu item follows its parent (three levels). The link of a sub-item gets the class
`wb-menu-d1` / `wb-menu-d2`, a parent's link `has-children`, so a card template can indent or fold them
(`wb-tokens` indents the two levels).

`data-wb-slot="post.field"` with `data-wb-field="<field name>"` prints a Pursae Custom Fields value of the
post (text, escaped; lists are joined with a comma); `post.field-url` sets `href` (or `src` on an
`<img>`) from a URL, link or image field. Hidden fields (`_name`), unset fields, password-protected
posts and a site with Pursae Custom Fields off print nothing.

In the editor the **Custom field** widget (Post group) inserts these slots: pick the field, show it as text,
formatted text, an image, a link or a button, with a text before, after, or for an empty field.

### Content widgets

Any layout cell can hold a dual-colour heading, a dual button, a team, a counter, a circle progress, a star
rating, share buttons, a before / after photo, a table of contents, a flip box or a data table. Their
settings live in the cell and publish as plain markup. The counter, the before / after handle, the table of
contents and the share links use the page runtime, which loads only on pages that need it; without
JavaScript the number and both photos still show, and the table of contents stays hidden.

Widgets of active plugins are listed in the same panel under their own category; see
[Web Builder widgets](plugins/admin-ui.md#web-builder-widgets).

### Store widgets

**Products** and **Archive products** can design their card: choose its parts (photo, sale badge, category, title,
rating, price, stock, short description, button, wishlist and compare) and their order, and show the products as a
grid, a list or a carousel. Without a design they use the store's own card.

**Product filters** (product archives) shows the store's filters in the order you choose: active filters, search,
categories, price, attributes, rating and availability (`?stock_status=instock`). **Account menu**, **My account**
(the whole account, on the My account page only) and **Wishlist** (a link with the number of products, or the list)
complete the set.

### Custom forms

The **Custom form** design has a field editor: text, email, phone, web address, number, date, long text, lists,
single and several choices, consent and newsletter boxes, and file uploads. Each field can be required, half
width, carry help text and its own error message, and be shown only while an earlier field matches. The server
checks every value against the stored page, so a hidden field is never required or kept. Files (8 MB per message
in all) are checked by name and content and attached to the notification email; the submissions list keeps their
names only. The allowed types and the size limit are printed under a file field.

A message that looks like spam (sent within two seconds of opening the page, a filled hidden field, or a word from
Settings › Discussion › Disallowed Comment Keys) is answered like any other, but it goes to Settings › Web Builder › Form submissions ›
**Suspicious** with the reason, and no email, webhook or mailing list gets it. **Not spam** moves it to the
messages and sends what was held back; attached files are not kept. Suspicious messages are deleted after 30
days. A message with missing or wrong fields always gets its errors, however fast it was sent. With storing
switched off, a message that was only fast is mailed with "(suspicious)" in the subject; webhooks and mailing
lists still do not get it.

When the server refuses a message, the published page writes under each field what is wrong with it (the field's own
error message, else a text for the reason in the page's language) and ties the text to the field with
`aria-describedby`.

**After sending** in every form section sets its recipients, messages and the page to open. A Pursae Commerce
product ID there sends the visitor to the checkout with that product in the cart.

**Mailing list** adds the sender to Mailchimp, Brevo, MailerLite or HubSpot, with the key and list from Settings ›
Web Builder. If the form has a newsletter box, only visitors who tick it are added. Mailchimp sends new contacts
its own confirmation email. The calls run in the job queue; no custom field values are sent, only the email
address, name, phone and company.

### Form webhooks

Settings › Web Builder › **Webhook URLs** (one per line, up to 10) receive every accepted form as JSON:

```json
{"event": "form.submitted", "page_id": 5, "page_url": "…", "section_id": "…", "form_title": "…",
 "submission_id": 12, "submitted_at": "2026-12-22T10:00:00Z", "posted_data": {"email": "…"}}
```

Deliveries run in the job queue, are retried with backoff and reach public addresses only. With a **Webhook
secret** each request carries `X-Pursae-Signature: sha256=<hex HMAC-SHA256(body, secret)>`. The visitor's IP
address is not sent. Personal data exports and erasures cover the deliveries.

### Regenerating pages

Settings › Web Builder › Regenerate pages lists how many pages were published by an older renderer (or
imported from a WordPress export without markup) and publishes them all again with one button: the
editor's renderer runs in a frame of that screen, page after page, keeping each page's status (and the editors' unpublished drafts of it), with a
progress bar and the pages that failed. The work list is `GET web-builder/v2/outdated?after=<id>&limit=<n>`
(no cap). Only the browser can draw a snapshot, so the tab has to stay open until it is done.

### Limits

Not in the builder (yet):

- **AI** — the upstream AI assistant, AI images and site cloning are stubbed out of the build; no
  AI request leaves the site. The design for a server-side proxy is in the contract (§9).
- **Forms**: only the Custom form design has a field editor; the others keep their designed fields. There are no
  auto-replies, and a payment goes through the store's checkout, not the form itself.
- The Style tab works per device: in the tablet or phone view a change of size, colour, spacing or alignment is
  stored as that device's local style (`Section.local`), marked in the panel and removable there. The font family,
  icons and the settings of a section or cell have one value for every screen. A text size over 32 px set on the
  desktop shrinks with the page's width until a narrower device gets its own.
- The ready-made layouts change at their own fixed widths: custom breakpoints apply to device styles, classes and
  device visibility.

The builder menu has **Revisions** — restore loads a published version as your draft — **Schedule publish**, and in a popup template **Popup settings**; builder revisions are pruned to the newest 50 per page, Settings › Web Builder › Revisions to keep.

These come back as later features. The previous builder and its data were removed in the release
that introduced this one ([upgrading](getting-started/upgrading.md)).

### Building pages with an AI agent

An AI agent connected through [Pursae MCP](operations/ai-mcp.md#building-sites) (**Connect AI** in the admin menu) builds
the same pages you edit here: it picks sections and designs from the library, writes the copy, publishes
— the server draws the page with the editor's own renderer — and gives you the **Edit with Pursae Web
Builder** link. It can also turn an HTML mock-up into free-form sections. Everything it makes stays
editable by drag and drop, with history and revisions like your own changes; a page it saved as a draft
waits in the editor until you (or it) publish.

### The canvas: screen size, zoom and several layers

The editor lays the page out at a real screen width and shows it scaled (a CSS transform, so line
breaks and breakpoints are those of that screen). The bar at the bottom left picks the desktop screen
(Auto, 1280 × 720 to 2560 × 1440; a dashed line marks where the first screen ends) and the zoom: fit
width, fit the whole page, or a percentage. Cmd / Ctrl with `+`, `-` and `0`, and Cmd / Ctrl + wheel
zoom too. The choice is kept per user (`canvas-view`).

Cmd / Ctrl + A selects every section. In the Structure panel, and on the page, Cmd / Ctrl + click adds
a layer to the selection or takes it out; Shift + click in the panel selects the rows in between.
Hide, Duplicate and Delete then apply to all of them in one undo step. Pages of code sections have the
screen size only: their element editor selects one element at a time.

## For developers

### Code map

| Path | What |
|------|------|
| `internal/webbuilder/` | server-independent pieces: contract types (`contract.go`), doc validation, HTML and CSS sanitizers, fallback HTML, forms, fonts; Theme Builder engine: `dynamic.go` (placeholder fill), `conditions.go` (display conditions) |
| `internal/webbuilder/code.go`, `codeimport.go`, `internal/server/webbuilder_kits.go`, `webbuilder_codeimport.go` | code sections (a design kept as its own markup) and design kits — see [Code sections and design kits](web-builder-code-sections.md) |
| `internal/store/webbuilder.go`, `webbuilder_templates.go` | storage (docs, drafts, revisions, library; templates and their index) |
| `internal/server/webbuilder_*.go` | plugin switch and settings, admin entry points, editor screen, assets, REST, front-end render, forms, hooks (drift, copies, export, cache), redirects of old URLs, one-time upgrade and cleanup |
| `internal/server/webbuilder_templates*.go`, `webbuilder_dynamic_ctx.go`, `webbuilder_theme_front.go`, `webbuilder_slots.go`, `webbuilder_shop.go` | Theme Builder: template index and pick, template REST, editor sample data, front assembly, slot resolver and loops, Commerce and language-switcher slots |
| `internal/server/theme_hellopursae.go`, `web/themes/hello-pursae/` | the Hello Pursae theme |
| `builder/` | Node workspace: `editor/src/` (the editor, vendored from pursae/Builder), `host/` (CMS adapter), `vite/`, `scripts/`, `test/` |
| `web/web-builder/` | the committed build output, embedded in the binary |

### Data model

The page **document** (`doc`, JSON) is the source of truth; everything the browser renders from it
is untrusted. Migration `0027_web_builder.sql` adds:

- `web_builder_docs` — one row per built post: `doc`, `page` settings, the sanitized snapshot
  (`html`, `css`, `fonts`, `features`), `renderer`, the publish counter `rev`, `content_hash` of the
  fallback written to `posts.content`, and `detached`.
- `web_builder_drafts` — per-user autosaves (`post_id`, `user_id`, `base_rev`).
- `web_builder_revisions` — the doc of each publish, keyed by the core `post_revisions` row it was
  created with.
- `web_builder_library` — saved sections.

Theme Builder templates are posts of the non-public type `wb_template` (migration
`0029_web_builder_templates.sql`) with the same docs, drafts and revisions; their type, display
conditions, priority, preview object and starter are post meta (`_wb_template_type`,
`_wb_conditions`, `_wb_priority`, `_wb_preview`, `_wb_starter`). Every template path checks
`edit_theme_options` explicitly — for a non-page type `edit_post` alone would let authors in.

The post itself only gets the marker meta `_web_builder = "1"`. Page settings map to the post:
title, slug, excerpt, and Pursae SEO description and noindex. WXR export carries the doc
(`_web_builder_doc`, `_web_builder_page`), import validates it again; Pursae Multi Language's
"Duplicate content" copies doc and snapshot to the translation; templates are a translated type,
and each language shows the translation of the winning template. WXR carries template meta, and
the ids in conditions are remapped on import (rules whose target was not imported are dropped and
logged).

### Publish = static snapshot

The editor calls the upstream live renderer (`renderStatic`, `builder/editor/src/builder/live/`) and
compiles the Tailwind classes it used. The server then, in one transaction: checks the API version
header, `edit_post`, the post lock and the revision (`baseRev`, else 409); validates the doc
(kinds, sizes, depth, URL schemes); strips html sections and custom CSS for users without
`unfiltered_html`; sanitizes the snapshot HTML (allowlist, one `div.wb-page` root, `data-wb-*`
attributes, restricted iframes) and the CSS (no `@import`, `expression()`, unsafe `url()`); writes
the fallback HTML to `posts.content` (a core revision); upserts the docs row; and purges the page
cache. The response lists what was stripped, and `removed` names the markup taken out for safety
(`<script>`, `onclick`, …), which the editor shows. A link without an address (`#`) is dropped without a report.

### REST: `web-builder/v2`

Cookie + `X-WP-Nonce` (or an Application Password), plus `X-WB-Api: 1` on every editor request
(a mismatch answers 409 so a stale editor reloads). Routes exist only while the plugin is on.

| Route | Purpose |
|-------|---------|
| `GET documents/{id}` | doc, page settings, your newer draft, lock, detached flag |
| `PUT` / `DELETE documents/{id}/autosave` | your draft |
| `POST documents/{id}/publish` | publish (validate, sanitize, store) |
| `POST documents/{id}/lock` | take or refresh the edit lock |
| `GET documents/{id}/revisions[/{rid}]`, `POST …/{rid}/restore` | revisions |
| `GET` / `POST library`, `DELETE library/{id}` | saved sections |
| `GET` / `PUT prefs` | the user's editor preferences |
| `PUT kits/{slug}/trust` | the calling user always runs (or is asked again about) a design kit's scripts in the editor, bound to the kit's installation and executable files, with the page's approved inline code hashes ([code sections](web-builder-code-sections.md#kits-rest)) |
| `POST documents/{id}/live-frame` | renders the editor's code sections as the front end prints them, for the Live canvas frame at the post's own path (kept in memory 15 minutes, at most 24 MB per user and 64 MB in all) |
| `GET fonts/css2` | Google Fonts css2 query answered with local files |
| `POST forms/{id}/{section}` | public form endpoint |
| `GET templates?type=`, `POST templates` | list templates, create a draft template |
| `PUT templates/{id}/conditions` | display conditions and priority |
| `PUT templates/{id}/preview` | the template's preview object, answers the new sample data |
| `GET templates/{id}/conflicts` | other published templates that can show on the same views |
| `GET navigator` | the page switcher list: templates and editable pages/posts with their builder URLs |
| `GET preview-context?object=` | sample data (DynContext) for the editor |

Payloads, status codes and limits: [contract §3](web-builder-contract.md#3-rest-namespace-web-builderv2)
and, for templates, [§11.8](web-builder-contract.md#118-template-rest). The Theme Builder raised
`APIVersion` to 2 (an editor tab opened before the upgrade reloads); `RendererVersion` stayed 1,
because the placeholders only add attributes.

### Building the editor

The dist in `web/web-builder/` is committed, so `go build` and the Docker image need no Node.
Rebuild it after changing `builder/`:

```sh
make builder          # builder/editor + builder/host → vite build → manifest, BUILD.json, fixtures, audit
make builder-watch    # rebuild the editor on change (with `make dev`, which reads web/ live)
make builder-test     # vitest (host), UI string lint, audit of the dist
```

Node 22+ (`builder/.nvmrc`). Commit `web/web-builder/` together with the source change.

**Editor sources.** `builder/editor/src` is the editor itself, edited in place. It was vendored
on 2026-12-18 from `github.com/pursae/Builder` at the commit in `builder/UPSTREAM_SHA`, with the
54 patches that used to live in `builder/patches/` (and were applied on every build) already
applied; their history is in git before that date. Where the former patches put things:

- `0001-host-seam` — the `BuilderHost` interface: load, autosave, publish, media, fonts, exit and
  site URLs go through the host (`builder/host/cms-host.ts`).
- `0002-live-render` — `src/builder/live/`: `renderStatic(doc)` and the vanilla `data-wb-*`
  runtime.
- `0004-i18n` — `t()` with English sources and the Turkish catalog
  ([contract §2.1](web-builder-contract.md#21-editor-ui-language)).
- `0008-dynamic` — dynamic widgets, the loop section, menu/logo binding, starters, the sample
  `DynContext` seam and placeholder output in live mode.
- `0009-template-mode` — template mode driven by the host (`BuilderHost.template()`, top-bar
  controls, `beforePublish`, the page `layout` setting while Hello Pursae is active). The Theme
  Builder dialogs themselves (Display Conditions, Preview as) live in `builder/host/`.
- `0024-basic-seam` — Basic mode shows a code section as named blocks (the elements seam's `Basic`
  panel and `summary` row); the panel is `builder/host/elements/BasicCode.tsx`.

- `0052-field-plugin-widgets` — the custom field widget and the widgets of plugins in the panel.
- `0053-content-widgets` — the content widgets (`dynamic/content.tsx`) and their runtime parts.

The pursae/Builder repository is no longer pulled in; a change there is carried over by hand.
`BUILD.json` records that source commit, `sourceSha256` (a hash of `builder/editor/src` and
`builder/host`) and the API and renderer versions; `TestWebBuilderDistIsCurrent` recomputes the
hash, so a source change committed without `make builder` fails it. An incompatible
change to the static markup or the `data-wb-*` attributes bumps `RendererVersion` (pages then show
up under Regenerate pages; additive attributes do not); an incompatible payload change bumps
`APIVersion`.

The element editor's live canvas (Live / Safe mode, trust, Interact mode) is checked against the
published page by two Playwright harnesses outside `make builder-test`: `builder/test/editor-parity`
and `builder/test/live` (see [Testing the editor](web-builder-code-sections.md#testing-the-editor):
`PW_CHROMIUM` names the Chromium to use).

`builder/test/audit.mjs` fails the build when an AI provider URL or key header shows up in the
bundles, and enforces the size budgets.

### License

The editor is built from `github.com/pursae/Builder`, which has **no LICENSE file yet**. Before the
builder is merged to `main` and shipped, that repository needs a GPL-compatible license (the repo
owner adds it); until then the integration lives on the `web-builder` branch.
