package server

import (
	"context"
	"maps"
	"slices"
	"strconv"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
)

// Golylang and the Navigation block: a navigation menu (wp_navigation post) can have another one in its
// place in each language (Languages › Settings › Navigation menus, option nav_blocks). Polylang Pro does
// this by translating the menus; without a menu of its own, a language gets the original menu, whose
// links lead to the translations (fse_navigation.go).

// pllNavRow is one navigation menu of the settings with its choice per language.
type pllNavRow struct {
	ID    int64
	Title string
	Langs []pllNavChoice
}

type pllNavChoice struct {
	Slug, Name string
	Selected   int64
	Hidden     string // the title of the selected menu when it is not published: the list of menus lacks it
}

// pllNavigations are the navigation menus of the settings: the published ones by title, and by ID those and
// every other one that a language's choice still names (a draft, a menu in the trash).
func (s *Server) pllNavigations(ctx context.Context, o pllOptions) (published []*store.Post, byID map[int64]*store.Post, err error) {
	var ids []int64
	for key, langs := range o.NavBlocks {
		id, _ := strconv.ParseInt(key, 10, 64)
		ids = append(ids, id)
		for _, own := range langs {
			ids = append(ids, own)
		}
	}
	if byID, err = s.store.PostsByIDsNoContent(ctx, ids); err != nil {
		return nil, nil, err
	}
	maps.DeleteFunc(byID, func(_ int64, p *store.Post) bool { return p.Type != "wp_navigation" })
	published, _, err = s.store.QueryPosts(ctx, store.PostQuery{Types: []string{"wp_navigation"}, Statuses: []string{"publish"},
		OrderBy: "title", Order: "asc", PerPage: -1, NoContent: true})
	for _, p := range published {
		byID[p.ID] = p
	}
	return published, byID, err
}

// pllNavRows lists every published navigation menu with the languages beside the default one; none without
// both. The default language is listed where it has a choice from the time it was not the default.
func (s *Server) pllNavRows(c *gin.Context, o pllOptions) []pllNavRow {
	ctx := c.Request.Context()
	langs := s.pllLanguages(ctx)
	if len(langs) < 2 {
		return nil
	}
	navs, byID, err := s.pllNavigations(ctx, o)
	if err != nil {
		return nil
	}
	title := func(p *store.Post) string { return p.Title + " (#" + itoa64(p.ID) + ")" } // menus often share a name
	var rows []pllNavRow
	for _, p := range navs {
		row := pllNavRow{ID: p.ID, Title: title(p)}
		for _, l := range langs {
			ch := pllNavChoice{Slug: l.Slug, Name: l.Name, Selected: o.NavBlocks[itoa64(p.ID)][l.Slug]}
			own := byID[ch.Selected]
			if l.IsDefault && own == nil {
				continue
			}
			if own != nil && own.Status != "publish" {
				ch.Hidden = title(own) + " — " + s.__(c, "Unpublished")
			}
			row.Langs = append(row.Langs, ch)
		}
		rows = append(rows, row)
	}
	return rows
}

// pllNavFromForm is the option after the settings form is saved. A language takes a published menu, or
// keeps the one it had; what the form does not show (the choices of a menu that is a draft just now)
// stays, and only choices of deleted menus go.
func (s *Server) pllNavFromForm(c *gin.Context, o pllOptions) (map[string]map[string]int64, error) {
	_, byID, err := s.pllNavigations(c.Request.Context(), o)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]int64{}
	for menu := range byID {
		key := itoa64(menu)
		for _, l := range s.pllLanguages(c) {
			id := o.NavBlocks[key][l.Slug]
			if v, sent := c.GetPostForm("nav[" + key + "][" + l.Slug + "]"); sent {
				chosen, _ := strconv.ParseInt(v, 10, 64)
				if p := byID[chosen]; p == nil || (p.Status != "publish" && chosen != id) {
					chosen = 0
				}
				id = chosen
			}
			if id == menu || byID[id] == nil {
				continue
			}
			if out[key] == nil {
				out[key] = map[string]int64{}
			}
			out[key][l.Slug] = id
		}
	}
	return out, nil
}

// pllNavTranslations are the menus that stand for another, published one in some language. Two menus that
// stand for each other (the default language was changed) are both originals.
func (s *Server) pllNavTranslations(ctx context.Context) []int64 {
	if !s.golylangOn() {
		return nil
	}
	navs := pllOptsMemo.Get(s.settings, s.pllDecodeOpts).NavBlocks
	if len(navs) == 0 {
		return nil
	}
	published, err := s.store.PublishedIDs(ctx, []string{"wp_navigation"})
	if err != nil {
		return nil
	}
	var out []int64
	for _, id := range published {
		for _, own := range navs[itoa64(id)] {
			back := slices.Contains(slices.Collect(maps.Values(navs[itoa64(own)])), id)
			if own != id && !back && !slices.Contains(out, own) {
				out = append(out, own)
			}
		}
	}
	return out
}

// navigationInLanguage is navigationPostBlocks of the menu the request's language has in place of menu
// id, or of id itself when there is none, or it is not published any more or empty.
func (s *Server) navigationInLanguage(ctx context.Context, id int64) (inner []navInner, title string, ok bool) {
	if l := s.pllCurrent(ctx); l != nil {
		if own := pllOptsMemo.Get(s.settings, s.pllDecodeOpts).NavBlocks[itoa64(id)][l.Slug]; own > 0 {
			if inner, title, ok = s.navigationPostBlocks(ctx, own); ok && len(inner) > 0 {
				return inner, title, true
			}
		}
	}
	return s.navigationPostBlocks(ctx, id)
}
