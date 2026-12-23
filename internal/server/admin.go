package server

import (
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
)

// adminView is the data every admin screen template receives.
type adminView struct {
	Title       string // page title without the " ‹ Site — WordPress" suffix
	UserTitle   bool   // ctxUserTitle
	BodyClass   string
	Screen      string // current file, e.g. "edit", used to highlight the menu
	Styles      []string
	Menu        []*menuTop
	User        *store.User
	Avatar26    string
	Avatar64    string
	SiteName    string
	SiteInitial string // first letter of SiteName, upper case (Pursae Modern's toolbar)
	HomeURL     string
	Notices     []notice
	Pending     int // comments awaiting moderation
	LogoutNonce string
	Data        any

	PageNow, TypeNow, AdminPage string // the pagenow/typenow/adminpage globals admin scripts read

	HeadScripts    template.HTML
	FooterScripts  template.HTML
	ExtraStyles    template.HTML
	ExtraBodyHTML  template.HTML // markup printed before the footer scripts (media templates, editor data)
	NormalBoxesTop template.HTML // meta boxes printed first in the editor's normal column (the classic Pursae SEO box)
	CacheBar       template.HTML // wpgo-cache toolbar node
	LateFooterHTML template.HTML // markup printed after the footer scripts (TinyMCE settings, link dialog)
	Help           *helpTab      // contextual Help panel (screen-meta), nil when the screen has none
	ScreenOptions  template.HTML // the Screen Options tab (screen-options-wrap), empty when the screen has none
	Color          adminColor    // the user's admin color scheme
	Theme          adminTheme    // the user's admin theme (admin_themes.go): where the Pursae stylesheet layer comes from

	CoreUpdate    string // a newer Pursae release for the "is available" notice (core_update_nag.go)
	FooterUpdate  string // the same release for the footer's "Get Version X"
	CanUpdateCore bool   // the user may run the update (update_core)
	HubOff        bool   // PURSAE_HUB=off: the "updates are off" notice for those who may update
	HubOffDismiss string // Pursae Modern: the notice's dismiss link (adminDismissHubOff)
}

type notice struct {
	Type        string // success, error, warning, info
	Message     template.HTML
	Dismissible bool
	// Tray marks a standing notice (plugin, licence, mail, security, update e-mail ones) rather than the
	// result of what the user just did. Pursae Modern moves it from the page into the admin bar's
	// notification tray (js/notify.js); everywhere else it is drawn in place as before.
	Tray bool
}

// trayNotices marks standing notices for Pursae Modern's notification tray (notice.Tray).
func trayNotices(ns []notice) []notice {
	for i := range ns {
		ns[i].Tray = true
	}
	return ns
}

type menuTop struct {
	Slug        string // file, e.g. "edit"
	Title       template.HTML
	ID          string
	Icon        string
	Classes     string
	Current     bool
	Sub         []*menuSub
	Separator   bool
	Label       string // a separator's heading ("Native plugins", "Third-party plugins": pmMenuGroups)
	ThirdParty  bool   // a Wasm plugin's page (plugins_ui.go)
	First, Last bool
}

type menuSub struct {
	Slug    string
	Title   template.HTML
	Current bool
	First   bool
}

// menuDef mirrors wp-admin/menu: top-level item, capability and its submenu.
type menuDef struct {
	slug, title, cap, id, icon string
	sub                        []subDef
	separator                  bool
}

type subDef struct {
	slug, title, cap string
	match            []string // extra screens that highlight this item
}

func adminMenu(pending int, cache bool) []menuDef {
	var comments string
	if pending > 0 {
		comments = fmt.Sprintf(`Comments <span class="awaiting-mod count-%d"><span class="pending-count" aria-hidden="true">%d</span><span class="comments-in-moderation-text screen-reader-text">%d Comments in moderation</span></span>`, pending, pending, pending)
	} else {
		comments = `Comments <span class="awaiting-mod count-0"><span class="pending-count" aria-hidden="true">0</span><span class="comments-in-moderation-text screen-reader-text">0 Comments in moderation</span></span>`
	}
	menu := []menuDef{
		{slug: "", title: "Dashboard", cap: "read", id: "menu-dashboard", icon: "dashicons-dashboard", sub: []subDef{
			{slug: "", title: "Home", cap: "read"},
			{slug: "update-core", title: `Updates <span class="update-plugins count-0"><span class="update-count">0</span></span>`, cap: "update_core"},
		}},
		{separator: true, cap: "read"},
		{slug: "edit", title: "Posts", cap: "edit_posts", id: "menu-posts", icon: "dashicons-admin-post", sub: []subDef{
			{slug: "edit", title: "All Posts", cap: "edit_posts", match: []string{"post?post_type=post"}},
			{slug: "post-new", title: "Add Post", cap: "edit_posts"},
			{slug: "edit-tags?taxonomy=category", title: "Categories", cap: "manage_categories", match: []string{"term?taxonomy=category"}},
			{slug: "edit-tags?taxonomy=post_tag", title: "Tags", cap: "manage_categories", match: []string{"term?taxonomy=post_tag"}},
		}},
		{slug: "upload", title: "Media", cap: "upload_files", id: "menu-media", icon: "dashicons-admin-media", sub: []subDef{
			{slug: "upload", title: "Library", cap: "upload_files"},
			{slug: "media-new", title: "Add Media File", cap: "upload_files"},
			{slug: "media-optimization", title: "Optimization", cap: "manage_options"},
		}},
		{slug: "edit?post_type=page", title: "Pages", cap: "edit_pages", id: "menu-pages", icon: "dashicons-admin-page", sub: []subDef{
			{slug: "edit?post_type=page", title: "All Pages", cap: "edit_pages", match: []string{"post?post_type=page"}},
			{slug: "post-new?post_type=page", title: "Add Page", cap: "edit_pages"},
		}},
		{slug: "edit-comments", title: comments, cap: "edit_posts", id: "menu-comments", icon: "dashicons-admin-comments"},
		{separator: true, cap: "read"},
		{slug: "themes", title: "Appearance", cap: "switch_themes", id: "menu-appearance", icon: "dashicons-admin-appearance", sub: []subDef{
			{slug: "themes", title: "Themes", cap: "switch_themes", match: []string{"theme-build"}},
			{slug: "customize", title: "Customize", cap: "edit_theme_options"},
			{slug: "widgets", title: "Widgets", cap: "edit_theme_options"},
			{slug: "nav-menus", title: "Menus", cap: "edit_theme_options"},
			{slug: "edit?post_type=wp_block", title: "Patterns", cap: "edit_posts", match: []string{"post?post_type=wp_block", "post-new?post_type=wp_block", "edit-tags?taxonomy=wp_pattern_category"}},
			{slug: "theme-editor", title: "Theme File Editor", cap: "edit_themes"},
		}},
		{slug: "plugins", title: `Plugins <span class="update-plugins count-0"><span class="plugin-count">0</span></span>`, cap: "activate_plugins", id: "menu-plugins", icon: "dashicons-admin-plugins", sub: []subDef{
			{slug: "plugins", title: "Installed Plugins", cap: "activate_plugins", match: []string{"plugin-build"}},
			{slug: "plugin-install", title: "Add Plugin", cap: "install_plugins"},
			{slug: "plugin-keys", title: "Trusted Keys", cap: "install_plugins"},
			{slug: "plugin-editor", title: "Plugin File Editor", cap: "edit_plugins"},
		}},
		{slug: "users", title: "Users", cap: "list_users", id: "menu-users", icon: "dashicons-admin-users", sub: []subDef{
			{slug: "users", title: "All Users", cap: "list_users"},
			{slug: "user-new", title: "Add User", cap: "create_users"},
			{slug: "profile", title: "Profile", cap: "read"},
		}},
		{slug: "profile", title: "Profile", cap: "read", id: "menu-users", icon: "dashicons-admin-users", sub: []subDef{
			{slug: "profile", title: "Profile", cap: "read"},
		}},
		{slug: "tools", title: "Tools", cap: "edit_posts", id: "menu-tools", icon: "dashicons-admin-tools", sub: []subDef{
			{slug: "tools", title: "Available Tools", cap: "edit_posts"},
			{slug: "import", title: "Import", cap: "import"},
			{slug: "export", title: "Export", cap: "export"},
			{slug: "site-health", title: "Site Health", cap: "manage_options"},
			{slug: "scheduled-actions", title: "Scheduled Actions", cap: "manage_options"},
			{slug: "export-personal-data", title: "Export Personal Data", cap: "manage_options"},
			{slug: "erase-personal-data", title: "Erase Personal Data", cap: "manage_options"},
		}},
		{slug: "ai-access", title: "Connect AI", cap: "manage_options", id: "menu-connect-ai", icon: "pursae-icon-robot"},
		{slug: "admin?page=wpgo-cache", title: "Pursae Cache", cap: "manage_options", id: "toplevel_page_wpgo-cache", icon: "dashicons-performance", sub: []subDef{
			{slug: "admin?page=wpgo-cache", title: "Dashboard", cap: "manage_options"},
			{slug: "admin?page=wpgo-cache-settings", title: "Cache", cap: "manage_options"},
			{slug: "admin?page=wpgo-cache-cloudflare", title: "Cloudflare", cap: "manage_options"},
			{slug: "admin?page=wpgo-cache-optimize", title: "Page Optimization", cap: "manage_options"},
			{slug: "admin?page=wpgo-cache-toolbox", title: "Toolbox", cap: "manage_options"},
		}},
		{slug: "options-general", title: "Settings", cap: "manage_options", id: "menu-settings", icon: "dashicons-admin-settings", sub: []subDef{
			{slug: "options-general", title: "General", cap: "manage_options"},
			{slug: "options-writing", title: "Writing", cap: "manage_options"},
			{slug: "options-reading", title: "Reading", cap: "manage_options"},
			{slug: "options-discussion", title: "Discussion", cap: "manage_options"},
			{slug: "options-media", title: "Media", cap: "manage_options"},
			{slug: "options-permalink", title: "Permalinks", cap: "manage_options"},
			{slug: "options-privacy", title: "Privacy", cap: "manage_privacy_options"},
			{slug: "options-security", title: "Script Security", cap: "manage_options"},
			{slug: "options-license", title: "License", cap: "manage_options"},
		}},
	}
	if cache {
		return menu
	}
	// Like WordPress, an inactive plugin adds nothing to the admin menu: without Pursae Cache its
	// top-level menu goes.
	out := menu[:0]
	for _, d := range menu {
		if d.id == "toplevel_page_wpgo-cache" {
			continue
		}
		out = append(out, d)
	}
	return out
}

// buildMenu filters the menu by capability and marks the current screen, like _wp_menu_output().
func buildMenu(u *store.User, screen string, pending int, cache bool) []*menuTop {
	var out []*menuTop
	for _, d := range adminMenu(pending, cache) {
		if d.separator {
			out = append(out, &menuTop{Separator: true})
			continue
		}
		// "Users" for list_users, otherwise the reduced "Profile" menu.
		if d.slug == "profile" && u.Can("list_users", nil) {
			continue
		}
		cap := d.cap
		if cap == "manage_privacy_options" {
			cap = "manage_options"
		}
		if !u.Can(cap, nil) {
			continue
		}
		// Tools has nothing of its own: it is there for those who may open one of its screens.
		if d.slug == "tools" && !u.Can("import", nil) && !u.Can("export", nil) && !u.Can("manage_options", nil) {
			continue
		}
		top := &menuTop{Slug: d.slug, Title: template.HTML(d.title), ID: d.id, Icon: d.icon}
		for i, sd := range d.sub {
			c := sd.cap
			if c == "manage_privacy_options" {
				c = "manage_options"
			}
			if !u.Can(c, nil) {
				continue
			}
			ms := &menuSub{Slug: sd.slug, Title: template.HTML(sd.title), First: i == 0}
			if sd.slug == screen {
				ms.Current = true
			}
			for _, m := range sd.match {
				if m == screen {
					ms.Current = true
				}
			}
			if ms.Current {
				top.Current = true
			}
			top.Sub = append(top.Sub, ms)
		}
		if d.slug == screen {
			top.Current = true
		}
		out = append(out, top)
	}
	// Drop separators that ended up adjacent or trailing, and mark first/last items per group.
	var cleaned []*menuTop
	for i, m := range out {
		if m.Separator && (len(cleaned) == 0 || cleaned[len(cleaned)-1].Separator || i == len(out)-1) {
			continue
		}
		cleaned = append(cleaned, m)
	}
	for i, m := range cleaned {
		if m.Separator {
			continue
		}
		m.First = i == 0 || cleaned[i-1].Separator
		m.Last = i == len(cleaned)-1 || cleaned[i+1].Separator
	}
	return cleaned
}

// pmMenuCore are the site-management menus that stay together under Appearance in Pursae Modern:
// Appearance, Web Builder (designing the site), Plugins, Users, Tools and Settings.
var pmMenuCore = map[string]bool{"menu-appearance": true, "toplevel_page_web-builder": true, "menu-plugins": true, "menu-users": true, "menu-tools": true, "menu-connect-ai": true, "menu-settings": true}

// menuAppendNative adds a native plugin's menu after the menus are grouped (pmMenuGroups): at the end of
// the "Native plugins" group, before the third-party plugins, or at the very end when there are none.
func menuAppendNative(menu []*menuTop, top *menuTop) []*menuTop {
	at := len(menu)
	for i, m := range menu {
		if m.Separator && m.Label == "Third-party plugins" {
			at = i
			break
		}
	}
	if at > 0 && !menu[at-1].Separator {
		menu[at-1].Last = false
		top.Last = true
	}
	top.First = at == 0 || menu[at-1].Separator
	out := append(append(append([]*menuTop{}, menu[:at]...), top), menu[at:]...)
	return out
}

// pmMenuPluginsUp are built-in plugins' menus that sit among the content menus (Commerce after Comments,
// Flipbook after Media, Forums, Contact) and move down to the "Native plugins" group as well.
var pmMenuPluginsUp = map[string]bool{"toplevel_page_goocommerce": true, "menu-posts-product": true, "toplevel_page_goo-analytics": true,
	"toplevel_page_goo-marketing": true, "toplevel_page_pursae-forum": true, "toplevel_page_wpcf7": true, "toplevel_page_" + flipbookSlug: true}

// pmMenuGroups is the admin menu order in both admin themes: the content menus (Posts, Media, Pages, …)
// on top, then the site's own screens (Appearance, Web Builder, Plugins, Users, Tools, Connect AI,
// Settings), then the built-in plugins' menus (Pursae Commerce, Forum, Contact, Flipbook, Security, Cache,
// Maintenance, Backup Manager, CDN, SEO, SMTP, ACF, Languages, …) under a "Native plugins" heading, and
// last the Wasm plugins' pages under "Third-party plugins".
func pmMenuGroups(menu []*menuTop) []*menuTop {
	start := -1
	for i, m := range menu {
		if m.ID == "menu-appearance" {
			start = i
			break
		}
	}
	if start < 0 {
		return menu
	}
	var head, core, native, third []*menuTop
	for i, m := range menu {
		switch {
		case m.ThirdParty:
			third = append(third, m)
		case i < start && pmMenuPluginsUp[m.ID]:
			native = append(native, m)
		case i < start:
			head = append(head, m)
		case m.Separator:
		case pmMenuCore[m.ID]:
			core = append(core, m)
		default:
			native = append(native, m)
		}
	}
	// Separators left side by side at the end of the content menus (Commerce's block moved out).
	var out []*menuTop
	for _, m := range head {
		if m.Separator && (len(out) == 0 || out[len(out)-1].Separator) {
			continue
		}
		out = append(out, m)
	}
	if len(out) > 0 && !out[len(out)-1].Separator {
		out = append(out, &menuTop{Separator: true})
	}
	out = append(out, core...)
	if len(native) > 0 {
		out = append(out, &menuTop{Separator: true, Label: "Native plugins"})
		out = append(out, native...)
	}
	if len(third) > 0 {
		out = append(out, &menuTop{Separator: true, Label: "Third-party plugins"})
		out = append(out, third...)
	}
	for i, m := range out {
		if m.Separator {
			continue
		}
		m.First = i == 0 || out[i-1].Separator
		m.Last = i == len(out)-1 || out[i+1].Separator
	}
	return out
}

// screenStyles lists the extra stylesheets a screen loads after WordPress's core admin bundle
// (the wp-admin style handle: common, forms, list-tables, edit, media, themes, nav-menus, … — see
// partials/layout.html). Paths are relative to the admin theme's stylesheet layer (adminTheme.CSSBase, /wp-admin/assets/css/
// for Classic) unless they start with "/".
// classicScreenStyles replaces a screen's screenStyles entry in the Classic admin theme: Pursae screens
// whose shared stylesheet follows the Pursae Modern design get plain WordPress admin styles there
// (square .card boxes, #c3c4c7 edges, WP buttons), and Pursae Modern keeps the screenStyles entry.
var classicScreenStyles = map[string][]string{
	"admin/ai-access":          {"/wp-admin/assets/css/wpgo/connect-ai-classic.css"},
	"admin/plugin-setup":       {"/wp-admin/assets/css/wpgo/plugin-setup-classic.css"},
	"admin/mailsmtp":           {"/wp-admin/assets/css/wpgo/plugin-screens-classic.css"},
	"admin/analytics":          {"/wp-admin/assets/css/wpgo/plugin-screens-classic.css"},
	"admin/forum":              {"/wp-admin/assets/css/wpgo/plugin-screens-classic.css"},
	"admin/tools":              {"/wp-admin/assets/css/wpgo/tools-classic.css"},
	"admin/seogo":              {"/wp-admin/assets/css/wpgo/seogo-classic.css"},
	"admin/golylang-languages": {"/wp-admin/assets/css/wpgo/plugin-screens-classic.css"},
	"admin/acfgo-groups":       {"/wp-admin/assets/css/wpgo/acfgo-classic.css"},
	"admin/acfgo-group-edit":   {"/wp-admin/assets/css/wpgo/acfgo-classic.css"},
	"admin/acfgo-types":        {"/wp-admin/assets/css/wpgo/acfgo-classic.css"},
	"admin/acfgo-type-edit":    {"/wp-admin/assets/css/wpgo/acfgo-classic.css"},
	"admin/acfgo-tools":        {"/wp-admin/assets/css/wpgo/acfgo-classic.css"},
	"admin/plugin-build":       {"/wp-admin/assets/css/wpgo/plugin-build.css", "/wp-admin/assets/css/wpgo/plugin-build-classic.css"},
	"admin/theme-build":        {"/wp-admin/assets/css/wpgo/plugin-build.css", "/wp-admin/assets/css/wpgo/plugin-build-classic.css"},
}

// classicFormColumns lists the screens whose settings rows (.form-table) sit in boxes and open into
// columns on wide screens in the Classic admin theme (wpgo/form-columns-classic.css): Users › Profile
// and the built-in plugins' settings screens.
var classicFormColumns = map[string]bool{
	"admin/profile": true, "admin/adminsecgo": true, "admin/mailsmtp": true, "admin/seogo": true,
	"admin/maintenance": true, "admin/gooike": true, "admin/pixelgo": true, "admin/headlessgo": true,
	"admin/forum": true, "admin/gocdn": true, "admin/goo-settings": true, "admin/goo-ext-pricing": true,
	"admin/gontact-integration": true, "admin/wpgo-cache": true, "admin/golylang-settings": true,
	"admin/backup": true, "admin/web-builder-settings": true, "admin/plugin-settings": true, "admin/analytics": true,
}

var screenStyles = map[string][]string{
	"admin/dashboard":            {"/wp-admin/css/site-health.min.css", "/wp-admin/assets/css/wpgo/pursae-brand.css"},
	"admin/posts-list":           {},
	"admin/patterns-list":        {},
	"admin/post-edit":            {},
	"admin/terms":                {},
	"admin/term-edit":            {},
	"admin/options":              {},
	"admin/profile":              {},
	"admin/not-found":            {},
	"admin/media-grid":           {"pages/media.css"},
	"admin/media-list":           {"pages/media.css"},
	"admin/media-new":            {"pages/media.css"},
	"admin/media-optimization":   {"pages/media.css"},
	"admin/attachment-edit":      {"pages/media.css"},
	"admin/plugins":              {},
	"admin/themes":               {},
	"admin/comments-list":        {"pages/comments.css"},
	"admin/comment-edit":         {"pages/comments.css"},
	"admin/users-list":           {"pages/users.css"},
	"admin/users-list-modern":    {},
	"admin/dashboard-modern":     {"/wp-admin/assets/css/wpgo/pursae-brand.css"},
	"admin/user-new":             {"pages/users.css"},
	"admin/user-delete":          {"pages/users.css"},
	"admin/update-core":          {"/wp-admin/assets/css/wpgo/update-core-classic.css"}, // Classic only: Modern renders admin/update-core-modern
	"admin/update-core-modern":   {},
	"admin/update-core-restart":  {},
	"admin/about":                {"/wp-admin/assets/css/wpgo/about-classic.css"}, // plain Classic page; Modern keeps the brand hero
	"admin/about-modern":         {"/wp-admin/assets/css/wpgo/pursae-brand.css"},
	"admin/ai-access":            {"/wp-admin/assets/css/wpgo/connect-ai.css"},
	"admin/plugin-build":         {"/wp-admin/assets/css/wpgo/plugin-build.css"},
	"admin/theme-build":          {"/wp-admin/assets/css/wpgo/plugin-build.css"},
	"admin/tools":                {},
	"admin/options-privacy":      {},
	"admin/options-license":      {},
	"admin/options-security":     {},
	"admin/privacy-policy-guide": {},
	"admin/theme-install":        {"wpgo/theme-install.css", "wpgo/theme-install-classic.css"}, // Classic only: Modern renders admin/theme-install-modern
	"admin/theme-install-modern": {"wpgo/theme-install.css"},
	"admin/theme-preview":        {},
	"admin/site-health":          {"/wp-admin/css/site-health.min.css"},
	"admin/export":               {"wpgo/tools.css"},
	"admin/file-editor":          {},
	"admin/privacy-tool":         {},
	"admin/import":               {},
	"admin/plugin-install":       {"wpgo/plugin-install.css"},
	"admin/wpgo-cache":           {"/wp-admin/assets/css/wpgo/cache-cloudflare.css"},
	"admin/mailsmtp":             {},
	"admin/theme-panel":          {"/wp-admin/assets/css/wpgo/theme-panel.css"},
	"admin/theme-settings":       {"/wp-admin/assets/css/wpgo/theme-panel.css"},
}

// ctxUserTitle marks (c.Set) a screen whose title is a name somebody typed: it is not translated.
const ctxUserTitle = "wpgo_user_title"

// adminPage renders an admin screen with the shared chrome.
func (s *Server) adminPage(c *gin.Context, screen, title, bodyClass, tmpl string, data any, notices ...notice) {
	u := currentUser(c)
	counts, _ := s.store.CommentCounts(c)
	v := &adminView{
		Title:     title,
		BodyClass: bodyClass,
		Screen:    screen,
		Menu:      s.adjustBlockThemeMenu(buildMenu(u, screen, counts["pending"], s.settings.Bool("wpgo_cache_enabled")), screen),
		User:      u,
		Avatar26:  s.avatarURL(c, u.Email, 26),
		Avatar64:  s.avatarURL(c, u.Email, 64),
		SiteName:  s.settings.String("blogname"),
		HomeURL:   s.links(c).HomeURL("/"),
		Notices:   append(append(append(flashNotices(c), trayNotices(s.pluginNotices(c))...), trayNotices(s.licenseNotices(c))...), append(trayNotices(s.updateEmailsNotices(c)), notices...)...),
		Pending:   counts["pending"],
		Data:      data,
		UserTitle: c.GetBool(ctxUserTitle),

		LogoutNonce: s.nonce(c, "log-out"),
	}
	v.Theme = adminThemeFor(u)
	v.SiteInitial = siteInitial(v.SiteName)
	s.rememberAdminTheme(c, v.Theme)
	styles := screenStyles[tmpl]
	if cs, ok := classicScreenStyles[tmpl]; ok && !v.Theme.Modern() {
		styles = cs
	}
	if classicFormColumns[tmpl] && !v.Theme.Modern() {
		styles = append(append([]string(nil), styles...), "/wp-admin/assets/css/wpgo/form-columns-classic.css")
	}
	for _, css := range styles {
		if strings.HasPrefix(css, "/") {
			v.Styles = append(v.Styles, css)
		} else {
			v.Styles = append(v.Styles, v.Theme.CSS(css))
		}
	}
	v.AdminPage = strings.Fields(bodyClass + " index-php")[0]
	v.PageNow = strings.TrimSuffix(v.AdminPage, "-php")
	if v.PageNow == "index" { // WP_Screen id of the Dashboard: the key postbox.js saves its order and closed boxes under
		v.PageNow = "dashboard"
	}
	if strings.Contains(bodyClass, "post-type-") {
		for _, cl := range strings.Fields(bodyClass) {
			if strings.HasPrefix(cl, "post-type-") {
				v.TypeNow = strings.TrimPrefix(cl, "post-type-")
				if v.PageNow == "edit" {
					v.PageNow = "edit-" + v.TypeNow
				} else if v.PageNow == "post" {
					v.PageNow = v.TypeNow
				}
			}
		}
	}
	if strings.HasPrefix(v.PageNow, "edit-tags") || strings.HasPrefix(v.PageNow, "term") { // WP_Screen ids: edit-category, edit-post_tag
		for _, cl := range strings.Fields(bodyClass) {
			if tax, ok := strings.CutPrefix(cl, "taxonomy-"); ok {
				v.PageNow = map[bool]string{true: "edit-", false: "term-"}[v.PageNow == "edit-tags"] + tax
			}
		}
	}
	if so, ok := c.Get("wpgo.screenOptions"); ok {
		v.ScreenOptions = so.(template.HTML)
	}
	v.Color = adminColorFor(u)
	if tmpl != "admin/block-editor" && tmpl != "admin/dashboard" {
		v.Help = helpFor(v.AdminPage, v.TypeNow)
	}
	// Menu folding is a user setting kept in the wp-settings-{uid} cookie by utils.js (setUserSetting('mfold')).
	if ck, err := c.Cookie("wp-settings-" + itoa64(u.ID)); err == nil && strings.Contains("&"+ck+"&", "&mfold=f&") {
		v.BodyClass += " folded"
	}
	v.CacheBar = s.cacheAdminBar(c, u) + s.maintAdminBar(c, u)
	v.Menu = s.gontactMenu(v.Menu, u, screen)
	v.Menu = s.pluginMenuEntries(v.Menu, screen) // Wasm plugins' settings pages (plugins_host.go)
	v.Menu = s.pluginUIMenu(v.Menu, u, screen)   // Wasm plugin admin pages (plugins_ui.go)
	// the plugin's own top-level Web Builder menu (webbuilder_templates_admin.go)
	v.Menu = s.wbMenu(v.Menu, screen, u)
	v.Menu = s.wbHideCustomizer(v.Menu) // the builder's site settings replace the Customizer
	v.Menu = s.maintMenu(v.Menu, u, screen)
	v.Menu = s.bmgrMenu(v.Menu, u, screen)
	v.Menu = s.mailSMTPMenu(c, v.Menu, screen)
	v.Notices = append(v.Notices, trayNotices(s.mailSMTPNotices(c))...)
	v.Notices = append(v.Notices, trayNotices(s.siteAddressNotices(c))...)     // PURSAE_SITE_URL and the stored address differ (site_address.go)
	v.Notices = append(v.Notices, trayNotices(s.privateEndpointNotices(c))...) // private SMTP host / purge URL (private_endpoint_notice.go)
	// ACF-Go: its menu, options pages and post types (acfgo.go)
	v.Menu = s.acfgoMenu(c, v.Menu, screen)
	// Pursae SEO's menu (seogo.go)
	v.Menu = s.seogoMenu(v.Menu, u, screen)
	v.Menu = s.flipbookMenu(v.Menu, u, screen)  // Pursae Flipbook (flipbook.go)
	v.Menu = s.gooikeMenu(v.Menu, u, screen)    // Gooike (gooike.go)
	v.Menu = s.pixelMenu(v.Menu, u, screen)     // Pursae Pixel (pixelgo.go)
	v.Menu = s.analyticsMenu(v.Menu, u, screen) // Pursae Analytics (analytics.go)
	v.Menu = s.forumMenu(v.Menu, u, screen)     // Pursae Forum (forum.go)
	v.Menu = s.gooMenu(v.Menu, u, screen)       // Goocommerce: its menus after Comments (goocommerce.go)
	v.Menu = s.gocdnMenu(v.Menu, u, screen)     // GoCDN: its menu and Media › Remote Storage (gocdn.go)
	v.Menu = s.hgMenu(v.Menu, u, screen)        // HeadlessGo (headlessgo.go)
	// AdminSecGo: its menu, Users › Security, the file editors and its notices (adminsec.go)
	v.Menu = s.adminsecMenu(c, v.Menu, screen)
	v.Menu = pmMenuGroups(v.Menu)
	v.Notices = append(v.Notices, trayNotices(s.adminsecNotices(c))...)
	s.coreUpdateChrome(v, tmpl)     // a newer Pursae release: notice, Updates count, footer link
	s.addPluginMenuCount(v.Menu, u) // Plugins › "Add Plugin (N)": built-in plugins that are off (plugins.go)
	v.HubOff = s.cfg.HubOff && tmpl != "admin/block-editor" && v.User.Can("update_core", nil)
	if v.HubOff { // each user can dismiss it for good, in both admin themes (admin_themes.go)
		if done, _ := v.User.Meta[hubOffDismissedMeta].(bool); done {
			v.HubOff = false
		} else {
			v.HubOffDismiss = "/wp-admin/pm-dismiss?notice=hub_off&_wpnonce=" + s.nonce(c, "pm-dismiss-hub_off")
		}
	}
	a := s.pageAssets(c)
	a.Script("common", "admin-bar", "utils", "svg-painter")
	v.ExtraStyles = s.styleTags(a) + s.pluginStyleTags("admin", screen)
	v.HeadScripts = template.HTML(s.importMap()) + s.scriptTags(c, a, false) + s.pluginScriptTags("admin", false)
	v.FooterScripts = s.scriptTags(c, a, true) + s.pluginScriptTags("admin", true)
	if extra, ok := c.Get("wpgo.bodyHTML"); ok {
		v.ExtraBodyHTML = extra.(template.HTML)
	}
	if top, ok := c.Get("wpgo.normalBoxesTop"); ok {
		v.NormalBoxesTop = top.(template.HTML)
	}
	if late, ok := c.Get("wpgo.lateFooterHTML"); ok {
		v.LateFooterHTML = late.(template.HTML)
	}
	s.golylangAdminView(c, v) // Golylang: Languages menu and admin bar language filter
	s.themePanelView(c, v)    // the theme's panel: its cards and the short menu (theme_admin_panel.go)
	status := http.StatusOK
	if n := c.GetInt(ctxSiteStatus); n != 0 { // a screen that does not exist
		status = n
	}
	s.renderAdminTemplate(c, status, tmpl, v)
}

// flashNotices turns WordPress-style query flags (?message=1, ?updated=1, ...) into notices.
func flashNotices(c *gin.Context) []notice {
	var out []notice
	if m := c.Query("wpgo-cache-msg"); m != "" {
		out = append(out, notice{Type: "success", Message: template.HTML("<strong>Pursae Cache:</strong> " + template.HTMLEscapeString(m)), Dismissible: true})
	}
	if m := c.Query("wpgo-cache-err"); m != "" {
		out = append(out, notice{Type: "error", Message: template.HTML("<strong>Pursae Cache:</strong> " + template.HTMLEscapeString(m)), Dismissible: true})
	}
	if c.Query("settings-updated") == "true" {
		out = append(out, notice{Type: "success", Message: "<strong>Settings saved.</strong>", Dismissible: true})
	}
	if c.Query("updated") == "1" && c.Request.URL.Path == "/wp-admin/profile" {
		out = append(out, notice{Type: "success", Message: "<strong>Profile updated.</strong>", Dismissible: true})
	}
	return out
}

// noAdminScreen answers an admin address without a screen: a 404 inside the admin, so the menu and the
// search are there to go on with.
func (s *Server) noAdminScreen(c *gin.Context) {
	screen := c.Param("screen")
	if screen == "" { // admin?page=… of a plugin that isn't there
		screen = c.Query("page")
	}
	if screen == "" || strings.Contains(screen, ".") {
		c.Status(http.StatusNotFound)
		return
	}
	c.Set(ctxSiteStatus, http.StatusNotFound)
	s.adminPage(c, "not-found", "Page not found", "", "admin/not-found", map[string]string{"Screen": screen})
}

// adminAjax answers the admin-ajax.php actions the editor and screens rely on.
func (s *Server) adminAjax(c *gin.Context) {
	action := c.Query("action")
	if action == "" {
		action = c.PostForm("action")
	}
	if s.themeFileAjax(c, action) {
		return
	}
	if s.imageEditorAjax(c, action) {
		return
	}
	if s.menuAjax(c, action) {
		return
	}
	if s.mediaAjax(c, action) {
		return
	}
	if action == "heartbeat" { // wp_ajax_heartbeat: the editors' heartbeat
		s.heartbeat(c)
		return
	}
	if s.acfgoAjax(c, action) { // ACF-Go: acfgo/* actions
		return
	}
	if s.golylangAjax(c, action) { // Golylang: pll_* actions
		return
	}
	switch action {
	case "rest-nonce":
		c.String(http.StatusOK, s.nonce(c, "wp_rest"))
	case "sample-permalink":
		s.samplePermalinkAjax(c)
	case "wp-link-ajax": // the classic editor's link dialog (editor_classic.go)
		s.wpLinkAjax(c)
	case "wp-remove-post-lock":
		s.removePostLock(c)
	case "inline-save":
		s.inlineSave(c)
	case "inline-save-tax":
		s.inlineSaveTax(c)
	case "ajax-tag-search":
		s.tagSearchAjax(c)
	case "replyto-comment":
		s.replyToCommentAjax(c)
	case "edit-comment":
		s.editCommentAjax(c)
	case "dim-comment":
		s.dimCommentAjax(c)
	case "delete-comment":
		s.deleteCommentAjax(c)
	case "add-meta":
		s.addMetaAjax(c)
	case "delete-meta":
		s.deleteMetaAjax(c)
	case "hidden-columns":
		s.hiddenColumnsAjax(c)
	case "meta-box-order":
		s.metaBoxOrderAjax(c)
	case "closed-postboxes":
		s.closedPostboxesAjax(c)
	default:
		c.String(http.StatusBadRequest, "0")
	}
}

// pageAssets returns the scripts and styles enqueued for the current request.
func (s *Server) pageAssets(c *gin.Context) *assets {
	if v, ok := c.Get("wpgo.assets"); ok {
		return v.(*assets)
	}
	a := newAssets()
	c.Set("wpgo.assets", a)
	return a
}

// addBodyHTML queues markup printed at the end of the admin page, before the footer scripts.
func addBodyHTML(c *gin.Context, h template.HTML) {
	if v, ok := c.Get("wpgo.bodyHTML"); ok {
		h = v.(template.HTML) + h
	}
	c.Set("wpgo.bodyHTML", h)
}

// heartbeat answers the Heartbeat API (wp_ajax_heartbeat): the auth check and server time, an
// expired heartbeat nonce, and fresh REST and heartbeat nonces when the editor asks for them
// (wp_refresh_post_nonces / wp_refresh_heartbeat_nonces).
func (s *Server) heartbeat(c *gin.Context) {
	out := gin.H{"wp-auth-check": currentUser(c) != nil, "server_time": time.Now().Unix()}
	if n := c.PostForm("_nonce"); n != "" && !s.checkNonceValue(c, n, "heartbeat-nonce") {
		out["nonces_expired"] = true
	}
	if c.PostForm("data[wp-refresh-post-nonces][post_id]") != "" || c.PostForm("data[wp-refresh-nonces]") != "" {
		if s.adminsecBlocked(c, currentUser(c)) == "" { // a blocked session gets no REST (restAuthUser)
			out["rest_nonce"] = s.nonce(c, "wp_rest")
		}
		out["heartbeat_nonce"] = s.nonce(c, "heartbeat-nonce")
	}
	s.heartbeatPostNonces(c, out)
	s.heartbeatAutosave(c, out)
	s.heartbeatPostLock(c, out)
	c.JSON(http.StatusOK, out)
}
