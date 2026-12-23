package server

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"log"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/gin-gonic/gin"

	"wpgo/internal/cache"
	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// The Theme Builder front (contract §11.9): while the plugin is on and Hello Pursae renders the
// request (active or previewed), wbRenderPage hands the view to wbRenderTheme. The header, main
// and footer parts are picked (wbPickTemplate, webbuilder_templates.go), filled over the view
// (webbuilder_slots.go) and given to Hello Pursae's own skeleton in v.Data["wb"]
// (wbThemePartsView, theme_hellopursae.go); the theme prints its minimal defaults for every
// location without a part.
//
//   - Main: the singular post's own builder doc (layout canvas: no header and footer part), else
//     the main template that matched, else none.
//   - Assets: the builder's base CSS (a copy that reaches only the parts when the page has other
//     content too, webbuilder_partscss.go), the merged fonts and one <style id="wb-css-<postID>"> (or
//     stylesheet link) per part are added to the head; the .wb-js class script goes first and the
//     runtime is loaded once, deferred, before </body>, when some part needs it.
//   - Cache: wb-theme on every page with a part, wb-loop when a part runs a post loop (purged when
//     any viewable post is saved, wbPurgeLoops).
//   - Admin bar: Edit Header / Edit Template / Edit Footer for the template parts in use.

// wbPart is one filled location.
type wbPart struct {
	loc      string // webbuilder.LocationHeader, LocationMain, LocationFooter
	id       int64  // the post id of the doc (template or page)
	template bool   // a Theme Builder template (else the page's own doc)
	doc      *store.WebBuilderDoc
	filled   wbFilled
	codeHead string // head markup of its code sections (lifted out of filled.html)
	codePage bool   // made of code sections only
	scoped   bool   // its design's CSS reaches only its own markup (webbuilder_designscope.go)
	// draftNewer: a preview of the page by a user whose autosave is newer than the published doc.
	draftNewer bool
	// layout: a region of a site layout (loc says which): its snapshot is cut at the slot.
	layout bool
}

// wbThemeParts is what wbRenderTheme prints.
type wbThemeParts struct {
	view   *wbThemePartsView
	parts  []*wbPart // in document order: header, main, footer
	canvas bool      // the page's own doc with layout canvas: no header and footer part
	// forumMain: a Pursae Forum view whose site template prints the page's whole main
	// (forum_site_templates.go); it stands in for a main part made of code sections.
	forumMain string
	// bodyClass: the design's <body> classes (code parts), added to the theme's.
	bodyClass string
}

// wbThemeParts picks and fills the parts of the request. nil when no location has one.
func (s *Server) wbThemeParts(c *gin.Context, v *siteView) *wbThemeParts {
	q := v.Q
	out := &wbThemeParts{view: &wbThemePartsView{}}
	var main *wbPart
	var own wbDocPage // the page's own choice of header and footer (its doc's page settings)
	// A main template previewed by ?wb_template_preview=<id> wins even over the post's own doc
	// (wbTemplatePreview applies the store gate: a store view only shows a store type).
	if s.wbTemplatePreviewing(c) {
		if d, id, ok := s.wbTemplatePreview(c, webbuilder.LocationMain); ok {
			main = &wbPart{loc: webbuilder.LocationMain, id: id, template: true, doc: d}
		}
	}
	// The singular post's own builder doc.
	if main == nil && q.Post != nil && (v.Template == "page" || v.Template == "single") {
		if fp := s.wbFrontFor(c, q, q.Post); fp != nil {
			main = &wbPart{loc: webbuilder.LocationMain, id: q.Post.ID, doc: fp.doc, draftNewer: fp.preview && (fp.draftNewer || fp.doc.Draft)}
			own = wbDocPageOf(fp.doc)
			out.canvas = own.canvas
		}
	}
	// Store views take only store types (single-product, product-archive: the store gate of
	// webbuilder.TemplateScore); the cart, checkout and account pages none.
	if main == nil {
		if d, id := s.wbPickTemplate(c, webbuilder.LocationMain, q); d != nil {
			main = &wbPart{loc: webbuilder.LocationMain, id: id, template: true, doc: d}
		}
	}
	var header, footer *wbPart
	if out.canvas && s.wbTemplatePreviewing(c) {
		// A header, footer or layout template previewed on a canvas page (its preview object is
		// often the front page): show it, or the preview would be empty.
		if d, id, ok := s.wbTemplatePreview(c, webbuilder.LocationHeader); ok {
			header, out.canvas = &wbPart{loc: webbuilder.LocationHeader, id: id, template: true, doc: d}, false
		} else if d, id, ok := s.wbTemplatePreview(c, webbuilder.LocationFooter); ok {
			footer, out.canvas = &wbPart{loc: webbuilder.LocationFooter, id: id, template: true, doc: d}, false
		} else if _, _, ok := s.wbTemplatePreview(c, webbuilder.LocationLayout); ok {
			out.canvas, own = false, wbDocPage{} // both regions of the previewed layout
		}
	}
	if !out.canvas {
		layout := s.wbLayoutOnce(c, q)
		if header == nil {
			r, hide := s.wbRegion(c, webbuilder.LocationHeader, q, own.header, layout)
			if r != nil {
				header = &wbPart{loc: webbuilder.LocationHeader, id: r.id, template: true, doc: r.doc, layout: r.layout}
			}
			out.view.NoHeader = hide
		}
		if footer == nil {
			r, hide := s.wbRegion(c, webbuilder.LocationFooter, q, own.footer, layout)
			if r != nil {
				footer = &wbPart{loc: webbuilder.LocationFooter, id: r.id, template: true, doc: r.doc, layout: r.layout}
			}
			out.view.NoFooter = hide
		}
		// A main template with its own menu or footer section is drawn in the editor as the whole
		// page, so the theme's minimal header and footer stay out, as around a page with its own
		// (DefaultPageLayout). Published header, footer and layout templates still show.
		if main != nil && main.template && wbDocCanvas(main.doc) {
			out.view.NoHeader = out.view.NoHeader || header == nil
			out.view.NoFooter = out.view.NoFooter || footer == nil
		}
	}
	// A site layout filling both regions is filled once.
	var layoutFilled map[int64]wbFilled
	for _, p := range []*wbPart{header, main, footer} {
		if p == nil {
			continue
		}
		if p.layout {
			f, ok := layoutFilled[p.id]
			if !ok {
				f = s.wbFill(c, v, p.doc, false)
				if layoutFilled == nil {
					layoutFilled = map[int64]wbFilled{}
				}
				layoutFilled[p.id] = f
			}
			head, foot, cut := webbuilder.SplitLayout(f.html)
			switch {
			case !cut && p.loc == webbuilder.LocationHeader: // no slot: the whole layout is the header
			case !cut:
				f.html = ""
			case p.loc == webbuilder.LocationHeader:
				f.html = head
			default:
				f.html = foot
			}
			if f.html == "" { // an empty region: nothing there, not the theme's default either
				if p.loc == webbuilder.LocationHeader {
					header, out.view.NoHeader = nil, true
				} else {
					footer, out.view.NoFooter = nil, true
				}
				continue
			}
			p.filled = f
		} else {
			p.filled = s.wbFill(c, v, p.doc, !p.template)
		}
		p.codeHead, p.filled.html = webbuilder.CodeHead(p.filled.html)
		p.codePage = webbuilder.IsCodePage(p.filled.html)
		if p.codePage {
			p.filled.html = webbuilder.UnwrapCodePage(p.filled.html)
		}
		if p.loc == webbuilder.LocationMain && p.codePage {
			// The design's scripts after its shell: printed after the footer, as in the design.
			var tail string
			p.filled.html, tail = webbuilder.SplitCodeTail(p.filled.html)
			out.view.Tail = template.HTML(tail)
		} else {
			p.filled.html = webbuilder.StripCodeTail(p.filled.html)
		}
		if p.codeHead != "" || strings.Contains(p.filled.html, webbuilder.AttrCode) {
			p.codeHead, p.filled.html = s.wbKitVersioned(p.codeHead), s.wbKitVersioned(p.filled.html)
		}
		out.parts = append(out.parts, p)
		h := template.HTML(p.filled.html)
		switch p.loc {
		case webbuilder.LocationHeader:
			out.view.Header, out.view.HeaderCode = h, p.codePage
		case webbuilder.LocationFooter:
			out.view.Footer, out.view.FooterCode = h, p.codePage
		default:
			if !p.template { // the page's own doc: Multi Language user content (golylang_uc.go)
				h = template.HTML(s.pllUC(c, p.filled.html, p.id))
			}
			if fv := gooViewFrom(c); fv != nil && fv.Kind == webbuilder.StoreKindProduct && fv.Product != nil && q.Store == webbuilder.StoreKindProduct {
				h = template.HTML(s.wbProductWrap(c, fv.Product, string(h)))
			} else if p.template && wbStoreArchive(fv) && q.Store != "" {
				h = template.HTML(s.wbArchiveNotices(c, string(h)))
			}
			if p.draftNewer {
				h = template.HTML(wbDraftNotice(s, c, p.doc)) + h
			}
			out.view.Main, out.view.MainCode = h, p.codePage
			out.view.HasMain = wbHasMainLandmark(p.filled.html)
			if p.codePage { // an imported design's page: its images as written (no lazy optimizer)
				c.Header(cache.HeaderOptimize, "as-written")
			}
		}
	}
	if body, ok := forumSiteMain(c, q); ok && main == nil && !out.canvas {
		body = s.wbKitVersioned(body)
		out.forumMain = body
		out.view.Main, out.view.MainCode, out.view.HasMain = template.HTML(body), true, wbHasMainLandmark(body)
	}
	if len(out.parts) == 0 && out.forumMain == "" && !out.view.NoHeader && !out.view.NoFooter {
		return nil
	}
	s.wbCodeParts(c, out, header, main, footer)
	// The site layout's region settings: the header's from the layout that fills the header, the
	// footer's from the one that fills the footer.
	if header != nil && header.layout && !header.codePage {
		r := wbLayoutRegionsOf(header.doc)
		var cls []string
		if r.Sticky {
			cls = append(cls, "wb-part-sticky")
		}
		if r.Overlay {
			cls = append(cls, "wb-part-overlay")
		}
		out.view.HeaderClass = strings.Join(cls, " ")
	}
	if footer != nil && footer.layout && wbLayoutRegionsOf(footer.doc).Stretch {
		out.bodyClass = strings.TrimSpace(out.bodyClass + " wb-foot-bottom")
	}
	out.view.Canvas = out.canvas // Hello Pursae then prints no header or footer at all
	return out
}

// wbLayoutRegionsCache: a stored layout doc's revision (wbDocKey) → its region settings.
var (
	wbLayoutRegionsCache sync.Map
	wbLayoutRegionsN     atomic.Int64
)

// wbLayoutRegionsOf reads a site layout's region settings once per stored revision.
func wbLayoutRegionsOf(d *store.WebBuilderDoc) webbuilder.LayoutRegions {
	if !wbDocKeyed(d) {
		return webbuilder.LayoutSettings(d.Doc)
	}
	key := wbDocKey(d)
	if v, ok := wbLayoutRegionsCache.Load(key); ok {
		return v.(webbuilder.LayoutRegions)
	}
	r := webbuilder.LayoutSettings(d.Doc)
	if wbLayoutRegionsN.Add(1) > 256 {
		wbLayoutRegionsCache.Clear()
		wbLayoutRegionsN.Store(0)
	}
	wbLayoutRegionsCache.Store(key, r)
	return r
}

// wbDocPage is what the front reads of a page's own page settings: the canvas layout (no header
// and footer part) and its own header / footer choice (PageSettings.Header / Footer).
type wbDocPage struct {
	canvas         bool
	header, footer string
}

// wbDocPageCache: a stored doc's revision (wbDocKey) → its wbDocPage.
var (
	wbDocPageCache sync.Map
	wbDocPageN     atomic.Int64
)

// wbDocCanvas reports whether a page's own doc has the canvas layout (no header and footer part).
func wbDocCanvas(d *store.WebBuilderDoc) bool { return wbDocPageOf(d).canvas }

// wbDocPageOf reads a page's own doc settings once per stored revision: the doc and its page
// settings change only with a publish.
func wbDocPageOf(d *store.WebBuilderDoc) wbDocPage {
	keyed := wbDocKeyed(d)
	var key string
	if keyed {
		key = wbDocKey(d)
		if v, ok := wbDocPageCache.Load(key); ok {
			return v.(wbDocPage)
		}
	}
	var ds webbuilder.DocState
	var ps webbuilder.PageSettings
	if len(d.Doc) > 0 {
		_ = json.Unmarshal(d.Doc, &ds)
	}
	if len(d.Page) > 0 {
		_ = json.Unmarshal(d.Page, &ps)
	}
	out := wbDocPage{canvas: webbuilder.EffectivePageLayout(ps, &ds) == webbuilder.PageLayoutCanvas}
	if webbuilder.ValidPagePart(ps.Header) {
		out.header = ps.Header
	}
	if webbuilder.ValidPagePart(ps.Footer) {
		out.footer = ps.Footer
	}
	if keyed {
		if wbDocPageN.Add(1) > 512 { // a bound, not an LRU: the next requests fill it again
			wbDocPageCache.Clear()
			wbDocPageN.Store(0)
		}
		wbDocPageCache.Store(key, out)
	}
	return out
}

// wbHelloCSSRE is Hello Pursae's stylesheet link (theme_hellopursae.go).
var wbHelloCSSRE = regexp.MustCompile(`<link rel='stylesheet' id='hello-pursae-css'[^>]*>\n?`)

// wbBlockCSSRE is the block library's stylesheet, which a page of code sections has no use for.
var wbBlockCSSRE = regexp.MustCompile(`<link rel='stylesheet' id='wp-block-library-css'[^>]*>\n?`)

// wbRenderTheme renders the request with Hello Pursae and its Theme Builder parts. false (nothing
// written) when no location has a part: the theme renders the view as usual.
func (s *Server) wbRenderTheme(c *gin.Context, v *siteView, status int) bool {
	wasStore := s.gooIsStorePage(c, v.Q) // the head and footer already carry the store assets
	tp := s.wbThemeParts(c, v)
	popups := s.wbPopups(c, v)
	{
		markups := []string{wbPostMarkup(v)}
		if tp != nil {
			for _, p := range tp.parts {
				markups = append(markups, p.filled.html)
			}
		}
		popups = s.wbLinkedPopups(c, v, popups, markups...)
	}
	if tp == nil {
		if len(popups) == 0 {
			return false
		}
		tp = &wbThemeParts{view: &wbThemePartsView{}} // popups only: the theme prints its own defaults
	}
	v.Data[wbThemePartsKey] = tp.view
	v.BodyClass = strings.TrimSpace(v.BodyClass + " wb-site " + tp.bodyClass)

	foreign := len(popups) > 0
	for _, p := range tp.parts {
		foreign = foreign || p.loc != webbuilder.LocationMain && (!p.codePage || p.scoped)
	}
	for _, p := range tp.parts {
		if foreign && p.loc == webbuilder.LocationMain && p.codePage && p.codeHead != "" {
			p.codeHead, p.scoped = s.wbScopePage(p.codeHead), true
		}
	}

	var fonts []webbuilder.FontNeed
	feats := map[string]bool{}
	var css strings.Builder
	loops, shop, catalog := false, false, false
	var bodies []string
	var heads []string
	allCode := len(tp.parts) > 0 || tp.forumMain != ""
	if tp.forumMain != "" {
		bodies = append(bodies, tp.forumMain)
	}
	// The page's own head first: an imported page's head is the design's whole head in its order
	// (the header and footer templates bring only what every page of theirs has, which it holds
	// too), so the cascade keeps the design's order; a theme view has none and the templates' come.
	for _, p := range tp.parts {
		if p.loc == webbuilder.LocationMain {
			heads = append(heads, p.codeHead)
		}
	}
	for _, p := range tp.parts {
		if p.loc != webbuilder.LocationMain {
			heads = append(heads, p.codeHead)
		}
	}
	cssDone := map[int64]bool{} // a site layout's two regions share one doc: its CSS once
	for _, p := range tp.parts {
		allCode = allCode && p.codePage
		loops = loops || p.filled.loops
		shop = shop || p.filled.shop
		catalog = catalog || p.filled.catalog
		bodies = append(bodies, p.filled.html)
		if cssDone[p.id] {
			continue
		}
		cssDone[p.id] = true
		var needs []webbuilder.FontNeed
		if !p.codePage && len(p.doc.Fonts) > 0 && json.Unmarshal(p.doc.Fonts, &needs) == nil { // a design brings its own fonts
			fonts = append(fonts, needs...)
		}
		for _, f := range p.doc.Features {
			feats[f] = true
		}
		css.WriteString(s.wbPartCSS(c, p.doc, "wb-css-"+itoa64(p.id), func() bool {
			if !p.template && v.Q.Post != nil && v.Q.Post.ID == p.id {
				return v.Q.Post.Status == "publish" && v.Q.Post.Password == ""
			}
			post, err := s.store.GetPost(c.Request.Context(), p.id)
			return err == nil && post.Status == "publish" && post.Password == ""
		}))
	}
	var popupHTML strings.Builder
	for _, p := range popups {
		var needs []webbuilder.FontNeed
		if len(p.doc.Fonts) > 0 && json.Unmarshal(p.doc.Fonts, &needs) == nil {
			fonts = append(fonts, needs...)
		}
		for _, f := range p.doc.Features {
			feats[f] = true
		}
		css.WriteString(s.wbPartCSS(c, p.doc, "wb-css-"+itoa64(p.id), func() bool { return !s.wbTemplatePreviewing(c) }))
		loops = loops || p.filled.loops
		shop = shop || p.filled.shop
		catalog = catalog || p.filled.catalog
		bodies = append(bodies, p.filled.html)
		popupHTML.WriteString(s.wbPopupHTML(p))
	}
	if len(popups) > 0 {
		css.WriteString(wbPopupCSS)
		v.Footer += template.HTML(popupHTML.String() + wbPopupJS())
	}
	site, err := s.wbSiteAssets()
	if err != nil {
		log.Printf("web builder: %v", err)
	}
	runtime := len(feats) > 0 && site.Runtime != ""
	lb := s.links(c)
	if allCode && len(popups) == 0 { // code sections only: the design's own CSS, no builder reset
		site.CSS = ""
	} else if !tp.view.wbOnlyParts() { // theme content or a design beside the parts: they keep their own look
		site.CSS = s.wbPartsCSS(site.CSS)
	}
	// Every part of the page is a design's own markup (no theme header, main or footer is left):
	// the theme's base stylesheet would only change the design.
	if allCode && tp.view.Main != "" { // a code main gets no default header or footer either (header.html)
		v.Head = template.HTML(wbBlockCSSRE.ReplaceAllString(wbHelloCSSRE.ReplaceAllString(string(v.Head), ""), ""))
	}

	var head strings.Builder
	if runtime { // the runtime's hiding rules apply only when it will run (content stays readable without JS)
		head.WriteString("<script" + cspNonceAttr() + ">document.documentElement.classList.add('" + webbuilder.ClassJS + "')</script>\n")
	}
	head.WriteString(string(v.Head))
	// Commerce widgets on a page that is not a store view: the store's styles and scripts
	// (wp_head and wp_footer ran before the parts were filled).
	storeAssets := shop && !wasStore && s.gooOn()
	if storeAssets {
		head.WriteString(gooStyleTags())
	}
	if site.CSS != "" {
		fmt.Fprintf(&head, "<link rel='stylesheet' id='web-builder-css' href='%s' media='all' />\n",
			html.EscapeString(lb.HomeURL(webbuilder.SiteAssetsPath+site.CSS)))
	}
	if len(fonts) > 0 {
		if raw, err := json.Marshal(fonts); err == nil {
			head.WriteString(s.wbFontLinks(c, raw))
		}
	}
	head.WriteString(wbTokenCSS(s.wbSiteTokens()))
	{
		var markups []string
		for _, p := range tp.parts {
			markups = append(markups, p.filled.html)
		}
		head.WriteString(s.wbClassesStyle(markups...))
	}
	if tp.view.HeaderClass != "" || strings.Contains(" "+tp.bodyClass+" ", " wb-foot-bottom ") {
		head.WriteString(wbRegionCSS)
	}
	head.WriteString(css.String())
	head.WriteString(webbuilder.MergeHeads(heads...))
	var own []string // the scoped parts brought their kit's changes themselves (wbScopeDesign, wbScopePage)
	for _, p := range tp.parts {
		if !p.scoped {
			own = append(own, p.codeHead)
		}
	}
	head.WriteString(s.wbKitOverrideStyles(strings.Join(own, "\n")))
	v.Head = template.HTML(head.String())
	if storeAssets {
		v.Footer += template.HTML(s.gooStoreScripts(c, v.Q))
	}
	if runtime {
		v.Footer += template.HTML(fmt.Sprintf("<script%s defer src=\"%s\" id=\"web-builder-runtime-js\"></script>\n", cspNonceAttr(),
			html.EscapeString(lb.HomeURL(webbuilder.SiteAssetsPath+site.Runtime))))
	}
	if v.AdminBar != "" {
		v.AdminBar = template.HTML(wbInsertAdminBarNodes(string(v.AdminBar), s.wbThemeAdminBarNodes(c, tp)))
	}
	wbEmbedCSP(c, strings.Join(bodies, "\n"))
	// The code's origins come from the stored code sections (and the forum's site templates), never
	// from the filled parts (wbCodeCSP).
	docs := make([]*store.WebBuilderDoc, 0, len(tp.parts)+len(popups))
	for _, p := range tp.parts {
		docs = append(docs, p.doc)
	}
	for _, p := range popups {
		docs = append(docs, p.doc)
	}
	var forum strings.Builder
	if tp.forumMain != "" {
		for _, t := range s.forumSiteTpls() {
			forum.WriteString(t.Source + "\n")
		}
	}
	s.wbCodeCSPDocs(c, docs, forum.String())
	wbAddCacheTags(c, true, loops)
	if catalog {
		wbAddTags(c, "goo:shop")
	}
	s.renderSiteTemplate(c, v, status)
	return true
}

// wbAddCacheTags adds wb-theme / wb-loop to the response's cache tags (cacheTags already ran).
func wbAddCacheTags(c *gin.Context, theme, loops bool) {
	var add []string
	if theme {
		add = append(add, webbuilder.CacheTagTheme)
	}
	if loops {
		add = append(add, webbuilder.CacheTagLoop)
	}
	wbAddTags(c, add...)
}

// wbAddTags adds cache tags to the response (once each).
func wbAddTags(c *gin.Context, add ...string) {
	if len(add) == 0 {
		return
	}
	cur0 := c.Writer.Header().Get(cache.HeaderTags)
	have := map[string]bool{}
	for _, t := range strings.Split(cur0, ",") {
		have[strings.TrimSpace(t)] = true
	}
	var fresh []string
	for _, t := range add {
		if !have[t] {
			have[t] = true
			fresh = append(fresh, t)
		}
	}
	if len(fresh) == 0 {
		return
	}
	add = fresh
	cur := c.Writer.Header().Get(cache.HeaderTags)
	if cur != "" {
		cur += ","
	}
	c.Header(cache.HeaderTags, cur+strings.Join(add, ","))
}

// wbPurgeLoops drops the cached pages whose parts run a post loop when a post that loops can show
// is saved (any status change of a viewable type: published, unpublished, trashed, edited).
func (s *Server) wbPurgeLoops(_ context.Context, p *store.Post) {
	if p == nil || wbIsTemplate(p) || !siteViewableType(p.Type) || p.Status == "auto-draft" {
		return
	}
	s.purgeTags(webbuilder.CacheTagLoop)
}

// wbAdminBarSecondary is where the toolbar's primary group ends (frontAdminBar, site_head.go).
const wbAdminBarSecondary = `</ul><ul role='menu' id='wp-admin-bar-top-secondary'`

// wbInsertAdminBarNodes adds nodes at the end of the toolbar's primary group.
func wbInsertAdminBarNodes(bar, nodes string) string {
	if nodes == "" {
		return bar
	}
	i := strings.Index(bar, wbAdminBarSecondary)
	if i < 0 {
		return bar
	}
	return bar[:i] + nodes + bar[i:]
}

// wbThemeAdminBarNodes is one "Theme Builder" toolbar item whose submenu lists Edit Header, Edit
// Template and Edit Footer for the template parts of the page, for users who may edit templates.
func (s *Server) wbThemeAdminBarNodes(c *gin.Context, tp *wbThemeParts) string {
	u := currentUser(c)
	if u == nil || !u.Can(webbuilder.TemplateCap, nil) {
		return ""
	}
	var items strings.Builder
	done := map[int64]bool{}
	for _, p := range tp.parts {
		if !p.template || done[p.id] {
			continue
		}
		done[p.id] = true
		id, label := "web_builder_edit_template", "Edit Template"
		switch {
		case p.layout:
			id, label = "web_builder_edit_layout", "Edit Layout"
		case p.loc == webbuilder.LocationHeader:
			id, label = "web_builder_edit_header", "Edit Header"
		case p.loc == webbuilder.LocationFooter:
			id, label = "web_builder_edit_footer", "Edit Footer"
		}
		items.WriteString(`<li role='group' id='wp-admin-bar-` + id + `'><a class='ab-item' role="menuitem" href='` +
			html.EscapeString(wbEditURL(p.id)) + `'>` + html.EscapeString(s.__(c, label)) + `</a></li>`)
	}
	if items.Len() == 0 {
		return ""
	}
	return `<li role='group' id='wp-admin-bar-web_builder_theme' class="menupop"><a class='ab-item' role="menuitem" aria-expanded="false" href='` +
		html.EscapeString("/wp-admin/themes?page="+webbuilder.ThemeBuilderPage) + `'><span class="ab-icon dashicons-admin-customizer" aria-hidden="true"></span><span class="ab-label">` +
		html.EscapeString(s.__(c, "Theme Builder")) + `</span></a><div class="ab-sub-wrapper"><ul role='menu' id='wp-admin-bar-web_builder_theme-default' class="ab-submenu">` +
		items.String() + `</ul></div></li>`
}
