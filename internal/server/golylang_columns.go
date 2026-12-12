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

// pllChip is one language in the Translations column: its flag (or code), the state shown by the chip's
// style (tick = this item's language, add = missing: a faded flag in a dashed chip) and a small dashicon for the
// state so it does not rest on colour alone.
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
	return fmt.Sprintf(`<a href="%s" class="pll-chip %s" title="%s">%s<span class="pll-chip-state dashicons dashicons-%s" aria-hidden="true"></span><span class="screen-reader-text">%s</span></a>`,
		x.href, x.class, x.title, face, x.icon, x.sr())
}

// pllChipCSS styles the Translations column for the Classic admin; the Modern theme restyles it in
// css/modern/{posts,lists}.css. Next to it Author, Categories and Tags give up a little of their
// WordPress percentages, and below 1400px share the free width with Title (auto), so Title keeps
// room on a 1280px screen with Pursae SEO's column too. Terms lists sit beside the add form: three chips a row.
const pllChipCSS = `.wp-list-table th.column-translations,.wp-list-table td.column-translations{width:212px}
.pll-chips{display:flex;flex-wrap:wrap;gap:4px}
.pll-chip{position:relative;display:inline-flex;align-items:center;justify-content:center;box-sizing:border-box;width:28px;height:24px;border:1px solid #c3c4c7;border-radius:4px;background:#fff;color:#2271b1;text-decoration:none}
.pll-chip:hover,.pll-chip:focus{border-color:#2271b1;color:#135e96}
.pll-chip .pll-chip-flag{font-size:15px;line-height:1;font-family:"Apple Color Emoji","Segoe UI Emoji","Noto Color Emoji",sans-serif}
.pll-chip .pll-chip-code{font-size:10px;font-weight:600;line-height:1;letter-spacing:.02em}
.pll-chip .pll-chip-state{position:absolute;right:-5px;bottom:-5px;width:12px;height:12px;border-radius:50%;background:#fff;font-size:11px;line-height:12px;box-shadow:0 0 0 1px currentColor}
.pll-chip.pll_icon_tick{border-color:#00a32a;background:#edfaef;color:#00a32a}
.pll-chip.pll_icon_edit .pll-chip-state{display:none}
.pll-chip.pll_icon_outdated{border-color:#dba617;background:#fcf9e8;color:#996800}.pll-chip.pll_icon_outdated .pll-chip-state{display:block}
.pll-chip.pll_icon_add{border-style:dashed;background:transparent}
.pll-chip.pll_icon_add>span:first-child{opacity:.5}
.pll-chip.pll_icon_add:hover>span:first-child,.pll-chip.pll_icon_add:focus>span:first-child{opacity:1}
.pll-chip.pll_icon_add .pll-chip-state{opacity:0}.pll-chip.pll_icon_add:hover .pll-chip-state,.pll-chip.pll_icon_add:focus .pll-chip-state{opacity:1}
.pll-chip-off{border-style:dotted;opacity:.5}
body.edit-tags-php .wp-list-table th.column-translations,body.edit-tags-php .wp-list-table td.column-translations{width:96px}
.wp-list-table.fixed:has(>thead .column-translations) .column-author{width:8%}
.wp-list-table.fixed:has(>thead .column-translations) :is(.column-categories,.column-tags){width:11%}
@media screen and (max-width:1400px){.wp-list-table th.column-translations,.wp-list-table td.column-translations{width:152px}
.wp-list-table.fixed:has(>thead .column-translations) :is(.column-categories,.column-tags){width:auto}}`
