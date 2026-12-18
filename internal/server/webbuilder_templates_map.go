package server

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// The Theme Builder's first view is a map of the site (web-builder-templates-map.html): the front
// page on top, the other kinds of pages below it, then what every page shares (header, footer,
// popups). Each place lists its designs side by side: the one on the site first, the alternatives
// after it, with "Use this one" to swap them. The table (search, filters, bulk actions, Trash) is
// the list view, ?view=list.

const wbTBListView = "list" // ?view=list: the table

// wbMapPlace is one place of the site and the designs made for it.
type wbMapPlace struct {
	Type, Label, Description, Icon string
	Shape                          string // the wireframe: front, list, single, search, 404, product, shop, top, bottom, layout, popup
	Cards                          []wbMapCard
	CreateURL                      string // a new design for this place, opened in the editor
	AskWhere                       bool   // a further one opens Add New first (header, footer, popup: "Where should it show?")
	Fallback                       string // what visitors see while no design is live here
	FallbackURL, FallbackTitle     string // the page behind the fallback
	Live                           bool
}

type wbMapCard struct {
	wbTBRow
	State  string // live | covered | off | empty
	UseURL string // "Use this one"
	Thumb  string // a preview of the design for the card's frame, "" = the wireframe
	Where  bool   // its conditions are not the type's own: say where it shows
}

type wbTBMap struct {
	Front    *wbMapPlace
	Pages    []wbMapPlace
	Shared   []wbMapPlace
	ListURL  string
	TrashURL string
	Trash    int
}

// wbMapPlaces are the places in the order the map shows them. Optional ones appear once they have a
// design (or, for a custom post type, never on their own: Add New names the type).
var wbMapPlaces = []struct {
	Type                     webbuilder.TemplateType
	Label, Description, Icon string
	Shape                    string
	Shared, Optional         bool
}{
	{webbuilder.TemplateFrontPage, "Front page", "The first page visitors see.", "dashicons-admin-home", "front", false, false},
	{webbuilder.TemplateSinglePage, "Pages", "How your pages look, such as About or Contact.", "dashicons-admin-page", "single", false, false},
	{webbuilder.TemplateArchive, "Blog list", "The list of posts: the blog, categories and tags.", "dashicons-list-view", "list", false, false},
	{webbuilder.TemplateSinglePost, "Blog posts", "How each blog post looks.", "dashicons-admin-post", "single", false, false},
	{webbuilder.TemplateProductArchive, "Shop", "The shop page that lists your products.", "dashicons-store", "shop", false, false},
	{webbuilder.TemplateSingleProduct, "Product page", "How each product of your shop looks.", "dashicons-cart", "product", false, false},
	{webbuilder.TemplateSearch, "Search results", "The page that shows what a search found.", "dashicons-search", "search", false, false},
	{webbuilder.Template404, "Page not found", "What visitors see when an address does not exist.", "dashicons-warning", "404", false, false},
	{webbuilder.TemplateSingle, "Other content", "Entries of your custom post types.", "dashicons-screenoptions", "single", false, true},
	{webbuilder.TemplateLayout, "Site layout", "The top and the bottom of every page in one design, the page in between.", "dashicons-layout", "layout", true, true},
	{webbuilder.TemplateHeader, "Top of the site", "The menu and logo shown on every page.", "dashicons-table-row-before", "top", true, false},
	{webbuilder.TemplateFooter, "Bottom of the site", "Contact details, links and copyright at the end of every page.", "dashicons-table-row-after", "bottom", true, false},
	{webbuilder.TemplatePopup, "Popups", "Small windows that open over a page.", "dashicons-external", "popup", true, true},
}

// wbSameSpot is the key of templates that compete for exactly the same views: type, display
// conditions (in any order) and language.
func (s *Server) wbSameSpot(ctx context.Context, t *store.WBTemplate) string {
	conds := slices.Clone(t.Conditions)
	slices.Sort(conds)
	lang := ""
	if s.pllDefault(ctx) != nil {
		lang = s.pllObjLang(ctx, pllPost, t.ID)
	}
	return string(t.Type) + "\n" + lang + "\n" + strings.Join(slices.Compact(conds), "\n")
}

// wbCovered lists the published templates that never show although they are on: another one with the
// same conditions wins (webbuilder.PickTemplate's order: priority, then the newest), or a site-wide
// site layout takes the place of a header or footer. Popups do not compete.
func (s *Server) wbCovered(ctx context.Context, all []*store.WBTemplate) map[int64]bool {
	win := map[string]*store.WBTemplate{}
	out := map[int64]bool{}
	layout := false
	for _, t := range all {
		if t.Status != webbuilder.StatusPublish || t.Type == webbuilder.TemplatePopup {
			continue
		}
		layout = layout || t.Type == webbuilder.TemplateLayout && slices.Equal(t.Conditions, webbuilder.DefaultConditions[webbuilder.TemplateLayout])
		k := s.wbSameSpot(ctx, t)
		w := win[k]
		if w == nil {
			win[k] = t
			continue
		}
		newer := t.ModifiedAt.After(w.ModifiedAt) || t.ModifiedAt.Equal(w.ModifiedAt) && t.ID > w.ID
		if t.Priority > w.Priority || t.Priority == w.Priority && newer {
			out[w.ID], win[k] = true, t
			continue
		}
		out[t.ID] = true
	}
	if layout {
		for _, t := range all {
			if t.Status == webbuilder.StatusPublish && (t.Type == webbuilder.TemplateHeader || t.Type == webbuilder.TemplateFooter) {
				out[t.ID] = true
			}
		}
	}
	return out
}

// wbUseTemplate makes t the design its place shows ("Use this one"): the caller enabled it; the
// other published templates for exactly the same views are turned off, not deleted.
func (s *Server) wbUseTemplate(ctx context.Context, t *store.WBTemplate) error {
	if t.Type == webbuilder.TemplatePopup { // several popups may show at once
		return nil
	}
	all, err := s.store.WebBuilder().Templates(ctx, store.WBTemplateFilter{Type: t.Type, Statuses: []string{webbuilder.StatusPublish}})
	if err != nil {
		return err
	}
	key := s.wbSameSpot(ctx, t)
	for _, o := range all {
		if o.ID == t.ID || s.wbSameSpot(ctx, o) != key {
			continue
		}
		if err := s.wbSetTemplateStatus(ctx, o.ID, webbuilder.StatusDraft); err != nil {
			return err
		}
		if p, err := s.store.GetPost(ctx, o.ID); err == nil {
			s.afterPostSave(ctx, p)
		}
	}
	return nil
}

func (s *Server) wbSetTemplateStatus(ctx context.Context, id int64, status string) error {
	_, err := s.store.Pool.Exec(ctx, `UPDATE posts SET status = $2, modified_at = now(), updated_at = now() WHERE id = $1 AND type = $3`,
		id, status, webbuilder.TemplatePostType)
	return err
}

// wbTemplatesMap builds the map from every template (not the Trash); row makes a template's row.
func (s *Server) wbTemplatesMap(c *gin.Context, all []*store.WBTemplate, createNonce string, row func(*store.WBTemplate) wbTBRow) *wbTBMap {
	ctx := c.Request.Context()
	base := wbThemeBuilderURL()
	m := &wbTBMap{ListURL: base + "&view=" + wbTBListView, TrashURL: base + "&post_status=trash"}
	covered := s.wbCovered(ctx, all)
	layout := false // a site-wide layout is live: it is the top and the bottom
	for _, t := range all {
		layout = layout || t.Type == webbuilder.TemplateLayout && t.Status == webbuilder.StatusPublish && !covered[t.ID] &&
			slices.Equal(t.Conditions, webbuilder.DefaultConditions[webbuilder.TemplateLayout])
	}
	for _, def := range wbMapPlaces {
		p := wbMapPlace{Type: string(def.Type), Label: def.Label, Description: def.Description, Icon: def.Icon, Shape: def.Shape,
			AskWhere: slices.Contains(webbuilder.WherePlaceTypes, def.Type)}
		for _, t := range all {
			if t.Type != def.Type {
				continue
			}
			card := wbMapCard{wbTBRow: row(t), State: "off"}
			use := base + "&post=" + itoa64(t.ID) + "&action=use&_wpnonce=" + s.nonce(c, "use-wb-template_"+itoa64(t.ID))
			switch {
			case !card.HasHTML:
				card.State = "empty"
			case !card.Disabled && covered[t.ID]:
				card.State = "covered"
				if !layout || def.Type == webbuilder.TemplateLayout {
					card.UseURL = use
				}
			case !card.Disabled:
				card.State, p.Live = "live", true
			case layout && (def.Type == webbuilder.TemplateHeader || def.Type == webbuilder.TemplateFooter):
				// A site-wide layout draws the header and the footer: using a disabled one would
				// say "on the site now" while visitors keep seeing the layout. Disable the layout first.
			default:
				card.UseURL = use
			}
			if card.HasHTML && card.PreviewURL != "" {
				card.Thumb = card.PreviewURL + previewSep(card.PreviewURL) + wbThumbQuery + "=1"
			}
			card.Where = !slices.Equal(t.Conditions, webbuilder.DefaultConditions[def.Type])
			p.Cards = append(p.Cards, card)
		}
		if len(p.Cards) == 0 && (def.Optional || !s.wbTemplateTypeOffered(def.Type) || layout && def.Shared) {
			continue
		}
		// The design on the site leads; the alternatives follow, newest first.
		rank := map[string]int{"live": 0, "covered": 1, "off": 2, "empty": 3}
		slices.SortStableFunc(p.Cards, func(a, b wbMapCard) int { return rank[a.State] - rank[b.State] })
		if def.Type != webbuilder.TemplateSingle { // a Single template needs its post type: Add New asks
			title := s.__(c, webbuilder.TemplateTypeLabels[def.Type])
			if n := len(p.Cards); n > 0 {
				title += " " + itoa64(int64(n+1))
			}
			q := url.Values{"page": {webbuilder.ThemeBuilderPage}, "action": {"create"}, "type": {string(def.Type)},
				"starter": {string(webbuilder.DefaultStarters[def.Type])}, "title": {title}, "_wpnonce": {createNonce}}
			p.CreateURL = "/wp-admin/themes?" + q.Encode()
		}
		if !p.Live {
			p.Fallback = "The theme’s standard look is shown."
			if def.Type == webbuilder.TemplateFrontPage {
				s.wbMapFront(ctx, &p)
			} else if layout && def.Shared {
				p.Fallback = "The site layout is shown instead."
			} else if def.Type == webbuilder.TemplatePopup {
				p.Fallback = "No popup is shown."
			}
		}
		switch {
		case def.Type == webbuilder.TemplateFrontPage:
			m.Front = &p
		case def.Shared:
			m.Shared = append(m.Shared, p)
		default:
			m.Pages = append(m.Pages, p)
		}
	}
	return m
}

// wbMapFront says what the home page shows while no front page design is live (Settings › Reading).
func (s *Server) wbMapFront(ctx context.Context, p *wbMapPlace) {
	p.Fallback = "Your latest posts are shown."
	if s.settings.String("show_on_front") != "page" {
		return
	}
	id := int64(s.settings.Int("page_on_front"))
	post, err := s.store.GetPost(ctx, id)
	if id <= 0 || err != nil || post.Status != "publish" {
		return
	}
	p.Fallback, p.FallbackTitle, p.FallbackURL = "This page is shown:", post.Title, "/wp-admin/post?post="+itoa64(id)+"&action=edit"
}

// wbThumbQuery on a template preview (?wb_template_preview=<id>&wb_thumb=1) leaves out the toolbar:
// the small frame of the map.
const wbThumbQuery = "wb_thumb"

func (s *Server) wbThumb(c *gin.Context) bool {
	return c != nil && c.Query(wbThumbQuery) == "1" && s.wbTemplatePreviewing(c)
}
