package server

import (
	"context"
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
}

// pllNavigations are the published navigation menus.
func (s *Server) pllNavigations(ctx context.Context) []*store.Post {
	ps, _, err := s.store.QueryPosts(ctx, store.PostQuery{Types: []string{"wp_navigation"}, Statuses: []string{"publish"},
		OrderBy: "title", Order: "asc", PerPage: -1})
	if err != nil {
		return nil
	}
	return ps
}

// pllNavRows lists every navigation menu with the languages beside the default one; none without both.
func (s *Server) pllNavRows(ctx context.Context, o pllOptions) []pllNavRow {
	var langs []*pllLanguage
	for _, l := range s.pllLanguages(ctx) {
		if !l.IsDefault {
			langs = append(langs, l)
		}
	}
	if len(langs) == 0 {
		return nil
	}
	var rows []pllNavRow
	for _, p := range s.pllNavigations(ctx) {
		row := pllNavRow{ID: p.ID, Title: p.Title + " (#" + itoa64(p.ID) + ")"} // menus often share a name
		for _, l := range langs {
			row.Langs = append(row.Langs, pllNavChoice{Slug: l.Slug, Name: l.Name, Selected: o.NavBlocks[itoa64(p.ID)][l.Slug]})
		}
		rows = append(rows, row)
	}
	return rows
}

// pllNavFromForm reads the choices of the settings form: published menus only.
func (s *Server) pllNavFromForm(c *gin.Context) map[string]map[string]int64 {
	out := map[string]map[string]int64{}
	navs := s.pllNavigations(c.Request.Context())
	known := map[int64]bool{}
	for _, p := range navs {
		known[p.ID] = true
	}
	for _, p := range navs {
		key := itoa64(p.ID)
		for _, l := range s.pllLanguages(c) {
			id, _ := strconv.ParseInt(c.PostForm("nav["+key+"]["+l.Slug+"]"), 10, 64)
			if l.IsDefault || id == p.ID || !known[id] {
				continue
			}
			if out[key] == nil {
				out[key] = map[string]int64{}
			}
			out[key][l.Slug] = id
		}
	}
	return out
}

// navigationInLanguage is navigationPostBlocks of the menu the request's language has in place of menu
// id, or of id itself when there is none, or it is not published any more or empty.
func (s *Server) navigationInLanguage(ctx context.Context, id int64) (inner []navInner, title string, ok bool) {
	if l := s.pllCurrent(ctx); l != nil && !l.IsDefault {
		if own := pllOptsMemo.Get(s.settings, s.pllDecodeOpts).NavBlocks[itoa64(id)][l.Slug]; own > 0 {
			if inner, title, ok = s.navigationPostBlocks(ctx, own); ok && len(inner) > 0 {
				return inner, title, true
			}
		}
	}
	return s.navigationPostBlocks(ctx, id)
}
