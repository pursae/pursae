package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/blocks"
	"wpgo/internal/store"
	"wpgo/internal/wp"
)

// Templates and template parts REST API (WP_REST_Templates_Controller, WP_REST_Template_Revisions_Controller,
// WP_REST_Template_Autosaves_Controller): the Site Editor lists, opens, saves, reverts and deletes the active
// block theme's templates through /wp/v2/templates and /wp/v2/template-parts. A theme file template
// (block-templates/{templates,parts}/*.html) becomes a wp_template / wp_template_part post when saved; the
// post's "theme" meta stands in for WordPress' wp_theme term, "area" for wp_template_part_area, "origin" and
// "is_wp_suggestion" are the post meta WordPress uses.

// wpBlockTemplate is WP_Block_Template.
type wpBlockTemplate struct {
	ID, Theme, Content, Slug, Source, Origin, Type string
	Description, Title, Status, Area               string
	WpID, Author                                   int64
	HasThemeFile, IsCustom                         bool
	PostTypes                                      []string
	Modified, Date                                 *time.Time
	ParentID                                       int64  // revisions and autosaves: the template post
	RevSub                                         string // "revisions" or "autosaves"
}

// defaultTemplateType is a get_default_block_template_types() entry.
type defaultTemplateType struct{ Title, Description string }

var defaultBlockTemplateTypes = func() map[string]defaultTemplateType {
	m := map[string]defaultTemplateType{
		"index":          {"Index", "Used as a fallback template for all pages when a more specific template is not defined."},
		"home":           {"Blog Home", `Displays the latest posts as either the site homepage or as the "Posts page" as defined under reading settings. If it exists, the Front Page template overrides this template when posts are shown on the homepage.`},
		"front-page":     {"Front Page", "Displays your site's homepage, whether it is set to display latest posts or a static page. The Front Page template takes precedence over all templates."},
		"singular":       {"Single Entries", "Displays any single entry, such as a post or a page. This template will serve as a fallback when a more specific template (e.g. Single Post, Page, or Attachment) cannot be found."},
		"single":         {"Single Posts", "Displays a single post on your website unless a custom template has been applied to that post or a dedicated template exists."},
		"page":           {"Pages", "Displays a static page unless a custom template has been applied to that page or a dedicated template exists."},
		"archive":        {"All Archives", "Displays any archive, including posts by a single author, category, tag, taxonomy, custom post type, and date. This template will serve as a fallback when more specific templates (e.g. Category or Tag) cannot be found."},
		"author":         {"Author Archives", "Displays a single author's post archive. This template will serve as a fallback when a more specific template (e.g. Author: Admin) cannot be found."},
		"category":       {"Category Archives", "Displays a post category archive. This template will serve as a fallback when a more specific template (e.g. Category: Recipes) cannot be found."},
		"taxonomy":       {"Taxonomy", `Displays a custom taxonomy archive. Like categories and tags, taxonomies have terms which you use to classify things. For example: a taxonomy named "Art" can have multiple terms, such as "Modern" and "18th Century." This template will serve as a fallback when a more specific template (e.g. Taxonomy: Art) cannot be found.`},
		"date":           {"Date Archives", "Displays a post archive when a specific date is visited (e.g., example.com/2023/)."},
		"tag":            {"Tag Archives", "Displays a post tag archive. This template will serve as a fallback when a more specific template (e.g. Tag: Pizza) cannot be found."},
		"attachment":     {"Attachment Pages", "Displays when a visitor views the dedicated page that exists for any media attachment."},
		"search":         {"Search Results", "Displays when a visitor performs a search on your website."},
		"privacy-policy": {"Privacy Policy", "Displays your site's Privacy Policy page."},
		"404":            {"Page: 404", "Displays when a visitor views a non-existent page, such as a dead link or a mistyped URL."},
	}
	// get_post_format_strings()
	for _, f := range [][2]string{{"standard", "Standard"}, {"aside", "Aside"}, {"chat", "Chat"}, {"gallery", "Gallery"}, {"link", "Link"},
		{"image", "Image"}, {"quote", "Quote"}, {"status", "Status"}, {"video", "Video"}, {"audio", "Audio"}} {
		m["taxonomy-post_format-post-format-"+f[0]] = defaultTemplateType{"Post Format: " + f[1], "Displays the " + f[1] + " post format archive."}
	}
	return m
}()

// themeTemplateInfo is what a theme's theme.json says about its templates (customTemplates) and parts
// (templateParts): wp_get_theme_data_custom_templates() / wp_get_theme_data_template_parts().
type themeTemplateInfo struct {
	custom map[string]struct {
		title     string
		postTypes []string
	}
	parts map[string]struct{ title, area string }
}

var themeTemplateInfoCache sync.Map // theme slug -> *themeTemplateInfo

func (s *Server) themeTemplateInfo(t *Theme) *themeTemplateInfo {
	if v, ok := themeTemplateInfoCache.Load(t.Slug); ok && s.cfg.WebDir == "" {
		return v.(*themeTemplateInfo)
	}
	info := &themeTemplateInfo{custom: map[string]struct {
		title     string
		postTypes []string
	}{}, parts: map[string]struct{ title, area string }{}}
	var raw struct {
		CustomTemplates []struct {
			Name      string   `json:"name"`
			Title     string   `json:"title"`
			PostTypes []string `json:"postTypes"`
		} `json:"customTemplates"`
		TemplateParts []struct {
			Name  string `json:"name"`
			Title string `json:"title"`
			Area  string `json:"area"`
		} `json:"templateParts"`
	}
	if b, err := fs.ReadFile(s.web, "themes/"+t.Slug+"/theme-json/base.json"); err == nil && json.Unmarshal(b, &raw) == nil {
		for _, ct := range raw.CustomTemplates {
			if ct.Name == "" {
				continue
			}
			pt := ct.PostTypes
			if pt == nil {
				pt = []string{"page"} // WP_Theme_JSON::get_custom_templates() default
			}
			info.custom[ct.Name] = struct {
				title     string
				postTypes []string
			}{ct.Title, pt}
		}
		for _, tp := range raw.TemplateParts {
			if tp.Name != "" {
				info.parts[tp.Name] = struct{ title, area string }{tp.Title, filterTemplatePartArea(tp.Area)}
			}
		}
	}
	themeTemplateInfoCache.Store(t.Slug, info)
	return info
}

// filterTemplatePartArea is _filter_block_template_part_area().
func filterTemplatePartArea(area string) string {
	if _, ok := templatePartAreaTags[area]; ok {
		return area
	}
	return "uncategorized"
}

func templateDir(typ string) string {
	if typ == wpTemplatePartType {
		return "parts"
	}
	return "templates"
}

// themeTemplateSlugs lists the theme's template or part files (_get_block_templates_files()).
func (s *Server) themeTemplateSlugs(t *Theme, typ string) []string {
	entries, err := fs.ReadDir(s.web, "themes/"+t.Slug+"/"+blockTemplatesDir+"/"+templateDir(typ))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if slug, ok := strings.CutSuffix(e.Name(), ".html"); ok && !e.IsDir() && validTemplateSlug(slug) {
			out = append(out, slug)
		}
	}
	sort.Strings(out)
	return out
}

func (s *Server) hasThemeTemplateFile(t *Theme, typ, slug string) bool {
	if t == nil || !validTemplateSlug(slug) {
		return false
	}
	_, err := fs.Stat(s.web, "themes/"+t.Slug+"/"+blockTemplatesDir+"/"+templateDir(typ)+"/"+slug+".html")
	return err == nil
}

// fileBlockTemplate is _build_block_template_result_from_file().
func (s *Server) fileBlockTemplate(t *Theme, typ, slug string) *wpBlockTemplate {
	if t == nil || !validTemplateSlug(slug) {
		return nil
	}
	b, err := fs.ReadFile(s.web, "themes/"+t.Slug+"/"+blockTemplatesDir+"/"+templateDir(typ)+"/"+slug+".html")
	if err != nil {
		return nil
	}
	bt := &wpBlockTemplate{ID: t.Slug + "//" + slug, Theme: t.Slug, Content: string(b), Slug: slug, Source: "theme", Type: typ,
		Title: slug, Status: "publish", HasThemeFile: true, IsCustom: true}
	info := s.themeTemplateInfo(t)
	if typ == wpTemplateType {
		if ct, ok := info.custom[slug]; ok { // _add_block_template_info()
			if ct.title != "" {
				bt.Title = ct.title
			}
			bt.PostTypes = ct.postTypes
		}
		if d, ok := defaultBlockTemplateTypes[slug]; ok {
			bt.Title, bt.Description, bt.IsCustom = d.Title, d.Description, false
		}
	} else { // _add_block_template_part_area_info()
		bt.Area = "uncategorized"
		if tp, ok := info.parts[slug]; ok && tp.area != "" {
			if tp.title != "" {
				bt.Title = tp.title
			}
			bt.Area = tp.area
		}
	}
	return bt
}

// postBlockTemplate is _build_block_template_result_from_post(); rev, when set, is a revision or autosave
// of p whose content, title and dates the result carries.
func (s *Server) postBlockTemplate(p *store.Post, rev *revision) *wpBlockTemplate {
	theme, _ := p.Meta["theme"].(string)
	active := s.activeTheme()
	if theme == "" && active != nil {
		theme = active.Slug // copies saved before the theme meta was written belong to the active theme
	}
	if theme == "" {
		return nil
	}
	origin, _ := p.Meta["origin"].(string)
	sugg := metaString(p.Meta, "is_wp_suggestion")
	mod, date := p.ModifiedAt, p.CreatedAt
	if p.PublishedAt != nil {
		date = *p.PublishedAt
	}
	bt := &wpBlockTemplate{WpID: p.ID, ID: theme + "//" + p.Slug, Theme: theme, Content: p.Content, Slug: p.Slug, Source: "custom",
		Origin: origin, Type: p.Type, Description: p.Excerpt, Title: p.Title, Status: p.Status, Author: p.AuthorID,
		IsCustom: sugg == "" || sugg == "0" || sugg == "false"}
	if rev != nil {
		bt.WpID, bt.Content, bt.Title, bt.Description, bt.Author, bt.Status = rev.ID, rev.Content, rev.Title, rev.Excerpt, rev.AuthorID, "inherit"
		mod, date = rev.CreatedAt, rev.CreatedAt
		bt.ParentID = p.ID
	}
	bt.Modified, bt.Date = &mod, &date
	var t *Theme
	if active != nil && active.Slug == theme {
		t = active
	}
	bt.HasThemeFile = s.hasThemeTemplateFile(t, p.Type, p.Slug)
	if p.Type == wpTemplateType {
		if bt.HasThemeFile {
			if ct, ok := s.themeTemplateInfo(t).custom[p.Slug]; ok {
				bt.PostTypes = ct.postTypes
			}
		}
		if _, ok := defaultBlockTemplateTypes[p.Slug]; ok {
			bt.IsCustom = false
		}
	} else {
		bt.Area, _ = p.Meta["area"].(string)
		if bt.Area == "" && t != nil {
			bt.Area = s.themeTemplatePartArea(t, p.Slug)
		}
		bt.Area = filterTemplatePartArea(bt.Area)
	}
	return bt
}

// templatePosts returns the template posts of a type, slug (any when empty) and theme, publish first.
func (s *Server) templatePosts(ctx context.Context, typ, slug, theme string, statuses []string) []*store.Post {
	q := store.PostQuery{Types: []string{typ}, Statuses: statuses, PerPage: -1, OrderBy: "id", Order: "ASC", NoTotal: true}
	if slug != "" {
		q.Slugs = []string{slug}
	}
	posts, _, err := s.store.QueryPosts(ctx, q)
	if err != nil {
		return nil
	}
	active := s.activeTheme()
	var out []*store.Post
	for _, p := range posts {
		th, _ := p.Meta["theme"].(string)
		if th == "" && active != nil {
			th = active.Slug
		}
		if th == theme {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Status == "publish" && out[j].Status != "publish" })
	return out
}

// templateQuery is get_block_templates()' $query.
type templateQuery struct {
	wpID     int64
	hasWpID  bool
	area     string
	postType string
}

// getBlockTemplates is get_block_templates() for the active theme.
func (s *Server) getBlockTemplates(ctx context.Context, q templateQuery, typ string) []*wpBlockTemplate {
	t := s.activeTheme()
	if t == nil {
		return nil
	}
	statuses := []string{"publish"}
	if q.hasWpID {
		statuses = []string{"auto-draft", "draft", "publish"}
	}
	var out []*wpBlockTemplate
	seen := map[string]bool{}
	for _, p := range s.templatePosts(ctx, typ, "", t.Slug, statuses) {
		if q.hasWpID && p.ID != q.wpID {
			continue
		}
		bt := s.postBlockTemplate(p, nil)
		if bt == nil || seen[bt.Slug] {
			continue
		}
		if typ == wpTemplatePartType && q.area != "" && bt.Area != q.area {
			continue
		}
		if q.postType != "" && (!bt.IsCustom || (bt.PostTypes != nil && !contains(bt.PostTypes, q.postType))) {
			continue
		}
		seen[bt.Slug] = true
		out = append(out, bt)
	}
	if q.hasWpID {
		return out
	}
	for _, slug := range s.themeTemplateSlugs(t, typ) {
		if seen[slug] {
			continue
		}
		bt := s.fileBlockTemplate(t, typ, slug)
		if bt == nil || (typ == wpTemplatePartType && q.area != "" && bt.Area != q.area) {
			continue
		}
		if q.postType != "" {
			if bt.PostTypes != nil {
				if !contains(bt.PostTypes, q.postType) {
					continue
				}
			} else if _, isDefault := defaultBlockTemplateTypes[slug]; isDefault {
				continue
			}
		}
		out = append(out, bt)
	}
	return out
}

// getBlockTemplate is get_block_template(): the user's copy (trashed ones included), else the theme file
// when the id names the active theme.
func (s *Server) getBlockTemplate(ctx context.Context, id, typ string) *wpBlockTemplate {
	theme, slug, ok := strings.Cut(id, "//")
	if !ok || theme == "" || !validTemplateSlug(slug) {
		return nil
	}
	if posts := s.templatePosts(ctx, typ, slug, theme, []string{"auto-draft", "draft", "publish", "trash"}); len(posts) > 0 {
		if bt := s.postBlockTemplate(posts[0], nil); bt != nil {
			return bt
		}
	}
	return s.getBlockFileTemplate(id, typ)
}

// getBlockFileTemplate is get_block_file_template().
func (s *Server) getBlockFileTemplate(id, typ string) *wpBlockTemplate {
	theme, slug, ok := strings.Cut(id, "//")
	t := s.activeTheme()
	if !ok || t == nil || theme != t.Slug {
		return nil
	}
	return s.fileBlockTemplate(t, typ, slug)
}

// sanitizeTemplateID is WP_REST_Templates_Controller::_sanitize_template_id(): "theme/slug" becomes
// "theme//slug".
func sanitizeTemplateID(id string) string {
	if d, err := url.PathUnescape(id); err == nil {
		id = d
	}
	i := strings.LastIndex(id, "/")
	if i < 0 || (i > 0 && id[i-1] == '/') {
		return id
	}
	return id[:i] + "/" + id[i:]
}

// templatePostTypes / templateTaxonomies stand in for get_post_types() / get_taxonomies() in the
// template hierarchy.
var templatePostTypes = []string{"post", "page", "attachment", "revision", "nav_menu_item", "wp_block", "wp_template", "wp_template_part", "wp_global_styles", "wp_navigation", "wp_font_family", "wp_font_face"}
var templateTaxonomies = []string{"category", "post_tag", "nav_menu", "link_category", "post_format", "wp_theme", "wp_template_part_area", "wp_pattern_category"}

var (
	templatePrefixedRe  = regexp.MustCompile(`^(author|category|archive|tag|page)-.+$`)
	templateTaxSingleRe = regexp.MustCompile(`^(taxonomy|single)-(.+)$`)
)

// getTemplateHierarchy is get_template_hierarchy().
func getTemplateHierarchy(slug string, isCustom bool, prefix string) []string {
	if slug == "index" {
		return []string{"index"}
	}
	if isCustom {
		return []string{"page", "singular", "index"}
	}
	if slug == "front-page" {
		return []string{"front-page", "home", "index"}
	}
	h := []string{slug}
	if prefix != "" {
		typ, _, _ := strings.Cut(prefix, "-")
		if prefix != slug && prefix != typ {
			h = append(h, prefix)
		}
		if slug != typ {
			h = append(h, typ)
		}
	} else if m := templatePrefixedRe.FindStringSubmatch(slug); m != nil {
		h = append(h, m[1])
	} else if m := templateTaxSingleRe.FindStringSubmatch(slug); m != nil {
		typ, rest := m[1], m[2]
		items := templateTaxonomies
		if typ == "single" {
			items = templatePostTypes
		}
		for _, item := range items {
			if !strings.HasPrefix(rest, item) {
				continue
			}
			if rest == item {
				h = append(h, typ)
				break
			}
			if len(rest) > len(item)+1 {
				h = append(h, typ+"-"+item, typ)
				break
			}
		}
	}
	for _, p := range []string{"author", "taxonomy", "category", "tag"} {
		if strings.HasPrefix(slug, p) {
			h = append(h, "archive")
			break
		}
	}
	if slug == "date" {
		h = append(h, "archive")
	}
	if slug == "attachment" {
		h = append(h, "single")
	}
	if strings.HasPrefix(slug, "single") || strings.HasPrefix(slug, "page") || slug == "attachment" {
		h = append(h, "singular")
	}
	return append(h, "index")
}

// resolveTemplatePatterns is resolve_pattern_blocks() on serialized content: core/pattern blocks are
// replaced by their pattern's blocks, and template-part blocks get the theme attribute
// (_inject_theme_attribute_in_template_part_block, applied by the block hooks pass on read).
func (s *Server) resolveTemplatePatterns(ctx context.Context, t *Theme, content string) string {
	if t == nil || !blocks.HasBlocks(content) {
		return content
	}
	list, _ := s.resolvePatternList(ctx, t, blocks.Parse(content), map[string]bool{})
	return blocks.Serialize(list)
}

// resolvePatternList resolves a block list; counts[i] is how many blocks list[i] became.
func (s *Server) resolvePatternList(ctx context.Context, t *Theme, list []*blocks.Block, seen map[string]bool) ([]*blocks.Block, []int) {
	out := make([]*blocks.Block, 0, len(list))
	counts := make([]int, len(list))
	for i, b := range list {
		if b.Name() == "core/pattern" {
			slug, _ := b.Attrs["slug"].(string)
			if content, ok := s.templatePatternContent(ctx, t, slug); ok && slug != "" && !seen[slug] {
				seen[slug] = true
				resolved, _ := s.resolvePatternList(ctx, t, blocks.Parse(content), seen)
				delete(seen, slug)
				out = append(out, resolved...)
				counts[i] = len(resolved)
				continue
			}
		}
		if b.Name() == "core/template-part" {
			if _, ok := b.Attrs["theme"]; !ok {
				if b.Attrs == nil {
					b.Attrs = map[string]any{}
				}
				b.Attrs["theme"] = t.Slug
				b.RawAttrs = ""
			}
		}
		if len(b.InnerBlocks) > 0 {
			inner, n := s.resolvePatternList(ctx, t, b.InnerBlocks, seen)
			// One nil chunk of innerContent per inner block: a resolved pattern's slot becomes one per block.
			var ic []*string
			k := 0
			for _, chunk := range b.InnerContent {
				if chunk != nil {
					ic = append(ic, chunk)
					continue
				}
				m := 1
				if k < len(n) {
					m = n[k]
				}
				for range m {
					ic = append(ic, nil)
				}
				k++
			}
			b.InnerBlocks, b.InnerContent = inner, ic
		}
		out = append(out, b)
		counts[i] = 1
	}
	return out, counts
}

// templatePatternContent is a registered pattern's content (the theme's, else core's).
func (s *Server) templatePatternContent(ctx context.Context, t *Theme, slug string) (string, bool) {
	if set := s.themePatterns(t); set != nil {
		for _, p := range set.Patterns {
			if p["name"] == slug {
				c, _ := p["content"].(string)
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

func templateRestBase(typ string) string {
	if typ == wpTemplatePartType {
		return "template-parts"
	}
	return "templates"
}

// templateTime is mysql_to_rfc3339() of a template date: null for theme files.
func (s *Server) templateTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.In(s.loc()).Format("2006-01-02T15:04:05")
}

// originalSource is get_wp_templates_original_source_field().
func originalSource(bt *wpBlockTemplate) string {
	if bt.HasThemeFile && (bt.Origin == "theme" || (bt.Origin == "" && (bt.Source == "theme" || bt.Source == "custom"))) {
		return "theme"
	}
	if bt.Origin == "plugin" {
		return "plugin"
	}
	if !bt.HasThemeFile && bt.Source == "custom" && bt.Author == 0 {
		return "site"
	}
	return "user"
}

// templateObject is prepare_item_for_response().
func (api *restAPI) templateObject(c *gin.Context, bt *wpBlockTemplate, context string) map[string]any {
	s := api.s
	ctx := c.Request.Context()
	content := s.resolveTemplatePatterns(ctx, s.themeFor(bt.Theme), bt.Content)
	rendered := bt.Title
	if bt.WpID != 0 {
		rendered = strings.TrimSpace(wp.Texturize(bt.Title)) // the_title
	}
	var origin any
	if bt.Origin != "" {
		origin = bt.Origin
	}
	c2 := map[string]any{"raw": content}
	if context == "edit" {
		bv := 0
		if blocks.HasBlocks(content) {
			bv = 1
		}
		c2["block_version"] = bv
	}
	out := map[string]any{
		"id": bt.ID, "theme": bt.Theme, "content": c2, "slug": bt.Slug, "source": bt.Source, "origin": origin, "type": bt.Type,
		"description": bt.Description, "title": map[string]any{"raw": bt.Title, "rendered": rendered}, "status": bt.Status,
		"wp_id": bt.WpID, "has_theme_file": bt.HasThemeFile, "author": bt.Author,
		"modified": s.templateTime(bt.Modified), "date": s.templateTime(bt.Date),
		"author_text": api.templateAuthorText(c, bt), "original_source": originalSource(bt),
	}
	if bt.Type == wpTemplateType {
		out["is_custom"] = bt.IsCustom
	} else {
		out["area"] = bt.Area
	}
	if bt.ParentID != 0 {
		out["parent"] = bt.ParentID
		home := s.links(c).Home + "/wp-json/wp/v2/" + templateRestBase(bt.Type) + "/" + bt.ID
		sub := bt.RevSub
		if sub == "" {
			sub = "revisions"
		}
		out["_links"] = map[string]any{
			"self":   []map[string]any{{"href": home + "/" + sub + "/" + itoa64(bt.WpID)}},
			"parent": []map[string]any{{"href": home}},
		}
		return out
	}
	out["_links"] = api.templateLinks(c, bt)
	return out
}

// templateAuthorText is get_wp_templates_author_text_field().
func (api *restAPI) templateAuthorText(c *gin.Context, bt *wpBlockTemplate) string {
	switch originalSource(bt) {
	case "theme":
		if t := api.s.themeFor(bt.Theme); t != nil && t.Name != "" {
			return t.Name
		}
		return bt.Theme
	case "site":
		return api.s.settings.String("blogname")
	}
	if bt.Author != 0 {
		if u, err := api.s.store.UserByID(c.Request.Context(), bt.Author); err == nil && u != nil {
			return u.DisplayName
		}
	}
	return "Unknown author"
}

// templateLinks is prepare_links() plus the available actions.
func (api *restAPI) templateLinks(c *gin.Context, bt *wpBlockTemplate) map[string]any {
	s := api.s
	root := s.links(c).Home + "/wp-json/wp/v2/"
	base := templateRestBase(bt.Type)
	self := root + base + "/" + bt.ID
	allow := []string{http.MethodGet}
	u := restCurrent(c)
	if u.Can("edit_theme_options", nil) {
		allow = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
	}
	links := map[string]any{
		"self":       []map[string]any{{"href": self, "targetHints": map[string]any{"allow": allow}}},
		"collection": []map[string]any{{"href": root + base}},
		"about":      []map[string]any{{"href": root + "types/" + bt.Type}},
	}
	if bt.WpID != 0 {
		revs, _ := s.revisions(c, bt.WpID, false, 0)
		links["version-history"] = []map[string]any{{"href": self + "/revisions", "count": len(revs)}}
		if len(revs) > 0 {
			links["predecessor-version"] = []map[string]any{{"href": self + "/revisions/" + itoa64(revs[0].ID), "id": revs[0].ID}}
		}
	}
	if u.Can("edit_theme_options", nil) {
		links["wp:action-publish"] = []map[string]any{{"href": self}}
	}
	if u.Can("unfiltered_html", nil) {
		links["wp:action-unfiltered-html"] = []map[string]any{{"href": self}}
	}
	return links
}

// templateIDPattern is the id part of WordPress' template routes: theme name, then template name.
const templateIDPattern = `([^\/:<>\*\?"\|]+(?:\/[^\/:<>\*\?"\|]+)?)[\/\w%-]+`

func (api *restAPI) registerTemplates() {
	for _, typ := range []string{wpTemplateType, wpTemplatePartType} {
		base := "/wp/v2/" + templateRestBase(typ)
		api.register("wp/v2", base, map[string]restHandler{
			http.MethodGet:  func(c *gin.Context, r *restRequest) { api.templatesList(c, r, typ) },
			http.MethodPost: func(c *gin.Context, r *restRequest) { api.templateCreate(c, r, typ) },
		}, nil)
		if typ == wpTemplateType {
			api.register("wp/v2", base+"/lookup", map[string]restHandler{http.MethodGet: api.templateLookup}, nil)
		}
		api.register("wp/v2", base+`/(?P<parent>`+templateIDPattern+`)/revisions/(?P<id>[\d]+)`, map[string]restHandler{
			http.MethodGet:    func(c *gin.Context, r *restRequest) { api.templateRevisionGet(c, r, typ, false) },
			http.MethodDelete: func(c *gin.Context, r *restRequest) { api.templateRevisionDelete(c, r, typ) },
		}, nil)
		api.register("wp/v2", base+`/(?P<parent>`+templateIDPattern+`)/revisions`, map[string]restHandler{
			http.MethodGet: func(c *gin.Context, r *restRequest) { api.templateRevisionsList(c, r, typ, false) },
		}, nil)
		api.register("wp/v2", base+`/(?P<parent>`+templateIDPattern+`)/autosaves/(?P<id>[\d]+)`, map[string]restHandler{
			http.MethodGet: func(c *gin.Context, r *restRequest) { api.templateRevisionGet(c, r, typ, true) },
		}, nil)
		api.register("wp/v2", base+`/(?P<parent>`+templateIDPattern+`)/autosaves`, map[string]restHandler{
			http.MethodGet:  func(c *gin.Context, r *restRequest) { api.templateRevisionsList(c, r, typ, true) },
			http.MethodPost: func(c *gin.Context, r *restRequest) { api.templateAutosaveCreate(c, r, typ) },
		}, nil)
		api.register("wp/v2", base+`/(?P<id>`+templateIDPattern+`)`, map[string]restHandler{
			http.MethodGet:    func(c *gin.Context, r *restRequest) { api.templateGet(c, r, typ) },
			http.MethodPost:   func(c *gin.Context, r *restRequest) { api.templateUpdate(c, r, typ) },
			http.MethodPut:    func(c *gin.Context, r *restRequest) { api.templateUpdate(c, r, typ) },
			http.MethodDelete: func(c *gin.Context, r *restRequest) { api.templateDelete(c, r, typ) },
		}, nil)
	}
}

// canReadTemplates is get_items_permissions_check(): users who can edit posts of any type.
func canReadTemplates(u *store.User) bool {
	for _, cap := range []string{"edit_posts", "edit_pages", "edit_theme_options"} {
		if u.Can(cap, nil) {
			return true
		}
	}
	return false
}

func templatesDenied(c *gin.Context) {
	forbidden(c, "rest_cannot_manage_templates", "Sorry, you are not allowed to access the templates on this site.")
}

func templateContext(c *gin.Context, r *restRequest) string {
	if v, _ := r.Str(c, "context"); v == "edit" || v == "embed" {
		return v
	}
	return "view"
}

func (api *restAPI) templatesList(c *gin.Context, r *restRequest, typ string) {
	if !canReadTemplates(restCurrent(c)) {
		templatesDenied(c)
		return
	}
	var q templateQuery
	if id, ok := r.Int(c, "wp_id"); ok {
		q.wpID, q.hasWpID = id, true
	}
	q.area, _ = r.Str(c, "area")
	q.postType, _ = r.Str(c, "post_type")
	out := []any{}
	ctxName := templateContext(c, r)
	for _, bt := range api.s.getBlockTemplates(c.Request.Context(), q, typ) {
		out = append(out, api.templateObject(c, bt, ctxName))
	}
	restJSON(c, http.StatusOK, out)
}

func (api *restAPI) templateGet(c *gin.Context, r *restRequest, typ string) {
	if !canReadTemplates(restCurrent(c)) {
		templatesDenied(c)
		return
	}
	id := sanitizeTemplateID(r.Params["id"])
	var bt *wpBlockTemplate
	if src, _ := r.Str(c, "source"); src == "theme" || src == "plugin" {
		bt = api.s.getBlockFileTemplate(id, typ)
	} else {
		bt = api.s.getBlockTemplate(c.Request.Context(), id, typ)
	}
	if bt == nil {
		restErr(c, http.StatusNotFound, "rest_template_not_found", "No templates exist with that id.")
		return
	}
	restJSON(c, http.StatusOK, api.templateObject(c, bt, templateContext(c, r)))
}

// templateLookup is get_template_fallback().
func (api *restAPI) templateLookup(c *gin.Context, r *restRequest) {
	if !canReadTemplates(restCurrent(c)) {
		templatesDenied(c)
		return
	}
	slug, _ := r.Str(c, "slug")
	if slug == "" {
		restErr(c, http.StatusBadRequest, "rest_missing_callback_param", "Missing parameter(s): slug", map[string]any{"params": []string{"slug"}})
		return
	}
	isCustom, _ := r.Bool(c, "is_custom")
	prefix, _ := r.Str(c, "template_prefix")
	t := api.s.activeTheme()
	if t == nil || !api.s.hasBlockTemplates(t) {
		restJSON(c, http.StatusOK, map[string]any{})
		return
	}
	ctx := c.Request.Context()
	for h := getTemplateHierarchy(slug, isCustom, prefix); len(h) > 0; h = h[1:] {
		for _, cand := range h { // resolve_block_template(): the first template of the hierarchy
			if bt := api.s.getBlockTemplate(ctx, t.Slug+"//"+cand, wpTemplateType); bt != nil && bt.Status == "publish" {
				if bt.Content != "" {
					restJSON(c, http.StatusOK, api.templateObject(c, bt, templateContext(c, r)))
					return
				}
				break
			}
		}
	}
	restJSON(c, http.StatusOK, map[string]any{})
}

// templateFields reads the writable fields of a request (prepare_item_for_database()).
type templateFields struct {
	content, title, description, area *string
	suggestion                        *bool
	author                            int64
}

func strField(c *gin.Context, r *restRequest, key string) *string {
	if _, ok := r.get(c, key); !ok {
		return nil
	}
	v, ok := r.Str(c, key)
	if !ok {
		return nil
	}
	return &v
}

func readTemplateFields(c *gin.Context, r *restRequest) templateFields {
	f := templateFields{content: strField(c, r, "content"), description: strField(c, r, "description"), area: strField(c, r, "area")}
	if v := strField(c, r, "title"); v != nil {
		if raw, isObj := r.Body["title"].(map[string]any); !isObj || raw["raw"] != "" { // empty title.raw keeps the old title
			f.title = v
		}
	}
	if b, ok := r.Bool(c, "is_wp_suggestion"); ok {
		f.suggestion = &b
	}
	f.author, _ = r.Int(c, "author")
	return f
}

// applyTemplateFields writes the fields onto the post; content_save_pre / title_save_pre /
// excerpt_save_pre run kses for users without unfiltered_html.
func (api *restAPI) applyTemplateFields(c *gin.Context, p *store.Post, f templateFields, u *store.User) bool {
	if f.content != nil {
		p.Content = *f.content
	}
	if f.title != nil {
		p.Title = *f.title
	}
	if f.description != nil {
		p.Excerpt = *f.description
	}
	if !u.Can("unfiltered_html", nil) {
		p.Content = wp.KsesPost(p.Content)
		p.Title = wp.KsesData(p.Title)
		p.Excerpt = wp.KsesPost(p.Excerpt)
	}
	if p.Type == wpTemplatePartType && f.area != nil {
		p.Meta["area"] = filterTemplatePartArea(*f.area)
	}
	if p.Type == wpTemplateType && f.suggestion != nil {
		if *f.suggestion {
			p.Meta["is_wp_suggestion"] = "1"
		} else {
			delete(p.Meta, "is_wp_suggestion")
		}
	}
	if f.author != 0 && f.author != u.ID && f.author != p.AuthorID {
		if au, err := api.s.store.UserByID(c.Request.Context(), f.author); err != nil || au == nil {
			restErr(c, http.StatusBadRequest, "rest_invalid_author", "Invalid author ID.")
			return false
		}
	}
	if f.author != 0 {
		p.AuthorID = f.author
	}
	return true
}

// insertTemplatePost inserts a template post keeping its slug when only another theme's copy has it
// (WordPress lets each theme have its own "index"; wp_unique_post_slug is per theme for templates).
func (api *restAPI) insertTemplatePost(ctx context.Context, p *store.Post, theme string) error {
	want := p.Slug
	if err := api.s.store.InsertPost(ctx, p); err != nil {
		return err
	}
	if p.Slug != want && len(api.s.templatePosts(ctx, p.Type, want, theme, []string{"publish", "draft"})) == 0 {
		if _, err := api.s.store.Pool.Exec(ctx, `UPDATE posts SET slug = $2 WHERE id = $1`, p.ID, want); err != nil {
			return err
		}
		p.Slug = want
	}
	return nil
}

func (api *restAPI) templatesChanged(ctx context.Context) { api.s.purgeAll(ctx) }

func (api *restAPI) templateCreate(c *gin.Context, r *restRequest, typ string) {
	u := restCurrent(c)
	if !u.Can("edit_theme_options", nil) {
		templatesDenied(c)
		return
	}
	ctx := c.Request.Context()
	t := api.s.activeTheme()
	theme, _ := r.Str(c, "theme")
	if theme == "" && t != nil {
		theme = t.Slug
	}
	if t == nil || theme != t.Slug {
		restErr(c, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): theme", map[string]any{"params": map[string]string{"theme": "Templates can only be created for the active theme."}})
		return
	}
	slug, _ := r.Str(c, "slug")
	if slug == "" || !validTemplateSlug(slug) {
		restErr(c, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): slug", map[string]any{"params": map[string]string{"slug": "slug is not a valid template slug."}})
		return
	}
	p := &store.Post{Type: typ, Status: "publish", Slug: slug, AuthorID: u.ID, Meta: map[string]any{"theme": theme},
		CommentStatus: "closed", PingStatus: "closed"}
	f := readTemplateFields(c, r)
	if !api.applyTemplateFields(c, p, f, u) {
		return
	}
	if typ == wpTemplatePartType && p.Meta["area"] == nil {
		p.Meta["area"] = "uncategorized"
	}
	if err := api.insertTemplatePost(ctx, p, theme); err != nil {
		restErr(c, http.StatusInternalServerError, "db_insert_error", err.Error())
		return
	}
	api.templatesChanged(ctx)
	bt := api.s.getBlockTemplate(ctx, theme+"//"+p.Slug, typ)
	if bt == nil {
		restErr(c, http.StatusBadRequest, "rest_template_insert_error", "No templates exist with that id.")
		return
	}
	c.Header("Location", api.s.links(c).Home+"/wp-json/wp/v2/"+templateRestBase(typ)+"/"+bt.ID)
	restJSON(c, http.StatusCreated, api.templateObject(c, bt, templateContext(c, r)))
}

func (api *restAPI) templateUpdate(c *gin.Context, r *restRequest, typ string) {
	u := restCurrent(c)
	if !u.Can("edit_theme_options", nil) {
		templatesDenied(c)
		return
	}
	ctx := c.Request.Context()
	id := sanitizeTemplateID(r.Params["id"])
	bt := api.s.getBlockTemplate(ctx, id, typ)
	if bt == nil {
		restErr(c, http.StatusNotFound, "rest_template_not_found", "No templates exist with that id.")
		return
	}
	if src, _ := r.Str(c, "source"); src == "theme" { // revert to the theme's file
		if bt.WpID != 0 {
			if err := api.s.store.DeletePost(ctx, bt.WpID); err != nil {
				restErr(c, http.StatusInternalServerError, "rest_cannot_delete", err.Error())
				return
			}
			api.templatesChanged(ctx)
		}
		if bt = api.s.getBlockTemplate(ctx, id, typ); bt == nil {
			restErr(c, http.StatusNotFound, "rest_template_not_found", "No templates exist with that id.")
			return
		}
		restJSON(c, http.StatusOK, api.templateObject(c, bt, "edit"))
		return
	}
	f := readTemplateFields(c, r)
	var p *store.Post
	if bt.Source == "custom" {
		var err error
		if p, err = api.s.store.GetPost(ctx, bt.WpID); err != nil {
			restErr(c, http.StatusNotFound, "rest_template_not_found", "No templates exist with that id.")
			return
		}
		p.Status = "publish"
		if p.Meta == nil {
			p.Meta = map[string]any{}
		}
	} else {
		// A theme file template becomes the user's copy: unchanged fields come from the file.
		p = &store.Post{Type: typ, Status: "publish", Slug: bt.Slug, AuthorID: u.ID, Title: bt.Title, Excerpt: bt.Description,
			Content: bt.Content, Meta: map[string]any{"theme": bt.Theme, "origin": bt.Source}, CommentStatus: "closed", PingStatus: "closed"}
		if typ == wpTemplatePartType {
			p.Meta["area"] = filterTemplatePartArea(bt.Area)
		}
	}
	if !api.applyTemplateFields(c, p, f, u) {
		return
	}
	if typ == wpTemplatePartType && p.Meta["area"] == nil {
		p.Meta["area"] = "uncategorized"
	}
	var err error
	if p.ID != 0 {
		err = api.s.store.UpdatePost(ctx, p, u.ID)
	} else {
		err = api.insertTemplatePost(ctx, p, bt.Theme)
	}
	if err != nil {
		restErr(c, http.StatusInternalServerError, "db_update_error", err.Error())
		return
	}
	api.templatesChanged(ctx)
	if bt = api.s.getBlockTemplate(ctx, id, typ); bt == nil {
		restErr(c, http.StatusNotFound, "rest_template_not_found", "No templates exist with that id.")
		return
	}
	restJSON(c, http.StatusOK, api.templateObject(c, bt, "edit"))
}

func (api *restAPI) templateDelete(c *gin.Context, r *restRequest, typ string) {
	if !restCurrent(c).Can("edit_theme_options", nil) {
		templatesDenied(c)
		return
	}
	ctx := c.Request.Context()
	bt := api.s.getBlockTemplate(ctx, sanitizeTemplateID(r.Params["id"]), typ)
	if bt == nil {
		restErr(c, http.StatusNotFound, "rest_template_not_found", "No templates exist with that id.")
		return
	}
	if bt.Source != "custom" {
		restErr(c, http.StatusBadRequest, "rest_invalid_template", "Templates based on theme files can't be removed.")
		return
	}
	if force, _ := r.Bool(c, "force"); force {
		prev := api.templateObject(c, bt, "edit")
		if err := api.s.store.DeletePost(ctx, bt.WpID); err != nil {
			restErr(c, http.StatusInternalServerError, "rest_cannot_delete", "The template cannot be deleted.")
			return
		}
		api.templatesChanged(ctx)
		restJSON(c, http.StatusOK, map[string]any{"deleted": true, "previous": prev})
		return
	}
	if bt.Status == "trash" {
		restErr(c, http.StatusGone, "rest_template_already_trashed", "The template has already been deleted.")
		return
	}
	if err := api.s.store.TrashPost(ctx, bt.WpID); err != nil {
		restErr(c, http.StatusInternalServerError, "rest_cannot_delete", "The template cannot be deleted.")
		return
	}
	api.templatesChanged(ctx)
	bt.Status = "trash"
	restJSON(c, http.StatusOK, api.templateObject(c, bt, "edit"))
}

// templateParent is WP_REST_Template_Revisions_Controller::get_parent(), with the permission check
// (edit_post on a template maps to edit_theme_options).
func (api *restAPI) templateParent(c *gin.Context, r *restRequest, typ string) *store.Post {
	if !restCurrent(c).Can("edit_theme_options", nil) {
		forbidden(c, "rest_cannot_read", "Sorry, you are not allowed to view revisions of this post.")
		return nil
	}
	param := r.Params["parent"]
	bt := api.s.getBlockTemplate(c.Request.Context(), sanitizeTemplateID(param), typ)
	if bt == nil {
		restErr(c, http.StatusNotFound, "rest_post_invalid_parent", "Invalid template parent ID.")
		return nil
	}
	if bt.WpID <= 0 {
		restErr(c, http.StatusBadRequest, "rest_invalid_template", "Templates based on theme files can't have revisions.")
		return nil
	}
	p, err := api.s.store.GetPost(c.Request.Context(), bt.WpID)
	if err != nil {
		restErr(c, http.StatusNotFound, "rest_post_invalid_parent", "Invalid template parent ID.")
		return nil
	}
	return p
}

func (api *restAPI) templateRevisionsList(c *gin.Context, r *restRequest, typ string, autosaves bool) {
	p := api.templateParent(c, r, typ)
	if p == nil {
		return
	}
	revs, _ := api.s.revisions(c, p.ID, autosaves, 0)
	out := []any{}
	ctxName := templateContext(c, r)
	for i := range revs {
		if bt := api.s.postBlockTemplate(p, &revs[i]); bt != nil {
			if autosaves {
				bt.RevSub = "autosaves"
			}
			out = append(out, api.templateObject(c, bt, ctxName))
		}
	}
	if !autosaves {
		paginate(c, len(out), 100, 1)
	}
	restJSON(c, http.StatusOK, out)
}

func (api *restAPI) templateRevision(c *gin.Context, r *restRequest, typ string, autosave bool) (*store.Post, *revision) {
	p := api.templateParent(c, r, typ)
	if p == nil {
		return nil, nil
	}
	revs, _ := api.s.revisions(c, p.ID, autosave, 0)
	for i := range revs {
		if revs[i].ID == r.ID() {
			return p, &revs[i]
		}
	}
	if autosave {
		restErr(c, http.StatusNotFound, "rest_post_no_autosave", "There is no autosave revision for this template.")
	} else {
		restErr(c, http.StatusNotFound, "rest_post_invalid_id", "Invalid revision ID.")
	}
	return nil, nil
}

func (api *restAPI) templateRevisionGet(c *gin.Context, r *restRequest, typ string, autosave bool) {
	p, rv := api.templateRevision(c, r, typ, autosave)
	if rv == nil {
		return
	}
	bt := api.s.postBlockTemplate(p, rv)
	if autosave {
		bt.RevSub = "autosaves"
	}
	restJSON(c, http.StatusOK, api.templateObject(c, bt, templateContext(c, r)))
}

func (api *restAPI) templateRevisionDelete(c *gin.Context, r *restRequest, typ string) {
	p, rv := api.templateRevision(c, r, typ, false)
	if rv == nil {
		return
	}
	if force, _ := r.Bool(c, "force"); !force {
		restErr(c, http.StatusNotImplemented, "rest_trash_not_supported", "Revisions do not support trashing. Set 'force=true' to delete.")
		return
	}
	prev := api.templateObject(c, api.s.postBlockTemplate(p, rv), "edit")
	if _, err := api.s.store.Pool.Exec(c, `DELETE FROM post_revisions WHERE id = $1`, rv.ID); err != nil {
		restErr(c, http.StatusInternalServerError, "rest_cannot_delete", "The post cannot be deleted.")
		return
	}
	restJSON(c, http.StatusOK, map[string]any{"deleted": true, "previous": prev})
}

// templateAutosaveCreate is WP_REST_Autosaves_Controller::create_item() for a template: the user's
// autosave revision (a published template is never changed in place).
func (api *restAPI) templateAutosaveCreate(c *gin.Context, r *restRequest, typ string) {
	p := api.templateParent(c, r, typ)
	if p == nil {
		return
	}
	u := restCurrent(c)
	title, content, excerpt := p.Title, p.Content, p.Excerpt
	f := readTemplateFields(c, r)
	if f.title != nil {
		title = *f.title
	}
	if f.content != nil {
		content = *f.content
	}
	if f.description != nil {
		excerpt = *f.description
	}
	if !u.Can("unfiltered_html", nil) {
		title = wp.KsesData(title)
	}
	rv, _, err := api.s.saveAutosave(c, p, u, title, content, excerpt)
	if err != nil {
		restErr(c, http.StatusInternalServerError, "db_insert_error", "Could not save the autosave.")
		return
	}
	bt := api.s.postBlockTemplate(p, &rv)
	bt.RevSub = "autosaves"
	restJSON(c, http.StatusOK, api.templateObject(c, bt, "edit"))
}
