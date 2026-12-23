package server

import (
	"context"
	"fmt"
	"html"
	"html/template"
	"io/fs"
	"net/url"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"

	"wpgo/internal/links"
	"wpgo/internal/store"
	"wpgo/web"
)

// wpHead reproduces what wp_head() prints on a fresh install; the theme adds its enqueued assets.
func (s *Server) wpHead(c *gin.Context, q *siteQuery, lb *links.Builder, adminBar bool, v *siteView) template.HTML {
	site := html.EscapeString(v.SiteName)
	var sb strings.Builder
	sb.WriteString(s.gooikeHead(c))   // Gooike: Consent Mode defaults first, banner styles, head scripts (gooike_front.go)
	sb.WriteString(s.pixelHead(c, q)) // Pursae Pixel: platform tags, inert until consent (pixelgo_front.go)
	sb.WriteString(s.gooHead(c, q))   // Goocommerce: store styles (goo_front.go)
	sb.WriteString(s.forumHead(c, q)) // Pursae Forum: forum.css on forum views and [pursae_forum] pages (forum_render.go)
	sb.WriteString(v.Theme.HeadTop)
	seo := ""
	if q.Forum == "" { // a Pursae Forum view is a synthetic page: its robots meta and canonical come from the forum
		seo = s.seogoHead(c, q, lb) // Pursae SEO replaces the robots meta and the canonical link (seogo_head.go)
	}
	storePrivate := q.Store == "cart" || q.Store == "checkout" || q.Store == "myaccount"
	if seo != "" {
		sb.WriteString(seo)
	} else if forumNoindex(c, q) && s.settings.Bool("blog_public") && !q.Preview {
		sb.WriteString("<meta name='robots' content='noindex, follow' />\n") // Pursae Forum: login, register, search, …
	} else if storePrivate && s.settings.Bool("blog_public") && !q.Preview {
		sb.WriteString("<meta name='robots' content='noindex, follow' />\n") // Pursae Commerce: wc_page_noindex
	} else if s.settings.Bool("blog_public") && q.Kind == "search" && !q.Preview {
		sb.WriteString("<meta name='robots' content='noindex, follow, max-image-preview:large' />\n") // wp_robots_noindex_search()
	} else if s.settings.Bool("blog_public") && q.Kind != "404" && !q.Preview {
		sb.WriteString("<meta name='robots' content='max-image-preview:large' />\n")
	} else {
		sb.WriteString("<meta name='robots' content='noindex, nofollow' />\n")
	}
	fmt.Fprintf(&sb, "<link rel=\"alternate\" type=\"application/rss+xml\" title=\"%s\" href=\"%s\" />\n", s.frontEf(c, "%1$s %2$s Feed", site, "&raquo;"), html.EscapeString(lb.FeedLink("")))
	if !s.commentsOff() { // no comment feeds while comments are off site-wide
		fmt.Fprintf(&sb, "<link rel=\"alternate\" type=\"application/rss+xml\" title=\"%s\" href=\"%s\" />\n", s.frontEf(c, "%1$s %2$s Comments Feed", site, "&raquo;"), html.EscapeString(lb.FeedLink("comments_rss2")))
	}
	if (q.Kind == "single" || q.Kind == "page") && q.Post != nil && !s.commentsOff() && (s.commentsOpen(q.Post) || q.Post.PingStatus == "open" || q.Post.CommentCount > 0) {
		fmt.Fprintf(&sb, "<link rel=\"alternate\" type=\"application/rss+xml\" title=\"%s\" href=\"%s\" />\n",
			s.frontEf(c, "%1$s %2$s %3$s Comments Feed", site, "&raquo;", html.EscapeString(q.Post.Title)), html.EscapeString(lb.PostCommentsFeed(q.Post)))
	}
	if q.Term != nil {
		format, args := "%1$s %2$s %3$s %4$s Feed", []string{site, "&raquo;", html.EscapeString(q.Term.Name)}
		switch q.Term.Taxonomy {
		case "category":
			format = "%1$s %2$s %3$s Category Feed"
		case "post_tag":
			format = "%1$s %2$s %3$s Tag Feed"
		default:
			label := ""
			if d := siteTaxonomy(q.Term.Taxonomy); d != nil {
				label = d.label("singular_name")
			}
			args = append(args, html.EscapeString(label))
		}
		fmt.Fprintf(&sb, "<link rel=\"alternate\" type=\"application/rss+xml\" title=\"%s\" href=\"%s\" />\n", s.frontEf(c, format, args...),
			html.EscapeString(strings.TrimSuffix(lb.TermLink(q.Term), "/")+"/feed/"))
	}
	if adminBar {
		sb.WriteString("<link rel='stylesheet' id='dashicons-css' href='/wp-includes/css/dashicons.min.css' media='all' />\n")
		sb.WriteString("<link rel='stylesheet' id='admin-bar-css' href='/wp-includes/css/admin-bar.min.css' media='all' />\n")
		sb.WriteString("<link rel='stylesheet' id='wpgo-brand-css' href='/wp-includes/css/wpgo-brand.css?ver=" + Version + "' media='all' />\n")
		sb.WriteString("<style id='admin-bar-inline-css'>\n@media screen { html { margin-top: 32px !important; } }\n@media screen and ( max-width: 782px ) { html { margin-top: 46px !important; } }\n</style>\n")
	}
	if s.useBlockTemplates(v.Theme) {
		// A block template page, like a block theme in WordPress (should_load_separate_core_block_assets):
		// the styles of the blocks the page uses, then the block library's common rules inline.
		sb.WriteString(blockStylesMarker)
		sb.WriteString("<style id='wp-block-library-inline-css'>\n" + s.webFile("wp-includes/css/dist/block-library/common.min.css") + "\n</style>\n")
	} else if v.Theme.BlockStyles != nil {
		sb.WriteString(blockStylesMarker) // the styles of the blocks the page uses (blockStylesFor)
	} else {
		if v.Theme.Slug == wbHelloSlug {
			// Hello Pursae's pages are mostly builder parts: like should_load_separate_core_block_assets,
			// the block library's common rules plus only the styles of the core blocks the page prints,
			// instead of the whole 140 KB render-blocking library.
			sb.WriteString("<link rel='stylesheet' id='wp-block-library-css' href='/wp-includes/css/dist/block-library/common.min.css?ver=" + Version + "' media='all' />\n")
			sb.WriteString(blockStylesMarker)
		} else {
			sb.WriteString("<link rel='stylesheet' id='wp-block-library-css' href='/wp-includes/css/dist/block-library/style.min.css?ver=" + Version + "' media='all' />\n")
		}
		sb.WriteString("<style id='wp-block-library-theme-inline-css'>\n" + s.webFile("wp-includes/css/dist/block-library/theme.min.css") + "\n</style>\n")
		sb.WriteString("<style id='classic-theme-styles-inline-css'>\n" + s.webFile("wp-includes/css/classic-themes.min.css") + "\n</style>\n")
		sb.WriteString("<style id='global-styles-inline-css'>\n" + s.webFile("wp-includes/css/global-styles-classic.css") + "\n</style>\n")
	}
	sb.WriteString(blockSupportsMarker) // block supports CSS of the page's blocks (block_supports.go)
	if v.Theme.Head != nil {
		sb.WriteString(v.Theme.Head(s, c, v))
	}
	sb.WriteString("<link rel=\"https://api.w.org/\" href=\"" + html.EscapeString(lb.HomeURL("/wp-json/")) + "\" />\n")
	if q.Forum == "" { // a Pursae Forum view's synthetic page has no permalink to embed
		sb.WriteString(oembedDiscoveryLinks(lb, q)) // wp_oembed_add_discovery_links() (rest_oembed.go)
	}
	if !s.asHideVersion() { // AdminSecGo can hide the version
		sb.WriteString("<meta name=\"generator\" content=\"Pursae " + Version + "\" />\n")
	}
	storeArchive := q.Store == "shop" || q.Store == "product_cat" || q.Store == "product_tag" || q.Store == "product_attr"
	switch {
	case q.Forum != "":
		// A forum view is a synthetic page with no id: its canonical is the forum URL, no shortlink.
		if q.ForumURL != "" {
			u := q.ForumURL
			if q.Paged > 1 {
				u = strings.TrimSuffix(u, "/") + "/page/" + itoa64(int64(q.Paged)) + "/"
			}
			fmt.Fprintf(&sb, "<link rel=\"canonical\" href=\"%s\" />\n", html.EscapeString(u))
		}
		if x := s.forumPllXDefault(c, q); x != "" { // Pursae Multi Language: the hreflang links come from golylangHTML
			fmt.Fprintf(&sb, "<link rel=\"alternate\" href=\"%s\" hreflang=\"x-default\" />\n", html.EscapeString(x))
		}
		sb.WriteString(s.forumSEOHead(c, q)) // v0.2.5: description and Open Graph of public views (forum_render.go)
	case storeArchive:
		// A store archive is a synthetic page whose id may be a term id: its canonical is the store URL.
		if seo == "" && q.StoreURL != "" {
			u := q.StoreURL
			if q.Paged > 1 {
				u = lb.Paged(u, q.Paged)
			}
			fmt.Fprintf(&sb, "<link rel=\"canonical\" href=\"%s\" />\n", html.EscapeString(u))
		}
	case (q.Kind == "single" || q.Kind == "page" || q.Kind == "front-page") && q.Post != nil:
		if seo == "" {
			can := lb.Permalink(q.Post)
			if q.Store == "product" && q.StoreURL != "" {
				can = q.StoreURL
			}
			fmt.Fprintf(&sb, "<link rel=\"canonical\" href=\"%s\" />\n", html.EscapeString(can))
		}
		short := "/?p="
		if q.Post.Type == "page" && q.Store != "product" {
			short = "/?page_id="
		}
		fmt.Fprintf(&sb, "<link rel='shortlink' href='%s' />\n", html.EscapeString(lb.HomeURL(short+itoa64(q.Post.ID))))
	}
	sb.WriteString(customizeHead(v))                                                                    // custom background, site icon, Additional CSS
	sb.WriteString(string(s.pluginStyleTags("front", "")) + string(s.pluginScriptTags("front", false))) // plugin assets
	// Wasm plugins (content:filter): the filter receives the head markup so far and returns it with
	// their additions; without content:html the additions are sanitised like any content filter.
	return template.HTML(s.filterNoncedMarkup(c.Request.Context(), "wp_head", sb.String()))
}

// filterNoncedMarkup runs a Wasm content filter over markup that holds trusted nonced scripts;
// applyFilters hides the nonce placeholder from the plugin (maskNoncePlaceholder).
func (s *Server) filterNoncedMarkup(ctx context.Context, name, markup string) string {
	out, _ := s.applyFilters(ctx, name, markup).(string)
	return out
}

// wpFooter is wp_footer(): comment-reply on singular views with threaded comments, and the admin bar script.
func (s *Server) wpFooter(c *gin.Context, q *siteQuery, lb *links.Builder, adminBar bool) template.HTML {
	var sb strings.Builder
	if (q.Kind == "single" || q.Kind == "page" || q.Kind == "front-page") && q.Post != nil && s.commentsOpen(q.Post) && s.settings.Bool("thread_comments") {
		sb.WriteString("<script" + cspNonceAttr() + " src=\"/wp-includes/js/comment-reply.min.js?ver=" + Version + "\" id=\"comment-reply-js\" async data-wp-strategy=\"async\"></script>\n")
	}
	if adminBar {
		sb.WriteString("<script" + cspNonceAttr() + " src=\"/wp-includes/js/hoverintent-js.min.js?ver=2.2.1\" id=\"hoverintent-js-js\"></script>\n") // admin-bar.js dependency
		sb.WriteString("<script" + cspNonceAttr() + " src=\"/wp-includes/js/admin-bar.min.js?ver=" + Version + "\" id=\"admin-bar-js\"></script>\n")
	}
	sb.WriteString(string(s.pluginScriptTags("front", true)))                                 // plugin footer scripts
	sb.WriteString(s.gooikeFooter(c))                                                         // Gooike: banner, preferences, footer scripts (gooike_front.go)
	sb.WriteString(s.pixelFooter(c, q))                                                       // Pursae Pixel: page config and pixelgo.js (pixelgo_front.go)
	sb.WriteString(s.analyticsFooter(c, q))                                                   // Pursae Analytics: the cookieless counter (analytics.go)
	sb.WriteString(s.gooFooter(c, q))                                                         // Goocommerce: store scripts, store notice (goo_front.go)
	sb.WriteString(s.pllCookieScript(c))                                                      // Multi Language: the language cookie behind a page cache (golylang.go)
	return template.HTML(s.filterNoncedMarkup(c.Request.Context(), "wp_footer", sb.String())) // Wasm plugins, see wpHead
}

// webFile returns an embedded asset as text (inline styles).
func (s *Server) webFile(name string) string {
	memo := s.webFileMemoable(name)
	if memo {
		if v, ok := webFileMemo.Load(name); ok {
			return v.(string)
		}
	}
	b, err := fs.ReadFile(s.web, name)
	if err != nil {
		return ""
	}
	out := strings.TrimSpace(string(b))
	if memo {
		webFileMemo.Store(name, out)
	}
	return out
}

// webFileMemo holds webFile's results for files of the binary's embedded assets, which never change:
// several are inlined into every page head (and every block's style), and each was read and copied
// per call. The names are the callers' fixed paths and the block style directories, a bounded set.
var webFileMemo sync.Map // name -> trimmed content

// webFileMemoable reports whether name always reads the same from s.web: assets come from the binary
// (not PURSAE_WEB_DIR, read live) and name is not under themes/, where overlayFS serves an edited
// copy as soon as it is saved. Servers on any other file system (tests) are never memoised.
func (s *Server) webFileMemoable(name string) bool {
	if s.cfg.WebDir != "" || strings.HasPrefix(name, "themes/") {
		return false
	}
	base := s.web
	if o, ok := base.(overlayFS); ok {
		base = o.base
	}
	return base == web.FS("") // the embed.FS value; comparing it with another type is false, not a panic
}

// frontAdminBar is the toolbar shown on the site to logged-in users (wp_admin_bar_render()), in the
// language the user has in the admin.
func (s *Server) frontAdminBar(c *gin.Context, q *siteQuery, lb *links.Builder, u *store.User) template.HTML {
	esc := html.EscapeString
	site := esc(s.settings.String("blogname"))
	var sb strings.Builder
	sb.WriteString(`<div id="wpadminbar" class="nojq nojs">
	<a class="screen-reader-shortcut" href="#wp-toolbar" tabindex="1">Skip to toolbar</a>
	<div class="quicklinks" id="wp-toolbar" role="navigation" aria-label="Toolbar">
		<ul role='menu' id='wp-admin-bar-root-default' class="ab-top-menu">`)
	// Pursae Modern draws the site toolbar like its admin header (modern/topbar.css, body.pm-front).
	barTheme := adminThemeFor(u)
	modern := barTheme.Modern()
	brand, initial := "", ""
	if modern {
		brand = `<span class="pm-brand-name" aria-hidden="true">Pursae</span>`
		initial = `<span class="pm-site-initial" aria-hidden="true">` + esc(siteInitial(s.settings.String("blogname"))) + `</span>`
	}
	sb.WriteString(`<li role='group' id='wp-admin-bar-wp-logo'><a class='ab-item' role="menuitem" href='/wp-admin/about'><span class="ab-icon" aria-hidden="true"></span>` + brand + `<span class="screen-reader-text">About Pursae</span></a></li>`)
	fmt.Fprintf(&sb, `<li role='group' id='wp-admin-bar-site-name' class="menupop"><a class='ab-item' role="menuitem" aria-expanded="false" href='/wp-admin/'>%s<span translate="no">%s</span></a><div class="ab-sub-wrapper"><ul role='menu' id='wp-admin-bar-site-name-default' class="ab-submenu">`, initial, site)
	if u.Can("read", nil) {
		sb.WriteString(`<li role='group' id='wp-admin-bar-dashboard'><a class='ab-item' role="menuitem" href='/wp-admin/'>Dashboard</a></li>`)
	}
	sb.WriteString(`</ul>`)
	// A block theme rendered from block templates has no widgets, classic menus or Customizer; the
	// toolbar links the Site Editor at the page's template instead (wp_admin_bar_edit_site_menu()).
	theme := s.activeTheme()
	blockTheme := s.useBlockTemplates(theme) // with the Web Builder on too (#317)
	if u.Can("switch_themes", nil) {
		sb.WriteString(`<ul role='menu' id='wp-admin-bar-appearance' class="ab-submenu"><li role='group' id='wp-admin-bar-themes'><a class='ab-item' role="menuitem" href='/wp-admin/themes'>Themes</a></li>`)
		if !blockTheme {
			sb.WriteString(`<li role='group' id='wp-admin-bar-widgets'><a class='ab-item' role="menuitem" href='/wp-admin/widgets'>Widgets</a></li><li role='group' id='wp-admin-bar-menus'><a class='ab-item' role="menuitem" href='/wp-admin/nav-menus'>Menus</a></li>`)
		}
		sb.WriteString(`</ul>`)
	}
	sb.WriteString(`</div></li>`)
	switch {
	case blockTheme && u.Can("edit_theme_options", nil):
		href := "/wp-admin/site-editor?postType=wp_template&canvas=edit"
		if bt, ok := s.blockTemplateFor(c.Request.Context(), theme, q); ok {
			href = "/wp-admin/site-editor?postType=wp_template&postId=" + url.QueryEscape(theme.Slug+"//"+bt.slug) + "&canvas=edit"
		}
		sb.WriteString(`<li role='group' id='wp-admin-bar-site-editor'><a class='ab-item' role="menuitem" href='` + esc(href) + `'>Edit Site</a></li>`)
	case u.Can("edit_theme_options", nil) && !s.wbOn(): // the builder's site settings replace the Customizer
		sb.WriteString(`<li role='group' id='wp-admin-bar-customize' class="hide-if-no-customize"><a class='ab-item' role="menuitem" href='/wp-admin/customize'>Customize</a></li>`)
	}
	if u.Can("moderate_comments", nil) {
		var pending int
		_ = s.store.Pool.QueryRow(c, `SELECT count(*) FROM comments WHERE status='pending'`).Scan(&pending)
		fmt.Fprintf(&sb, `<li role='group' id='wp-admin-bar-comments'><a class='ab-item' role="menuitem" href='/wp-admin/edit-comments'><span class="ab-icon" aria-hidden="true"></span><span class="ab-label awaiting-mod pending-count count-%d" aria-hidden="true">%d</span><span class="screen-reader-text comments-in-moderation-text">%d Comments in moderation</span></a></li>`, pending, pending, pending)
	}
	if u.Can("edit_posts", nil) {
		sb.WriteString(`<li role='group' id='wp-admin-bar-new-content' class="menupop"><a class='ab-item' role="menuitem" aria-expanded="false" href='/wp-admin/post-new'><span class="ab-icon" aria-hidden="true"></span><span class="ab-label">New</span></a><div class="ab-sub-wrapper"><ul role='menu' id='wp-admin-bar-new-content-default' class="ab-submenu"><li role='group' id='wp-admin-bar-new-post'><a class='ab-item' role="menuitem" href='/wp-admin/post-new'>Post</a></li>`)
		if u.Can("upload_files", nil) {
			sb.WriteString(`<li role='group' id='wp-admin-bar-new-media'><a class='ab-item' role="menuitem" href='/wp-admin/media-new'>Media</a></li>`)
		}
		if u.Can("edit_pages", nil) {
			sb.WriteString(`<li role='group' id='wp-admin-bar-new-page'><a class='ab-item' role="menuitem" href='/wp-admin/post-new?post_type=page'>Page</a></li>`)
		}
		if u.Can("create_users", nil) {
			sb.WriteString(`<li role='group' id='wp-admin-bar-new-user'><a class='ab-item' role="menuitem" href='/wp-admin/user-new'>User</a></li>`)
		}
		sb.WriteString(`</ul></div></li>`)
	}
	if q.Post != nil && q.Forum == "" && u.Can("edit_post", q.Post) { // a forum view's synthetic page has nothing to edit
		label := "Edit Post"
		if q.Post.Type == "page" {
			label = "Edit Page"
		}
		fmt.Fprintf(&sb, `<li role='group' id='wp-admin-bar-edit'><a class='ab-item' role="menuitem" href='%s'>%s</a></li>`, esc(links.EditLink(q.Post.ID)), label)
	} else if q.Term != nil && u.Can("manage_categories", nil) {
		label := map[string]string{"category": "Edit Category", "post_tag": "Edit Tag"}[q.Term.Taxonomy]
		fmt.Fprintf(&sb, `<li role='group' id='wp-admin-bar-edit'><a class='ab-item' role="menuitem" href='/wp-admin/term?taxonomy=%s&amp;tag_ID=%d'>%s</a></li>`, q.Term.Taxonomy, q.Term.ID, label)
	}
	sb.WriteString(s.wbAdminBarNode(c, q, u))     // Pursae Web Builder: Edit with Pursae Web Builder (webbuilder_admin.go)
	sb.WriteString(string(s.maintAdminBar(c, u))) // Maintenance-Go
	sb.WriteString(s.pllVisualAdminBarNode(c, u)) // Pursae Multi Language: Translate Page (golylang_visual.go)
	sb.WriteString(`</ul><ul role='menu' id='wp-admin-bar-top-secondary' class="ab-top-secondary ab-top-menu">`)
	sAction, sHidden := searchFormAction(lb) // the language home (Golylang)
	sb.WriteString(`<li role='group' id='wp-admin-bar-search' class="admin-bar-search"><div class="ab-item ab-empty-item" tabindex="-1" role="menuitem"><form action="` + esc(sAction) + `" method="get" id="adminbarsearch"><input class="adminbar-input" name="s" id="adminbar-search" type="text" value="` + esc(q.Search) + `" maxlength="150" translate="no" /><label for="adminbar-search" class="screen-reader-text">Search</label><input type="submit" class="adminbar-button" value="Search" />` + string(sHidden) + `</form></div></li>`)
	fmt.Fprintf(&sb, `<li role='group' id='wp-admin-bar-my-account' class="menupop with-avatar"><a class='ab-item' role="menuitem" aria-expanded="false" href='/wp-admin/profile'>Howdy, <span class="display-name" translate="no">%s</span><img alt='' src='%s' srcset='%s 2x' class='avatar avatar-26 photo' height='26' width='26' decoding='async'/></a><div class="ab-sub-wrapper"><ul role='menu' id='wp-admin-bar-user-actions' class="ab-submenu"><li role='group' id='wp-admin-bar-user-info'><a class='ab-item' tabindex="-1" role="menuitem" href='/wp-admin/profile'><img alt='' src='%s' srcset='%s 2x' class='avatar avatar-64 photo' height='64' width='64' decoding='async'/><span class='display-name' translate="no">%s</span><span class='display-name edit-profile'>Edit Profile</span></a></li><li role='group' id='wp-admin-bar-logout'><a class='ab-item' role="menuitem" href='%s?action=logout&amp;_wpnonce=%s'>Log Out</a></li></ul></div></li>`,
		esc(u.DisplayName), esc(s.avatarURL(c, u.Email, 26)), esc(s.avatarURL(c, u.Email, 52)), esc(s.avatarURL(c, u.Email, 64)), esc(s.avatarURL(c, u.Email, 128)), esc(u.DisplayName), s.loginPath(), s.nonce(c, "log-out"))
	sb.WriteString(`</ul></div></div>`)
	// wp_customize_support_script(): swaps no-customize-support for customize-support on the body, which
	// shows the toolbar's Customize link (the admin-bar CSS hides .hide-if-no-customize without it).
	sb.WriteString(`<script` + cspNonceAttr() + `>(function(){var b=document.body,c=b.className.replace(/(^|\s)no-customize-support(\s|$)/,'$1$2');b.className=c+' customize-support';})();</script>`)
	if modern {
		sb.WriteString(`<link rel="stylesheet" id="pursae-modern-bar-css" href="` + barTheme.CSS("modern/topbar.css") + `?ver=` + Version + `" media="all" />`)
		sb.WriteString(`<script` + cspNonceAttr() + `>document.body.classList.add('admin-theme-pursae-modern','pm-front');</script>`)
	}
	return template.HTML(s.catalog(c).TranslateHTML([]byte(sb.String())))
}
