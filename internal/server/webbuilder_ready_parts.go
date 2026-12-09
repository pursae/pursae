package server

import (
	"encoding/json"
	"log"
	"net/http"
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
//   - The "Main menu" is created when the primary location holds no menu: "auto add" on (every new
//     top-level page joins it) and the published top-level pages already there, a few of them.
//   - A header and a footer template are created from the editor's own starters (bundle __wbStarter,
//     builder dynamic/starters.ts) and published with the server renderer, exactly as Pursae MCP
//     publishes a page (mcpSaveDoc: REST documents/{id}/publish with serverRender), when no published
//     template of that type exists.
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
	r, err := webbuilder.SharedServerRenderer(s.web)
	if err != nil {
		log.Printf("web builder: ready parts: %v", err)
		return
	}
	for _, p := range []struct {
		typ   webbuilder.TemplateType
		title string
	}{{webbuilder.TemplateHeader, "Header"}, {webbuilder.TemplateFooter, "Footer"}} {
		if s.wbHasLiveTemplate(c, p.typ) {
			continue
		}
		if err := s.wbPublishStarter(c, r, u, p.typ, s.__(c, p.title)); err != nil {
			log.Printf("web builder: ready %s: %v", p.typ, err)
		}
	}
}

// wbHasLiveTemplate reports whether a published template of typ exists.
func (s *Server) wbHasLiveTemplate(c *gin.Context, typ webbuilder.TemplateType) bool {
	list, err := s.store.WebBuilder().Templates(c, store.WBTemplateFilter{Type: typ, Statuses: []string{"publish"}, Limit: 1})
	return err != nil || len(list) > 0 // on a read error do nothing rather than add a duplicate
}

// wbPublishStarter creates a typ template from its starter and publishes it.
func (s *Server) wbPublishStarter(c *gin.Context, r *webbuilder.ServerRenderer, u *store.User, typ webbuilder.TemplateType, title string) error {
	doc, err := r.Starter(c.Request.Context(), typ, "", s.siteLocale()) // visitor text in the site language
	if err != nil {
		return err
	}
	t, err := s.store.WebBuilder().CreateTemplate(c, store.NewWBTemplate{Type: typ, Title: title,
		Starter: webbuilder.DefaultStarters[typ], AuthorID: u.ID})
	if err != nil {
		return err
	}
	body := map[string]any{"baseRev": 0, "status": "publish", "doc": json.RawMessage(doc), "serverRender": true,
		"page": map[string]any{"title": title, "slug": "", "description": "", "indexable": true}}
	var res webbuilder.PublishResponse
	if err := s.wbInternalREST(c, http.MethodPost, "/web-builder/v2/documents/"+itoa64(t.ID)+"/publish", body, &res); err != nil {
		return err
	}
	if d, err := s.store.WebBuilder().Doc(c, t.ID); err == nil && d != nil {
		s.wbMarkReadyPart(c, t.ID, d.Rev)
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
