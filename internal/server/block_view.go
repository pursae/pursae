package server

import (
	"bytes"
	"context"
	"html"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/blocks"
	"wpgo/internal/themejson"
)

// The core blocks that do something in the visitor's browser: Accordion, Tabs and the Image block's
// "Enlarge on click". WordPress drives them with the Interactivity API (script modules Pursae's front end
// does not load); here the server writes the closed state and the ARIA attributes on the same markup, and
// /wp-includes/js/wpgo-blocks.js opens and closes them. Without JavaScript everything is open. Feeds and the
// REST API get the saved markup: nothing there could open a closed panel.

const blockViewNoScript = `<noscript><style>.wp-block-accordion-panel[hidden],.wp-block-tab-panel[hidden]{display:block!important;content-visibility:visible!important}.lightbox-trigger{display:none!important}</style></noscript>`

func registerBlockViews() {
	blocks.RegisterDynamic("core/accordion", renderAccordion)
	blocks.RegisterDynamic("core/accordion-item", renderAccordionItem)
	blocks.RegisterDynamic("core/tabs", renderTabs)
}

// inPage reports whether the render is a page for a browser.
func (rc *renderCtx) inPage() bool { return rc != nil && rc.s != nil && rc.c != nil && !rc.feed }

// htmlTag is a start tag found in saved block markup.
type htmlTag struct{ start, end int }

var classAttrRe = regexp.MustCompile(`(?is)\sclass\s*=\s*(?:"([^"]*)"|'([^']*)')`)

var startTagRe = regexp.MustCompile(`(?s)<[a-zA-Z][a-zA-Z0-9-]*(?:\s+(?:"[^"]*"|'[^']*'|[^"'>])*)?>`)

// tagsWithClass finds the start tags that carry class.
func tagsWithClass(s, class string) []htmlTag {
	if !strings.Contains(s, class) {
		return nil
	}
	var out []htmlTag
	for _, m := range startTagRe.FindAllStringIndex(s, -1) {
		if c := classAttrRe.FindStringSubmatch(s[m[0]:m[1]]); c != nil {
			for _, f := range strings.Fields(c[1] + c[2]) {
				if f == class {
					out = append(out, htmlTag{m[0], m[1]})
					break
				}
			}
		}
	}
	return out
}

// tagAttr is an attribute's value in a start tag.
func tagAttr(tag, name string) string {
	m := regexp.MustCompile(`(?is)\s` + regexp.QuoteMeta(name) + `\s*=\s*(?:"([^"]*)"|'([^']*)')`).FindStringSubmatch(tag)
	if m == nil {
		return ""
	}
	return html.UnescapeString(m[1] + m[2])
}

// withTagAttrs inserts attributes (" name=…") before the end of the start tag t.
func withTagAttrs(s string, t htmlTag, attrs string) string {
	return s[:t.end-1] + attrs + s[t.end-1:]
}

func renderAccordion(ctx context.Context, b *blocks.Block, content string) string {
	if !renderFrom(ctx).inPage() || !attrBool(b, "autoclose", false) {
		return content
	}
	if t := tagsWithClass(content, "wp-block-accordion"); len(t) > 0 {
		return withTagAttrs(content, t[0], ` data-autoclose="1"`)
	}
	return content
}

// renderAccordionItem is block_core_accordion_item_render(). The item's own heading and panel come before
// those of an accordion inside the panel.
func renderAccordionItem(ctx context.Context, b *blocks.Block, content string) string {
	rc := renderFrom(ctx)
	if !rc.inPage() {
		return content
	}
	panels, toggles := tagsWithClass(content, "wp-block-accordion-panel"), tagsWithClass(content, "wp-block-accordion-heading__toggle")
	if len(panels) == 0 || len(toggles) == 0 || toggles[0].start > panels[0].start {
		return content
	}
	id := rc.uniqueID("accordion-item-")
	expanded, hidden := "true", ""
	if !attrBool(b, "openByDefault", false) {
		expanded, hidden = "false", ` hidden="until-found"`
	}
	content = withTagAttrs(content, panels[0], ` id="`+id+`-panel" aria-labelledby="`+id+`"`+hidden)
	return withTagAttrs(content, toggles[0], ` id="`+id+`" aria-controls="`+id+`-panel" aria-expanded="`+expanded+`"`)
}

// renderTabs is block_core_tabs_render(). Tabs inside a panel are rendered before: their buttons and panels
// carry aria-controls and aria-labelledby already.
func renderTabs(ctx context.Context, b *blocks.Block, content string) string {
	rc := renderFrom(ctx)
	if !rc.inPage() {
		return content
	}
	var panels, buttons []htmlTag
	for _, t := range tagsWithClass(content, "wp-block-tab-panel") {
		if !strings.Contains(content[t.start:t.end], " aria-labelledby=") {
			panels = append(panels, t)
		}
	}
	lists := tagsWithClass(content, "wp-block-tab-list")
	if len(panels) == 0 || len(lists) == 0 {
		return content
	}
	list := lists[0]
	listEnd := len(content)
	if n := strings.Index(content[list.end:], "</div>"); n >= 0 {
		listEnd = list.end + n
	}
	for _, m := range startTagRe.FindAllStringIndex(content[list.end:listEnd], -1) {
		if tag := content[list.end+m[0] : list.end+m[1]]; strings.HasPrefix(tag, "<button") {
			buttons = append(buttons, htmlTag{list.end + m[0], list.end + m[1]})
		}
	}
	n := min(len(panels), len(buttons))
	if n == 0 || panels[0].start < list.start {
		return content
	}
	active := attrInt(b, "activeTabIndex", 0)
	if active < 0 || active >= n {
		active = 0
	}
	id := rc.uniqueID("tabs-")
	ids := make([]string, len(panels))
	for i := len(panels) - 1; i >= 0; i-- { // from the end, so earlier positions stay right
		tag, attrs := content[panels[i].start:panels[i].end], ""
		if ids[i] = tagAttr(tag, "id"); ids[i] == "" {
			ids[i] = id + "-panel-" + itoa(i+1)
			attrs = ` id="` + ids[i] + `"`
		}
		if i < n {
			attrs += ` aria-labelledby="` + id + `-tab-` + itoa(i+1) + `"`
			if i != active {
				attrs += ` hidden`
			}
		}
		content = withTagAttrs(content, panels[i], attrs)
	}
	for i := n - 1; i >= 0; i-- {
		attrs := ` id="` + id + `-tab-` + itoa(i+1) + `" aria-controls="` + html.EscapeString(ids[i]) + `"`
		if i == active {
			attrs += ` aria-selected="true"`
		} else {
			attrs += ` aria-selected="false" tabindex="-1"`
		}
		content = withTagAttrs(content, buttons[i], attrs)
	}
	return content
}

const lightboxIcon = `<svg xmlns="http://www.w3.org/2000/svg" width="12" height="12" fill="none" viewBox="0 0 12 12" aria-hidden="true"><path fill="#fff" d="M2 0a2 2 0 0 0-2 2v2h1.5V2a.5.5 0 0 1 .5-.5h2V0H2Zm2 10.5H2a.5.5 0 0 1-.5-.5V8H0v2a2 2 0 0 0 2 2h2v-1.5ZM8 12v-1.5h2a.5.5 0 0 0 .5-.5V8H12v2a2 2 0 0 1-2 2H8Zm2-12a2 2 0 0 1 2 2v2h-1.5V2a.5.5 0 0 0-.5-.5H8V0h2Z" /></svg>`

// imageLightbox is block_core_image_render_lightbox(): the button that enlarges an image without a link of its
// own, when the block or the theme (settings.blocks.core/image.lightbox) says so.
func imageLightbox(ctx context.Context, b *blocks.Block, content string) string {
	rc := renderFrom(ctx)
	if !rc.inPage() {
		return content
	}
	on, set := false, false
	if lb, ok := b.Attrs["lightbox"].(map[string]any); ok {
		on, set = lb["enabled"].(bool)
	}
	if !set {
		if link := attrStr(b, "linkDestination", "none"); link != "none" {
			return content
		}
		if sup := rc.blockSupports(); sup != nil && sup.ctx != nil && sup.ctx.Tree != nil {
			on, _ = themejson.GetPath(sup.ctx.Tree.Settings(), []string{"blocks", "core/image", "lightbox", "enabled"}, false).(bool)
		}
	}
	figures, img := tagsWithClass(content, "wp-block-image"), imageBlockImgRe.FindStringIndex(content)
	if !on || len(figures) == 0 || img == nil || img[0] < figures[0].start || strings.Contains(content[:img[0]], "<a ") {
		return content
	}
	label := rc.s.frontE(ctx, "Enlarge")
	if alt := tagAttr(content[img[0]:img[1]], "alt"); alt != "" {
		label += ": " + html.EscapeString(alt)
	}
	content = content[:img[1]] + `<button class="lightbox-trigger" type="button" aria-haspopup="dialog" aria-label="` + label + `">` + lightboxIcon + `</button>` + content[img[1]:]
	return blocks.AddClass(content, "wp-lightbox-container", "figure", "div")
}

// withBlockViewScript adds the script of the blocks above to a page that has one of them.
func (s *Server) withBlockViewScript(c *gin.Context, page []byte) []byte {
	found := false
	for _, m := range []string{"wp-block-accordion-heading__toggle", "wp-block-tab-list", "wp-lightbox-container"} {
		if bytes.Contains(page, []byte(m)) {
			found = true
			break
		}
	}
	if !found {
		return page
	}
	tag := blockViewNoScript + "\n<script" + cspNonceAttr() + ` src="/wp-includes/js/wpgo-blocks.js?ver=` + Version + `" id="wpgo-blocks-js" data-close="` + s.frontE(c, "Close") +
		`" data-enlarged="` + s.frontE(c, "Enlarged image") + `" data-previous="` + s.frontE(c, "Previous") + `" data-next="` + s.frontE(c, "Next") + "\" defer></script>\n</head>"
	return bytes.Replace(page, []byte("</head>"), []byte(tag), 1)
}
