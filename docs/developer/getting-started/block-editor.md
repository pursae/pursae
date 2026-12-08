---
title: Pursae Editor
description: "A guide to the block editor: blocks and the inserter, the toolbar, the settings sidebar, List View, patterns, publishing and keyboard shortcuts."
weight: 45
section: getting-started
standalone: block-editor
---

# Pursae Editor

Pursae Editor is the block editor you meet when you add or edit a post, a page or a pattern in the
admin panel. Every piece of content is a **block**: a paragraph, a heading, an image, a list, a
button, a group of columns. You build a page by adding blocks, arranging them and adjusting each one;
what you see on the canvas is close to what visitors will see on the site.

This guide walks through the editor from the top of the screen to the bottom. It is written for
people who write and publish content; theme authors will find the developer side in
[Block editor support](../themes/block-editor-support.md).

## The editor at a glance

Open **Posts › Add Post** or **Pages › Add Page** (or click a title in either list) and the editor
fills the screen. It has four areas:

- **The top toolbar** runs across the top. On the left are the inserter, undo/redo and List View; in
  the middle the document bar with the title; on the right the save, preview and publish buttons, the
  settings toggle and the Options menu.
- **The canvas** in the middle is the content itself: the title, then the blocks.
- **The settings sidebar** on the right holds the settings of the whole post or page and of the
  selected block. Close it for more room and open it again with the settings icon.
- **The breadcrumb bar** at the bottom shows where the selected block sits (for example
  *Document › Group › Columns › Paragraph*); click a step to select that parent.

The first time you open the editor, a short welcome guide introduces these parts. You can bring it
back at any time from **Options (⋮) › Welcome Guide**.

> **Tip:** Pursae Editor fills the whole window by default. To see the admin menu next to it, turn
> off **Options › Fullscreen mode**.

## Blocks

A block is one unit of content with its own toolbar and settings. Click a block to select it; a
small toolbar appears above it:

- **The block type icon** changes the block into another type (a paragraph into a heading, a list
  into a quote, an image into a gallery) wherever the content allows it.
- **The drag handle** and the **up/down arrows** move the block.
- **The formatting buttons** depend on the block: alignment, bold, italic, link and more for text;
  replace, crop and caption for images.
- **More options (⋮)** copies, duplicates or removes the block, inserts a block before or after it,
  groups it with others, or makes it a pattern.

Blocks can hold other blocks. **Group**, **Row**, **Stack**, **Columns** and **Cover** are
containers: put blocks inside them to build layouts, then style the container (background, spacing,
width) as one piece. Select several blocks with Shift+click or by dragging across them, and the
toolbar acts on all of them at once.

### Common blocks

| Group | Blocks |
|-------|--------|
| Text | Paragraph, Heading, List, Quote, Pullquote, Code, Preformatted, Table, Verse, Details, Footnotes |
| Media | Image, Gallery, Audio, Video, Cover, File, Media & Text |
| Design | Buttons, Columns, Group, Row, Stack, Separator, Spacer, More, Page Break |
| Widgets | Shortcode, Custom HTML, Archives, Categories, Latest Posts, Search, Social Icons, Tag Cloud |
| Theme | Site Logo, Site Title, Navigation, Query Loop, Post Title, Post Date and other post fields |
| Embeds | links from video, audio and social sites rendered in place |

Plugins can add more. Built-in plugins such as Pursae Commerce and Pursae Contact Form, and
plugins from the Marketplace, bring their own blocks; they appear in the inserter under their own
category.

## Adding blocks

There are several ways to add a block; use whichever is closest to hand.

- **The inserter (+)** at the top left opens the block library. Search by name or browse by
  category; the **Patterns** and **Media** tabs list ready-made layouts and files from the Media
  Library. Click an item to add it below the selected block, or drag it to the exact spot.
- **The + on the canvas** appears in an empty paragraph and between blocks when you hover. It opens
  a small inserter at that spot.
- **The slash command**: in an empty paragraph, type `/` followed by a block name (`/image`,
  `/heading`, `/columns`) and press Enter.
- **Just type**: press Enter at the end of a paragraph for a new one. Markdown-style shortcuts work
  while you type: `## ` starts a heading, `- ` or `* ` a list, `1. ` a numbered list, `> ` a quote,
  and three backticks a code block.
- **Paste or drop**: pasting text from another document keeps its headings, lists and links as
  blocks; pasting a video or social link makes an embed; dropping an image file on the canvas uploads
  it to the Media Library and adds an Image block.

## The top toolbar

From left to right:

| Control | What it does |
|---------|--------------|
| **Back** | returns to the post or page list (in fullscreen mode) |
| **Block inserter (+)** | opens the block and pattern library |
| **Undo / Redo** | steps back and forward through your changes |
| **Document Overview** | opens List View and the outline of headings |
| **Document bar** | shows the title and type of what you are editing; click it to open the command palette |
| **Save draft** | saves without publishing; shows *Saved* once the draft is stored |
| **Preview** | shows the post as visitors will see it, at desktop, tablet or mobile width, or in a new tab |
| **Publish / Update / Schedule** | publishes the post, saves changes to a published one, or schedules it |
| **Settings** | shows or hides the settings sidebar |
| **Options (⋮)** | view settings, the code editor, keyboard shortcuts, preferences and help |

The **Options** menu groups the editor's view switches:

- **Top toolbar** pins the block toolbar to the top of the screen instead of floating above each
  block.
- **Distraction free** hides every panel and toolbar, so only your text is on the screen.
- **Spotlight mode** fades every block except the one you are working on.
- **Fullscreen mode** hides the admin menu.
- **Code editor** shows the post as block markup (HTML with block comments). Use it to check or
  paste markup; switch back with **Exit code editor**.
- **Preferences** turns panels on and off, sets whether button labels show as text, and chooses
  which block types appear in the inserter.

## The settings sidebar

The sidebar has two tabs: one for the post or page, and one for the selected block.

### Post and page settings

The first tab is named after what you are editing (**Post** or **Page**). Its panels cover the whole
document:

- **Summary**: status and visibility (public, private, password protected), the publish date (pick
  a future date to schedule), the URL slug, the author, the page template, and whether comments are
  open.
- **Featured image**: the image themes show in lists, headers and social cards (when the theme
  supports it).
- **Excerpt**: a short summary shown in lists and feeds; without one, the start of the content is
  used.
- **Categories** and **Tags** for posts; **Parent** and **Order** for pages, which build the page
  hierarchy (a page under *Docs* lives at `/docs/<slug>/`).
- **Revisions**: every save keeps a revision. Open the revisions screen to compare two versions
  side by side and restore an earlier one.

Built-in plugins add their own panels when they are active: Pursae SEO adds the SEO title,
description and analysis, Pursae Multi Language adds the language and the links to translations,
Pursae Custom Fields adds the field groups attached to the post type.

### Block settings

The **Block** tab shows the settings of the selected block. What appears depends on the block and
on what the theme allows:

- **Typography**: font size, line height, letter case, weight.
- **Color**: text, background and link colours, from the theme's palette or a custom value.
- **Dimensions**: padding, margin and block spacing.
- **Layout**: content width, justification and wrapping for containers.
- **Styles**: alternative looks the block or theme provides (rounded image, outline button).
- **Advanced**: the HTML anchor (to link to the block with `#anchor`) and extra CSS classes.

## List View

**Document Overview** (the icon with three lines in the toolbar, or Shift+Alt+O) opens a panel
with two tabs:

- **List View** shows every block as a tree. Click a row to select the block, drag rows to reorder
  them, expand containers to see what is inside, and use the ⋮ menu of a row for the same actions
  as the block toolbar. **Rename** in that menu gives a block a label of your own, which helps on
  long pages.
- **Outline** lists the headings, warns when a level is skipped, and shows the number of words and
  the estimated reading time.

List View is the easiest way to select a block that sits inside other blocks, or one that is hard to
click on the canvas, such as a spacer or an empty group.

## Patterns

A pattern is a ready-made group of blocks: a hero section, a call to action, a pricing table, a team
grid. Insert one from the **Patterns** tab of the inserter, then change the text and images as you
like.

Patterns come from three places:

- **Core patterns** shipped with Pursae.
- **Theme patterns** from the active theme, in categories the theme defines.
- **Your own patterns**, saved from the editor.

To save your own, select one or more blocks, open **More options (⋮) › Create pattern**, give it a
name and a category, and choose whether it is **synced**:

- **A synced pattern** (formerly a *reusable block*) is the same content everywhere it is used.
  Edit it once and every post and page that contains it changes. Use it for things that must stay
  identical, such as a contact box or a disclaimer. To change one copy only, choose **Detach** on
  it; it becomes ordinary blocks.
- **An unsynced pattern** is a starting point: each insert is an independent copy that you edit
  freely.

All saved patterns are listed under **Appearance › Patterns**, where you can edit, rename,
categorise, delete, and export them as JSON or import them on another site.

## Saving, previewing and publishing

- **Save draft** stores your work without publishing it. Pursae Editor also saves an autosave in
  the background as you write; if your browser closes or the connection drops, the editor offers to
  restore it the next time you open the post.
- **Preview** shows the post as visitors will see it. Choose *Desktop*, *Tablet* or *Mobile* to
  check the layout at that width on the canvas, or **Preview in new tab** to see it on the site
  with the theme around it.
- **Publish** opens a short pre-publish check (visibility, publish date, tags, a suggested
  featured image) before the post goes live; confirm with **Publish** again. Afterwards the button
  reads **Update** and saves your changes to the live post.
- **Schedule**: set a future date in **Summary › Publish** and the button reads **Schedule**; the
  post goes live on its own at that time.
- **Switch to draft** takes a published post off the site without deleting it.
- **Move to trash** is at the bottom of the Summary panel; trashed posts can be restored from the
  list for a while before they are deleted for good.

## Keyboard shortcuts

Open the full list in the editor with **Options › Keyboard shortcuts** or Shift+Alt+H (⌃⌥H on a
Mac). The ones used most:

| Action | Windows / Linux | macOS |
|--------|-----------------|-------|
| Save | Ctrl+S | ⌘S |
| Undo / Redo | Ctrl+Z / Ctrl+Shift+Z | ⌘Z / ⌘⇧Z |
| Show or hide the settings sidebar | Ctrl+Shift+, | ⌘⇧, |
| Show or hide List View | Shift+Alt+O | ⌃⌥O |
| Distraction free | Ctrl+Shift+\ | ⌘⇧\ |
| Visual editor / code editor | Ctrl+Shift+Alt+M | ⇧⌥⌘M |
| Duplicate the selected blocks | Ctrl+Shift+D | ⌘⇧D |
| Remove the selected blocks | Shift+Alt+Z | ⌃⌥Z |
| Insert a block before / after | Ctrl+Alt+T / Ctrl+Alt+Y | ⌥⌘T / ⌥⌘Y |
| Move the selected blocks up / down | Ctrl+Shift+Alt+T / Ctrl+Shift+Alt+Y | ⇧⌥⌘T / ⇧⌥⌘Y |
| Group the selected blocks | Ctrl+G | ⌘G |
| Select all text, then all blocks | Ctrl+A | ⌘A |
| Clear the selection | Esc | Esc |
| Jump to the block toolbar | Alt+F10 | ⌥F10 |
| Next / previous part of the editor | Ctrl+\` / Ctrl+Shift+\` | ⌃\` / ⌃⇧\` |
| Add a link to the selected text | Ctrl+K | ⌘K |
| Bold / italic | Ctrl+B / Ctrl+I | ⌘B / ⌘I |

## Tips

- **Start from a pattern.** It is usually quicker to change a pattern than to build a section
  from empty blocks, and the result follows the theme's spacing and colours.
- **Use headings in order.** One title, then `H2` for sections and `H3` inside them. The
  Outline tab shows the structure, and readers and search engines follow it.
- **Group before you style.** Put related blocks in a Group and set the background, padding and
  width on the group instead of on each block.
- **Lean on List View** for nested layouts; it is faster and more precise than clicking on the
  canvas.
- **Write alt text** for every image that carries meaning (Block tab › *Alternative text*).
- **Preview on mobile** before publishing; columns stack and large images shrink on small screens.
- **Prefer a different editor?** Turn on the built-in **Classic Editor** plugin to edit posts in
  the TinyMCE editor instead, and pages built with **Pursae Web Builder** open in the Web Builder
  ([Web Builder](../web-builder.md)).
