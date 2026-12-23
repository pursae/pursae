package server

import (
	"context"
	"html"
	"regexp"
	"strconv"
	"strings"

	"wpgo/internal/blocks"
	"wpgo/internal/store"
	"wpgo/internal/wp"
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

// homeURL is home_url(): the front page of the page's language ("https://example.com",
// "https://example.com/de/").
func (rc *renderCtx) homeURL() string {
	if front := rc.lb.Front(); front != rc.lb.HomeURL("/") {
		return front
	}
	return strings.TrimSuffix(rc.lb.HomeURL("/"), "/")
}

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

// registerFSEBlocks registers the renderers ported 1:1 for block themes; it runs last, so these replace
// older registrations of the same blocks.
func registerFSEBlocks(s *Server) {
	blocks.RegisterDynamic("core/post-navigation-link", renderPostNavigationLink)
	blocks.RegisterDynamic("core/post-date", renderPostDate)
	blocks.RegisterDynamic("core/list", renderListBlock)
	blocks.RegisterDynamic("core/image", renderImageBlock)
	registerBlockViews() // block_view.go
}

// renderListBlock is block_core_list_render: wp-block-list on the first <ol> or <ul>.
func renderListBlock(_ context.Context, _ *blocks.Block, content string) string {
	if content == "" {
		return content
	}
	return blocks.AddClass(content, "wp-block-list", "ol", "ul")
}

// imageBlockImgRe and imageBlockSrcRe find the first <img> tag and its src attribute.
var imageBlockImgRe = regexp.MustCompile(`(?is)<img\b[^>]*>`)
var imageBlockSrcRe = regexp.MustCompile(`(?is)\ssrc\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)

// renderImageBlock is the part of render_block_core_image that decides whether the block prints: an
// image block without an <img>, or whose <img> has no src, renders nothing (a pattern's placeholder
// image, an image whose file was never chosen).
func renderImageBlock(ctx context.Context, b *blocks.Block, content string) string {
	img := imageBlockImgRe.FindString(content)
	if img == "" {
		return ""
	}
	m := imageBlockSrcRe.FindStringSubmatch(img)
	if m == nil || m[1]+m[2]+m[3] == "" {
		return ""
	}
	return imageLightbox(ctx, b, content)
}

// isSingular is is_singular() for the main query.
func (rc *renderCtx) isSingular() bool {
	return rc.q != nil && (rc.q.Kind == "single" || rc.q.Kind == "page" || rc.q.Kind == "front-page") && rc.q.Post != nil
}

// renderPostNavigationLink is render_block_core_post_navigation_link.
func renderPostNavigationLink(ctx context.Context, b *blocks.Block, _ string) string {
	rc, p := loopPost(ctx)
	if rc == nil || !rc.isSingular() {
		return ""
	}
	if p == nil {
		p = rc.q.Post
	}
	kind := attrStr(b, "type", "next")
	if kind != "next" && kind != "previous" {
		return ""
	}
	classes := "post-navigation-link-" + kind
	if ta := attrStr(b, "textAlign", ""); ta != "" {
		classes += " has-text-align-" + ta
	}
	wrapper := wrapperAttrs(ctx, b, classes)
	format := "%link"
	link := rc.s.frontE(ctx, "Next")
	if kind == "previous" {
		link = rc.s.frontE(ctx, "Previous")
	}
	label := ""
	if l := attrStr(b, "label", ""); l != "" {
		label = l
		link = wp.KsesPost(label)
	}
	if attrBool(b, "showTitle", false) {
		if !attrBool(b, "linkLabel", false) {
			if label != "" {
				format = `<span class="post-navigation-link__label">` + wp.KsesPost(label) + `</span> %link`
			}
			link = "%title"
		} else if label != "" {
			link = `<span class="post-navigation-link__label">` + wp.KsesPost(label) + `</span> <span class="post-navigation-link__title">%title</span>`
		} else {
			pre := rc.s.frontE(ctx, "Next:")
			if kind == "previous" {
				pre = rc.s.frontE(ctx, "Previous:")
			}
			link = `<span class="post-navigation-link__label">` + pre + `</span> <span class="post-navigation-link__title">%title</span>`
		}
	}
	arrows := map[string][2]string{"arrow": {"→", "←"}, "chevron": {"»", "«"}}
	if a := attrStr(b, "arrow", "none"); a != "none" {
		if ar, ok := arrows[a]; ok {
			if kind == "next" {
				format = `%link<span class="wp-block-post-navigation-link__arrow-next is-arrow-` + a + `" aria-hidden="true">` + ar[0] + `</span>`
			} else {
				format = `<span class="wp-block-post-navigation-link__arrow-previous is-arrow-` + a + `" aria-hidden="true">` + ar[1] + `</span>%link`
			}
		}
	}
	content := ""
	if adj, err := rc.s.gooAdjacent(ctx, p, kind == "previous"); err == nil && adj != nil { // Memberships may hide posts
		title := rc.s.theTitle(ctx, adj)
		if title == "" {
			title = rc.s.frontE(ctx, "Next Post")
			if kind == "previous" {
				title = rc.s.frontE(ctx, "Previous Post")
			}
		}
		rel := "next"
		if kind == "previous" {
			rel = "prev"
		}
		date := rc.s.siteDate(ctx, adj.Date().In(rc.s.loc()), rc.s.settings.String("date_format"))
		inlink := strings.ReplaceAll(strings.ReplaceAll(link, "%title", title), "%date", date)
		inlink = `<a href="` + html.EscapeString(rc.lb.Permalink(adj)) + `" rel="` + rel + `">` + inlink + `</a>`
		content = strings.ReplaceAll(format, "%link", inlink)
	}
	return `<div ` + wrapper + `>` + content + `</div>`
}

// renderPostDate is render_block_core_post_date.
func renderPostDate(ctx context.Context, b *blocks.Block, _ string) string {
	rc, p := loopPost(ctx)
	if p == nil {
		return ""
	}
	var classes []string
	t := p.Date().In(rc.s.loc())
	if attrStr(b, "displayType", "") == "modified" {
		t = p.ModifiedAt.In(rc.s.loc())
		classes = append(classes, "wp-block-post-date__modified-date")
	}
	format := attrStr(b, "format", "")
	var formatted string
	if format == "human-diff" {
		formatted = rc.s.siteTimeAgo(ctx, t)
	} else {
		if format == "" {
			format = rc.s.settings.String("date_format")
		}
		formatted = rc.s.siteDate(ctx, t, format)
	}
	if ta := attrStr(b, "textAlign", ""); ta != "" {
		classes = append(classes, "has-text-align-"+ta)
	}
	if hasLinkColor(b) {
		classes = append(classes, "has-link-color")
	}
	tag := `<time datetime="` + html.EscapeString(t.Format(phpISODate)) + `">` + html.EscapeString(formatted) + `</time>`
	if attrBool(b, "isLink", false) {
		tag = `<a href="` + html.EscapeString(rc.lb.Permalink(p)) + `">` + tag + `</a>`
	}
	return `<div ` + wrapperAttrs(ctx, b, strings.Join(classes, " ")) + `>` + tag + `</div>`
}
