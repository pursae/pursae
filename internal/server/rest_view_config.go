package server

import (
	"net/http"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
)

// GET /wp/v2/view-config (WP_REST_View_Config_Controller, wp-includes/view-config.php): the default
// DataViews configuration of an entity's list — the Site Editor's Pages, Templates, Template Parts
// and Patterns screens read it before they draw. Pursae has no get_entity_view_config_* filters, so
// the result is wp_get_entity_view_config() with core's own callbacks (page, wp_block,
// wp_template_part, wp_template) applied.

type vcObj = map[string]any

// viewConfigCap is get_required_capability(): the capability that reads kind/name's view config ("" for
// an entity WordPress does not know, a 404).
func viewConfigCap(kind, name string) string {
	switch kind {
	case "postType":
		switch name {
		case "post", "attachment", "wp_block":
			return "edit_posts"
		case "page":
			return "edit_pages"
		case wpTemplateType, wpTemplatePartType, "wp_navigation", wpGlobalStylesType, "wp_font_family", "wp_font_face":
			return "edit_theme_options"
		}
		if acfgoRESTBaseFor(name) != "" {
			return "edit_" + restCapPlural(name)
		}
		return ""
	case "taxonomy":
		switch name {
		case "category", "post_tag", "wp_pattern_category":
			return "manage_categories"
		case "nav_menu":
			return "edit_theme_options"
		}
		if tx := acfgoTaxDef(name); tx != nil && tx.ShowInREST {
			return "manage_categories"
		}
		return ""
	case "root":
		return "manage_options"
	}
	return "edit_posts"
}

// viewConfigAllItems is the post type's all_items label.
func (s *Server) viewConfigAllItems(c *gin.Context, kind, name string) string {
	if kind == "postType" {
		switch name {
		case "page":
			return s.__(c, "All Pages")
		case "wp_block":
			return s.__(c, "All Patterns")
		case wpTemplateType:
			return s.__(c, "Templates")
		case wpTemplatePartType:
			return s.__(c, "Template Parts")
		case "wp_navigation":
			return s.__(c, "Navigation Menus")
		case "post", "attachment", wpGlobalStylesType, "wp_font_family", "wp_font_face":
			return s.__(c, "All Posts")
		}
		acfgoRegistry.RLock()
		pt := acfgoRegistry.types[name]
		acfgoRegistry.RUnlock()
		if pt != nil {
			if l := pt.Labels["all_items"]; l != "" {
				return l
			}
			if l := pt.Labels["menu_name"]; l != "" {
				return l
			}
			return s.__(c, "All Posts")
		}
	}
	return s.__(c, "All items")
}

func layoutField(id, typ, label string) vcObj {
	return vcObj{"id": id, "layout": vcObj{"type": typ, "labelPosition": label}}
}

func lockedFilter(field, op, value string) []any {
	return []any{vcObj{"field": field, "operator": op, "value": value, "isLocked": true}}
}

// defaultPosttypeForm is _wp_get_default_posttype_form().
func (s *Server) defaultPosttypeForm(c *gin.Context) vcObj {
	return vcObj{"layout": vcObj{"type": "panel"}, "fields": []any{
		layoutField("featured_media", "regular", "none"),
		layoutField("post-content-info", "regular", "none"),
		layoutField("excerpt", "panel", "top"),
		vcObj{"id": "status", "label": s.__(c, "Status"), "children": []any{layoutField("status", "regular", "none"), "scheduled_date", "password", "sticky"}},
		"date", "slug", "author", "template",
		vcObj{"id": "discussion", "label": s.__(c, "Discussion"), "children": []any{layoutField("comment_status", "regular", "none"), "ping_status"}},
		"parent", "format", "revisions",
	}}
}

// viewConfig is wp_get_entity_view_config( kind, name ).
func (api *restAPI) viewConfig(c *gin.Context, kind, name string) vcObj {
	s := api.s
	cfg := vcObj{
		"default_view": vcObj{"type": "table", "filters": []any{}, "sort": vcObj{"field": "title", "direction": "asc"}, "perPage": 20,
			"fields": []any{"author", "status"}, "titleField": "title"},
		"default_layouts": vcObj{"table": vcObj{}, "grid": vcObj{}, "list": vcObj{}},
		"view_list":       []any{vcObj{"title": s.viewConfigAllItems(c, kind, name), "slug": "all"}},
		"form":            vcObj{},
	}
	if kind == "postType" {
		cfg["form"] = s.defaultPosttypeForm(c)
	}
	if kind != "postType" {
		return cfg
	}
	switch name {
	case "page":
		tableLayout := vcObj{"styles": vcObj{"author": vcObj{"align": "start"}}}
		cfg["default_layouts"] = vcObj{"table": vcObj{"layout": tableLayout}, "grid": vcObj{}, "list": vcObj{}}
		cfg["default_view"] = vcObj{"type": "list", "filters": []any{}, "perPage": 20, "sort": vcObj{"field": "title", "direction": "asc"},
			"showLevels": true, "titleField": "title", "mediaField": "featured_media", "fields": []any{"author", "status"}}
		views := cfg["view_list"].([]any)
		for _, st := range [][3]string{{"Published", "published", "publish"}, {"Scheduled", "future", "future"}, {"Drafts", "drafts", "draft"},
			{"Pending", "pending", "pending"}, {"Private", "private", "private"}} {
			views = append(views, vcObj{"title": s.__(c, st[0]), "slug": st[1], "view": vcObj{"filters": lockedFilter("status", "isAny", st[2])}})
		}
		views = append(views, vcObj{"title": s.__(c, "Trash"), "slug": "trash", "view": vcObj{"type": "table", "layout": tableLayout,
			"filters": lockedFilter("status", "isAny", "trash")}})
		cfg["view_list"] = views
	case "wp_block":
		grid := vcObj{"badgeFields": []any{"sync-status"}}
		cfg["default_layouts"] = vcObj{"table": vcObj{"layout": vcObj{"styles": vcObj{"author": vcObj{"width": "1%"}}}}, "grid": vcObj{"layout": grid}}
		cfg["default_view"] = vcObj{"type": "grid", "perPage": 20, "titleField": "title", "mediaField": "preview", "fields": []any{"sync-status"},
			"filters": []any{}, "layout": grid}
		views := []any{vcObj{"title": s.__(c, "All patterns"), "slug": "all-patterns"}, vcObj{"title": s.__(c, "My patterns"), "slug": "my-patterns"}}
		cats := map[string]string{}
		for _, cat := range corePatternCategories() {
			n, _ := cat["name"].(string)
			l, _ := cat["label"].(string)
			if n != "" {
				cats[n] = s.__(c, l)
			}
		}
		if _, ok := cats["uncategorized"]; !ok {
			cats["uncategorized"] = s.__(c, "Uncategorized")
		}
		if terms, _, err := s.store.QueryTerms(c.Request.Context(), store.TermQuery{Taxonomy: "wp_pattern_category"}); err == nil {
			for _, t := range terms {
				cats[t.Slug] = t.Name
			}
		}
		names := make([]string, 0, len(cats))
		for n := range cats {
			names = append(names, n)
		}
		sort.SliceStable(names, func(i, j int) bool { // asort( SORT_NATURAL | SORT_FLAG_CASE ) by label
			return naturalLess(strings.ToLower(cats[names[i]]), strings.ToLower(cats[names[j]]))
		})
		for _, n := range names {
			views = append(views, vcObj{"title": cats[n], "slug": n})
		}
		cfg["view_list"] = views
		cfg["form"] = vcObj{"layout": vcObj{"type": "panel"}, "fields": []any{
			layoutField("excerpt", "panel", "top"), layoutField("post-content-info", "regular", "none"), "sync-status", "revisions"}}
	case wpTemplatePartType:
		cfg["default_layouts"] = vcObj{"table": vcObj{"layout": vcObj{"styles": vcObj{"author": vcObj{"width": "1%"}}}}, "grid": vcObj{"layout": vcObj{}}}
		cfg["default_view"] = vcObj{"type": "grid", "perPage": 20, "titleField": "title", "mediaField": "preview", "fields": []any{"author"},
			"filters": []any{}, "layout": vcObj{}}
		views := []any{vcObj{"title": s.__(c, "All template parts"), "slug": "all-parts"}}
		order := map[string]int{"header": 0, "footer": 1, "sidebar": 2, "navigation-overlay": 3, "uncategorized": 4}
		var ordered, rest []map[string]any
		for _, a := range blockTemplateTypes().TemplatePartAreas {
			if _, ok := order[a["area"].(string)]; ok {
				ordered = append(ordered, a)
			} else {
				rest = append(rest, a)
			}
		}
		sort.SliceStable(ordered, func(i, j int) bool { return order[ordered[i]["area"].(string)] < order[ordered[j]["area"].(string)] })
		for _, a := range append(ordered, rest...) {
			area, _ := a["area"].(string)
			label, _ := a["label"].(string)
			views = append(views, vcObj{"title": s.__(c, label), "slug": area, "view": vcObj{"filters": lockedFilter("area", "is", area)}})
		}
		cfg["view_list"] = views
		cfg["form"] = vcObj{"layout": vcObj{"type": "panel"}, "fields": []any{layoutField("last_edited_date", "panel", "none"), "revisions"}}
	case wpTemplateType:
		cfg["default_view"] = vcObj{"type": "grid", "perPage": 20, "sort": vcObj{"field": "title", "direction": "asc"}, "titleField": "title",
			"descriptionField": "description", "mediaField": "preview", "fields": []any{"author", "active", "slug", "theme"}, "filters": []any{}, "showMedia": true}
		cfg["default_layouts"] = vcObj{"table": vcObj{"showMedia": false}, "grid": vcObj{"showMedia": true}, "list": vcObj{"showMedia": false}}
		views := []any{vcObj{"title": s.__(c, "All templates"), "slug": "all"}}
		seen := map[string]bool{}
		var registered, users []any
		for _, bt := range s.getBlockTemplates(c.Request.Context(), templateQuery{}, wpTemplateType) {
			text := api.templateAuthorText(c, bt)
			if text == "" || seen[text] {
				continue
			}
			seen[text] = true
			e := vcObj{"title": text, "slug": text, "view": vcObj{"filters": lockedFilter("author", "is", text)}}
			if originalSource(bt) == "user" {
				users = append(users, e)
			} else {
				registered = append(registered, e)
			}
		}
		cfg["view_list"] = append(append(views, registered...), users...)
		cfg["form"] = vcObj{"layout": vcObj{"type": "panel"}, "fields": []any{
			layoutField("description", "panel", "top"), layoutField("description_readonly", "regular", "none"),
			layoutField("last_edited_date", "panel", "none"), "revisions", "posts_page_title", "posts_per_page", "default_comment_status"}}
	}
	return cfg
}

// naturalLess compares like strnatcmp(): runs of digits compare by value.
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := digitRun(a), digitRun(b)
		if da > 0 && db > 0 {
			na, nb := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digitRun(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

func (api *restAPI) viewConfigGet(c *gin.Context, r *restRequest) {
	kind, _ := r.Str(c, "kind")
	name, _ := r.Str(c, "name")
	var missing []string
	if kind == "" {
		missing = append(missing, "kind")
	}
	if name == "" {
		missing = append(missing, "name")
	}
	if len(missing) > 0 {
		restErr(c, http.StatusBadRequest, "rest_missing_callback_param", "Missing parameter(s): "+strings.Join(missing, ", "), map[string]any{"params": missing})
		return
	}
	capName := viewConfigCap(kind, name)
	if capName == "" {
		restErr(c, http.StatusNotFound, "rest_view_config_invalid_entity", "Invalid entity kind or name.")
		return
	}
	u := restCurrent(c)
	if u == nil || !u.Can(capName, nil) {
		code := http.StatusForbidden
		if u == nil {
			code = http.StatusUnauthorized
		}
		restErr(c, code, "rest_cannot_read", "Sorry, you are not allowed to read view config.")
		return
	}
	cfg := api.viewConfig(c, kind, name)
	out := vcObj{"kind": kind, "name": name, "version": 1}
	for _, k := range []string{"default_view", "default_layouts", "view_list", "form"} {
		out[k] = cfg[k]
	}
	if fields := c.Query("_fields"); fields != "" { // rest_filter_response_fields()
		keep := vcObj{}
		for _, f := range strings.Split(fields, ",") {
			if v, ok := out[strings.TrimSpace(f)]; ok {
				keep[strings.TrimSpace(f)] = v
			}
		}
		out = keep
	}
	restJSON(c, http.StatusOK, out)
}
