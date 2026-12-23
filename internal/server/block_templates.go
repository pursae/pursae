package server

import (
	"context"
	"encoding/json"
	"html"
	"html/template"
	"io/fs"
	"regexp"
	"strconv"
	"strings"

	"wpgo/internal/blocks"
	"wpgo/internal/store"
	"wpgo/internal/wp"
)

// Block templates (WordPress' block template canvas): a block theme's pages are rendered from block
// markup templates — the theme's templates/*.html and parts/*.html (web/themes/<slug>/block-templates/),
// or the user's copies edited in the Site Editor (wp_template / wp_template_part posts) — resolved
// through the template hierarchy, like locate_block_template() and get_the_block_template_html().

const (
	wpTemplateType     = "wp_template"
	wpTemplatePartType = "wp_template_part"
	blockTemplatesDir  = "block-templates"
)

// hasBlockTemplates reports whether a theme ships block templates.
func (s *Server) hasBlockTemplates(t *Theme) bool {
	if t == nil {
		return false
	}
	_, err := fs.Stat(s.web, "themes/"+t.Slug+"/"+blockTemplatesDir+"/templates/index.html")
	return err == nil
}

// useBlockTemplates reports whether the site renders the theme through its block templates: every bundled
// block theme does (Theme.BlockTemplatesOnly, no Go-template port).
func (s *Server) useBlockTemplates(t *Theme) bool {
	return s.hasBlockTemplates(t) && t.BlockTemplatesOnly
}

// templateHierarchy is the block template slugs WordPress' template loader tries for a request, in order
// (get_*_template() candidates, file extensions dropped).
func templateHierarchy(q *siteQuery) []string {
	var out []string
	add := func(s ...string) {
		for _, x := range s {
			if x != "" {
				out = append(out, x)
			}
		}
	}
	singular := func(p *store.Post) {
		if p == nil {
			return
		}
		custom, _ := p.Meta["_wp_page_template"].(string)
		custom = strings.TrimSuffix(custom, ".php")
		if custom == "default" {
			custom = ""
		}
		if p.Type == "page" {
			add(custom)
			slug := p.Slug
			add("page-"+slug, "page-"+strconv.FormatInt(p.ID, 10), "page")
		} else {
			add(custom)
			add("single-"+p.Type+"-"+p.Slug, "single-"+p.Type, "single")
		}
		add("singular")
	}
	switch q.Kind {
	case "404":
		add("404")
	case "search":
		add("search")
	case "front-page":
		add("front-page")
		singular(q.Post)
	case "home":
		if q.PostsPage == nil {
			add("front-page")
		}
		add("home")
	case "single", "page":
		singular(q.Post)
	case "category", "tag", "taxonomy":
		if t := q.Term; t != nil {
			switch t.Taxonomy {
			case "category":
				add("category-"+t.Slug, "category-"+strconv.FormatInt(t.ID, 10), "category")
			case "post_tag":
				add("tag-"+t.Slug, "tag-"+strconv.FormatInt(t.ID, 10), "tag")
			default:
				add("taxonomy-"+t.Taxonomy+"-"+t.Slug, "taxonomy-"+t.Taxonomy, "taxonomy")
			}
		}
		add("archive")
	case "author":
		if a := q.Author; a != nil {
			add("author-"+a.Nicename, "author-"+strconv.FormatInt(a.ID, 10), "author")
		}
		add("archive")
	case "date":
		add("date", "archive")
	case "post-type-archive":
		add("archive-"+q.PostType, "archive")
	}
	add("index")
	return out
}

// blockTemplate is a resolved template or template part.
type blockTemplate struct {
	slug    string
	content string
	area    string // template parts: header, footer, uncategorized
	custom  bool   // the user's copy
}

// userBlockTemplate returns the user's copy of a template or part of the theme (a published
// wp_template / wp_template_part post whose "theme" meta is the theme; rest_templates.go templatePosts).
func (s *Server) userBlockTemplate(ctx context.Context, typ, theme, slug string) (*blockTemplate, bool) {
	for _, p := range s.userTemplatePosts(ctx, typ, theme, slug) {
		area, _ := p.Meta["area"].(string)
		return &blockTemplate{slug: slug, content: p.Content, area: area, custom: true}, true
	}
	return nil, false
}

// userTemplatePosts is templatePosts(typ, slug, theme, publish); with a request memo every published
// template (or part) of the theme is loaded once and the page's lookups are answered from it.
func (s *Server) userTemplatePosts(ctx context.Context, typ, theme, slug string) []*store.Post {
	m := viewMemoFrom(ctx)
	if m == nil {
		return s.templatePosts(ctx, typ, slug, theme, []string{"publish"})
	}
	key := typ + "|" + theme
	m.mu.Lock()
	all, ok := m.templates[key]
	m.mu.Unlock()
	if !ok {
		all = s.templatePosts(ctx, typ, "", theme, []string{"publish"})
		m.mu.Lock()
		if m.templates == nil {
			m.templates = map[string][]*store.Post{}
		}
		m.templates[key] = all
		m.mu.Unlock()
	}
	var out []*store.Post
	for _, p := range all {
		if p.Slug == slug {
			out = append(out, p)
		}
	}
	return out
}

// themeBlockTemplate returns a theme file template or part.
func (s *Server) themeBlockTemplate(t *Theme, typ, slug string) (*blockTemplate, bool) {
	if t == nil || !validTemplateSlug(slug) {
		return nil, false
	}
	dir := "templates"
	if typ == wpTemplatePartType {
		dir = "parts"
	}
	b, err := fs.ReadFile(s.web, "themes/"+t.Slug+"/"+blockTemplatesDir+"/"+dir+"/"+slug+".html")
	if err != nil {
		return nil, false
	}
	bt := &blockTemplate{slug: slug, content: string(b)}
	if typ == wpTemplatePartType {
		bt.area = s.themeTemplatePartArea(t, slug)
	}
	return bt, true
}

var templateSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// validTemplateSlug is validate_file() for template slugs: no path separators or dots.
func validTemplateSlug(slug string) bool { return templateSlugRe.MatchString(slug) }

// themeTemplatePartArea is the area theme.json gives a part (templateParts), else uncategorized.
func (s *Server) themeTemplatePartArea(t *Theme, slug string) string {
	d := s.themeTreeData(t)
	if d != nil {
		if list, ok := d.tree.Raw().Value("templateParts").([]any); ok {
			for _, item := range list {
				if o, ok := item.(interface{ Value(string) any }); ok && o.Value("name") == slug {
					if a, ok := o.Value("area").(string); ok && a != "" {
						return a
					}
				}
			}
		}
	}
	return "uncategorized"
}

// resolveBlockTemplate is resolve_block_template(): the first slug of the hierarchy with a template,
// the user's copy before the theme's file.
// blockTemplateFor is the template a front request resolves to (nil q: none).
func (s *Server) blockTemplateFor(ctx context.Context, t *Theme, q *siteQuery) (*blockTemplate, bool) {
	if q == nil || t == nil {
		return nil, false
	}
	return s.resolveBlockTemplate(ctx, t, templateHierarchy(q))
}

func (s *Server) resolveBlockTemplate(ctx context.Context, t *Theme, hierarchy []string) (*blockTemplate, bool) {
	for _, slug := range hierarchy {
		if bt, ok := s.userBlockTemplate(ctx, wpTemplateType, t.Slug, slug); ok {
			return bt, true
		}
		if bt, ok := s.themeBlockTemplate(t, wpTemplateType, slug); ok {
			return bt, true
		}
	}
	return nil, false
}

// templatePart returns a template part by slug: the user's copy, else the theme's file.
func (s *Server) templatePart(ctx context.Context, t *Theme, slug string) (*blockTemplate, bool) {
	if bt, ok := s.userBlockTemplate(ctx, wpTemplatePartType, t.Slug, slug); ok {
		if bt.area == "" {
			bt.area = s.themeTemplatePartArea(t, slug)
		}
		return bt, true
	}
	return s.themeBlockTemplate(t, wpTemplatePartType, slug)
}

// blockTemplateHTML is get_the_block_template_html(): the template rendered, wrapped in
// <div class="wp-site-blocks"> with the skip link to its <main>.
func (s *Server) blockTemplateHTML(ctx context.Context, v *siteView, bt *blockTemplate) string {
	if bt == nil || bt.content == "" {
		if v != nil && v.Q != nil {
			if rc := renderFrom(ctx); rc != nil && rc.user != nil {
				return "<h1>No matching template found</h1>"
			}
		}
		return ""
	}
	content := s.doShortcodes(ctx, s.themeMarkupText(ctx, bt)) // do_shortcode (shortcode_unautop included)
	rc := renderFrom(ctx)
	if rc != nil && v != nil && v.Q != nil && v.Q.Post != nil && (v.Q.Kind == "single" || v.Q.Kind == "page" || v.Q.Kind == "front-page") {
		// the_post(): the template renders with the queried post as the current post.
		prev, prevLoop := rc.postID, rc.mainLoop
		rc.postID, rc.mainLoop = v.Q.Post.ID, true // in_the_loop() && is_main_query(): the first content images are not lazy-loaded
		content = blocks.Render(ctx, content)
		rc.postID, rc.mainLoop = prev, prevLoop
	} else {
		content = blocks.Render(ctx, content)
	}
	content = wp.Texturize(content)
	if lb := s.links(ctx); lb != nil {
		content = s.convertSmilies(lb, content)
	}
	content = s.filterContentTagsIn(ctx, content, "template")
	content = strings.ReplaceAll(content, "]]>", "]]&gt;")
	return addSkipLink(`<div class="wp-site-blocks">`+content+`</div>`, s.skipLinkText(ctx))
}

var mainTagRe = regexp.MustCompile(`(?is)<main\b[^>]*>`)
var idAttrRe = regexp.MustCompile(`(?i)\sid\s*=\s*("([^"]*)"|'([^']*)'|([^\s>]+))`)

// addSkipLink is _block_template_add_skip_link(): the link before .wp-site-blocks, to the first
// <main> (which gets the id wp--skip-link--target when it has none).
func addSkipLink(tpl, text string) string {
	loc := mainTagRe.FindStringIndex(tpl)
	if loc == nil {
		return tpl
	}
	tag := tpl[loc[0]:loc[1]]
	id := ""
	if m := idAttrRe.FindStringSubmatch(tag); m != nil {
		id = m[2] + m[3] + m[4]
	}
	if id == "" {
		id = "wp--skip-link--target"
		newTag := tag[:5] + ` id="` + id + `"` + tag[5:]
		tpl = tpl[:loc[0]] + newTag + tpl[loc[1]:]
	}
	link := `<a class="skip-link screen-reader-text" id="wp-skip-link" href="#` + html.EscapeString(id) + `">` + html.EscapeString(text) + `</a>`
	return link + tpl
}

// renderBlockTemplatePage renders a page of a block theme through its block templates; false when the
// theme has none for the request.
func (s *Server) renderBlockTemplatePage(ctx context.Context, v *siteView) (template.HTML, bool) {
	bt, ok := s.resolveBlockTemplate(ctx, v.Theme, templateHierarchy(v.Q))
	if !ok {
		return "", false
	}
	if rc := renderFrom(ctx); rc != nil {
		rc.blockTemplates = true
	}
	return template.HTML(s.blockTemplateHTML(ctx, v, bt)), true //nolint:gosec // rendered block markup
}

// templatePartAreaTags are get_allowed_block_template_part_areas()' area tags.
var templatePartAreaTags = map[string]string{"uncategorized": "div", "header": "header", "footer": "footer", "navigation-overlay": "div"}

var tagNameRe = regexp.MustCompile(`^[a-zA-Z0-9_:-]+$`)

// renderTemplatePart is render_block_core_template_part.
func (s *Server) renderTemplatePart(ctx context.Context, b *blocks.Block, _ string) string {
	rc := renderFrom(ctx)
	if rc == nil {
		return ""
	}
	t := rc.theme
	if t == nil {
		t = s.activeTheme()
	}
	slug := attrStr(b, "slug", "")
	theme := attrStr(b, "theme", t.Slug)
	if slug == "" || theme != t.Slug {
		return ""
	}
	bt, ok := s.templatePart(ctx, t, slug)
	if !ok || bt.content == "" {
		return ""
	}
	id := t.Slug + "//" + slug
	if rc.seenParts[id] {
		return ""
	}
	area := bt.area
	if _, ok := templatePartAreaTags[area]; !ok {
		area = "uncategorized"
	}
	if rc.seenParts == nil {
		rc.seenParts = map[string]bool{}
	}
	rc.seenParts[id] = true
	content := s.doShortcodes(ctx, s.themeMarkupText(ctx, bt))
	content = blocks.Render(ctx, content)
	delete(rc.seenParts, id)
	content = wp.Texturize(content)
	content = s.convertSmilies(s.links(ctx), content)
	content = s.filterContentTagsIn(ctx, content, "template_part_"+area)
	tag := attrStr(b, "tagName", "")
	if tag == "" || !tagNameRe.MatchString(tag) {
		tag = templatePartAreaTags[area]
	}
	return "<" + tag + " " + rc.wrapperAttributes(b) + ">" + strings.ReplaceAll(content, "]]>", "]]&gt;") + "</" + tag + ">"
}

// renderPatternBlock is render_block_core_pattern: a registered pattern's content rendered in place.
func (s *Server) renderPatternBlock(ctx context.Context, b *blocks.Block, _ string) string {
	rc := renderFrom(ctx)
	slug := attrStr(b, "slug", "")
	if slug == "" || rc == nil {
		return ""
	}
	content, ok := s.patternContent(ctx, rc, slug)
	if !ok {
		return ""
	}
	if rc.seenPatterns[slug] {
		return ""
	}
	if rc.seenPatterns == nil {
		rc.seenPatterns = map[string]bool{}
	}
	rc.seenPatterns[slug] = true
	out := blocks.Render(ctx, s.translateThemeMarkup(ctx, content))
	delete(rc.seenPatterns, slug)
	return out
}

// patternContent returns a registered pattern's content: the theme's (with its URL), else core's.
func (s *Server) patternContent(ctx context.Context, rc *renderCtx, slug string) (string, bool) {
	t := rc.theme
	if t == nil {
		t = s.activeTheme()
	}
	if set := s.themePatterns(t); set != nil {
		for _, p := range set.Patterns {
			if p["name"] == slug {
				c, _ := p["content"].(string)
				// {{theme_uri}} is the theme's assets/ directory (tools/twentytwentyfive/build.php).
				return strings.ReplaceAll(c, "{{theme_uri}}", s.links(ctx).HomeURL(t.URI())+"/assets"), true
			}
		}
	}
	for _, p := range corePatterns() {
		if p["name"] == slug {
			c, _ := p["content"].(string)
			return c, true
		}
	}
	return "", false
}

// skipLinkText is the skip link's text in the site language: a gettext string of the active theme, as
// {{__ . "Skip to content"}} was in the Go templates (Multi Language lists it under the theme).
func (s *Server) skipLinkText(ctx context.Context) string {
	source, domain := "core", "default"
	if rc := renderFrom(ctx); rc != nil {
		t := rc.theme
		if t == nil {
			t = s.activeTheme()
		}
		if t != nil {
			source, domain = "theme:"+t.Slug, t.Slug
		}
	}
	return s.pllGettext(ctx, "Skip to content", "", 0, "", domain, source)
}

// themeMarkupText is a template's markup with the theme's own text in the site language: a template or
// part from the theme's files is translated (WordPress translates a theme's strings with its text domain),
// the user's copy from the Site Editor is saved text and stays as it is.
func (s *Server) themeMarkupText(ctx context.Context, bt *blockTemplate) string {
	if bt.custom {
		return bt.content
	}
	return s.translateThemeMarkup(ctx, bt.content)
}

// markupTextRe finds what translateThemeMarkup leaves alone (scripts, styles) or translates (the
// attributes in a block comment and in a tag, a text node). The ">" after a tag and the "<" after a
// text node are not part of the match: they start the next one.
var markupTextRe = regexp.MustCompile(`(?s)<!--.*?-->|<script\b.*?</script>|<style\b.*?</style>|<[a-zA-Z][^<>]*|>[^<>]+`)

// tagTextAttrRe finds the attributes of a tag that hold text a visitor reads or hears.
var tagTextAttrRe = regexp.MustCompile(`(\s(?:aria-label|alt|title|placeholder)=")([^"]+)(")`)

// blockTextAttrRe finds the block attributes that hold text a visitor reads: the label of a menu link,
// a search field or a pagination link, a button's text, a placeholder.
var blockTextAttrRe = regexp.MustCompile(`"(label|buttonText|placeholder|moreText|ariaLabel|prefix|suffix|noResultsText)":("(?:[^"\\]|\\.)+")`)

// translateBlockAttrs is translateThemeMarkup for the attributes in one block comment.
func (s *Server) translateBlockAttrs(ctx context.Context, comment string) string {
	return blockTextAttrRe.ReplaceAllStringFunc(comment, func(m string) string {
		g := blockTextAttrRe.FindStringSubmatch(m)
		var text string
		if json.Unmarshal([]byte(g[2]), &text) != nil {
			return m
		}
		tr := s.themeGettext(ctx, text)
		if tr == text {
			return m
		}
		v, err := json.Marshal(tr)
		if err != nil {
			return m
		}
		return `"` + g[1] + `":` + strings.ReplaceAll(string(v), "--", `\u002d\u002d`) // "--" would end the comment
	})
}

// translateThemeMarkup puts the text of a theme's block markup (templates, parts, patterns) in the
// site language from the language pack (packGettext); Multi Language's page string pass then records
// them as page text and applies the site's own translations. A text that is not a msgid of the catalog,
// and any text on an English site, stays as it is.
func (s *Server) translateThemeMarkup(ctx context.Context, markup string) string {
	rc := renderFrom(ctx)
	if rc == nil || !strings.Contains(markup, ">") {
		return markup
	}
	t := rc.theme
	if t == nil {
		t = s.activeTheme()
	}
	if t == nil {
		return markup
	}
	var sb strings.Builder
	last := 0
	for _, loc := range markupTextRe.FindAllStringIndex(markup, -1) {
		m := markup[loc[0]:loc[1]]
		sb.WriteString(markup[last:loc[0]])
		last = loc[1]
		switch {
		case strings.HasPrefix(m, "<!-- wp:"):
			m = s.translateBlockAttrs(ctx, m)
		case strings.HasPrefix(m, "<script"), strings.HasPrefix(m, "<style"):
		case strings.HasPrefix(m, "<") && !strings.HasPrefix(m, "<!"):
			m = tagTextAttrRe.ReplaceAllStringFunc(m, func(a string) string {
				g := tagTextAttrRe.FindStringSubmatch(a)
				return g[1] + html.EscapeString(s.themeGettext(ctx, html.UnescapeString(g[2]))) + g[3]
			})
		case strings.HasPrefix(m, ">") && strings.HasPrefix(markup[loc[1]:], "<"):
			if text := html.UnescapeString(m[1:]); strings.TrimSpace(text) != "" {
				if tr := s.themeGettext(ctx, text); tr != text {
					m = ">" + html.EscapeString(tr)
				}
			}
		}
		sb.WriteString(m)
	}
	sb.WriteString(markup[last:])
	return sb.String()
}
