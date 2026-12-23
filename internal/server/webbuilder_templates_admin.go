package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
	"wpgo/internal/wp"
)

// Appearance › Theme Builder (themes?page=web-builder-templates, contract §11.1): the list of
// Theme Builder templates as a WordPress list table, the Add New dialog, the display conditions
// dialog (web/admin/assets/js/web-builder-templates.js) and the row and bulk actions. The screen
// exists only while Pursae Web Builder is on and needs edit_theme_options everywhere
// (webbuilder.TemplateCap): the core maps wb_template meta caps to *_posts, which would admit
// authors and editors.
//
// The core post screens send templates here too (wbTemplatePostScreen, wbTemplatesListRedirect):
// post?post=<template> opens the builder, its trash/untrash/delete links need edit_theme_options,
// and edit?post_type=wb_template is this screen.

const (
	wbTBPerPage     = 20
	wbTBBulkNonce   = "bulk-wb-templates"
	wbTBCreateNonce = "wb-template-create"
	wbTBHelloNonce  = "wb-template-activate-hello"
	wbTBTypeParam   = "template_type" // the subsubsub filter
	wbTBCopySuffix  = " (Copy)"
)

var (
	errWBTForbidden  = errors.New("web builder: not allowed")
	errWBTNoSnapshot = errors.New("web builder: template has no published design")
	errWBTUnknown    = errors.New("web builder: unknown action")
)

// wbTBStarterLabels describe the starter designs of the Add New dialog.
var wbTBStarterLabels = map[webbuilder.StarterID][2]string{
	webbuilder.StarterBlank:          {"Blank", "An empty template."},
	webbuilder.StarterLayout:         {"Site Layout", "Header, the page content between, and the footer."},
	webbuilder.StarterHeader:         {"Header", "Logo, site title and the primary menu."},
	webbuilder.StarterFooter:         {"Footer", "Footer menu, tagline and copyright."},
	webbuilder.StarterSingle:         {"Single", "Title, meta, featured image, content and comments."},
	webbuilder.StarterArchive:        {"Archive", "Archive title, a post grid and pagination."},
	webbuilder.StarterSearch:         {"Search Results", "Search form, results grid and pagination."},
	webbuilder.StarterProduct:        {"Single Product", "Gallery, title, price, add to cart, tabs and related products."},
	webbuilder.StarterProductArchive: {"Product Archive", "Archive title, description and the store's product grid."},
}

// wbTemplatesPage runs the Theme Builder screen when the Themes request asks for it
// (themes?page=web-builder-templates; themesScreen calls it first).
func (s *Server) wbTemplatesPage(c *gin.Context) bool {
	if c.Query("page") != webbuilder.ThemeBuilderPage {
		return false
	}
	s.wbTemplatesScreen(c)
	return true
}

// wbMenu adds the plugin's own top-level "Web Builder" menu while the plugin is on, right after
// Appearance: Theme Builder (templates, edit_theme_options) and Settings (manage_options). The
// screens keep their URLs (themes?page=web-builder-templates, options-general?page=web-builder).
func (s *Server) wbMenu(menu []*menuTop, screen string, u *store.User) []*menuTop {
	if !s.wbOn() || u == nil {
		return menu
	}
	top := &menuTop{Title: template.HTML("Web Builder"), ID: "toplevel_page_web-builder", Icon: "dashicons-admin-customizer"}
	add := func(slug, title string) {
		sub := &menuSub{Slug: slug, Title: template.HTML(title), Current: slug == screen, First: len(top.Sub) == 0}
		if sub.Current {
			top.Current = true
		}
		top.Sub = append(top.Sub, sub)
	}
	// The beginner's way first (Get Started, the ready designs), the Theme Builder's template list last
	// and marked as the advanced tool.
	can := u.Can(webbuilder.TemplateCap, nil)
	if can {
		add(strings.TrimPrefix(wbStartURL(), "/wp-admin/"), "Get Started")
		add(strings.TrimPrefix(wbLibraryURL(), "/wp-admin/"), "Theme Library")
	}
	if wbWizMenuAllowed(u) {
		add(wbWizPageSlug, "Import HTML site")
	}
	if u.Can("manage_options", nil) {
		add("options-general?page="+wbSettingsPage, "Settings")
	}
	if can {
		add(strings.TrimPrefix(wbThemeBuilderURL(), "/wp-admin/"), "Theme Builder (Advanced)")
	}
	if len(top.Sub) == 0 {
		return menu
	}
	top.Slug = top.Sub[0].Slug
	out := make([]*menuTop, 0, len(menu)+1)
	placed := false
	for _, m := range menu {
		out = append(out, m)
		if m.ID == "menu-appearance" {
			out = append(out, top)
			placed = true
		}
	}
	if !placed {
		out = append(out, top)
	}
	for i, m := range out { // First/Last follow the position, like buildMenu
		if m.Separator {
			continue
		}
		m.First = i == 0 || out[i-1].Separator
		m.Last = i == len(out)-1 || out[i+1].Separator
	}
	return out
}

func (s *Server) wbTBDeny(c *gin.Context) {
	c.String(http.StatusForbidden, "Sorry, you are not allowed to access this page.")
}

// wbTemplatesScreen is GET themes?page=web-builder-templates: the list, or one of its actions.
func (s *Server) wbTemplatesScreen(c *gin.Context) {
	u := currentUser(c)
	if !s.wbOn() || u == nil || !u.Can(webbuilder.TemplateCap, nil) {
		s.wbTBDeny(c)
		return
	}
	if a := bulkAction(c); a != "" {
		s.wbTemplatesBulk(c, a)
		return
	}
	if s.wbStartRedirect(c) { // a new builder site starts on Get Started (webbuilder_start.go)
		return
	}
	// A row action names its template; the bulk selects also send action/action2 with a search,
	// which only lists.
	switch action := c.Query("action"); {
	case action == "create":
		s.wbTemplateCreate(c)
	case action == "activate-hello":
		s.wbTemplateActivateHello(c)
	case (action == wbPopupAdminAction || action == wbPopupAdminAction+"-save") && c.Query("post") != "":
		s.wbPopupAdmin(c, action != wbPopupAdminAction)
	case action == "export-parts":
		s.wbThemePartsExportAdmin(c)
	case action == "make-layout":
		s.wbMakeLayoutAdmin(c)
	case action == "export" && c.Query("post") != "":
		s.wbTemplateExportAdmin(c)
	case action != "" && action != "-1" && c.Query("post") != "":
		s.wbTemplateRowAction(c, action)
	default:
		s.wbTemplatesList(c)
	}
}

// --- list --------------------------------------------------------------------------------------

type wbTBView struct {
	Key, Label, URL string
	Count           int
	Current         bool
}

type wbTBCond struct {
	Label   string
	Exclude bool
}

type wbTBRow struct {
	ID                                int64
	Title, Type, TypeLabel, Status    string
	IsTrash, Disabled, HasHTML        bool
	Conditions                        []wbTBCond
	ConditionsJSON, LabelsJSON        string
	Priority                          int
	Author                            string
	DateLabel, DateValue              string
	EditURL, PreviewURL, DuplicateURL string
	ToggleURL, ToggleLabel            string
	PopupURL, ExportURL               string
	TrashURL, RestoreURL, DeleteURL   string
	CanDelete                         bool
	Classes                           string
}

type wbTBOption struct {
	Value, Label string
	Selected     bool
}

type wbTBStarter struct {
	ID, Label, Description string
}

// wbTBPurpose is one card of Add New: what the template is for, in plain words (the type behind it).
type wbTBPurpose struct {
	Type, Label, Description, Icon string
	Selected                       bool
}

// wbTBPurposes are Add New's cards; the store ones only while Pursae Commerce is on. Every other type
// (front page, Single for a custom post type) is under "More template types".
var wbTBPurposes = []struct {
	Type                     webbuilder.TemplateType
	Label, Description, Icon string
}{
	{webbuilder.TemplateHeader, "Top of the site", "The menu and logo shown on every page.", "dashicons-table-row-before"},
	{webbuilder.TemplateFooter, "Bottom of the site", "Contact details, links and copyright at the end of every page.", "dashicons-table-row-after"},
	{webbuilder.TemplateLayout, "Site layout", "The top and the bottom of every page in one design, the page in between.", "dashicons-layout"},
	{webbuilder.TemplateSinglePost, "Blog posts", "How each blog post looks.", "dashicons-admin-post"},
	{webbuilder.TemplateSinglePage, "Pages", "How your pages look, such as About or Contact.", "dashicons-admin-page"},
	{webbuilder.TemplateArchive, "Blog list", "The list of posts: the blog, categories and tags.", "dashicons-list-view"},
	{webbuilder.TemplateSearch, "Search results", "The page that shows what a search found.", "dashicons-search"},
	{webbuilder.TemplatePopup, "Popup", "A window that opens over a page: an offer, a sign-up form, an announcement.", "dashicons-megaphone"},
	{webbuilder.Template404, "Page not found", "What visitors see when an address does not exist (404).", "dashicons-warning"},
	{webbuilder.TemplateSingleProduct, "Product page", "How each product of your shop looks.", "dashicons-cart"},
	{webbuilder.TemplateProductArchive, "Shop", "The shop page that lists your products.", "dashicons-store"},
}

type wbTemplatesData struct {
	Map        *wbTBMap // the site map (webbuilder_templates_map.go), nil in the list view
	List       bool     // the table
	MapURL     string
	Views      []wbTBView
	Rows       []wbTBRow
	Search     string
	Type       string // the subsubsub filter, "" = all
	IsTrash    bool
	BulkNonce  string
	Pagination pagination

	Types       []wbTBOption // Add New: template types
	PostTypes   []wbTBOption // Add New: custom post types for "Single"
	Starters    []wbTBStarter
	Purposes    []wbTBPurpose // Add New: the cards (wbTBPurposes)
	CreateNonce string

	// The empty list (no template yet): three ways to start instead of an empty table.
	LibraryURL, AIURL, HeaderURL string
	StartCards                   bool // the cards lead the list (no design of its own yet)

	Config template.JS // the dialogs' settings (web-builder-templates.js)
	Ver    string

	ThemeNotice bool   // the active theme is not Hello Pursae
	ThemeName   string // the active theme's name
	ActivateURL string // "" when the user may not switch themes
	PartsURL    string // "Export Theme Parts": the published templates as a library parts.json
	LayoutURL   string // "Make a site layout" (webbuilder_layout_convert.go), "" when there is no pair to convert
}

// wbTemplatesList renders the list table.
func (s *Server) wbTemplatesList(c *gin.Context) {
	ctx := c.Request.Context()
	u := currentUser(c)
	wb := s.store.WebBuilder()
	d := wbTemplatesData{Search: strings.TrimSpace(c.Query("s")), BulkNonce: s.nonce(c, wbTBBulkNonce),
		CreateNonce: s.nonce(c, wbTBCreateNonce), Ver: Version}
	d.IsTrash = c.Query("post_status") == "trash"
	d.LibraryURL, d.AIURL = wbLibraryURL(), "/wp-admin/ai-access"
	d.HeaderURL = "/wp-admin/themes?page=web-builder-templates&action=create&type=" + string(webbuilder.TemplateHeader) + "&_wpnonce=" + url.QueryEscape(d.CreateNonce)
	if hs, err := wb.Templates(ctx, store.WBTemplateFilter{Type: webbuilder.TemplateHeader, Limit: 1}); err == nil && len(hs) > 0 {
		d.HeaderURL = wbEditURL(hs[0].ID)
	}
	if typ := webbuilder.TemplateType(c.Query(wbTBTypeParam)); typ != "" {
		if _, ok := webbuilder.TemplateTypeLabels[typ]; ok {
			d.Type = string(typ)
		}
	}
	counts, err := wb.TemplateCounts(ctx)
	if err != nil {
		c.String(http.StatusInternalServerError, internalError(c, err))
		return
	}
	base := wbThemeBuilderURL()
	d.MapURL = base
	// The map is the first view; the table is for lists: ?view=list, a search, a filter, the Trash.
	d.List = c.Query("view") == wbTBListView || d.IsTrash || d.Search != "" || d.Type != "" || c.Query("paged") != ""
	d.Views = append(d.Views, wbTBView{Key: "all", Label: "All", URL: base + "&view=" + wbTBListView, Count: counts.All, Current: !d.IsTrash && d.Type == ""})
	for _, t := range webbuilder.TemplateTypes {
		if !s.wbTemplateTypeOffered(t) && counts.ByType[t] == 0 {
			continue
		}
		d.Views = append(d.Views, wbTBView{Key: string(t), Label: webbuilder.TemplateTypeLabels[t], URL: base + "&" + wbTBTypeParam + "=" + string(t),
			Count: counts.ByType[t], Current: !d.IsTrash && d.Type == string(t)})
	}
	if counts.Trash > 0 || d.IsTrash {
		d.Views = append(d.Views, wbTBView{Key: "trash", Label: "Trash", URL: base + "&post_status=trash", Count: counts.Trash, Current: d.IsTrash})
	}

	f := store.WBTemplateFilter{Type: webbuilder.TemplateType(d.Type), Search: d.Search}
	if d.IsTrash {
		f.Statuses = []string{"trash"}
	}
	list, err := wb.Templates(ctx, f)
	if err != nil {
		c.String(http.StatusInternalServerError, internalError(c, err))
		return
	}
	page, _ := strconv.Atoi(c.Query("paged"))
	page = max(page, 1)
	pu, _ := url.Parse(c.Request.URL.RequestURI())
	if d.List {
		d.Pagination = newPagination(len(list), wbTBPerPage, page, *pu)
		from := min((page-1)*wbTBPerPage, len(list))
		list = list[from:min(from+wbTBPerPage, len(list))]
	}

	site := s.wbSiteBoot(c, nil)
	names := &wbCondNames{s: s, ctx: ctx, posts: map[int64]string{}, terms: map[int64]string{}, users: map[int64]string{}}
	ids := make([]int64, 0, len(list))
	for _, t := range list {
		ids = append(ids, t.ID)
	}
	withHTML := s.wbTemplatesWithHTML(ctx, ids)
	loc := s.loc()
	// The three ways to start lead the list while the site has no design of its own: no template, or
	// only the header and footer activation published (webbuilder_ready_parts.go).
	d.StartCards = !d.IsTrash && d.Search == "" && d.Type == "" && len(list) <= 2
	for _, t := range list {
		if t.Type != webbuilder.TemplateHeader && t.Type != webbuilder.TemplateFooter {
			d.StartCards = false
		}
	}
	row := func(t *store.WBTemplate) wbTBRow { return s.wbTemplateRow(c, u, t, site, names, withHTML[t.ID], loc) }
	if d.List {
		for _, t := range list {
			d.Rows = append(d.Rows, row(t))
		}
	} else {
		d.Map = s.wbTemplatesMap(c, list, d.CreateNonce, row)
		d.Map.Trash = counts.Trash
	}
	s.wbTemplatesDialogs(c, &d, site)
	d.PartsURL = base + "&action=export-parts&_wpnonce=" + s.nonce(c, "export-wb-theme-parts")
	if !d.IsTrash {
		if _, _, err := s.wbLayoutPair(ctx); err == nil {
			d.LayoutURL = base + "&action=make-layout&_wpnonce=" + url.QueryEscape(s.nonce(c, wbLayoutConvertNonce))
		}
	}

	th := s.activeTheme()
	if th == nil || th.Slug != webbuilder.HelloPursaeTheme {
		if _, offered := s.wbThemeNotice(c); !offered { // the core offer already says it on Themes
			d.ThemeNotice = true
			if th != nil {
				d.ThemeName = th.Name
			}
			if u.Can("switch_themes", nil) {
				d.ActivateURL = base + "&action=activate-hello&_wpnonce=" + s.nonce(c, wbTBHelloNonce)
			}
		}
	}
	s.adminPage(c, strings.TrimPrefix(base, "/wp-admin/"), "Theme Builder", "appearance_page_"+webbuilder.ThemeBuilderPage,
		"admin/web-builder-templates", d, s.wbTemplatesNotices(c)...)
}

// wbTemplateRow is one list row.
func (s *Server) wbTemplateRow(c *gin.Context, u *store.User, t *store.WBTemplate, site webbuilder.SiteBoot, names *wbCondNames, hasHTML bool, loc *time.Location) wbTBRow {
	id := itoa64(t.ID)
	base := wbThemeBuilderURL() + "&post=" + id + "&action="
	r := wbTBRow{ID: t.ID, Title: t.Title, Type: string(t.Type), TypeLabel: webbuilder.TemplateTypeLabels[t.Type], Status: t.Status,
		IsTrash: t.Status == "trash", Disabled: t.Status != webbuilder.StatusPublish, HasHTML: hasHTML, Priority: t.Priority,
		Author: t.AuthorName, EditURL: wbEditURL(t.ID),
		CanDelete: u.Can("delete_others_posts", nil)}
	if strings.TrimSpace(r.Title) == "" {
		r.Title = "(no title)"
	}
	if r.TypeLabel == "" {
		r.TypeLabel = "Unknown"
	}
	labels := map[string]string{}
	for _, rule := range t.Conditions {
		label, exclude, idLabel := s.wbConditionLabel(site, rule, names)
		r.Conditions = append(r.Conditions, wbTBCond{Label: label, Exclude: exclude})
		if idLabel != "" {
			labels[rule] = idLabel
		}
	}
	cj, _ := json.Marshal(t.Conditions)
	lj, _ := json.Marshal(labels)
	r.ConditionsJSON, r.LabelsJSON = string(cj), string(lj)
	if r.IsTrash {
		r.RestoreURL = base + "untrash&_wpnonce=" + s.nonce(c, "untrash-wb-template_"+id)
		r.DeleteURL = base + "delete&_wpnonce=" + s.nonce(c, "delete-wb-template_"+id)
	} else {
		info, _ := s.wbTemplatePreviewInfo(c, t)
		r.PreviewURL = info.URL
		if t.Type == webbuilder.TemplatePopup {
			r.PopupURL = base + wbPopupAdminAction
		}
		r.ExportURL = base + "export&_wpnonce=" + s.nonce(c, "export-wb-template_"+id)
		r.DuplicateURL = base + "duplicate&_wpnonce=" + s.nonce(c, "duplicate-wb-template_"+id)
		r.TrashURL = base + "trash&_wpnonce=" + s.nonce(c, "trash-wb-template_"+id)
		if r.Disabled {
			r.ToggleLabel, r.ToggleURL = "Enable", base+"enable&_wpnonce="+s.nonce(c, "enable-wb-template_"+id)
		} else {
			r.ToggleLabel, r.ToggleURL = "Disable", base+"disable&_wpnonce="+s.nonce(c, "disable-wb-template_"+id)
		}
	}
	m := t.ModifiedAt.In(loc)
	r.DateLabel, r.DateValue = "Last Modified", wp.FormatDate(m, "Y/m/d")+" at "+wp.FormatDate(m, "g:i a")
	if t.Status == webbuilder.StatusPublish {
		r.DateLabel = "Published"
	}
	classes := []string{"iedit", "level-0", "post-" + id, "type-" + webbuilder.TemplatePostType, "status-" + t.Status}
	if t.AuthorID == u.ID {
		classes = append(classes, "author-self")
	} else {
		classes = append(classes, "author-other")
	}
	r.Classes = strings.Join(classes, " ")
	return r
}

// wbTemplatesWithHTML reports which templates have a published snapshot (only those can be enabled).
func (s *Server) wbTemplatesWithHTML(ctx context.Context, ids []int64) map[int64]bool {
	out := map[int64]bool{}
	if len(ids) == 0 {
		return out
	}
	rows, err := s.store.Pool.Query(ctx, `SELECT post_id FROM web_builder_docs WHERE post_id = ANY($1) AND html <> ''`, ids)
	if err != nil {
		log.Printf("web builder: template snapshots: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out
}

// wbTemplatesDialogs fills the Add New choices and the dialogs' JSON settings.
func (s *Server) wbTemplatesDialogs(c *gin.Context, d *wbTemplatesData, site webbuilder.SiteBoot) {
	sel := webbuilder.TemplateType(d.Type)
	if sel == "" {
		sel = webbuilder.TemplateHeader
	}
	types := make([]map[string]string, 0, len(webbuilder.TemplateTypes))
	for _, t := range webbuilder.TemplateTypes {
		if !s.wbTemplateTypeOffered(t) {
			continue
		}
		d.Types = append(d.Types, wbTBOption{Value: string(t), Label: webbuilder.TemplateTypeLabels[t], Selected: t == sel})
		types = append(types, map[string]string{"slug": string(t), "label": webbuilder.TemplateTypeLabels[t], "starter": string(webbuilder.DefaultStarters[t])})
	}
	rest := map[string]string{"post": "posts", "page": "pages"}
	for _, pt := range siteRoutedTypes() {
		d.PostTypes = append(d.PostTypes, wbTBOption{Value: pt.Name, Label: wbTypePlural(pt.Name)})
		if pt.ShowInREST {
			base := pt.RestBase
			if base == "" {
				base = pt.Name
			}
			rest[pt.Name] = base
		}
	}
	for _, p := range wbTBPurposes {
		if !s.wbTemplateTypeOffered(p.Type) {
			continue
		}
		d.Purposes = append(d.Purposes, wbTBPurpose{Type: string(p.Type), Label: p.Label, Description: p.Description, Icon: p.Icon,
			Selected: len(d.Purposes) == 0 && (d.Type == "" || d.Type == string(p.Type)) || d.Type == string(p.Type)})
	}
	for _, id := range webbuilder.StarterIDs {
		if id == webbuilder.StarterProduct && !s.wbTemplateTypeOffered(webbuilder.TemplateSingleProduct) ||
			id == webbuilder.StarterProductArchive && !s.wbTemplateTypeOffered(webbuilder.TemplateProductArchive) {
			continue // the store starters come with their template types (Pursae Commerce on)
		}
		l := wbTBStarterLabels[id]
		d.Starters = append(d.Starters, wbTBStarter{ID: string(id), Label: l[0], Description: l[1]})
	}
	cfg := map[string]any{
		"rest":       s.links(c).HomeURL("/wp-json/"),
		"nonce":      s.nonce(c, "wp_rest"),
		"apiHeader":  webbuilder.APIHeader,
		"api":        webbuilder.APIVersion,
		"namespace":  webbuilder.RESTNamespace,
		"postTypes":  site.PostTypes,
		"taxonomies": site.Taxonomies,
		"roles":      site.Roles,
		"restBases":  rest,
		"types":      types,
		"pattern":    webbuilder.ConditionPattern,
		"limits": map[string]int{"maxConditions": webbuilder.MaxConditions, "maxConditionBytes": webbuilder.MaxConditionBytes,
			"priorityMin": webbuilder.PriorityMin, "priorityMax": webbuilder.PriorityMax},
		"reservedSingular": webbuilder.ReservedSingularWords,
		"reservedArchive":  webbuilder.ReservedArchiveWords,
	}
	b, _ := json.Marshal(cfg) // json.Marshal escapes <, > and & (\u003c …): safe inside the <script> element
	d.Config = template.JS(b)
}

// wbTemplatesNotices are the result notices of an action (query arguments of the redirect).
func (s *Server) wbTemplatesNotices(c *gin.Context) []notice {
	var out []notice
	n := func(key, one, many string) {
		if v, _ := strconv.Atoi(c.Query(key)); v > 0 {
			msg := one
			if v != 1 {
				msg = strconv.Itoa(v) + " " + many
			}
			out = append(out, notice{Type: "success", Message: template.HTML(template.HTMLEscapeString(msg)), Dismissible: true})
		}
	}
	if v, _ := strconv.Atoi(c.Query("trashed")); v > 0 {
		msg := "1 template moved to the Trash."
		if v != 1 {
			msg = strconv.Itoa(v) + " templates moved to the Trash."
		}
		if ids := c.Query("ids"); ids != "" && wbTBIDsRE(ids) {
			undo := wbThemeBuilderURL() + "&action=untrash&bulk_action=1&_wpnonce=" + s.nonce(c, wbTBBulkNonce)
			for _, id := range strings.Split(ids, ",") {
				undo += "&post%5B%5D=" + id
			}
			msg = template.HTMLEscapeString(msg) + ` <a href="` + template.HTMLEscapeString(undo) + `">Undo</a>`
			out = append(out, notice{Type: "success", Message: template.HTML(msg), Dismissible: true})
		} else {
			out = append(out, notice{Type: "success", Message: template.HTML(template.HTMLEscapeString(msg)), Dismissible: true})
		}
	}
	n("untrashed", "1 template restored from the Trash. It stays disabled until you enable it.", "templates restored from the Trash. They stay disabled until you enable them.")
	n("deleted", "1 template permanently deleted.", "templates permanently deleted.")
	n("enabled", "1 template enabled.", "templates enabled.")
	n("used", "This design is on the site now. The one it replaced is kept as an alternative.", "designs are on the site now.")
	n("disabled", "1 template disabled.", "templates disabled.")
	if id, _ := strconv.ParseInt(c.Query("duplicated"), 10, 64); id > 0 {
		out = append(out, notice{Type: "success", Dismissible: true, Message: template.HTML(`Template duplicated. The copy is disabled. <a href="` +
			template.HTMLEscapeString(wbEditURL(id)) + `">Edit with Pursae Web Builder</a>`)})
	}
	switch c.Query("wb_error") {
	case "snapshot":
		out = append(out, notice{Type: "error", Dismissible: true, Message: "A template can only be enabled after it was published once in Pursae Web Builder."})
	case "forbidden":
		out = append(out, notice{Type: "error", Dismissible: true, Message: "Sorry, you are not allowed to do that."})
	case "create":
		out = append(out, notice{Type: "error", Dismissible: true, Message: "The template could not be created. Choose a template type (and a post type for a Single template)."})
	case "export":
		out = append(out, notice{Type: "error", Dismissible: true, Message: "This template has no design yet. Open it in Pursae Web Builder and publish it first."})
	case "failed":
		out = append(out, notice{Type: "error", Dismissible: true, Message: "The action could not be completed."})
	case "layout":
		out = append(out, notice{Type: "error", Dismissible: true, Message: "The site layout could not be made. It needs one published header and one published footer shown on the entire site, and no published site layout yet."})
	case "layout-translated":
		out = append(out, notice{Type: "error", Dismissible: true, Message: "The site layout could not be made: the header or the footer has translations. Translate a site layout instead."})
	case "layout-mismatch":
		out = append(out, notice{Type: "error", Dismissible: true, Message: "The site layout could not be made: the header and the footer are shown on different pages, with different priorities or with different site colours and fonts. Give them the same display conditions and look, or keep them as they are. Nothing was changed."})
	case "layout-stripped":
		out = append(out, notice{Type: "error", Dismissible: true, Message: "The site layout could not be made: some of the header or footer code may only be published by an administrator. Nothing was changed."})
	}
	if id, _ := strconv.ParseInt(c.Query("layout_made"), 10, 64); id > 0 {
		out = append(out, notice{Type: "success", Dismissible: true, Message: template.HTML(`Site layout made. The header and the footer are now one design; the old ones are disabled and can be enabled again. <a href="` +
			template.HTMLEscapeString(wbEditURL(id)) + `">Edit with Pursae Web Builder</a>`)})
	}
	if id, _ := strconv.ParseInt(c.Query("imported"), 10, 64); id > 0 {
		out = append(out, notice{Type: "success", Dismissible: true, Message: template.HTML(`Template imported. It stays disabled until you publish it. <a href="` +
			template.HTMLEscapeString(wbEditURL(id)) + `">Edit with Pursae Web Builder</a>`)})
	}
	if c.Query("hello") == "1" {
		out = append(out, notice{Type: "success", Dismissible: true, Message: "Hello Pursae is now the active theme."})
	}
	return out
}

func wbTBIDsRE(ids string) bool {
	for _, p := range strings.Split(ids, ",") {
		if _, err := strconv.ParseInt(p, 10, 64); err != nil {
			return false
		}
	}
	return true
}

// --- display condition labels --------------------------------------------------------------------

// wbCondNames looks up (and remembers) the names a rule's id stands for.
type wbCondNames struct {
	s                   *Server
	ctx                 context.Context
	posts, terms, users map[int64]string
}

func (n *wbCondNames) post(id int64) string {
	if v, ok := n.posts[id]; ok {
		return v
	}
	v := ""
	if p, err := n.s.store.GetPost(n.ctx, id); err == nil && p.Type != webbuilder.TemplatePostType {
		v = strings.TrimSpace(wbPlain(p.Title))
		if v == "" {
			v = "(no title)"
		}
	}
	n.posts[id] = v
	return v
}

func (n *wbCondNames) term(id int64) string {
	if v, ok := n.terms[id]; ok {
		return v
	}
	v := ""
	if t, err := n.s.store.GetTerm(n.ctx, id); err == nil {
		v = t.Name
	}
	n.terms[id] = v
	return v
}

func (n *wbCondNames) user(id int64) string {
	if v, ok := n.users[id]; ok {
		return v
	}
	v := ""
	if u, err := n.s.store.UserByID(n.ctx, id); err == nil {
		v = u.DisplayName
	}
	n.users[id] = v
	return v
}

// wbConditionLabel is the human wording of a rule, the same as the editor's conditions dialog
// (builder/host/conditions.ts ruleLabel): "Entire Site", "Pages: “About”", "Excluded: Categories:
// “News”". idLabel is the name of the rule's id ("" without one or when it names nothing).
func (s *Server) wbConditionLabel(site webbuilder.SiteBoot, rule string, names *wbCondNames) (label string, exclude bool, idLabel string) {
	c, err := webbuilder.ParseCondition(strings.TrimSpace(rule))
	if err != nil {
		return rule, false, ""
	}
	typeLabel := func(slug string) string {
		for _, p := range site.PostTypes {
			if p.Slug == slug && p.Label != "" {
				return p.Label
			}
		}
		return slug
	}
	taxLabel := func(slug string) string {
		for _, x := range site.Taxonomies {
			if x.Slug == slug && x.Label != "" {
				return x.Label
			}
		}
		return slug
	}
	switch c.Scope {
	case webbuilder.ScopeEntry, webbuilder.ScopeChildOf:
		idLabel = names.post(c.ID)
	case webbuilder.ScopeInTerm, webbuilder.ScopeTaxonomy:
		if c.ID != 0 {
			idLabel = names.term(c.ID)
		}
	case webbuilder.ScopeByAuthor, webbuilder.ScopeAuthor:
		if c.ID != 0 {
			idLabel = names.user(c.ID)
		}
	}
	item := "#" + strconv.FormatInt(c.ID, 10)
	if idLabel != "" {
		item = "“" + idLabel + "”"
	}
	switch c.Scope {
	case webbuilder.ScopeGeneral:
		label = "Entire Site"
	case webbuilder.Scope404:
		label = "404 Page"
	case webbuilder.ScopeSingular:
		label = "All Singular"
	case webbuilder.ScopeFrontPage:
		label = "Front Page"
	case webbuilder.ScopePostType:
		label = typeLabel(c.PostType)
	case webbuilder.ScopeEntry:
		label = typeLabel(c.PostType) + ": " + item
	case webbuilder.ScopeChildOf:
		label = typeLabel(c.PostType) + ": child of " + item
	case webbuilder.ScopeByAuthor:
		label = typeLabel(c.PostType) + " by " + item
	case webbuilder.ScopeInTerm:
		label = typeLabel(c.PostType) + " in " + taxLabel(c.Taxonomy) + ": " + item
	case webbuilder.ScopeArchive:
		label = "All Archives"
	case webbuilder.ScopeHome:
		label = "Posts Page"
	case webbuilder.ScopeDate:
		label = "Date Archives"
	case webbuilder.ScopeSearch:
		label = "Search Results"
	case webbuilder.ScopeTypeArchive:
		label = typeLabel(c.PostType) + " Archive"
	case webbuilder.ScopeAuthor:
		label = "Author Archives"
		if c.ID != 0 {
			label += ": " + item
		}
	case webbuilder.ScopeTaxonomy:
		label = taxLabel(c.Taxonomy)
		if c.ID != 0 {
			label += ": " + item
		}
	case webbuilder.ScopeUserIn:
		label = "Logged-in Users"
	case webbuilder.ScopeUserOut:
		label = "Logged-out Visitors"
	case webbuilder.ScopeUserRole:
		label = "Role: " + c.Role
		for _, r := range site.Roles {
			if r.Slug == c.Role && r.Label != "" {
				label = "Role: " + r.Label
			}
		}
	default:
		label = rule
	}
	if c.Exclude {
		label = "Excluded: " + label
	}
	return label, c.Exclude, idLabel
}

// --- actions -----------------------------------------------------------------------------------

// wbTBRedirect goes back to the list (the trash view when trash is set) with result arguments.
func (s *Server) wbTBRedirect(c *gin.Context, trash bool, args url.Values) {
	target := wbThemeBuilderURL()
	if trash {
		target += "&post_status=trash"
	}
	if t := c.Query(wbTBTypeParam); t != "" && !trash {
		if _, ok := webbuilder.TemplateTypeLabels[webbuilder.TemplateType(t)]; ok {
			target += "&" + wbTBTypeParam + "=" + t
		}
	}
	if ref, err := url.Parse(c.Request.Referer()); !trash && (c.Query("view") == wbTBListView || err == nil && ref.Query().Get("view") == wbTBListView) {
		target += "&view=" + wbTBListView // an action of the table stays in the table
	}
	if len(args) > 0 {
		target += "&" + args.Encode()
	}
	c.Redirect(http.StatusFound, target)
}

// wbApplyTemplateAction runs one row action on the template p as u. It answers the result key of
// the redirect (trashed, untrashed, deleted, enabled, disabled, used) or, for duplicate, the copy's id.
func (s *Server) wbApplyTemplateAction(c *gin.Context, u *store.User, p *store.Post, action string) (string, int64, error) {
	ctx := c.Request.Context()
	if !u.Can(webbuilder.TemplateCap, nil) {
		return "", 0, errWBTForbidden
	}
	wb := s.store.WebBuilder()
	var err error
	var key string
	switch action {
	case "trash":
		if p.Status == "trash" {
			return "", 0, errWBTUnknown
		}
		err, key = s.store.TrashPost(ctx, p.ID), "trashed"
	case "untrash":
		if p.Status != "trash" {
			return "", 0, errWBTUnknown
		}
		err, key = s.store.UntrashPost(ctx, p.ID), "untrashed"
	case "delete":
		if !u.Can("delete_others_posts", nil) {
			return "", 0, errWBTForbidden
		}
		err, key = s.store.DeletePost(ctx, p.ID), "deleted"
	case "enable", "disable", "use":
		if p.Status == "trash" {
			return "", 0, errWBTUnknown
		}
		status, k := webbuilder.StatusDraft, "disabled"
		if action != "disable" {
			status, k = webbuilder.StatusPublish, "enabled"
			if !s.wbTemplatesWithHTML(ctx, []int64{p.ID})[p.ID] {
				return "", 0, errWBTNoSnapshot
			}
		}
		key = k
		if p.Status != status {
			err = s.wbSetTemplateStatus(ctx, p.ID, status)
		}
		if action == "use" && err == nil {
			key = "used"
			t, terr := wb.Template(ctx, p.ID)
			if terr != nil {
				return "", 0, terr
			}
			err = s.wbUseTemplate(ctx, t)
		}
	case "duplicate":
		if p.Status == "trash" {
			return "", 0, errWBTUnknown
		}
		t, terr := wb.Template(ctx, p.ID)
		if terr != nil {
			return "", 0, terr
		}
		cp, derr := s.wbDuplicateTemplate(ctx, t, u.ID)
		if derr != nil {
			return "", 0, derr
		}
		return "duplicated", cp.ID, nil // a disabled copy: nothing on the site changes
	default:
		return "", 0, errWBTUnknown
	}
	if err != nil {
		return "", 0, err
	}
	if fresh, ferr := s.store.GetPost(ctx, p.ID); ferr == nil {
		s.afterPostSave(ctx, fresh) // save_post side effects; wbAfterPostSave calls wbTemplatesChanged
	} else {
		s.wbTemplatesChanged(ctx) // deleted
	}
	return key, 0, nil
}

func wbTBErrorKey(err error) string {
	switch {
	case errors.Is(err, errWBTForbidden):
		return "forbidden"
	case errors.Is(err, errWBTNoSnapshot):
		return "snapshot"
	}
	return "failed"
}

// wbTemplateRowAction is a row action link (…&action=<a>&post=<id>&_wpnonce=…).
func (s *Server) wbTemplateRowAction(c *gin.Context, action string) {
	switch action {
	case "trash", "untrash", "delete", "enable", "disable", "use", "duplicate":
	default:
		c.String(http.StatusBadRequest, "Unknown action.")
		return
	}
	id, _ := strconv.ParseInt(c.Query("post"), 10, 64)
	if !s.checkNonce(c, action+"-wb-template_"+itoa64(id)) {
		s.denyNonce(c)
		return
	}
	p, err := s.store.GetPost(c, id)
	if err != nil || !wbIsTemplate(p) {
		c.String(http.StatusNotFound, "You attempted to edit an item that does not exist. Perhaps it was deleted?")
		return
	}
	trash := p.Status == "trash" && action != "untrash"
	key, newID, err := s.wbApplyTemplateAction(c, currentUser(c), p, action)
	if err != nil {
		if !errors.Is(err, errWBTForbidden) && !errors.Is(err, errWBTNoSnapshot) && !errors.Is(err, errWBTUnknown) {
			log.Printf("web builder: template %d %s: %v", id, action, err)
		}
		s.wbTBRedirect(c, trash, url.Values{"wb_error": {wbTBErrorKey(err)}})
		return
	}
	if action == "untrash" || action == "delete" {
		trash = action == "delete"
	}
	args := url.Values{key: {"1"}}
	switch action {
	case "duplicate":
		args = url.Values{"duplicated": {itoa64(newID)}}
	case "trash":
		args.Set("ids", itoa64(id))
	}
	s.wbTBRedirect(c, trash, args)
}

// wbTemplatesBulk applies a bulk action to the checked templates (post[]).
func (s *Server) wbTemplatesBulk(c *gin.Context, action string) {
	switch action {
	case "trash", "untrash", "delete", "enable", "disable":
	default:
		c.String(http.StatusBadRequest, "Unknown action.")
		return
	}
	if !s.checkNonce(c, wbTBBulkNonce) {
		s.denyNonce(c)
		return
	}
	u := currentUser(c)
	trashView := c.Query("post_status") == "trash"
	n := 0
	var done []string
	var firstErr error
	key := ""
	for _, raw := range c.QueryArray("post[]") {
		id, _ := strconv.ParseInt(raw, 10, 64)
		p, err := s.store.GetPost(c, id)
		if err != nil || !wbIsTemplate(p) {
			continue
		}
		k, _, err := s.wbApplyTemplateAction(c, u, p, action)
		if err != nil {
			if firstErr == nil && !errors.Is(err, errWBTUnknown) {
				firstErr = err
			}
			continue
		}
		key = k
		n++
		done = append(done, raw)
	}
	args := url.Values{}
	if key != "" {
		args.Set(key, strconv.Itoa(n))
		if key == "trashed" {
			args.Set("ids", strings.Join(done, ","))
		}
	}
	if firstErr != nil {
		args.Set("wb_error", wbTBErrorKey(firstErr))
	}
	if action == "untrash" {
		trashView = false
	} else if action == "delete" {
		trashView = true
	}
	s.wbTBRedirect(c, trashView, args)
}

// wbTemplateCreate is the Add New form without JavaScript (the dialog posts to REST
// web-builder/v2/templates instead): it creates the draft and opens it in the builder.
func (s *Server) wbTemplateCreate(c *gin.Context) {
	if !s.checkNonce(c, wbTBCreateNonce) {
		s.denyNonce(c)
		return
	}
	u := currentUser(c)
	typ := webbuilder.TemplateType(c.Query("type"))
	starter := webbuilder.StarterID(c.Query("starter"))
	if _, ok := webbuilder.TemplateTypeLabels[typ]; !ok || !s.wbTemplateTypeOffered(typ) || (starter != "" && !slices.Contains(webbuilder.StarterIDs, starter)) {
		s.wbTBRedirect(c, false, url.Values{"wb_error": {"create"}})
		return
	}
	n := store.NewWBTemplate{Type: typ, Title: wbClip(strings.TrimSpace(c.Query("title")), wbTitleMax), Starter: starter, AuthorID: u.ID}
	if n.Title == "" {
		n.Title = s.__(c, webbuilder.TemplateTypeLabels[typ])
	}
	if typ == webbuilder.TemplateSingle {
		pt := c.Query("post_type")
		if pt == "" || siteCPT(pt) == nil {
			s.wbTBRedirect(c, false, url.Values{"wb_error": {"create"}})
			return
		}
		n.Conditions = []string{webbuilder.CondInclude + "/singular/" + pt}
	} else if rules, ok := webbuilder.WhereRules(typ, c.Query("where")); ok && rules != nil {
		n.Conditions = rules
	}
	t, err := s.store.WebBuilder().CreateTemplate(c, n)
	if err != nil {
		log.Printf("web builder: create template: %v", err)
		s.wbTBRedirect(c, false, url.Values{"wb_error": {"create"}})
		return
	}
	c.Redirect(http.StatusFound, wbEditURL(t.ID))
}

// wbTemplateActivateHello is the notice's Activate: Hello Pursae becomes the active theme.
func (s *Server) wbTemplateActivateHello(c *gin.Context) {
	if !s.checkNonce(c, wbTBHelloNonce) {
		s.denyNonce(c)
		return
	}
	if !currentUser(c).Can("switch_themes", nil) {
		c.String(http.StatusForbidden, "Sorry, you are not allowed to switch themes for this site.")
		return
	}
	s.wbSwitchToHello(c.Request.Context())
	s.wbReadyParts(c) // the header and footer an activation that kept the theme left out
	c.Redirect(http.StatusFound, wbThemeBuilderURL()+"&hello=1")
}

// --- duplicate ---------------------------------------------------------------------------------

// wbDuplicateTemplate copies a template as a disabled draft "<title> (Copy)" with its conditions,
// priority, preview object, language (Pursae Multi Language: the language only, not the
// translation group) and published doc. Every section id
// of the copy (and every editor-style item id) is regenerated in the doc and, consistently, in the
// snapshot and its CSS (ids are HTML ids, CSS selectors, loop and form keys), so the copy never
// shares ids with its source and the editor needs no extra step. Should a section id be too short
// to be replaced safely in the snapshot, the copy keeps only the doc and is rendered on its first
// publish.
func (s *Server) wbDuplicateTemplate(ctx context.Context, src *store.WBTemplate, authorID int64) (*store.WBTemplate, error) {
	if src.Type == "" {
		return nil, store.ErrTemplateType
	}
	wb := s.store.WebBuilder()
	title := wbClip(strings.TrimSpace(src.Title)+wbTBCopySuffix, wbTitleMax)
	cp, err := wb.CreateTemplate(ctx, store.NewWBTemplate{Type: src.Type, Title: title, Starter: src.Starter,
		Conditions: append([]string{}, src.Conditions...), Priority: src.Priority, Preview: src.Preview, AuthorID: authorID})
	if err != nil {
		return nil, err
	}
	s.pllCopyLang(ctx, pllPost, src.ID, cp.ID)
	if src.Type == webbuilder.TemplatePopup {
		// The copy opens like the original: trigger, delay, frequency, position, width.
		if raw, err := wb.TemplatePopup(ctx, src.ID); err == nil && raw != "" {
			if err := wb.SetTemplatePopup(ctx, cp.ID, raw); err != nil {
				return cp, err
			}
		}
	}
	from, err := wb.Doc(ctx, src.ID)
	if errors.Is(err, store.ErrNotFound) {
		return cp, nil // nothing designed yet
	}
	if err != nil {
		return cp, err
	}
	doc, html, css, kept := wbRegenerateSectionIDs(from.Doc, from.HTML, from.CSS)
	page := map[string]any{}
	_ = json.Unmarshal(from.Page, &page)
	if page == nil {
		page = map[string]any{}
	}
	page["title"] = cp.Title
	pageJSON, _ := json.Marshal(page)
	var content string
	_ = s.store.Pool.QueryRow(ctx, `SELECT content FROM posts WHERE id = $1`, src.ID).Scan(&content)
	d := &store.WebBuilderDoc{PostID: cp.ID, Doc: doc, Page: pageJSON, Fonts: from.Fonts, Features: from.Features,
		ContentHash: store.WebBuilderContentHash(content), SnapshotUser: from.SnapshotUser, SnapshotUnfiltered: from.SnapshotUnfiltered}
	if kept {
		html = wbRetargetForms(html, src.ID, cp.ID)
		html = strings.ReplaceAll(html, `data-wb-post="`+itoa64(src.ID)+`"`, `data-wb-post="`+itoa64(cp.ID)+`"`)
		d.HTML, d.CSS, d.Renderer = html, css, from.Renderer
	}
	if d.Features == nil {
		d.Features = []string{}
	}
	if err := wb.PublishDoc(ctx, d, 0); err != nil {
		return cp, err
	}
	if _, err := s.store.Pool.Exec(ctx, `UPDATE posts SET content = $2, meta = meta || jsonb_build_object($3::text, '1') WHERE id = $1`,
		cp.ID, content, webbuilder.PostMarkerMeta); err != nil {
		return cp, err
	}
	return cp, nil
}

// wbRegenerateSectionIDs gives every section of a doc (nested layout sections included) a new id
// and applies the same renaming to the snapshot html and css. When every old section id is
// distinctive enough to be renamed as a whole token (the editor's ids look like "s_k3j9x0a"), the
// three texts are rewritten token by token and kept is true; the distinctive item ids ("i_…",
// "c_…", "n_…": item parents and element style keys follow, being the same tokens) are renamed
// with them. Otherwise only the section ids of the doc are rewritten and kept is false (the
// snapshot must be rendered again).
func wbRegenerateSectionIDs(doc json.RawMessage, html, css string) (json.RawMessage, string, string, bool) {
	dec := json.NewDecoder(strings.NewReader(string(doc)))
	dec.UseNumber()
	var root any
	if dec.Decode(&root) != nil {
		return doc, html, css, html != ""
	}
	var ids, itemIDs []string
	wbWalkSections(root, func(sec map[string]any) {
		if id, ok := sec["id"].(string); ok && id != "" {
			ids = append(ids, id)
		}
		items, _ := sec["items"].([]any)
		for _, it := range items {
			if im, ok := it.(map[string]any); ok {
				if id, ok := im["id"].(string); ok && wbDistinctiveID(id) {
					itemIDs = append(itemIDs, id)
				}
			}
		}
	})
	if len(ids) == 0 {
		return doc, html, css, true
	}
	all := string(doc) + html + css
	m := make(map[string]string, len(ids)+len(itemIDs))
	taken := func(n string) bool {
		if strings.Contains(all, n) || slices.Contains(ids, n) || slices.Contains(itemIDs, n) {
			return true
		}
		for _, v := range m {
			if v == n {
				return true
			}
		}
		return false
	}
	safe := true
	for _, id := range ids {
		if _, dup := m[id]; dup {
			continue
		}
		m[id] = wbNewSectionID(taken)
		if !wbDistinctiveID(id) {
			safe = false
		}
	}
	if safe {
		for _, id := range itemIDs {
			if _, dup := m[id]; !dup {
				m[id] = wbNewItemID(id, taken)
			}
		}
		return json.RawMessage(wbReplaceTokens(string(doc), m)), wbReplaceTokens(html, m), wbReplaceTokens(css, m), true
	}
	wbWalkSections(root, func(sec map[string]any) {
		if id, ok := sec["id"].(string); ok && m[id] != "" {
			sec["id"] = m[id]
		}
	})
	out, err := json.Marshal(root)
	if err != nil {
		return doc, html, css, html != ""
	}
	return out, "", "", false
}

// wbWalkSections calls fn for every section of a DocState: doc.sections[] and, recursively, the
// sub sections of their items.
func wbWalkSections(root any, fn func(map[string]any)) {
	var section func(v any)
	section = func(v any) {
		sec, ok := v.(map[string]any)
		if !ok {
			return
		}
		fn(sec)
		items, _ := sec["items"].([]any)
		for _, it := range items {
			if im, ok := it.(map[string]any); ok {
				section(im["sub"])
			}
		}
	}
	if m, ok := root.(map[string]any); ok {
		secs, _ := m["sections"].([]any)
		for _, sec := range secs {
			section(sec)
		}
	}
}

// wbDistinctiveID: long enough and not a plain word, so renaming it as a whole token cannot hit an
// element name, a class or a CSS keyword.
func wbDistinctiveID(id string) bool {
	if len(id) < 5 {
		return false
	}
	return strings.ContainsAny(id, "0123456789_")
}

// wbNewSectionID is a fresh editor-style id ("s_" + 7 base-36 characters) for which taken is false.
func wbNewSectionID(taken func(string) bool) string { return wbNewID("s_", taken) }

// wbNewItemID is a fresh editor-style id for the item id old, keeping its prefix ("i_", "c_",
// "n_"; "i_" when it has none).
func wbNewItemID(old string, taken func(string) bool) string {
	prefix := "i_"
	if i := strings.IndexByte(old, '_'); i > 0 && i <= 3 {
		prefix = old[:i+1]
	}
	return wbNewID(prefix, taken)
}

// wbNewID is prefix + 7 random base-36 characters, for which taken is false.
func wbNewID(prefix string, taken func(string) bool) string {
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	for {
		b := []byte(prefix)
		for range 7 {
			n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
			if err != nil {
				panic(err)
			}
			b = append(b, alphabet[n.Int64()])
		}
		if id := string(b); !taken(id) {
			return id
		}
	}
}

// wbReplaceTokens replaces every maximal run of id characters ([A-Za-z0-9_-], IDPattern) that is a
// key of m by its value.
func wbReplaceTokens(s string, m map[string]string) string {
	isID := func(b byte) bool {
		return b == '_' || b == '-' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
	}
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); {
		if !isID(s[i]) {
			out.WriteByte(s[i])
			i++
			continue
		}
		j := i
		for j < len(s) && isID(s[j]) {
			j++
		}
		if v, ok := m[s[i:j]]; ok {
			out.WriteString(v)
		} else {
			out.WriteString(s[i:j])
		}
		i = j
	}
	return out.String()
}

// --- core post screens -------------------------------------------------------------------------

// wbTemplatePostScreen handles post?post=<id> for a template (postEdit calls it first): trash,
// untrash and delete need edit_theme_options (and delete_others_posts to delete) and return to
// the Theme Builder; editing opens the builder. It reports whether it answered the request.
func (s *Server) wbTemplatePostScreen(c *gin.Context, p *store.Post) bool {
	if !wbIsTemplate(p) {
		return false
	}
	u := currentUser(c)
	action := c.DefaultQuery("action", "edit")
	switch action {
	case "trash", "untrash", "delete":
		if !s.checkNonce(c, action+"-post_"+itoa64(p.ID)) {
			s.denyNonce(c)
			return true
		}
		if u == nil || !u.Can(webbuilder.TemplateCap, nil) || (action == "delete" && !u.Can("delete_others_posts", nil)) {
			c.String(http.StatusForbidden, "Sorry, you are not allowed to move this item to the Trash.")
			return true
		}
		key, _, err := s.wbApplyTemplateAction(c, u, p, action)
		if err != nil {
			s.wbTBRedirect(c, p.Status == "trash", url.Values{"wb_error": {wbTBErrorKey(err)}})
			return true
		}
		args := url.Values{key: {"1"}}
		if action == "trash" {
			args.Set("ids", itoa64(p.ID))
		}
		s.wbTBRedirect(c, action == "delete", args)
		return true
	}
	if u == nil || !u.Can(webbuilder.TemplateCap, nil) {
		c.String(http.StatusForbidden, "Sorry, you are not allowed to edit this item.")
		return true
	}
	if !s.wbOn() {
		c.String(http.StatusForbidden, "Theme Builder templates can only be edited while Pursae Web Builder is active.")
		return true
	}
	if action == wbEditAction || action == wbEditActionDev {
		return false // the builder (postEdit)
	}
	if p.Status == "trash" {
		c.String(http.StatusForbidden, "You cannot edit this item because it is in the Trash. Please restore it and try again.")
		return true
	}
	c.Redirect(http.StatusFound, wbEditURL(p.ID)) // no core editor for templates
	return true
}

// wbTemplatesListRedirect sends edit?post_type=wb_template to the Theme Builder (postsList calls
// it first), keeping the trash view and the result arguments.
func (s *Server) wbTemplatesListRedirect(c *gin.Context) bool {
	if c.Query("post_type") != webbuilder.TemplatePostType {
		return false
	}
	u := currentUser(c)
	if !s.wbOn() || u == nil || !u.Can(webbuilder.TemplateCap, nil) {
		s.wbTBDeny(c)
		return true
	}
	args := url.Values{}
	for _, k := range []string{"trashed", "untrashed", "deleted", "ids", "s"} {
		if v := c.Query(k); v != "" {
			args.Set(k, v)
		}
	}
	s.wbTBRedirect(c, c.Query("post_status") == "trash", args)
	return true
}
