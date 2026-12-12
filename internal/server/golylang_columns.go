package server

import (
	"fmt"
	"html"
	"html/template"
	"strings"
)

// pllCompactAfter is the most languages that get a column each in the admin lists (posts, products,
// terms, media). Past it the cells fold into one Translations column of flag chips: every language
// column has a fixed width, so 15 of them left the Title column a letter wide.
const pllCompactAfter = 5

// pllCell is one language's cell of a list row. href is HTML-escaped already; class is
// pll_icon_tick, pll_icon_edit, pll_icon_edit pll_icon_outdated or pll_icon_add ("" = no link).
type pllCell struct {
	l      *pllLanguage
	class  string
	href   string
	icon   string // dashicon: yes, edit, update, plus
	title  string // escaped
	srText string // escaped; "" = title
}

func pllCompact(n int) bool { return n > pllCompactAfter }

// pllColumnHeads are the header cells: one per language, or the one Translations column.
func pllColumnHeads(langs []*pllLanguage) []template.HTML {
	if pllCompact(len(langs)) {
		return []template.HTML{`<th scope="col" class="manage-column column-translations">Translations</th>`}
	}
	out := make([]template.HTML, 0, len(langs))
	for _, l := range langs {
		out = append(out, pllColumnHead(l))
	}
	return out
}

func pllColumnHead(l *pllLanguage) template.HTML {
	label := string(l.FlagHTML())
	if label == "" {
		label = html.EscapeString(l.Slug)
	}
	return template.HTML(fmt.Sprintf(`<th scope="col" class="manage-column column-language_%s">%s<span class="screen-reader-text">%s</span></th>`,
		html.EscapeString(l.Slug), label, html.EscapeString(l.Name)))
}

// pllRowCells are a row's language cells, in the layout pllColumnHeads chose for the same languages.
func pllRowCells(cells []pllCell) []template.HTML {
	if pllCompact(len(cells)) {
		var b strings.Builder
		b.WriteString(`<td class="column-translations" data-colname="Translations"><div class="pll-chips">`)
		for _, x := range cells {
			b.WriteString(pllChip(x))
		}
		b.WriteString(`</div></td>`)
		return []template.HTML{template.HTML(b.String())}
	}
	out := make([]template.HTML, 0, len(cells))
	for _, x := range cells {
		slug := html.EscapeString(x.l.Slug)
		var inner string
		if x.class != "" {
			inner = fmt.Sprintf(`<a href="%s" class="%s" title="%s"><span class="dashicons dashicons-%s" aria-hidden="true"></span><span class="screen-reader-text">%s</span></a>`,
				x.href, x.class, x.title, x.icon, x.sr())
		}
		out = append(out, template.HTML(fmt.Sprintf(`<td class="language_%s column-language_%s" data-colname="%s">%s</td>`,
			slug, slug, html.EscapeString(x.l.Name), inner)))
	}
	return out
}

func (x pllCell) sr() string {
	if x.srText != "" {
		return x.srText
	}
	return x.title
}

// pllChip is one language in the Translations column: its flag (or code), bare, its state shown by a quiet
// mark instead of a frame (pllChipCSS): the item's own language has a ring, a translation is the full flag, an
// outdated one has a short amber line under it, a missing one is a faded flag. The title and the
// screen-reader text name the state, and the link opens or adds the translation as before.
func pllChip(x pllCell) string {
	mark := pllFlagEmoji(x.l.Flag)
	cls := "pll-chip-flag"
	if mark == "" {
		mark, cls = html.EscapeString(strings.ToUpper(x.l.Slug)), "pll-chip-code"
	}
	face := fmt.Sprintf(`<span class="%s" aria-hidden="true">%s</span>`, cls, mark)
	if x.class == "" {
		return fmt.Sprintf(`<span class="pll-chip pll-chip-off" title="%s">%s<span class="screen-reader-text">%s</span></span>`,
			html.EscapeString(x.l.Name), face, html.EscapeString(x.l.Name))
	}
	return fmt.Sprintf(`<a href="%s" class="pll-chip %s" title="%s">%s<span class="screen-reader-text">%s</span></a>`,
		x.href, x.class, x.title, face, x.sr())
}

// pllChipCSS styles the Translations column for the Classic admin; the Modern theme retints it in
// css/modern/lists.css. Flags sit bare in a tight grid, eight to a row at 212px, so 19 languages take three
// short rows; no frames, fills or corner badges. Colours are translucent so the Classic dark content area
// (html.pm-content-dark) needs no rules of its own. Next to it Author gives up a little of its WordPress
// percentage and Categories and Tags share the free width with Title (auto); below 1600px the column takes
// six flags a row (152px) and Pursae SEO's column stacks its details (classic-chrome.css), so Title keeps room
// at 1280-1600px: with fixed percentages a 1440px screen left it no width at all. Terms lists sit beside the
// add form: four flags a row.
const pllChipCSS = `.wp-list-table th.column-translations,.wp-list-table td.column-translations{width:212px}
.pll-chips{display:flex;flex-wrap:wrap;gap:3px 4px}
.pll-chip{position:relative;display:inline-flex;align-items:center;justify-content:center;box-sizing:border-box;width:22px;height:20px;border-radius:4px;color:inherit;text-decoration:none}
.pll-chip:hover,.pll-chip:focus{background:rgb(128 128 128 / .16);box-shadow:none}
.pll-chip:focus-visible{outline:2px solid #2271b1;outline-offset:0}
.pll-chip .pll-chip-flag{font-size:14px;line-height:1;font-family:"Apple Color Emoji","Segoe UI Emoji","Noto Color Emoji",sans-serif}
.pll-chip .pll-chip-code{font-size:9px;font-weight:600;line-height:1;letter-spacing:.02em}
.pll-chip.pll_icon_tick{box-shadow:inset 0 0 0 1.5px rgb(0 163 42 / .75)}
.pll-chip.pll_icon_outdated::after{content:"";position:absolute;left:5px;right:5px;bottom:0;height:2px;border-radius:1px;background:#dba617}
.pll-chip.pll_icon_add>span:first-child{opacity:.35;filter:grayscale(.6)}
.pll-chip.pll_icon_add:hover>span:first-child,.pll-chip.pll_icon_add:focus>span:first-child{opacity:1;filter:none}
.pll-chip-off{opacity:.2;filter:grayscale(1)}
body.edit-tags-php .wp-list-table th.column-translations,body.edit-tags-php .wp-list-table td.column-translations{width:100px}
.wp-list-table.fixed:has(>thead .column-translations) .column-author{width:8%}
.wp-list-table.fixed:has(>thead .column-translations) :is(.column-categories,.column-tags){width:auto}
@media screen and (max-width:1600px){.wp-list-table th.column-translations,.wp-list-table td.column-translations{width:152px}}`
