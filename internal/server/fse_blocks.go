package server

import (
	"context"
	"html"
	"strconv"
	"strings"

	"wpgo/internal/blocks"
	"wpgo/internal/store"
)

// Block renderers and render_block_{name} filters ported 1:1 from WordPress 7.1's
// wp-includes/blocks/*.php (the block template pages are compared with WordPress' own output in
// fse_parity_test.go).

// phpISODate is PHP's date format "c".
const phpISODate = "2006-01-02T15:04:05-07:00"

// blockNameFilters are render_block_{name} filters: they run after the block supports' render_block.
var blockNameFilters = map[string]func(string) string{
	"core/paragraph": paragraphAddClass,
}

// paragraphAddClass is block_core_paragraph_add_class: wp-block-paragraph on the first <p>.
func paragraphAddClass(content string) string {
	if content == "" {
		return content
	}
	return addClassToFirstTag(content, "p", "wp-block-paragraph")
}

// addClassToFirstTag adds a class to the first tag with the name (WP_HTML_Tag_Processor::next_tag( $tag )).
func addClassToFirstTag(content, tag, class string) string {
	return blocks.AddClass(content, class, tag)
}

// headingTag is the tag of a heading level attribute: 0 is a paragraph.
func headingTag(level int) string {
	if level == 0 {
		return "p"
	}
	return "h" + strconv.Itoa(level)
}

// hasLinkColor reports isset( $attributes['style']['elements']['link']['color']['text'] ).
func hasLinkColor(b *blocks.Block) bool {
	st, _ := b.Attrs["style"].(map[string]any)
	el, _ := st["elements"].(map[string]any)
	ln, _ := el["link"].(map[string]any)
	co, _ := ln["color"].(map[string]any)
	_, ok := co["text"]
	return ok && co["text"] != nil
}

// homeURL is home_url(): the site address without a trailing slash.
func (rc *renderCtx) homeURL() string { return strings.TrimSuffix(rc.lb.HomeURL("/"), "/") }

// isFrontPage / isHome / isPaged are is_front_page(), is_home() and is_paged() for the main query.
func (rc *renderCtx) isFrontPage() bool {
	q := rc.q
	return q != nil && (q.Kind == "front-page" || (q.Kind == "home" && q.PostsPage == nil))
}

func (rc *renderCtx) isHome() bool { return rc.q != nil && rc.q.Kind == "home" }

func (rc *renderCtx) isPaged() bool { return rc.q != nil && rc.q.Paged > 1 }

// renderSiteTitle is render_block_core_site_title.
func renderSiteTitle(ctx context.Context, b *blocks.Block, _ string) string {
	rc := renderFrom(ctx)
	if rc == nil {
		return ""
	}
	name := rc.s.settings.String("blogname")
	if strings.TrimSpace(name) == "" {
		return ""
	}
	tag := "h1"
	classes := ""
	if ta := attrStr(b, "textAlign", ""); ta != "" {
		classes = "has-text-align-" + ta
	}
	if hasLinkColor(b) {
		classes += " has-link-color"
	}
	if lv, ok := b.Attrs["level"].(float64); ok {
		tag = headingTag(int(lv))
	}
	out := html.EscapeString(name)
	if attrBool(b, "isLink", true) {
		current := ""
		if !rc.isPaged() && (rc.isFrontPage() || (rc.isHome() && rc.q.PostsPage == nil)) {
			current = ` aria-current="page"`
		}
		target := attrStr(b, "linkTarget", "")
		if target == "" {
			target = "_self"
		}
		out = `<a href="` + html.EscapeString(rc.homeURL()) + `" target="` + html.EscapeString(target) + `" rel="home"` + current + `>` + out + `</a>`
	}
	return `<` + tag + ` ` + wrapperAttrs(ctx, b, strings.TrimSpace(classes)) + `>` + out + `</` + tag + `>`
}

// renderSiteTagline is render_block_core_site_tagline.
func renderSiteTagline(ctx context.Context, b *blocks.Block, _ string) string {
	rc := renderFrom(ctx)
	if rc == nil {
		return ""
	}
	tagline := rc.s.settings.String("blogdescription")
	if tagline == "" {
		return ""
	}
	tag := "p"
	align := ""
	if ta := attrStr(b, "textAlign", ""); ta != "" {
		align = "has-text-align-" + ta
	}
	if lv, ok := b.Attrs["level"].(float64); ok && lv != 0 {
		tag = "h" + strconv.Itoa(int(lv))
	}
	return `<` + tag + ` ` + wrapperAttrs(ctx, b, align) + `>` + html.EscapeString(tagline) + `</` + tag + `>`
}

// postClass is get_post_class( $class, $post ).
func (s *Server) postClass(ctx context.Context, rc *renderCtx, p *store.Post, class string) []string {
	var classes []string
	if class != "" {
		classes = append(classes, strings.Fields(class)...)
	}
	classes = append(classes, "post-"+itoa64(p.ID), p.Type, "type-"+p.Type, "status-"+p.Status)
	if p.Type == "post" { // post_type_supports( $post->post_type, 'post-formats' )
		classes = append(classes, "format-"+store.CanonicalPostFormat(p.Format))
	}
	if p.Password != "" {
		classes = append(classes, "post-password-required")
	}
	if p.FeaturedMediaID != 0 {
		classes = append(classes, "has-post-thumbnail")
	}
	if p.Sticky && rc != nil && rc.isHome() && !rc.isPaged() {
		classes = append(classes, "sticky")
	}
	classes = append(classes, "hentry")
	for _, t := range s.postTerms(ctx, p.ID, "category") {
		classes = append(classes, "category-"+t.Slug)
	}
	for _, t := range s.postTerms(ctx, p.ID, "post_tag") {
		classes = append(classes, "tag-"+t.Slug)
	}
	return classes
}
