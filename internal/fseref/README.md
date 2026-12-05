# fseref — WordPress reference output for the Site Editor port

The Site Editor (FSE) port has to render what WordPress renders: global styles from theme.json, block
supports (layout containers, elements, section styles), block templates and template parts. Every case here
pins WordPress' own output for a fixture, so the Go side can be tested against it 1:1.

## A case

`cases/<name>/fixture.json`:

| Field | Meaning |
|---|---|
| `description` | what the case covers (required) |
| `theme` | the active theme's directory: `twentytwentyfive` (default), `twentytwentyfour`, `twentytwentythree` |
| `kind` | `stylesheet` (global styles only), `blocks` (`markup` through `do_blocks`), `template` (a whole block template page) |
| `options` | WordPress options (`blogname`, `show_on_front`, `page_on_front`, …); defaults in `tools/fse-reference/fixture-plugin.php` |
| `theme_mods` | `theme_mods_<theme>` |
| `user_styles` | the user origin of the global styles (theme.json `settings` / `styles`), what the Site Editor's Styles save |
| `templates` | user templates and parts by slug: `"index"`, `"single"`, `"parts/header"` → block markup (a `wp_template` / `wp_template_part` edited in the Site Editor) |
| `users` | users (user 1 `admin` exists by default) |
| `posts` | posts and pages (`ID`, `post_type`, `post_title`, `post_name`, `post_date`, `post_content`, `post_excerpt`, `meta`, …) |
| `request` | template cases: `query` (WordPress query vars: `p`, `page_id`, `s`, …) and `path` |
| `markup` | blocks cases: the block markup |

Reference outputs next to it, written by the tool (never edit by hand):

- `want.html`: blocks → the rendered markup; template → the template's HTML (`<div class="wp-site-blocks">…`,
  what `get_the_block_template_html()` returns, with the skip link).
- `want.styles.json`: inline styles WordPress enqueued, by handle (`global-styles`, `core-block-supports`,
  `block-style-variation-styles`, `wp-block-<name>`, …), `_wordpress` (the version) and `_enqueued` (every
  enqueued style handle, inline or linked: `Case.Enqueued`).
- `want.page.html`: template → the whole document (informational; Pursae's head is its own).

## Regenerating

```bash
make fse-reference WP=<wordpress 7.1 dir> TT5=<twentytwentyfive 1.5 dir> \
  THEMES="<twentytwentyfour 1.6 dir> <twentytwentythree 1.7 dir>"
```

`reference.php` takes the theme dirs as one comma-separated argument (`<tt5>,<tt4>,<tt3>`) and renders each
case with the theme its fixture names; a case whose theme is not among them fails. The `template-tt4-*` and
`template-tt3-*` cases need THEMES.

The tool (`tools/fse-reference/reference.php`) boots the WordPress tree read only with a database stub
(`tools/twentytwentyfive/stub-db.php`), one PHP process per case. Regenerate every case when the bundled
WordPress (`web/wp-includes/js/dist`) or Twenty Twenty-Five is upgraded, and review the diff: a changed
reference means WordPress changed and the port must follow.

## Comparing in a test

```go
c, _ := fseref.Load("blocks-layout")
html := render(c.Fixture.Markup)                       // the Go port
fseref.CompareHTML(t, c.Name, c.WantHTML, html)
fseref.CompareCSS(t, c.Name, c.Style("core-block-supports"), supportsCSS)
```

`NormalizeHTML` ignores attribute order, class order, style spacing, comments and indentation between tags;
everything else (nesting, text, class names including the `wp-container-*` / `wp-elements-*` hashes) must
match. `NormalizeCSS` keeps rule order (it decides the cascade) and ignores whitespace and comments.
Diffs show WordPress' lines with `-` and Pursae's with `+`.

The parity test (`internal/server/fse_parity_test.go`) turns off Pursae's page-cache image optimization
(`wpgo_opt_lazy`, which adds `loading` / `fetchpriority` / `decoding` to every `<img>` of the finished page):
it is Pursae's own pass, not WordPress' render.

Add a case for every behaviour the port implements; prefer small `blocks` cases for block supports and one
`template` case per template.
