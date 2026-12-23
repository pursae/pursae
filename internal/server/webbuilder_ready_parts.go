package server

import (
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// Ready parts: a site that turns Pursae Web Builder on (or imports a theme that lacks one) gets a live
// header and footer straight away, so a beginner never starts from a site without navigation.
//
//   - When the primary location holds no menu it gets the one the site already shows as its main menu in
//     another location (wbMainMenu), else a new "Main menu": "auto add" on (every new
//     top-level page joins it) and the published top-level pages already there, a few of them.
//   - Unless a site-wide site layout is live (it draws both regions), a header and a footer
//     template are created from the editor's own starters (bundle __wbStarter,
//     builder dynamic/starters.ts) and published with the server renderer, exactly as Pursae MCP
//     publishes a page (mcpSaveDoc: REST documents/{id}/publish with serverRender), when no template
//     of that type exists, live or disabled (a disabled one is the owner's choice).
//
// Failures are logged and skipped: the parts are a convenience, activation must not fail on them.

// wbReadyMenuMax is how many existing pages the new Main menu lists.
const wbReadyMenuMax = 6

// wbReadyParts runs the steps above for the current request's user.
func (s *Server) wbReadyParts(c *gin.Context) {
	if !s.wbOn() {
		return
	}
	u := currentUser(c)
	if u == nil || !u.Can(webbuilder.TemplateCap, nil) {
		return
	}
	s.wbReadyMenu(c)
	if s.wbSiteWideLayout(c) { // a site layout draws the header and footer of every page
		return
	}
	r, err := webbuilder.SharedServerRenderer(s.web)
	if err != nil {
		log.Printf("web builder: ready parts: %v", err)
		return
	}
	for _, p := range []struct {
		typ   webbuilder.TemplateType
		title string
	}{{webbuilder.TemplateHeader, "Header"}, {webbuilder.TemplateFooter, "Footer"}} {
		title := s.__(c, p.title)
		has, left := s.wbHasTemplate(c, p.typ, title)
		if has {
			continue
		}
		if err := s.wbPublishStarter(c, r, u, p.typ, title, left); err != nil {
			log.Printf("web builder: ready %s: %v", p.typ, err)
		}
	}
}

// wbSiteWideLayout reports whether a published site layout applies to the whole site
// (include/general); true on a read error, so nothing is added twice.
func (s *Server) wbSiteWideLayout(c *gin.Context) bool {
	list, err := s.store.WebBuilder().Templates(c, store.WBTemplateFilter{Type: webbuilder.TemplateLayout, Statuses: []string{"publish"}})
	if err != nil {
		return true
	}
	for _, t := range list {
		if slices.Contains(t.Conditions, "include/general") {
			return true
		}
	}
	return false
}

// wbHasTemplate reports whether a template of typ exists, live or disabled: a header or footer the
// owner disabled (to show the theme's own) is a choice, which turning the builder off and on again
// or importing a theme must not undo by publishing a new one. The ready part an activation could not
// publish (0.8.9 from the command line) is no choice: a draft with the ready part's title that nobody
// has ever saved. left is its ID, to be published now.
func (s *Server) wbHasTemplate(c *gin.Context, typ webbuilder.TemplateType, title string) (has bool, left int64) {
	list, err := s.store.WebBuilder().Templates(c, store.WBTemplateFilter{Type: typ,
		Statuses: []string{"publish", "draft", "pending", "private", "future"}, Limit: 2})
	if err != nil {
		return true, 0 // on a read error do nothing rather than add a duplicate
	}
	if len(list) != 1 || list[0].Status != "draft" || list[0].Starter != webbuilder.DefaultStarters[typ] || (list[0].Title != title && !contains([]string{"Header", "Footer"}, list[0].Title)) {
		return len(list) > 0, 0
	}
	var used bool
	if err := s.store.Pool.QueryRow(c, `SELECT EXISTS (SELECT 1 FROM web_builder_docs WHERE post_id = $1) OR EXISTS (SELECT 1 FROM web_builder_drafts WHERE post_id = $1)`,
		list[0].ID).Scan(&used); err != nil || used {
		return true, 0
	}
	return false, list[0].ID
}

// wbPublishStarter creates a typ template from its starter and publishes it; id is an unpublished one to
// use (wbHasTemplate), 0 for none. A template that could not be published does not stay behind.
func (s *Server) wbPublishStarter(c *gin.Context, r *webbuilder.ServerRenderer, u *store.User, typ webbuilder.TemplateType, title string, id int64) error {
	doc, err := r.Starter(c.Request.Context(), typ, "", s.siteLocale()) // visitor text in the site language
	if err != nil {
		return err
	}
	created := id == 0
	if created {
		t, err := s.store.WebBuilder().CreateTemplate(c, store.NewWBTemplate{Type: typ, Title: title,
			Starter: webbuilder.DefaultStarters[typ], AuthorID: u.ID})
		if err != nil {
			return err
		}
		id = t.ID
	}
	body := map[string]any{"baseRev": 0, "status": "publish", "doc": json.RawMessage(doc), "serverRender": true,
		"page": map[string]any{"title": title, "slug": "", "description": "", "indexable": true}}
	var res webbuilder.PublishResponse
	if err := s.wbInternalREST(c, http.MethodPost, "/web-builder/v2/documents/"+itoa64(id)+"/publish", body, &res); err != nil {
		if created {
			if derr := s.store.DeletePost(c, id); derr != nil {
				log.Printf("web builder: removing the unpublished %s: %v", typ, derr)
			}
		}
		return err
	}
	if d, err := s.store.WebBuilder().Doc(c, id); err == nil && d != nil {
		s.wbMarkReadyPart(c, id, d.Rev)
	}
	return nil
}

// wbReadyPartsOption remembers the parts wbReadyParts published, "id:rev" each, comma-separated: a part
// still at that revision is the stock one and is no design of the site's own (wbHomeDesigned).
const wbReadyPartsOption = "web_builder_ready_parts"

func (s *Server) wbMarkReadyPart(c *gin.Context, id int64, rev int) {
	cur := s.settings.String(wbReadyPartsOption)
	if cur != "" {
		cur += ","
	}
	if err := s.settings.Set(c, map[string]any{wbReadyPartsOption: cur + itoa64(id) + ":" + strconv.Itoa(rev)}); err != nil {
		log.Printf("web builder: ready parts: %v", err)
	}
}

// wbStockPart reports whether template id is a ready part nobody changed since it was published.
func (s *Server) wbStockPart(id int64, rev int) bool {
	return slices.Contains(strings.Split(s.settings.String(wbReadyPartsOption), ","), itoa64(id)+":"+strconv.Itoa(rev))
}

// wbInternalREST is mcpREST for an admin screen or an admin action: the cookie session's REST nonce
// goes with the in-process request, as the editor sends it.
func (s *Server) wbInternalREST(c *gin.Context, method, route string, body, out any) error {
	if c.GetHeader("X-WP-Nonce") == "" && c.GetHeader("Authorization") == "" {
		c.Request.Header.Set("X-WP-Nonce", s.nonce(c, "wp_rest"))
	}
	return s.mcpREST(c, method, route, body, out)
}

// wbMainLocationRE and wbOtherLocationRE tell a theme's main menu location ("menu-1", "header-menu",
// "main") from its others ("footer", "social", "top-bar").
var (
	wbMainLocationRE  = regexp.MustCompile(`(?i)primary|main|header|menu-1$|nav`)
	wbOtherLocationRE = regexp.MustCompile(`(?i)foot|social|secondary|legal|bottom|mobile|top-?bar|account|utility|expanded`)
)

// wbMainMenu is the menu a site on another theme shows as its main one: the menu with items in a main
// location, else the only one assigned outside the footer, social links and the like; nil for none.
func wbMainMenu(menus []*store.Menu) *store.Menu {
	var rest []*store.Menu
	for _, m := range menus {
		if m.Count == 0 {
			continue
		}
		other := false
		for _, l := range m.Locations {
			if wbOtherLocationRE.MatchString(l) {
				continue
			}
			if wbMainLocationRE.MatchString(l) {
				return m
			}
			other = true
		}
		if other {
			rest = append(rest, m)
		}
	}
	if len(rest) == 1 {
		return rest[0]
	}
	return nil
}

// wbReadyMenu gives the primary location a "Main menu" when it has none.
func (s *Server) wbReadyMenu(c *gin.Context) {
	menus, err := s.store.Menus(c)
	if err != nil {
		return
	}
	for _, m := range menus {
		for _, l := range m.Locations {
			if l == "primary" {
				return
			}
		}
	}
	if m := wbMainMenu(menus); m != nil {
		if err := s.store.SetMenuLocations(c, map[string]int64{"primary": m.ID}); err != nil {
			log.Printf("web builder: ready menu location: %v", err)
		}
		return
	}
	name := s.__(c, "Main menu")
	var id int64
	for _, m := range menus {
		if m.Name == name {
			id = m.ID
		}
	}
	if id == 0 {
		if id, err = s.store.CreateMenu(c, name); err != nil {
			log.Printf("web builder: ready menu: %v", err)
			return
		}
		if err := s.store.UpdateMenu(c, id, name, true); err != nil {
			log.Printf("web builder: ready menu: %v", err)
		}
		top := int64(0)
		pages, _, _ := s.store.QueryPosts(c, store.PostQuery{Types: []string{"page"}, Statuses: []string{"publish"}, ParentID: &top,
			OrderBy: "menu_order", Order: "ASC", Page: 1, PerPage: wbReadyMenuMax})
		for i, p := range pages {
			if err := s.store.AddMenuItem(c, &store.EditItem{MenuID: id, Label: "", Order: i + 1, Status: "publish", Kind: "post_type", Object: "page", TargetID: p.ID}); err != nil {
				log.Printf("web builder: ready menu item: %v", err)
				break
			}
		}
	}
	if err := s.store.SetMenuLocations(c, map[string]int64{"primary": id}); err != nil {
		log.Printf("web builder: ready menu location: %v", err)
	}
}
