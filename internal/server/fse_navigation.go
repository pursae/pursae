package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"wpgo/internal/blocks"
	"wpgo/internal/blocksupports"
	"wpgo/internal/store"
	tj "wpgo/internal/themejson"
	"wpgo/internal/wp"
)

// The navigation block family, ported from WordPress 7.1: core/navigation (class-wp-navigation-block-
// renderer in blocks/navigation.php), core/navigation-link, core/navigation-submenu, core/page-list and
// core/home-link. The navigation block provides its attributes as block context to every descendant
// (providesContext); here that context travels in the context.Context (navContext).
//
// Pursae differences, where WordPress has no equivalent:
//   - "ref" names a wp_navigation post as in WordPress; when no wp_navigation post has that id it
//     names a classic nav menu (sites from before wp_navigation), whose items render as navigation
//     links/submenus and whose name is the navigation's name.
//     Pursae Multi Language can name another navigation post for the page's language.
//   - With no inner blocks and no ref, the most recently published wp_navigation post is used, else
//     the menu assigned to the theme's first location (else "primary"), else the page list. A page
//     view never creates a navigation post (WordPress' get_fallback() does; here only the editor's
//     /wp-block-editor/v1/navigation-fallback does); the markup is the same.
//   - A navigation link to a post or term follows its current permalink, and page-list titles are
//     escaped as text (wp_kses_post would keep <a>/<img> inside the link).

func registerNavigationBlocks() {
	blocks.RegisterContainer("core/navigation", renderNavigationBlock)
	blocks.RegisterContainer("core/navigation-link", renderNavigationLinkBlock)
	blocks.RegisterContainer("core/navigation-submenu", renderNavigationSubmenuBlock)
	blocks.RegisterDynamic("core/page-list", renderPageListBlock)
	blocks.RegisterDynamic("core/home-link", renderHomeLinkBlock)
}

// navBlockContext is the block context a navigation block gives its descendants.
type navBlockContext struct {
	attrs         map[string]any // the navigation's attributes (with defaults): its providesContext
	insideSubmenu bool           // core/isInsideSubmenu (a navigation-submenu ancestor)
}

type navContextKey struct{}

func navContext(ctx context.Context) *navBlockContext {
	nc, _ := ctx.Value(navContextKey{}).(*navBlockContext)
	if nc == nil {
		return &navBlockContext{attrs: map[string]any{}}
	}
	return nc
}

// navProvidedContext lists navigation.json's providesContext (context key = attribute name).
var navProvidedContext = []string{"textColor", "customTextColor", "backgroundColor", "customBackgroundColor",
	"overlayTextColor", "customOverlayTextColor", "overlayBackgroundColor", "customOverlayBackgroundColor",
	"fontSize", "customFontSize", "showSubmenuIcon", "submenuVisibility", "openSubmenusOnClick", "style", "maxNestingLevel"}

func (nc *navBlockContext) has(key string) bool { _, ok := nc.attrs[key]; return ok }

func (nc *navBlockContext) str(key string) string { return navAttrString(nc.attrs[key]) }

// navAttrString is a PHP string conversion of an attribute value.
func navAttrString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "1"
		}
		return ""
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

// navStyleColor is $context['style']['color'][$key].
func navStyleColor(attrs map[string]any, key string) (string, bool) {
	st, _ := attrs["style"].(map[string]any)
	col, _ := st["color"].(map[string]any)
	v, ok := col[key]
	if !ok || v == nil {
		return "", false
	}
	return navAttrString(v), true
}

// navWrapper is get_block_wrapper_attributes( $extra ) for b.
func navWrapper(ctx context.Context, b *blocks.Block, extra ...blocksupports.Attr) string {
	if rc := renderFrom(ctx); rc != nil && rc.s != nil {
		if out := rc.wrapperAttributes(b, extra...); out != "" {
			return out
		}
	}
	// Outside a render: the block's class name plus the extra attributes.
	cls := "wp-block-" + strings.TrimPrefix(b.Name(), "core/")
	var parts []string
	var rest []string
	for _, a := range extra {
		switch {
		case a.Name == "class":
			if v := strings.TrimSpace(a.Value); v != "" {
				cls = v + " " + cls
			}
		case a.Value != "":
			rest = append(rest, a.Name+`="`+html.EscapeString(a.Value)+`"`)
		}
	}
	if cn := attrStr(b, "className", ""); cn != "" {
		cls += " " + strings.Join(blocks.SafeClassTokens(cn), " ")
	}
	parts = append(parts, `class="`+html.EscapeString(cls)+`"`)
	return strings.Join(append(parts, rest...), " ")
}

// Navigation ---------------------------------------------------------------------------------------

type navColors struct {
	classes, overlayClasses []string
	inline, overlayInline   string
}

// navBuildCSSColors is block_core_navigation_build_css_colors().
func navBuildCSSColors(a map[string]any) navColors {
	var c navColors
	has := func(k string) bool { _, ok := a[k]; return ok }
	s := func(k string) string { return navAttrString(a[k]) }
	if has("textColor") || has("customTextColor") {
		c.classes = append(c.classes, "has-text-color")
	}
	if has("textColor") {
		c.classes = append(c.classes, "has-"+s("textColor")+"-color")
	} else if has("customTextColor") {
		c.inline += "color: " + s("customTextColor") + ";"
	}
	if has("backgroundColor") || has("customBackgroundColor") {
		c.classes = append(c.classes, "has-background")
	}
	if has("backgroundColor") {
		c.classes = append(c.classes, "has-"+s("backgroundColor")+"-background-color")
	} else if has("customBackgroundColor") {
		c.inline += "background-color: " + s("customBackgroundColor") + ";"
	}
	if has("overlayTextColor") || has("customOverlayTextColor") {
		c.overlayClasses = append(c.overlayClasses, "has-text-color")
	}
	if has("overlayTextColor") {
		c.overlayClasses = append(c.overlayClasses, "has-"+s("overlayTextColor")+"-color")
	} else if has("customOverlayTextColor") {
		c.overlayInline += "color: " + s("customOverlayTextColor") + ";"
	}
	if has("overlayBackgroundColor") || has("customOverlayBackgroundColor") {
		c.overlayClasses = append(c.overlayClasses, "has-background")
	}
	if has("overlayBackgroundColor") {
		c.overlayClasses = append(c.overlayClasses, "has-"+s("overlayBackgroundColor")+"-background-color")
	} else if has("customOverlayBackgroundColor") {
		c.overlayInline += "background-color: " + s("customOverlayBackgroundColor") + ";"
	}
	return c
}

// navBuildCSSFontSizes is block_core_navigation_build_css_font_sizes().
func navBuildCSSFontSizes(a map[string]any) (classes []string, inline string) {
	if _, ok := a["fontSize"]; ok {
		return []string{"has-" + navAttrString(a["fontSize"]) + "-font-size"}, ""
	}
	if _, ok := a["customFontSize"]; ok {
		return nil, "font-size: " + navAttrString(a["customFontSize"]) + "px;"
	}
	return nil, ""
}

// navSubmenuVisibility is block_core_navigation_get_submenu_visibility() (and its submenu and
// page-list twins, which read the same keys from the context).
func navSubmenuVisibility(a map[string]any) string {
	if v, ok := a["openSubmenusOnClick"]; ok && v != nil {
		if b, _ := v.(bool); b {
			return "click"
		}
		return "hover"
	}
	if v, ok := a["submenuVisibility"]; ok && v != nil {
		return navAttrString(v)
	}
	return "hover"
}

func navTruthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return t != "" && t != "0"
	case float64:
		return t != 0
	}
	return v != nil
}

// navIsResponsive is WP_Navigation_Block_Renderer::is_responsive().
func navIsResponsive(a map[string]any) bool {
	om, ok := a["overlayMenu"]
	return ok && om != nil && navAttrString(om) != "never" || navTruthy(a["isResponsive"])
}

// navLayoutClass is get_layout_class().
func navLayoutClass(a map[string]any) string {
	layout, _ := a["layout"].(map[string]any)
	cls := ""
	switch navAttrString(layout["justifyContent"]) {
	case "left", "right", "center", "space-between":
		cls += "items-justified-" + navAttrString(layout["justifyContent"])
	}
	if navAttrString(layout["orientation"]) == "vertical" {
		cls += " is-vertical"
	}
	if navAttrString(layout["flexWrap"]) == "nowrap" {
		cls += " no-wrap"
	}
	return cls
}

// navClasses is get_classes().
func navClasses(a map[string]any) string {
	colors := navBuildCSSColors(a)
	fonts, _ := navBuildCSSFontSizes(a)
	classes := append([]string{}, colors.classes...)
	classes = append(classes, fonts...)
	if navIsResponsive(a) {
		classes = append(classes, "is-responsive")
	}
	if lc := navLayoutClass(a); lc != "" {
		classes = append(classes, lc)
	}
	st, _ := a["style"].(map[string]any)
	typo, _ := st["typography"].(map[string]any)
	if td := navAttrString(typo["textDecoration"]); td != "" {
		classes = append(classes, "has-text-decoration-"+td)
	}
	return strings.Join(classes, " ")
}

// navStyles is get_styles().
func navStyles(a map[string]any) string {
	colors := navBuildCSSColors(a)
	_, fonts := navBuildCSSFontSizes(a)
	return navAttrString(a["styles"]) + colors.inline + fonts
}

// navAttributes are the navigation's attributes as render() sees them: block.json defaults applied,
// the legacy rgb colors moved to the custom ones.
func navAttributes(b *blocks.Block) map[string]any {
	a := map[string]any{"showSubmenuIcon": true, "submenuVisibility": "hover", "overlayMenu": "mobile", "icon": "handle", "hasIcon": true, "maxNestingLevel": float64(5)}
	for k, v := range b.Attrs {
		a[k] = v
	}
	if v, ok := a["rgbTextColor"]; ok && v != nil && navAttrString(a["textColor"]) == "" {
		a["customTextColor"] = v
	}
	if v, ok := a["rgbBackgroundColor"]; ok && v != nil && navAttrString(a["backgroundColor"]) == "" {
		a["customBackgroundColor"] = v
	}
	delete(a, "rgbTextColor")
	delete(a, "rgbBackgroundColor")
	if v, ok := a["navigationMenuId"]; ok {
		a["ref"] = v
	}
	return a
}

// navInner is one inner block of a navigation: a block to render, or (Pursae menus) ready markup.
type navInner struct {
	block  *blocks.Block
	markup string
	name   string
}

var navListItemRe = regexp.MustCompile(`(?i)<li[\s/>]`)

// renderNavigationBlock is render_block_core_navigation() (WP_Navigation_Block_Renderer::render).
func renderNavigationBlock(ctx context.Context, b *blocks.Block, _ string) string {
	rc := renderFrom(ctx)
	if rc == nil {
		return ""
	}
	a := navAttributes(b)
	nc := &navBlockContext{attrs: map[string]any{}}
	for _, k := range navProvidedContext {
		if v, ok := a[k]; ok {
			nc.attrs[k] = v
		}
	}
	ictx := context.WithValue(ctx, navContextKey{}, nc)

	// get_inner_blocks(): the block's own inner blocks, the menu "ref" names, else the fallback.
	var inner []navInner
	for _, ib := range b.InnerBlocks {
		if ib.BlockName != nil {
			inner = append(inner, navInner{block: ib, name: ib.Name()})
		}
	}
	menuName := ""
	var menu []*store.MenuItem
	menuResolved := false
	ref := attrInt(b, "ref", 0)
	useFallback := len(inner) == 0
	if ref > 0 {
		inner = nil
		if blks, title, ok := rc.s.navigationInLanguage(ctx, int64(ref)); ok {
			// get_inner_blocks_from_navigation_post(): a published wp_navigation post's blocks and title.
			inner, menuName = blks, title
			useFallback = len(inner) == 0
		} else if ok = rc.s.isNavigationPost(ctx, int64(ref)); ok {
			useFallback = true // an unpublished navigation post renders the fallback
		} else {
			useFallback = false
			// Pursae before wp_navigation: ref names a classic nav menu.
			if tree, err := rc.s.store.MenuTree(ctx, int64(ref)); err == nil {
				menu = tree
			}
			if menus, err := rc.s.store.Menus(ctx); err == nil {
				for _, m := range menus {
					if m.ID == int64(ref) {
						menuName = m.Name
					}
				}
			}
		}
	}
	if useFallback {
		// block_core_navigation_get_fallback_blocks(): the most recently published navigation menu
		// (without creating one on a page view), else the classic menu, else the page list below.
		cacheDep(ctx, "archive:wp_navigation", "archive:page") // the fallback is a navigation menu, a classic menu (its pages' titles and links) or the page list
		if p := rc.s.latestNavigation(ctx); p != nil {
			if inner, _, _ = rc.s.navigationInLanguage(ctx, p.ID); len(inner) == 0 {
				inner = navInnerFromContent(p.Content)
			}
		}
		if len(inner) == 0 {
			// Resolved once per request (resolvedMenuAt): the view resolved the same locations.
			if t := rc.s.activeTheme(); t != nil {
				for _, loc := range t.MenuLocations {
					if menu = rc.s.resolvedMenuAt(ctx, loc.Slug, rc.lb, rc.q); len(menu) > 0 {
						break
					}
				}
			}
			if len(menu) == 0 {
				menu = rc.s.resolvedMenuAt(ctx, "primary", rc.lb, rc.q)
			}
			menuResolved = true
		}
	}
	hasSubmenus := false
	if len(menu) > 0 {
		if !menuResolved {
			menu = rc.s.resolveMenu(ctx, menu, rc.lb, rc.q)
		}
		for _, it := range menu {
			if len(it.Children) > 0 {
				hasSubmenus = true
			}
		}
		inner = []navInner{{markup: navMenuItems(menu, a), name: "core/navigation-link"}}
	} else if len(inner) == 0 && useFallback {
		inner = []navInner{{block: pageListFallbackBlock(), name: "core/page-list"}}
	}
	// Prevent navigation blocks referencing themselves from rendering.
	for _, in := range inner {
		if in.block != nil && navTreeHas(in.block, "core/navigation") {
			return ""
		}
	}

	for i, in := range inner {
		if in.name == pllNavSwitcherBlock || in.name == pllSwitcherBlock { // the languages as menu items
			items := rc.s.pllNavSwitcherItems(rc, in.block)
			inner[i] = navInner{markup: navMenuItems(items, a), name: in.name}
			hasSubmenus = hasSubmenus || len(items) > 0 && len(items[0].Children) > 0
		}
	}

	// has_submenus(): a page list with a child page, or a submenu block.
	for _, in := range inner {
		if in.name == "core/navigation-submenu" {
			hasSubmenus = true
		}
		if in.name == "core/page-list" && !hasSubmenus {
			hasSubmenus = rc.s.pagesHaveChildren(ctx)
		}
	}
	responsive := navIsResponsive(a)
	visibility := navSubmenuVisibility(a)
	interactive := hasSubmenus && (visibility == "click" || navTruthy(a["showSubmenuIcon"])) || responsive

	// get_inner_blocks_html()
	containerAttrs := navWrapper(ctx, b, blocksupports.Attr{Name: "class", Value: "wp-block-navigation__container " + navClasses(a)},
		blocksupports.Attr{Name: "style", Value: navStyles(a)})
	var sb strings.Builder
	listOpen := false
	for _, in := range inner {
		markup := in.markup
		if in.block != nil {
			markup = blocks.RenderBlock(ictx, in.block)
			if markup != "" && (in.name == "core/site-title" || in.name == "core/site-logo" || in.name == "core/social-links") {
				markup = `<li class="wp-block-navigation-item">` + markup + `</li>`
			}
		}
		isItem := navListItemRe.MatchString(markup)
		if isItem && !listOpen {
			listOpen = true
			sb.WriteString(`<ul ` + containerAttrs + `>`)
		}
		if !isItem && listOpen {
			listOpen = false
			sb.WriteString(`</ul>`)
		}
		sb.WriteString(markup)
	}
	if listOpen {
		sb.WriteString(`</ul>`)
	}
	innerHTML := sb.String()
	if hasSubmenus && interactive {
		innerHTML = navAddSubmenuDirectives(innerHTML, visibility == "hover")
	}

	// get_nav_attributes()
	extra := []blocksupports.Attr{{Name: "class", Value: navClasses(a)}, {Name: "style", Value: navStyles(a)}}
	name := navAttrString(a["ariaLabel"])
	if name == "" {
		name = menuName
	}
	if name = rc.uniqueNavigationName(name); name != "" {
		extra = append(extra, blocksupports.Attr{Name: "aria-label", Value: name})
	}
	navAttrs := navWrapper(ctx, b, extra...)
	if responsive && interactive {
		navAttrs += ` data-wp-interactive="core/navigation" data-wp-context="` + html.EscapeString(navOverlayContext) + `"`
	}
	if responsive {
		innerHTML = navResponsiveContainer(ctx, rc, a, interactive, innerHTML)
	}
	return `<nav ` + navAttrs + `>` + innerHTML + `</nav>`
}

// navOverlayContext is the navigation's wp_interactivity_data_wp_context().
var navOverlayContext = func() string {
	type opened struct {
		Click bool `json:"click"`
		Hover bool `json:"hover"`
		Focus bool `json:"focus"`
	}
	out, _ := json.Marshal(struct {
		OverlayOpenedBy opened `json:"overlayOpenedBy"`
		Type            string `json:"type"`
		RoleAttribute   string `json:"roleAttribute"`
		AriaLabel       string `json:"ariaLabel"`
	}{Type: "overlay", AriaLabel: "Menu"})
	return string(out)
}()

// uniqueNavigationName is get_unique_navigation_name(): a name seen before in this render gets its
// count appended (an unnamed second navigation is " 2").
func (rc *renderCtx) uniqueNavigationName(name string) string {
	if rc.ids == nil {
		rc.ids = map[string]int{}
	}
	key := "\x00core/navigation name:" + name
	rc.ids[key]++
	if n := rc.ids[key]; n > 1 {
		return name + " " + strconv.Itoa(n)
	}
	return name
}

// pagesHaveChildren reports whether a published page has a parent (has_submenus() for a page list).
func (s *Server) pagesHaveChildren(ctx context.Context) bool {
	pages, _, err := s.store.QueryPosts(ctx, store.PostQuery{Types: []string{"page"}, Statuses: []string{"publish"}, PerPage: -1, NoContent: true, NoTotal: true})
	if err != nil {
		return false
	}
	for _, p := range pages {
		if p.ParentID != 0 {
			return true
		}
	}
	return false
}

func navTreeHas(b *blocks.Block, name string) bool {
	if b.Name() == name {
		return true
	}
	for _, ib := range b.InnerBlocks {
		if ib.BlockName != nil && navTreeHas(ib, name) {
			return true
		}
	}
	return false
}

const (
	navOpenIcon     = `<svg width="24" height="24" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="M4 7.5h16v1.5H4z"></path><path d="M4 15h16v1.5H4z"></path></svg>`
	navMenuIcon     = `<svg width="24" height="24" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M5 5v1.5h14V5H5z"></path><path d="M5 12.8h14v-1.5H5v1.5z"></path><path d="M5 19h14v-1.5H5V19z"></path></svg>`
	navCloseIcon    = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" aria-hidden="true" focusable="false"><path d="m13.06 12 6.47-6.47-1.06-1.06L12 10.94 5.53 4.47 4.47 5.53 10.94 12l-6.47 6.47 1.06 1.06L12 13.06l6.47 6.47 1.06-1.06L13.06 12Z"></path></svg>`
	navSubmenuIcon  = `<svg xmlns="http://www.w3.org/2000/svg" width="12" height="12" viewBox="0 0 12 12" fill="none" aria-hidden="true" focusable="false"><path d="M1.50002 4L6.00002 8L10.5 4" stroke-width="1.5"></path></svg>`
	navOpenButtonJS = ` data-wp-on--click="actions.openMenuOnClick" data-wp-on--keydown="actions.handleMenuKeydown"`
)

// navResponsiveContainer is get_responsive_container_markup() (without overlay template parts).
func navResponsiveContainer(ctx context.Context, rc *renderCtx, a map[string]any, interactive bool, innerHTML string) string {
	colors := navBuildCSSColors(a)
	id := rc.uniqueIDGlobal("modal-")
	hidden := navAttrString(a["overlayMenu"]) == "always"
	containerClasses := []string{"wp-block-navigation__responsive-container"}
	if hidden {
		containerClasses = append(containerClasses, "hidden-by-default")
	}
	containerClasses = append(containerClasses, strings.Join(colors.overlayClasses, " "))
	openClasses := "wp-block-navigation__responsive-container-open"
	if hidden {
		openClasses += " always-shown"
	}
	withIcon := a["hasIcon"] == true
	openContent, closeContent, openLabel, closeLabel := rcFrontE(ctx, "Menu"), rcFrontE(ctx, "Close"), "", ""
	if withIcon {
		openContent = navOpenIcon
		if navAttrString(a["icon"]) == "menu" {
			openContent = navMenuIcon
		}
		closeContent = navCloseIcon
		openLabel, closeLabel = ` aria-label="`+rcFrontE(ctx, "Open menu")+`"`, ` aria-label="`+rcFrontE(ctx, "Close menu")+`"`
	}
	openJS, containerJS, dialogJS, closeJS, contentJS := "", "", "", "", ""
	if interactive {
		openJS = navOpenButtonJS
		containerJS = ` data-wp-class--has-modal-open="state.isMenuOpen" data-wp-class--is-menu-open="state.isMenuOpen" data-wp-watch="callbacks.initMenu" data-wp-on--keydown="actions.handleMenuKeydown" data-wp-on--focusout="actions.handleMenuFocusout" tabindex="-1"`
		dialogJS = ` data-wp-bind--aria-modal="state.ariaModal" data-wp-bind--aria-label="state.ariaLabel" data-wp-bind--role="state.roleAttribute"`
		closeJS = ` data-wp-on--click="actions.closeMenuOnClick"`
		contentJS = ` data-wp-watch="callbacks.focusFirstElement"`
	}
	style := ""
	if css := html.EscapeString(tj.SafecssFilterAttr(colors.overlayInline)); css != "" {
		style = ` style="` + css + `"`
	}
	eid := html.EscapeString(id)
	return `<button aria-haspopup="dialog"` + openLabel + ` class="` + html.EscapeString(openClasses) + `"` + openJS + `>` + openContent + `</button>` +
		`<div class="` + html.EscapeString(strings.TrimSpace(strings.Join(containerClasses, " "))) + `"` + style + ` id="` + eid + `"` + containerJS + `>` +
		`<div class="wp-block-navigation__responsive-close" tabindex="-1">` +
		`<div class="wp-block-navigation__responsive-dialog"` + dialogJS + `>` +
		`<button` + closeLabel + ` class="wp-block-navigation__responsive-container-close"` + closeJS + `>` + closeContent + `</button>` +
		`<div class="wp-block-navigation__responsive-container-content"` + contentJS + ` id="` + eid + `-content">` + innerHTML +
		`</div></div></div></div>`
}

var navTagRe = regexp.MustCompile(`(?is)<(li|button|ul)\b[^>]*>`)

// navClassAttrRe reads a tag's class attribute (quoted or bare).
var navClassAttrRe = regexp.MustCompile(`(?is)\sclass\s*=\s*("([^"]*)"|'([^']*)'|([^\s>]+))`)

// navAddSubmenuDirectives is block_core_navigation_add_directives_to_submenu(): Interactivity API
// directives on every submenu item (li.has-child), its toggle button and its submenu list.
func navAddSubmenuDirectives(s string, openOnHover bool) string {
	type ins struct {
		at   int
		text string
	}
	var edits []ins
	tags := navTagRe.FindAllStringSubmatchIndex(s, -1)
	hasClass := func(tag, cls string) bool {
		m := navClassAttrRe.FindStringSubmatch(tag)
		if m == nil {
			return false
		}
		v := m[2] + m[3] + m[4]
		for _, c := range strings.Fields(v) {
			if c == cls {
				return true
			}
		}
		return false
	}
	end := func(t []int) int { // insertion point: before ">" or "/>"
		e := t[1] - 1
		if e > t[0] && s[e-1] == '/' {
			e--
		}
		return e
	}
	for i := 0; i < len(tags); i++ {
		t := tags[i]
		tag := s[t[0]:t[1]]
		if !strings.EqualFold(s[t[2]:t[3]], "li") || !hasClass(tag, "has-child") {
			continue
		}
		li := ` data-wp-interactive="core/navigation" data-wp-context="{ &quot;submenuOpenedBy&quot;: { &quot;click&quot;: false, &quot;hover&quot;: false, &quot;focus&quot;: false }, &quot;type&quot;: &quot;submenu&quot;, &quot;modal&quot;: null, &quot;previousFocus&quot;: null }" data-wp-watch="callbacks.initMenu" data-wp-on--focusout="actions.handleMenuFocusout" data-wp-on--keydown="actions.handleMenuKeydown" tabindex="-1"`
		if openOnHover {
			li += ` data-wp-on--pointerenter="actions.openMenuOnHover" data-wp-on--pointerleave="actions.closeMenuOnHover"`
		}
		edits = append(edits, ins{end(t), li})
		j := i + 1
		for ; j < len(tags); j++ {
			if strings.EqualFold(s[tags[j][2]:tags[j][3]], "button") && hasClass(s[tags[j][0]:tags[j][1]], "wp-block-navigation-submenu__toggle") {
				edits = append(edits, ins{end(tags[j]), ` data-wp-on--click="actions.toggleMenuOnClick" data-wp-bind--aria-expanded="state.isSubmenuOpen"`})
				break
			}
		}
		if j >= len(tags) {
			break // the processor ran off the end: nothing after it is visited
		}
		k := j + 1
		for ; k < len(tags); k++ {
			if strings.EqualFold(s[tags[k][2]:tags[k][3]], "ul") && hasClass(s[tags[k][0]:tags[k][1]], "wp-block-navigation__submenu-container") {
				edits = append(edits, ins{end(tags[k]), ` data-wp-on--focus="actions.openMenuOnFocus"`})
				break
			}
		}
		if k >= len(tags) {
			break
		}
		i = k
	}
	sort.SliceStable(edits, func(x, y int) bool { return edits[x].at > edits[y].at })
	for _, e := range edits {
		s = s[:e.at] + e.text + s[e.at:]
	}
	return s
}

// navMenuItems renders a Pursae nav menu's items as navigation links and submenus.
func navMenuItems(items []*store.MenuItem, a map[string]any) string {
	showIcon := navTruthy(a["showSubmenuIcon"])
	visibility := navSubmenuVisibility(a)
	var sb strings.Builder
	for _, it := range items {
		label := html.EscapeString(it.Label)
		cls, aria := "", ""
		if it.Current {
			cls, aria = " current-menu-item", ` aria-current="page"`
		}
		if it.CurrentAncestor {
			cls += " current-menu-ancestor"
		}
		if it.Classes != "" {
			cls += " " + html.EscapeString(strings.Join(blocks.SafeClassTokens(it.Classes), " "))
		}
		target := ""
		if it.Target == "_blank" {
			target = ` target="_blank"`
		}
		if it.Lang != "" {
			target += ` lang="` + html.EscapeString(it.Lang) + `" hreflang="` + html.EscapeString(it.Lang) + `"`
		}
		link := `<a class="wp-block-navigation-item__content" href="` + wp.EscURL(it.URL) + `"` + target + aria + `><span class="wp-block-navigation-item__label">` + label + `</span></a>`
		if len(it.Children) == 0 {
			sb.WriteString(`<li class="wp-block-navigation-item` + cls + ` wp-block-navigation-link">` + link + `</li>`)
			continue
		}
		mode := ""
		switch {
		case visibility == "click":
			mode = " open-on-click"
		case visibility == "hover" && showIcon:
			mode = " open-on-hover-click"
		case visibility == "always":
			mode = " open-always"
		}
		sb.WriteString(`<li class="wp-block-navigation-item has-child` + mode + cls + ` wp-block-navigation-submenu">` + link)
		if showIcon && visibility != "click" {
			sb.WriteString(`<button aria-label="` + label + ` submenu" class="wp-block-navigation__submenu-icon wp-block-navigation-submenu__toggle" aria-expanded="false">` + navSubmenuIcon + `</button>`)
		}
		sb.WriteString(`<ul class="wp-block-navigation__submenu-container wp-block-navigation-submenu">` + navMenuItems(it.Children, a) + `</ul></li>`)
	}
	return sb.String()
}

// Navigation link / submenu ------------------------------------------------------------------------

// navItemShouldRender is block_core_shared_navigation_item_should_render(): a link to a post that is
// not published (or does not exist) renders nothing.
func navItemShouldRender(ctx context.Context, rc *renderCtx, b *blocks.Block) (*store.Post, bool) {
	id, hasID := b.Attrs["id"].(float64)
	isPostType := attrStr(b, "kind", "") == "post-type" || attrStr(b, "type", "") == "post" || attrStr(b, "type", "") == "page"
	if !isPostType || !hasID {
		return nil, true
	}
	p, err := rc.s.store.GetPost(ctx, int64(id))
	if err != nil || p == nil || p.Status != "publish" {
		return nil, false
	}
	return p, true
}

// navItemURL is the item's url; a link to a post or term follows its current permalink (Pursae: the
// stored url goes stale on a slug change).
func navItemURL(ctx context.Context, rc *renderCtx, b *blocks.Block, n navTarget) (string, bool) {
	switch {
	case n.post != nil:
		return rc.lb.Permalink(n.post), true
	case n.term != nil:
		return rc.lb.TermLink(n.term), true
	case n.url != "":
		return n.url, true
	}
	link, ok := b.Attrs["url"].(string)
	if ok && link != "" {
		link = rc.s.pllNavURL(ctx, rc, link)
	}
	return link, ok
}

// navItemActive is the $is_active test of navigation-link and navigation-submenu.
func navItemActive(rc *renderCtx, b *blocks.Block, n navTarget) bool {
	if rc.q == nil {
		return false
	}
	active := false
	if raw, ok := b.Attrs["id"].(float64); ok && raw != 0 {
		id := int64(raw)
		if n.post != nil {
			id = n.post.ID
		} else if n.term != nil {
			id = n.term.ID
		}
		kind := strings.ReplaceAll(attrStr(b, "kind", ""), "-", "_")
		if kind == "" {
			kind = "post_type"
		}
		switch kind {
		case "post_type":
			if p := queriedPost(rc.q); p != nil && p.ID == id {
				active = true
			}
		case "taxonomy":
			if rc.q.Term != nil && queriedPost(rc.q) == nil && rc.q.Term.ID == id {
				active = true
			}
		}
	}
	if rc.q.Kind == "post-type-archive" && rc.q.PostType != "" {
		if u := attrStr(b, "url", ""); u != "" && u == rc.lb.PostTypeArchiveLink(rc.q.PostType) {
			active = true
		}
	}
	return active
}

// queriedPost is get_queried_object() when it is a post.
func queriedPost(q *siteQuery) *store.Post {
	switch q.Kind {
	case "single", "page", "front-page":
		return q.Post
	case "home":
		return q.PostsPage
	}
	return nil
}

// navRawURLDecode is PHP's rawurldecode(): %XX sequences decoded, invalid ones kept.
func navRawURLDecode(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHexByte(s[i+1]) && isHexByte(s[i+2]) {
			v, _ := strconv.ParseUint(s[i+1:i+3], 16, 8)
			sb.WriteByte(byte(v))
			i += 2
			continue
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

func isHexByte(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// navMaybeURLDecode is block_core_navigation_link_maybe_urldecode(): a url whose query is encoded
// twice is decoded once.
func navMaybeURLDecode(u string) string {
	query := ""
	if i := strings.IndexByte(u, '?'); i >= 0 {
		query = u[i+1:]
		if j := strings.IndexByte(query, '#'); j >= 0 {
			query = query[:j]
		}
	}
	if query == "" {
		return u
	}
	vals, _ := url.ParseQuery(query)
	for _, vs := range vals {
		for _, v := range vs {
			if v != "" && navRawURLDecode(v) != v {
				return navRawURLDecode(u)
			}
		}
	}
	return u
}

// renderNavigationLinkBlock is render_block_core_navigation_link().
func renderNavigationLinkBlock(ctx context.Context, b *blocks.Block, _ string) string {
	rc := renderFrom(ctx)
	if rc == nil {
		return ""
	}
	p, ok := navItemShouldRender(ctx, rc, b)
	if !ok {
		return ""
	}
	label := attrStr(b, "label", "")
	if label == "" {
		return ""
	}
	var inner strings.Builder
	for _, ib := range b.InnerBlocks {
		if ib.BlockName != nil {
			inner.WriteString(blocks.RenderBlock(ctx, ib))
		}
	}
	innerHTML := inner.String()
	hasSubmenu := strings.TrimSpace(innerHTML) != ""
	target := navItemTarget(ctx, rc, b, p)
	active := navItemActive(rc, b, target)
	cls := " wp-block-navigation-item"
	if hasSubmenu {
		cls += " has-child"
	}
	if active {
		cls += " current-menu-item"
	}
	var sb strings.Builder
	sb.WriteString(`<li ` + navWrapper(ctx, b, blocksupports.Attr{Name: "class", Value: cls}) + `><a class="wp-block-navigation-item__content" `)
	if link, ok := navItemURL(ctx, rc, b, target); ok {
		sb.WriteString(` href="` + wp.EscURL(navMaybeURLDecode(link)) + `"`)
	}
	if active {
		sb.WriteString(` aria-current="page"`)
	}
	if attrBool(b, "opensInNewTab", false) {
		sb.WriteString(` target="_blank"  `)
	}
	if rel, ok := b.Attrs["rel"]; ok && rel != nil {
		sb.WriteString(` rel="` + html.EscapeString(navAttrString(rel)) + `"`)
	} else if navTruthy(b.Attrs["nofollow"]) {
		sb.WriteString(` rel="nofollow"`)
	}
	if title, ok := b.Attrs["title"]; ok && title != nil {
		sb.WriteString(` title="` + html.EscapeString(navAttrString(title)) + `"`)
	}
	sb.WriteString(`><span class="wp-block-navigation-item__label">` + target.label(ctx, rc, label) + `</span>`)
	if d := attrStr(b, "description", ""); d != "" {
		sb.WriteString(`<span class="wp-block-navigation-item__description">` + wp.KsesPost(d) + `</span>`)
	}
	sb.WriteString(`</a>`)
	if navTruthy(navContext(ctx).attrs["showSubmenuIcon"]) && hasSubmenu {
		sb.WriteString(`<span class="wp-block-navigation__submenu-icon">` + navSubmenuIcon + `</span>`)
	}
	if hasSubmenu {
		sb.WriteString(`<ul class="wp-block-navigation__submenu-container">` + innerHTML + `</ul>`)
	}
	sb.WriteString(`</li>`)
	return sb.String()
}

// renderNavigationSubmenuBlock is render_block_core_navigation_submenu().
func renderNavigationSubmenuBlock(ctx context.Context, b *blocks.Block, _ string) string {
	rc := renderFrom(ctx)
	if rc == nil {
		return ""
	}
	p, ok := navItemShouldRender(ctx, rc, b)
	if !ok {
		return ""
	}
	if attrStr(b, "label", "") == "" {
		return ""
	}
	nc := navContext(ctx)
	// The submenu provides core/isInsideSubmenu (its isParentSubmenu attribute, true by default).
	child := &navBlockContext{attrs: nc.attrs, insideSubmenu: attrBool(b, "isParentSubmenu", true)}
	cctx := context.WithValue(ctx, navContextKey{}, child)
	var inner strings.Builder
	for _, ib := range b.InnerBlocks {
		if ib.BlockName != nil {
			inner.WriteString(blocks.RenderBlock(cctx, ib))
		}
	}
	innerHTML := inner.String()
	hasSubmenu := strings.TrimSpace(innerHTML) != ""
	target := navItemTarget(ctx, rc, b, p)
	active := navItemActive(rc, b, target)
	showIcons := navTruthy(nc.attrs["showSubmenuIcon"])
	visibility := navSubmenuVisibility(nc.attrs)
	onClick := visibility == "click"
	classes := []string{"wp-block-navigation-item"}
	if hasSubmenu {
		classes = append(classes, "has-child")
	}
	if onClick {
		classes = append(classes, "open-on-click")
	}
	if visibility == "hover" && showIcons {
		classes = append(classes, "open-on-hover-click")
	}
	if visibility == "always" {
		classes = append(classes, "open-always")
	}
	if active {
		classes = append(classes, "current-menu-item")
	}
	if hasSubmenu && strings.Index(innerHTML, "current-menu-item") > 0 {
		classes = append(classes, "current-menu-ancestor")
	}
	label := target.label(ctx, rc, attrStr(b, "label", ""))
	ariaLabel := target.submenuLabel(ctx, rc, attrStr(b, "label", ""))
	desc := ""
	if d := attrStr(b, "description", ""); d != "" {
		desc = `<span class="wp-block-navigation-item__description">` + wp.KsesPost(d) + `</span>`
	}
	var sb strings.Builder
	sb.WriteString(`<li ` + navWrapper(ctx, b, blocksupports.Attr{Name: "class", Value: strings.Join(classes, " ")}) + `>`)
	if !onClick {
		sb.WriteString(`<a class="wp-block-navigation-item__content"`)
		if link, _ := navItemURL(ctx, rc, b, target); link != "" {
			sb.WriteString(` href="` + wp.EscURL(link) + `"`)
		}
		if active {
			sb.WriteString(` aria-current="page"`)
		}
		if attrBool(b, "opensInNewTab", false) {
			sb.WriteString(` target="_blank"  `)
		}
		if rel, ok := b.Attrs["rel"]; ok && rel != nil {
			sb.WriteString(` rel="` + html.EscapeString(navAttrString(rel)) + `"`)
		} else if navTruthy(b.Attrs["nofollow"]) {
			sb.WriteString(` rel="nofollow"`)
		}
		if title, ok := b.Attrs["title"]; ok && title != nil {
			sb.WriteString(` title="` + html.EscapeString(navAttrString(title)) + `"`)
		}
		sb.WriteString(`><span class="wp-block-navigation-item__label">` + label + `</span>` + desc + `</a>`)
		if showIcons && hasSubmenu {
			sb.WriteString(`<button aria-label="` + ariaLabel + `" class="wp-block-navigation__submenu-icon wp-block-navigation-submenu__toggle" aria-expanded="false">` + navSubmenuIcon + `</button>`)
		}
	} else {
		sb.WriteString(`<button aria-label="` + ariaLabel + `" class="wp-block-navigation-item__content wp-block-navigation-submenu__toggle" aria-expanded="false"><span class="wp-block-navigation-item__label">` + label + `</span>` + desc + `</button>`)
		if hasSubmenu {
			sb.WriteString(`<span class="wp-block-navigation__submenu-icon">` + navSubmenuIcon + `</span>`)
		}
	}
	if hasSubmenu {
		// wp_apply_colors_support() with the overlay colors of the navigation.
		ca := map[string]any{}
		for _, k := range []string{"textColor", "backgroundColor"} {
			if v, ok := b.Attrs[k]; ok {
				ca[k] = v
			}
		}
		text, hasText := navStyleColor(b.Attrs, "text")
		bg, hasBg := navStyleColor(b.Attrs, "background")
		if nc.has("overlayTextColor") {
			ca["textColor"] = nc.attrs["overlayTextColor"]
		}
		if nc.has("overlayBackgroundColor") {
			ca["backgroundColor"] = nc.attrs["overlayBackgroundColor"]
		}
		if nc.has("customOverlayTextColor") {
			text, hasText = nc.str("customOverlayTextColor"), true
		}
		if nc.has("customOverlayBackgroundColor") {
			bg, hasBg = nc.str("customOverlayBackgroundColor"), true
		}
		cls := []string{"wp-block-navigation__submenu-container"}
		style := ""
		if tc := navAttrString(ca["textColor"]); tc != "" || hasText {
			cls = append(cls, "has-text-color")
			if tc != "" {
				cls = append(cls, "has-"+tj.KebabCase(tc)+"-color")
			} else {
				style += "color:" + text + ";"
			}
		}
		if bc := navAttrString(ca["backgroundColor"]); bc != "" || hasBg {
			cls = append(cls, "has-background")
			if bc != "" {
				cls = append(cls, "has-"+tj.KebabCase(bc)+"-background-color")
			} else {
				style += "background-color:" + bg + ";"
			}
		}
		sb.WriteString(`<ul ` + navWrapper(ctx, b, blocksupports.Attr{Name: "class", Value: strings.Join(cls, " ")}, blocksupports.Attr{Name: "style", Value: style}) + `>` + innerHTML + `</ul>`)
	}
	sb.WriteString(`</li>`)
	return sb.String()
}

// Home link ----------------------------------------------------------------------------------------

// renderHomeLinkBlock is render_block_core_home_link().
func renderHomeLinkBlock(ctx context.Context, b *blocks.Block, _ string) string {
	rc := renderFrom(ctx)
	if rc == nil {
		return ""
	}
	label := attrStr(b, "label", "")
	if label == "" {
		label = rc.s.frontT(ctx, "Home")
	}
	nc := navContext(ctx)
	var classes []string
	style := ""
	text, hasText := navStyleColor(nc.attrs, "text")
	if nc.has("textColor") || hasText {
		classes = append(classes, "has-text-color")
	}
	if nc.has("textColor") {
		classes = append(classes, "has-"+nc.str("textColor")+"-color")
	} else if hasText {
		style += "color: " + text + ";"
	}
	bg, hasBg := navStyleColor(nc.attrs, "background")
	if nc.has("backgroundColor") || hasBg {
		classes = append(classes, "has-background")
	}
	if nc.has("backgroundColor") {
		classes = append(classes, "has-"+nc.str("backgroundColor")+"-background-color")
	} else if hasBg {
		style += "background-color: " + bg + ";"
	}
	classes = append(classes, "wp-block-navigation-item")
	current := false
	if rc.q != nil {
		// is_front_page(), or is_home() when the blog is not on the page for posts.
		current = rc.q.Kind == "front-page" || rc.q.Kind == "home" && rc.q.PostsPage == nil
	}
	aria := ""
	if current {
		classes = append(classes, "current-menu-item")
		aria = ` aria-current="page"`
	}
	target := ""
	if attrBool(b, "opensInNewTab", false) {
		target = ` target="_blank"`
	}
	desc := ""
	if d := attrStr(b, "description", ""); d != "" {
		desc = `<span class="wp-block-navigation-item__description">` + wp.KsesPost(d) + `</span>`
	}
	return `<li ` + navWrapper(ctx, b, blocksupports.Attr{Name: "class", Value: strings.Join(classes, " ")}, blocksupports.Attr{Name: "style", Value: style}) +
		`><a class="wp-block-home-link__content wp-block-navigation-item__content" href="` + wp.EscURL(strings.TrimSuffix(rc.lb.Front(), "/")) + `" rel="home" ` +
		target + aria + `>` + wp.KsesPost(label) + desc + `</a></li>`
}

// Page list ----------------------------------------------------------------------------------------

type pageListItem struct {
	page     *store.Post
	active   bool
	children []*pageListItem
}

// pageListColors is block_core_page_list_build_css_colors().
func pageListColors(nc *navBlockContext) navColors {
	var c navColors
	text, hasText := navStyleColor(nc.attrs, "text")
	if hasText || nc.has("customTextColor") || nc.has("textColor") {
		c.classes = append(c.classes, "has-text-color")
	}
	switch {
	case nc.has("textColor"):
		c.classes = append(c.classes, "has-"+tj.KebabCase(nc.str("textColor"))+"-color")
	case nc.has("customTextColor"):
		c.inline += "color: " + nc.str("customTextColor") + ";"
	case hasText:
		c.inline += "color: " + text + ";"
	}
	bg, hasBg := navStyleColor(nc.attrs, "background")
	if hasBg || nc.has("customBackgroundColor") || nc.has("backgroundColor") {
		c.classes = append(c.classes, "has-background")
	}
	switch {
	case nc.has("backgroundColor"):
		c.classes = append(c.classes, "has-"+tj.KebabCase(nc.str("backgroundColor"))+"-background-color")
	case nc.has("customBackgroundColor"):
		c.inline += "background-color: " + nc.str("customBackgroundColor") + ";"
	case hasBg:
		c.inline += "background-color: " + bg + ";"
	}
	if nc.has("overlayTextColor") || nc.has("customOverlayTextColor") {
		c.overlayClasses = append(c.overlayClasses, "has-text-color")
	}
	if nc.has("overlayTextColor") {
		c.overlayClasses = append(c.overlayClasses, "has-"+tj.KebabCase(nc.str("overlayTextColor"))+"-color")
	} else if nc.has("customOverlayTextColor") {
		c.overlayInline += "color: " + nc.str("customOverlayTextColor") + ";"
	}
	if nc.has("overlayBackgroundColor") || nc.has("customOverlayBackgroundColor") {
		c.overlayClasses = append(c.overlayClasses, "has-background")
	}
	if nc.has("overlayBackgroundColor") {
		c.overlayClasses = append(c.overlayClasses, "has-"+tj.KebabCase(nc.str("overlayBackgroundColor"))+"-background-color")
	} else if nc.has("customOverlayBackgroundColor") {
		c.overlayInline += "background-color: " + nc.str("customOverlayBackgroundColor") + ";"
	}
	return c
}

// renderPageListBlock is render_block_core_page_list(): every published page nested under its parent,
// sorted by menu order then title (get_pages()).
func renderPageListBlock(ctx context.Context, b *blocks.Block, _ string) string {
	rc := renderFrom(ctx)
	if rc == nil {
		return ""
	}
	nc := navContext(ctx)
	cacheDep(ctx, "archive:page") // the list follows every published page
	// Memberships "hide completely": restricted pages are left out for non-members (with their subpages).
	pages, _, err := rc.s.store.QueryPosts(ctx, store.PostQuery{Types: []string{"page"}, Statuses: []string{"publish"}, OrderBy: "menu_order", Order: "asc", PerPage: -1, NoContent: true, NoTotal: true,
		ExcludeID: rc.s.gooListingExclude(ctx, "post")})
	if err != nil || len(pages) == 0 {
		return ""
	}
	rc.s.pllPrimePosts(ctx, pages) // Golylang: every page link's language in one query
	sort.SliceStable(pages, func(i, j int) bool {
		if pages[i].MenuOrder != pages[j].MenuOrder {
			return pages[i].MenuOrder < pages[j].MenuOrder
		}
		return strings.ToLower(pages[i].Title) < strings.ToLower(pages[j].Title)
	})
	var queried int64
	if rc.q != nil {
		if p := queriedPost(rc.q); p != nil {
			queried = p.ID
		} else if rc.q.Post != nil {
			queried = rc.q.Post.ID
		}
	}
	items := map[int64]*pageListItem{}
	for _, p := range pages {
		items[p.ID] = &pageListItem{page: p, active: p.ID == queried}
	}
	// The parent chain of every listed page is in items: walk it in memory instead of one GetPost per
	// level and page (links.Builder.Ancestors → store.Ancestors). A parent that is not published falls
	// back to the store.
	lb := *rc.lb
	lb.Ancestors = func(p *store.Post) []*store.Post {
		var chain []*store.Post
		cur := p
		for i := 0; cur.ParentID != 0 && i < 20; i++ {
			par, ok := items[cur.ParentID]
			if !ok {
				if rc.lb.Ancestors != nil {
					return rc.lb.Ancestors(p)
				}
				return nil
			}
			chain = append([]*store.Post{par.page}, chain...)
			cur = par.page
		}
		return chain
	}
	var top []*pageListItem
	withChildren := map[int64][]*pageListItem{}
	ancestors := map[int64]bool{}
	for _, p := range pages {
		it := items[p.ID]
		if it.active {
			for _, a := range lb.Ancestors(p) {
				ancestors[a.ID] = true
			}
		}
		if p.ParentID != 0 {
			withChildren[p.ParentID] = append(withChildren[p.ParentID], it)
		} else {
			top = append(top, it)
		}
	}
	// nested marks pages already placed, so a parent loop in stored data (A under B under A) ends
	// instead of recursing until the stack overflows.
	var nest func(list []*pageListItem, placed map[int64]bool) []*pageListItem
	nest = func(list []*pageListItem, placed map[int64]bool) []*pageListItem {
		out := list[:0:0]
		for _, it := range list {
			if placed[it.page.ID] {
				continue
			}
			placed[it.page.ID] = true
			out = append(out, it)
		}
		for _, it := range out {
			it.children = nil
			if kids := withChildren[it.page.ID]; len(kids) > 0 {
				it.children = nest(kids, placed)
			}
		}
		return out
	}
	nested := nest(top, map[int64]bool{})
	if parent := int64(attrInt(b, "parentPageID", 0)); parent != 0 {
		kids, ok := withChildren[parent]
		if !ok {
			return ""
		}
		nested = nest(kids, map[int64]bool{parent: true})
	}
	isNested := nc.insideSubmenu || attrBool(b, "isNested", false)
	colors := pageListColors(nc)
	isNavChild := nc.has("showSubmenuIcon")
	visibility := "hover"
	if isNavChild {
		visibility = navSubmenuVisibility(nc.attrs)
	}
	showIcons := isNavChild && navTruthy(nc.attrs["showSubmenuIcon"])
	contentClass := ""
	if isNavChild {
		contentClass = " wp-block-navigation-item__content"
	}
	frontID := int64(rc.s.settings.Int("page_on_front"))
	var render func(list []*pageListItem, depth int) string
	render = func(list []*pageListItem, depth int) string {
		var sb strings.Builder
		for _, it := range list {
			class, aria, style := "", "", ""
			if it.active {
				class += " current-menu-item"
				aria = ` aria-current="page"`
			}
			if ancestors[it.page.ID] {
				class += " current-menu-ancestor"
			}
			if len(it.children) > 0 {
				class += " has-child"
			}
			if isNavChild {
				class += " wp-block-navigation-item"
				switch {
				case visibility == "click":
					class += " open-on-click"
				case visibility == "hover" && showIcons:
					class += " open-on-hover-click"
				case visibility == "always":
					class += " open-always"
				}
			}
			if depth > 0 || isNested {
				class += " " + strings.TrimSpace(strings.Join(colors.overlayClasses, " "))
				if colors.overlayInline != "" {
					style = ` style="` + html.EscapeString(colors.overlayInline) + `"`
				}
			}
			if it.page.ID == frontID {
				class += " menu-item-home"
			}
			// A page title is text inside the link. KsesPost keeps <a> and <img>, which break out of it.
			title := html.EscapeString(it.page.Title)
			if title == "" {
				title = "(no title)"
			}
			ariaLabel := html.EscapeString(wp.StripTags(it.page.Title) + " submenu")
			if it.page.Title == "" {
				ariaLabel = "(no title) submenu"
			}
			fmt.Fprintf(&sb, `<li class="wp-block-pages-list__item%s"%s>`, html.EscapeString(class), style)
			if len(it.children) > 0 && isNavChild && visibility == "click" {
				sb.WriteString(`<button aria-label="` + ariaLabel + `" class="` + html.EscapeString(contentClass) + ` wp-block-navigation-submenu__toggle" aria-expanded="false">` + title +
					`</button><span class="wp-block-page-list__submenu-icon wp-block-navigation__submenu-icon">` + navSubmenuIcon + `</span>`)
			} else {
				fmt.Fprintf(&sb, `<a class="wp-block-pages-list__item__link%s" href="%s"%s>%s</a>`, contentClass, wp.EscURL(lb.Permalink(it.page)), aria, title)
			}
			if len(it.children) > 0 {
				if isNavChild && showIcons && visibility != "click" {
					sb.WriteString(`<button aria-label="` + ariaLabel + `" class="wp-block-navigation__submenu-icon wp-block-navigation-submenu__toggle" aria-expanded="false">` + navSubmenuIcon + `</button>`)
				}
				sb.WriteString(`<ul class="wp-block-navigation__submenu-container">` + render(it.children, depth+1) + `</ul>`)
			}
			sb.WriteString("</li>")
		}
		return sb.String()
	}
	markup := render(nested, 0)
	if isNested {
		return markup
	}
	return `<ul ` + navWrapper(ctx, b, blocksupports.Attr{Name: "class", Value: strings.Join(colors.classes, " ")}, blocksupports.Attr{Name: "style", Value: colors.inline}) + `>` + markup + `</ul>`
}

// pageListFallbackBlock is the navigation's fallback block: an attribute-less core/page-list.
// navigationPostBlocks is get_inner_blocks_from_navigation_post(): the blocks and title of the
// published wp_navigation post id; ok is false when id is not a published navigation post.
func (s *Server) navigationPostBlocks(ctx context.Context, id int64) (inner []navInner, title string, ok bool) {
	cacheDep(ctx, "post:"+itoa64(id))
	p, err := s.store.GetPost(ctx, id)
	if err != nil || p.Type != "wp_navigation" || p.Status != "publish" {
		return nil, "", false
	}
	return navInnerFromContent(p.Content), p.Title, true
}

// isNavigationPost reports whether id is a wp_navigation post, whatever its status.
func (s *Server) isNavigationPost(ctx context.Context, id int64) bool {
	p, err := s.store.GetPost(ctx, id)
	return err == nil && p.Type == "wp_navigation"
}

// navInnerFromContent parses a navigation post's content without the whitespace-only freeform blocks
// (block_core_navigation_filter_out_empty_blocks()).
func navInnerFromContent(content string) []navInner {
	var out []navInner
	for _, ib := range blocks.Parse(content) {
		if ib.BlockName != nil {
			out = append(out, navInner{block: ib, name: ib.Name()})
		}
	}
	return out
}

func pageListFallbackBlock() *blocks.Block {
	name := "core/page-list"
	return &blocks.Block{BlockName: &name, Attrs: map[string]any{}}
}

// withNavigationScript adds, to a block template page with an overlay or submenu navigation, the script
// that opens and closes them. WordPress drives these with the Interactivity API (the navigation block's
// view script module); Pursae's front end loads no script modules, so /wp-includes/js/wpgo-navigation.js
// does the same in plain JavaScript on the same markup (Twenty Twenty-Five's Go templates use it too).
func withNavigationScript(page []byte) []byte {
	if !bytes.Contains(page, []byte("wp-block-navigation__responsive-container-open")) && !bytes.Contains(page, []byte("wp-block-navigation-submenu__toggle")) {
		return page
	}
	tag := []byte("<script" + cspNonceAttr() + " src=\"/wp-includes/js/wpgo-navigation.js?ver=" + Version + "\" id=\"wpgo-navigation-js\" defer></script>\n</head>")
	return bytes.Replace(page, []byte("</head>"), tag, 1)
}
