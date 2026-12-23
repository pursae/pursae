package server

import (
	"context"
	"fmt"
	"html"
	"strconv"
	"strings"

	"wpgo/internal/blocks"
	"wpgo/internal/store"
	"wpgo/internal/wp"
)

// Server-rendered Query Loop family and the post/site blocks of the block theme set: core/query,
// post-template, query-pagination (+ next/previous/numbers), query-no-results, post-title,
// post-excerpt, post-date, post-featured-image, post-content, read-more, site-title and site-tagline
// (wp-includes/blocks/query.php, post-template.php, query-pagination*.php, post-*.php, site-*.php).

type queryState struct {
	id         int
	attrs      map[string]any
	display    map[string]any // the query block's displayLayout (block context, the legacy column setting)
	inherit    bool
	page       int
	totalPages int
	total      int
	ran        bool
}

type queryStateKey struct{}

func queryFrom(ctx context.Context) *queryState {
	q, _ := ctx.Value(queryStateKey{}).(*queryState)
	return q
}

func registerQueryBlocks(s *Server) {
	blocks.RegisterContainer("core/query", renderQueryBlock)
	blocks.RegisterContainer("core/post-template", renderPostTemplateBlock)
	blocks.RegisterContainer("core/query-no-results", func(ctx context.Context, b *blocks.Block, _ string) string {
		if q := queryFrom(ctx); q != nil && q.ran && q.total == 0 {
			return blocks.RenderInner(ctx, b)
		}
		return ""
	})
	blocks.RegisterDynamic("core/query-pagination", func(ctx context.Context, b *blocks.Block, content string) string {
		if q := queryFrom(ctx); q == nil || q.totalPages < 2 {
			return ""
		}
		return `<nav ` + wrapperAttrs(ctx, b, "") + ` aria-label="` + rcFrontE(ctx, "Pagination") + `">` + content + `</nav>`
	})
	blocks.RegisterDynamic("core/query-pagination-next", func(ctx context.Context, b *blocks.Block, _ string) string {
		q, rc := queryFrom(ctx), renderFrom(ctx)
		if q == nil || rc == nil || q.page >= q.totalPages {
			return ""
		}
		label := attrStr(b, "label", "Next Page")
		return `<a href="` + html.EscapeString(queryPageURL(rc, q, q.page+1)) + `" ` + wrapperAttrs(ctx, b, "") + `>` + html.EscapeString(label) + ` <span class="wp-block-query-pagination-next-arrow is-arrow-arrow" aria-hidden="true">&rarr;</span></a>`
	})
	blocks.RegisterDynamic("core/query-pagination-previous", func(ctx context.Context, b *blocks.Block, _ string) string {
		q, rc := queryFrom(ctx), renderFrom(ctx)
		if q == nil || rc == nil || q.page <= 1 {
			return ""
		}
		label := attrStr(b, "label", "Previous Page")
		return `<a href="` + html.EscapeString(queryPageURL(rc, q, q.page-1)) + `" ` + wrapperAttrs(ctx, b, "") + `><span class="wp-block-query-pagination-previous-arrow is-arrow-arrow" aria-hidden="true">&larr;</span> ` + html.EscapeString(label) + `</a>`
	})
	blocks.RegisterDynamic("core/query-pagination-numbers", func(ctx context.Context, b *blocks.Block, _ string) string {
		q, rc := queryFrom(ctx), renderFrom(ctx)
		if q == nil || rc == nil || q.totalPages < 2 {
			return ""
		}
		var sb strings.Builder
		for i := 1; i <= q.totalPages; i++ {
			if i == q.page {
				fmt.Fprintf(&sb, `<span aria-current="page" class="page-numbers current">%d</span>`, i)
			} else {
				fmt.Fprintf(&sb, `<a class="page-numbers" href="%s">%d</a>`, html.EscapeString(queryPageURL(rc, q, i)), i)
			}
		}
		return `<div ` + wrapperAttrs(ctx, b, "") + `>` + sb.String() + `</div>`
	})

	blocks.RegisterDynamic("core/post-title", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, p := loopPost(ctx)
		if p == nil {
			return ""
		}
		title := p.Title
		if title == "" {
			return ""
		}
		tag := "h2"
		if lv, ok := b.Attrs["level"].(float64); ok {
			tag = headingTag(int(lv))
		}
		out := rc.s.pllUC(ctx, rc.s.theTitle(ctx, p), 0) // Multi Language: user content, never translated as page text
		if attrBool(b, "isLink", false) {
			rel := ""
			if r := attrStr(b, "rel", ""); r != "" {
				rel = `rel="` + html.EscapeString(r) + `"`
			}
			out = `<a href="` + html.EscapeString(rc.lb.Permalink(p)) + `" target="` + html.EscapeString(attrStr(b, "linkTarget", "_self")) + `" ` + rel + `>` + out + `</a>`
		}
		var classes []string
		if ta := attrStr(b, "textAlign", ""); ta != "" {
			classes = append(classes, "has-text-align-"+ta)
		}
		if hasLinkColor(b) {
			classes = append(classes, "has-link-color")
		}
		return `<` + tag + ` ` + wrapperAttrs(ctx, b, strings.Join(classes, " ")) + `>` + out + `</` + tag + `>`
	})
	blocks.RegisterDynamic("core/post-excerpt", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, p := loopPost(ctx)
		if p == nil {
			return ""
		}
		if p.Password != "" && (rc.c == nil || rc.s.passwordRequired(rc.c, p)) {
			return ""
		}
		// Memberships: a restricted post shows the restriction message instead of its excerpt, as
		// the Latest Posts block and Post Content do.
		if msg, hidden := rc.s.gmemNestedRestricted(ctx, rc.user, p.ID, true); hidden {
			return `<div ` + wrapperAttrs(ctx, b, "") + `>` + msg + `</div>`
		}
		more := attrStr(b, "moreText", "")
		link := html.EscapeString(rc.lb.Permalink(p))
		ex := wp.KsesPost(gmemStripShortcodes(p.Excerpt))
		if ex == "" {
			ex = wp.TrimWords(stripBlocks(gmemStripShortcodes(p.Content)), attrInt(b, "excerptLength", 55), " …")
		}
		out := `<p class="wp-block-post-excerpt__excerpt">` + ex
		if more != "" && attrBool(b, "showMoreOnNewLine", true) {
			out += `</p><p class="wp-block-post-excerpt__more-text"><a class="wp-block-post-excerpt__more-link" href="` + link + `">` + html.EscapeString(more) + `</a></p>`
		} else if more != "" {
			out += ` <a class="wp-block-post-excerpt__more-link" href="` + link + `">` + html.EscapeString(more) + `</a></p>`
		} else {
			out += `</p>`
		}
		return `<div ` + wrapperAttrs(ctx, b, "") + `>` + out + `</div>`
	})
	blocks.RegisterDynamic("core/post-featured-image", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, p := loopPost(ctx)
		if p == nil || p.FeaturedMediaID == 0 {
			return ""
		}
		a := rc.s.attachmentsByIDs(ctx, []int64{p.FeaturedMediaID})[p.FeaturedMediaID] // the request memo (prefetchPosts)
		if a == nil {
			return ""
		}
		size := attrStr(b, "sizeSlug", "post-thumbnail")
		src, w, h := rc.s.uploadURL(ctx, a.FilePath), a.Width, a.Height
		if v := a.Variant(size); v != nil {
			src, w, h = rc.s.uploadURL(ctx, v.FilePath), v.Width, v.Height
		}
		// render_block_core_post_featured_image(): the image's inline style from the block's height,
		// aspect ratio and scale, wp_get_attachment_image's attributes, then the loading optimisation.
		aspect := attrStr(b, "aspectRatio", "")
		extra := ""
		switch {
		case aspect != "":
			extra += "width:100%;height:100%;"
		case attrStr(b, "height", "") != "":
			extra += "height:" + attrStr(b, "height", "") + ";"
		}
		if sc := attrStr(b, "scale", ""); sc != "" {
			extra += "object-fit:" + sc + ";"
		}
		if aspect != "" {
			extra += "aspect-ratio:" + aspect + ";"
		}
		style := ""
		if extra != "" {
			style = ` style="` + html.EscapeString(extra) + `"`
		}
		img := fmt.Sprintf(`<img width="%d" height="%d" src="%s" class="attachment-%s size-%s wp-post-image" alt="%s"%s decoding="async" />`,
			w, h, html.EscapeString(src), html.EscapeString(size), html.EscapeString(size), html.EscapeString(a.Alt), style)
		img = rc.s.imgAddSrcsetSizes(ctx, img, a)
		img = imgAddLoadingAttrs(rc, img)
		img = imgAddAutoSizes(img)
		if attrBool(b, "isLink", false) {
			rel := ""
			if r := attrStr(b, "rel", ""); r != "" {
				rel = ` rel="` + html.EscapeString(r) + `"`
			}
			img = `<a href="` + html.EscapeString(rc.lb.Permalink(p)) + `" target="` + html.EscapeString(attrStr(b, "linkTarget", "_self")) + `"` + rel + `>` + img + `</a>`
		}
		fig := ""
		if aspect != "" {
			fig += "aspect-ratio:" + aspect + ";"
		}
		if w := attrStr(b, "width", ""); w != "" {
			fig += "width:" + w + ";"
		}
		if h := attrStr(b, "height", ""); h != "" {
			fig += "height:" + h + ";"
		}
		return `<figure ` + wrapperAttrsStyle(ctx, b, "", fig) + `>` + img + `</figure>`
	})
	blocks.RegisterDynamic("core/post-content", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, p := loopPost(ctx)
		// render_block_core_post_content(): a post whose content is already rendering ($seen_ids)
		// renders empty.
		if p == nil || rc.depth >= 3 || rc.seenPosts[p.ID] {
			return ""
		}
		if p.Password != "" && (rc.c == nil || rc.s.passwordRequired(rc.c, p)) {
			if rc.c == nil || rc.lb == nil {
				return ""
			}
			// get_the_content() of a protected post is the password form, not the content.
			return `<div ` + wrapperAttrs(ctx, b, "entry-content") + `>` + rc.s.theContent(ctx, rc.c, p, false, rc.lb) + `</div>`
		}
		// Memberships: the inner post's own plans apply, as on its page (its the_content is bypassed).
		if msg, hidden := rc.s.gmemNestedRestricted(ctx, rc.user, p.ID, false); hidden {
			return `<div ` + wrapperAttrs(ctx, b, "entry-content") + `>` + msg + `</div>`
		}
		if !rc.enterNested() {
			return ""
		}
		if rc.seenPosts == nil {
			rc.seenPosts = map[int64]bool{}
		}
		rc.seenPosts[p.ID] = true
		rc.depth++
		defer func() {
			rc.depth--
			delete(rc.seenPosts, p.ID)
		}()
		if rc.c != nil && rc.lb != nil {
			// the_content: the shortcodes of the plugins, the content filters and Multi Language's user
			// content markers, as on the Go-template pages (theContent), so a page without a post of its
			// own (the shop's cart, checkout and payment pages) renders its markup in the block template.
			singular := rc.q != nil && rc.q.Post != nil && rc.q.Post.ID == p.ID && (rc.q.Kind == "single" || rc.q.Kind == "page" || rc.q.Kind == "front-page")
			if body, ok := rc.mainContent[p.ID]; ok && singular {
				return `<div ` + wrapperAttrs(ctx, b, "entry-content") + `>` + body + `</div>`
			}
			return `<div ` + wrapperAttrs(ctx, b, "entry-content") + `>` + rc.s.pllUC(ctx, rc.s.theContent(ctx, rc.c, p, singular, rc.lb), p.ID) + `</div>`
		}
		return `<div ` + wrapperAttrs(ctx, b, "entry-content") + `>` + blocks.Render(ctx, rc.s.gmemNestedShortcodes(ctx, rc.user, rc.s.cspTrustPostContent(ctx, p))) + `</div>`
	})
	blocks.RegisterDynamic("core/read-more", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, p := loopPost(ctx)
		if p == nil {
			return ""
		}
		text := attrStr(b, "content", rc.s.frontT(ctx, "Read more"))
		return `<a ` + wrapperAttrs(ctx, b, "") + ` href="` + html.EscapeString(rc.lb.Permalink(p)) + `" target="` + html.EscapeString(attrStr(b, "linkTarget", "_self")) + `">` + wp.KsesPost(text) + `</a>`
	})
	blocks.RegisterDynamic("core/query-title", renderQueryTitle)           // below
	blocks.RegisterDynamic("core/term-description", renderTermDescription) // below
	blocks.RegisterDynamic("core/site-title", renderSiteTitle)             // fse_blocks.go
	blocks.RegisterDynamic("core/site-tagline", renderSiteTagline)         // fse_blocks.go
}

// loopPost is the post a post-* block renders: the current Query Loop item, else the post whose
// content is rendering, else the queried post.
func loopPost(ctx context.Context) (*renderCtx, *store.Post) {
	rc := renderFrom(ctx)
	if rc == nil {
		return nil, nil
	}
	id := rc.postID
	if id == 0 && rc.q != nil && rc.q.Post != nil {
		return rc, rc.q.Post
	}
	if id == 0 {
		return rc, nil
	}
	if rc.q != nil && rc.q.Post != nil && rc.q.Post.ID == id {
		return rc, rc.q.Post
	}
	if p := rc.loopPosts[id]; p != nil {
		return rc, p // the Query Loop listed it with the query's visibility already applied
	}
	p, err := rc.s.store.GetPost(ctx, id)
	if err != nil || p.Status != "publish" && (rc.user == nil || !rc.user.Can("read_post", p)) {
		return rc, nil
	}
	return rc, p
}

func queryPageURL(rc *renderCtx, q *queryState, n int) string {
	if rc.c == nil {
		return "#"
	}
	u := *rc.c.Request.URL
	if q.inherit {
		// get_pagenum_link(): the main query's archive URL, its query arguments kept (?post_type=book
		// under plain permalinks).
		if rc.q != nil {
			return rc.lb.Paged(rc.s.archiveBase(rc.q, rc.lb), n)
		}
		return rc.lb.Paged(rc.lb.HomeURL(u.Path), n)
	}
	v := u.Query()
	key := "query-" + strconv.Itoa(q.id) + "-page"
	if n <= 1 {
		v.Del(key)
	} else {
		v.Set(key, strconv.Itoa(n))
	}
	u.RawQuery = v.Encode()
	return u.String()
}

func renderQueryBlock(ctx context.Context, b *blocks.Block, _ string) string {
	rc := renderFrom(ctx)
	if rc == nil {
		return ""
	}
	attrs, _ := b.Attrs["query"].(map[string]any)
	if attrs == nil {
		attrs = map[string]any{}
	}
	st := &queryState{id: attrInt(b, "queryId", 0), attrs: attrs, page: 1}
	st.display, _ = b.Attrs["displayLayout"].(map[string]any)
	st.inherit, _ = attrs["inherit"].(bool)
	if st.inherit && rc.q != nil {
		st.page = max(rc.q.Paged, 1)
	} else if rc.c != nil {
		if n, _ := strconv.Atoi(rc.c.Query("query-" + strconv.Itoa(st.id) + "-page")); n > 1 {
			st.page = n
		}
	}
	// render_block_core_query: the saved markup (its wrapper included) with the inner blocks rendered.
	return blocks.RenderInner(context.WithValue(ctx, queryStateKey{}, st), b)
}

func qInts(v any) []int64 {
	arr, _ := v.([]any)
	var out []int64
	for _, e := range arr {
		switch n := e.(type) {
		case float64:
			out = append(out, int64(n))
		case string:
			if i, err := strconv.ParseInt(n, 10, 64); err == nil {
				out = append(out, i)
			}
		}
	}
	return out
}

func renderPostTemplateBlock(ctx context.Context, b *blocks.Block, _ string) string {
	rc, st := renderFrom(ctx), queryFrom(ctx)
	if rc == nil || st == nil || rc.depth >= 3 {
		return ""
	}
	var posts []*store.Post
	var err error
	a := st.attrs
	if st.inherit && rc.q != nil && rc.q.Kind != "" && rc.q.Post == nil {
		var total, per int
		posts, total, per, err = rc.s.mainPosts(ctx, rc.q, rc.user)
		if per > 0 {
			st.totalPages = (total + per - 1) / per
		}
		st.total = total
	} else {
		pt, _ := a["postType"].(string)
		if pt == "" {
			pt = "post"
		}
		if !siteViewableType(pt) && !(pt == "product" && rc.s.gooOn()) {
			// Not viewable on the front (a public=false Custom Fields type, a template, ...):
			// list nothing, and count the query as run so no "no results" fallback shows.
			st.ran = true
			return ""
		}
		per := 10
		if n, ok := a["perPage"].(float64); ok && n > 0 {
			per = int(n)
		} else if n := rc.s.settings.Int("posts_per_page"); n > 0 {
			per = n
		}
		per = min(per, 100)
		q := store.PostQuery{Types: []string{pt}, Statuses: []string{"publish"}, PerPage: per, Page: st.page, Loc: rc.s.loc(),
			OrderBy: "date", Order: "desc"}
		if o, _ := a["order"].(string); o != "" {
			q.Order = o
		}
		if o, _ := a["orderBy"].(string); o != "" {
			q.OrderBy = o
		}
		// build_query_vars_from_query_block(): one tax_query clause per taxonomy, AND-joined (a post
		// must be in one of the chosen terms of every taxonomy). The newer shape nests them under
		// include / exclude.
		if tq, ok := a["taxQuery"].(map[string]any); ok {
			addClauses := func(m map[string]any, exclude bool) {
				for _, ids := range m {
					if list := qInts(ids); len(list) > 0 {
						q.TermClauses = append(q.TermClauses, store.TermClause{IDs: list, Exclude: exclude})
					}
				}
			}
			inc, hasInc := tq["include"].(map[string]any)
			exc, hasExc := tq["exclude"].(map[string]any)
			if hasInc || hasExc {
				addClauses(inc, false)
				addClauses(exc, true)
			} else {
				addClauses(tq, false)
			}
		}
		if parents := qInts(a["parents"]); len(parents) > 0 {
			q.ParentIDs = parents
		}
		if fs, ok := a["format"].([]any); ok {
			for _, f := range fs {
				if v, _ := f.(string); v != "" {
					q.Formats = append(q.Formats, v)
				}
			}
		}
		// offset skips the first posts of the query on every page: ($per * ($page - 1)) + offset.
		offset := 0
		if n, ok := a["offset"].(float64); ok && n > 0 {
			offset = int(n)
			o := offset + per*(max(st.page, 1)-1)
			q.Offset = &o
		}
		if ids := qInts([]any{a["author"]}); len(ids) == 1 && ids[0] > 0 {
			q.AuthorID = ids[0]
		}
		if s, _ := a["search"].(string); s != "" {
			q.Search = s
		}
		q.ExcludeID = append(qInts(a["exclude"]), rc.s.gooListingKindsSearch(ctx, []string{pt}, q.Search)...) // "post" kind covers pages and CPTs too
		if sv, _ := a["sticky"].(string); sv == "only" {
			t := true
			q.Sticky = &t
		} else if sv == "exclude" {
			f := false
			q.Sticky = &f
		}
		var total int
		posts, total, err = rc.s.store.QueryPosts(ctx, q)
		total = max(total-offset, 0) // the skipped posts are not paged through
		st.total = total
		st.totalPages = (total + per - 1) / per
		if mp := attrIntMap(a, "pages"); mp > 0 && st.totalPages > mp {
			st.totalPages = mp
		}
	}
	st.ran = true
	if err != nil || len(posts) == 0 {
		return ""
	}
	prev, prevLoop := rc.postID, rc.mainLoop
	defer func() { rc.postID, rc.mainLoop = prev, prevLoop }()
	rc.mainLoop = rc.mainLoop || st.inherit // the main query's loop: in_the_loop() && is_main_query(), its first images are not lazy
	rc.depth++
	defer func() { rc.depth-- }()
	// The loop's terms, authors and featured images in one query each (prefetchPosts), and its posts
	// for loopPost.
	rc.s.prefetchPosts(ctx, posts)
	if rc.loopPosts == nil {
		rc.loopPosts = map[int64]*store.Post{}
	}
	for _, p := range posts {
		rc.loopPosts[p.ID] = p
	}
	var sb strings.Builder
	for _, p := range posts {
		rc.postID = p.ID
		inner := blocks.RenderInner(ctx, b)
		sb.WriteString(`<li class="` + html.EscapeString(strings.Join(rc.s.postClass(ctx, rc, p, "wp-block-post"), " ")) + `">` + inner + `</li>`)
	}
	return `<ul ` + wrapperAttrs(ctx, b, postTemplateClasses(st, b)) + `>` + sb.String() + `</ul>`
}

// postTemplateClasses are the classes render_block_core_post_template adds to the wrapper: the legacy
// flex columns of the query's displayLayout, has-link-color, and the grid layout's column count.
func postTemplateClasses(st *queryState, b *blocks.Block) string {
	var cls string
	if t, _ := st.display["type"].(string); t == "flex" {
		cols := st.display["columns"]
		if f, ok := cols.(float64); ok {
			cols = strconv.FormatFloat(f, 'f', -1, 64)
		}
		cls = fmt.Sprintf("is-flex-container columns-%v", cols)
	}
	style, _ := b.Attrs["style"].(map[string]any)
	if el, _ := style["elements"].(map[string]any); el != nil {
		if link, _ := el["link"].(map[string]any); link != nil {
			if c, _ := link["color"].(map[string]any); c != nil && c["text"] != nil {
				cls += " has-link-color"
			}
		}
	}
	if layout, _ := b.Attrs["layout"].(map[string]any); layout != nil && layout["type"] == "grid" {
		if n := layout["columnCount"]; n != nil && n != float64(0) && n != "" {
			if f, ok := n.(float64); ok {
				n = strconv.FormatFloat(f, 'f', -1, 64)
			}
			cls += " " + wp.SanitizeTitle(fmt.Sprintf("columns-%v", n))
			if m := layout["minimumColumnWidth"]; m != nil && m != "" {
				cls += " has-native-responsive-grid"
			}
		}
	}
	return strings.TrimSpace(cls)
}

func attrIntMap(m map[string]any, key string) int {
	if v, ok := m[key].(float64); ok {
		return int(v)
	}
	return 0
}

// renderQueryTitle is render_block_core_query_title(): the archive title ("Category: <span>Name</span>",
// the name alone without the prefix) or the search results heading of the main query; "" on any other page.
func renderQueryTitle(ctx context.Context, b *blocks.Block, _ string) string {
	rc := renderFrom(ctx)
	if rc == nil || rc.q == nil {
		return ""
	}
	q := rc.q
	title := ""
	switch attrStr(b, "type", "") {
	case "archive":
		switch q.Kind {
		case "category", "tag", "taxonomy", "author", "date", "post-type-archive":
		default:
			return ""
		}
		full, plain := rc.s.archiveTitle(ctx, q)
		title = full
		if !attrBool(b, "showPrefix", true) {
			title = plain
		}
	case "search":
		if q.Kind != "search" {
			return ""
		}
		title = rc.s.frontE(ctx, "Search results")
		if attrBool(b, "showSearchTerm", true) {
			title = rc.s.frontH(ctx, "Search results for: &#8220;%s&#8221;", html.EscapeString(q.Search))
		}
		if q.Paged > 1 {
			title += " &#8211; " + rc.s.frontH(ctx, "Page %s", strconv.Itoa(q.Paged))
		}
	default:
		return ""
	}
	tag := "h1"
	if lv := attrInt(b, "level", 1); lv >= 1 && lv <= 6 {
		tag = "h" + strconv.Itoa(lv)
	} else if lv == 0 {
		tag = "p"
	}
	cls := ""
	if ta := attrStr(b, "textAlign", ""); ta != "" {
		cls = "has-text-align-" + ta
	}
	return "<" + tag + " " + wrapperAttrs(ctx, b, cls) + ">" + title + "</" + tag + ">"
}

// renderTermDescription is render_block_core_term_description(): the description of the queried
// category, tag or taxonomy term; "" without one.
func renderTermDescription(ctx context.Context, b *blocks.Block, _ string) string {
	rc := renderFrom(ctx)
	if rc == nil || rc.q == nil || rc.q.Term == nil {
		return ""
	}
	switch rc.q.Kind {
	case "category", "tag", "taxonomy":
	default:
		return ""
	}
	desc := wp.Autop(html.EscapeString(rc.q.Term.Description))
	if strings.TrimSpace(desc) == "" {
		return ""
	}
	cls := ""
	if ta := attrStr(b, "textAlign", ""); ta != "" {
		cls = "has-text-align-" + ta
	}
	return "<div " + wrapperAttrs(ctx, b, cls) + ">" + desc + "</div>"
}
