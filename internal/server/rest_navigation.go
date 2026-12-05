package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"

	"wpgo/internal/caps"
	"wpgo/internal/store"
)

// Block theme navigation menus (the wp_navigation post type), ported from WordPress 7.1:
//   - /wp/v2/navigation is WP_REST_Posts_Controller for wp_navigation (rest_posts.go registers it with the
//     other post bases). register_post_type( 'wp_navigation' ) maps every primitive capability
//     (edit_posts, edit_others_posts, publish_posts, read_private_posts, delete_…, create_posts) to
//     edit_theme_options with map_meta_cap, so here the type's capability type "navigations" maps to
//     edit_theme_options; published menus stay readable by anyone (check_read_permission()).
//   - /wp-block-editor/v1/navigation-fallback is WP_REST_Navigation_Fallback_Controller over
//     WP_Navigation_Fallback::get_fallback().

func init() {
	caps.RegisterTypePlural("wp_navigation", "navigations")
	caps.RegisterTypePrimitives("navigations", "edit_theme_options")
}

// restNavigationFields trims a wp_navigation REST item to the fields of its schema: the type supports
// title, editor and revisions only and is not viewable, so it has no excerpt, author, featured media,
// comment/ping status, meta, permalink template, generated slug or class list.
func restNavigationFields(out, extra map[string]any) {
	for _, k := range []string{"excerpt", "author", "featured_media", "comment_status", "ping_status", "meta",
		"permalink_template", "generated_slug", "class_list"} {
		delete(out, k)
	}
	delete(extra, "author")
	delete(extra, "replies")
}

// navFallbackMu serialises get_fallback() so that two editors opening the Site Editor at once do not
// both create a fallback menu.
var navFallbackMu sync.Mutex

// latestNavigation is WP_Navigation_Fallback::get_most_recently_published_navigation().
func (s *Server) latestNavigation(ctx context.Context) *store.Post {
	ps, _, err := s.store.QueryPosts(ctx, store.PostQuery{Types: []string{"wp_navigation"}, Statuses: []string{"publish"},
		OrderBy: "date", Order: "desc", PerPage: 1, Page: 1})
	if err != nil || len(ps) == 0 {
		return nil
	}
	return ps[0]
}

// navigationFallback is WP_Navigation_Fallback::get_fallback(): the most recently published navigation
// menu, else one created from the classic menu, else the default page list menu.
func (s *Server) navigationFallback(c *gin.Context, authorID int64) *store.Post {
	ctx := c.Request.Context()
	navFallbackMu.Lock()
	defer navFallbackMu.Unlock()
	if p := s.latestNavigation(ctx); p != nil {
		return p
	}
	p := &store.Post{Type: "wp_navigation", AuthorID: authorID, Status: "publish", Meta: map[string]any{},
		CommentStatus: "closed", PingStatus: "closed"}
	if m := s.fallbackClassicMenu(ctx); m != nil {
		if content := s.classicMenuToBlocks(c, m.ID); content != "" {
			p.Title, p.Slug, p.Content = m.Name, m.Slug, content
		}
	}
	if p.Content == "" { // create_default_fallback()
		p.Title, p.Slug, p.Content = "Navigation", "navigation", "<!-- wp:page-list /-->"
	}
	if err := s.store.InsertPost(ctx, p); err != nil {
		return nil
	}
	s.afterPostSave(ctx, p)
	return s.latestNavigation(ctx)
}

// fallbackClassicMenu is WP_Navigation_Fallback::get_fallback_classic_menu(): the menu at the
// "primary" location, else the menu with the slug "primary", else the most recently created menu.
func (s *Server) fallbackClassicMenu(ctx context.Context) *store.Menu {
	menus, err := s.store.Menus(ctx)
	if err != nil || len(menus) == 0 {
		return nil
	}
	for _, m := range menus {
		for _, l := range m.Locations {
			if l == "primary" {
				return m
			}
		}
	}
	for _, m := range menus {
		if m.Slug == "primary" {
			return m
		}
	}
	sorted := append([]*store.Menu(nil), menus...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID > sorted[j].ID })
	return sorted[0]
}

// classicMenuToBlocks is WP_Classic_To_Block_Menu_Converter::convert(): the menu's items as
// navigation-link blocks, navigation-submenu blocks for items with children. Pursae menu items have no
// description, title attribute or XFN, so those attributes are left out.
func (s *Server) classicMenuToBlocks(c *gin.Context, menuID int64) string {
	items, err := s.store.MenuTree(c.Request.Context(), menuID)
	if err != nil || len(items) == 0 {
		return ""
	}
	items = s.resolveMenu(c.Request.Context(), items, s.links(c), &siteQuery{})
	var conv func(list []*store.MenuItem) string
	conv = func(list []*store.MenuItem) string {
		var sb strings.Builder
		for _, it := range list {
			kind := strings.ReplaceAll(it.Kind, "_", "-")
			if kind == "" {
				kind = "custom"
			}
			attrs := []navAttr{}
			if cls := strings.TrimSpace(it.Classes); cls != "" {
				attrs = append(attrs, navAttr{"className", cls})
			}
			if it.TargetID != 0 && it.Object != "custom" {
				attrs = append(attrs, navAttr{"id", it.TargetID})
			}
			attrs = append(attrs, navAttr{"kind", kind}, navAttr{"label", it.Label}, navAttr{"opensInNewTab", it.Target == "_blank"})
			if it.Object != "" {
				attrs = append(attrs, navAttr{"type", it.Object})
			}
			attrs = append(attrs, navAttr{"url", it.URL})
			js := navAttrsJSON(attrs)
			if len(it.Children) == 0 {
				sb.WriteString("<!-- wp:navigation-link " + js + " /-->")
				continue
			}
			sb.WriteString("<!-- wp:navigation-submenu " + js + " -->" + conv(it.Children) + "<!-- /wp:navigation-submenu -->")
		}
		return sb.String()
	}
	return conv(items)
}

type navAttr struct {
	key string
	val any
}

// navAttrsJSON is serialize_block_attributes() for attributes in the converter's order.
func navAttrsJSON(attrs []navAttr) string {
	var sb strings.Builder
	sb.WriteByte('{')
	for i, a := range attrs {
		if i > 0 {
			sb.WriteByte(',')
		}
		k, _ := json.Marshal(a.key)
		v, _ := json.Marshal(a.val)
		sb.Write(k)
		sb.WriteByte(':')
		sb.Write(v)
	}
	sb.WriteByte('}')
	// serialize_block_attributes() escapes what would end the comment or read as markup.
	r := strings.NewReplacer("--", `--`, "<", `<`, ">", `>`, "&", `&`, `\"`, `"`)
	return r.Replace(sb.String())
}

// navigationFallbackRoute is WP_REST_Navigation_Fallback_Controller::get_item().
func (api *restAPI) navigationFallbackRoute(c *gin.Context, _ *restRequest) {
	u := restCurrent(c)
	// get_item_permissions_check(): getting the fallback means creating and reading wp_navigation posts.
	if u == nil || !u.Can(restCreateCap("wp_navigation"), nil) || !u.Can("edit_theme_options", nil) || !u.Can("edit_posts", nil) {
		forbidden(c, "rest_cannot_create", "Sorry, you are not allowed to create Navigation Menus as this user.")
		return
	}
	p := api.s.navigationFallback(c, u.ID)
	if p == nil {
		restErr(c, http.StatusNotFound, "no_fallback_menu", "No fallback menu found.")
		return
	}
	self := api.s.links(c).Home + "/wp-json/wp/v2/navigation/" + itoa64(p.ID)
	out := map[string]any{"id": p.ID, "_links": map[string]any{"self": []map[string]any{{"href": self, "embeddable": true}}}}
	if _, ok := c.GetQuery("_embed"); ok {
		// The embed context of a wp_navigation item, which update_wp_navigation_post_schema() widens with
		// status, content (raw, rendered, block_version) and the raw title.
		full := api.s.restPost(c, p, "edit")
		emb := map[string]any{}
		for _, k := range []string{"id", "date", "slug", "type", "link", "title", "status", "content", "_links"} {
			if v, ok := full[k]; ok {
				emb[k] = v
			}
		}
		if ct, ok := emb["content"].(map[string]any); ok {
			delete(ct, "protected")
		}
		out["_embedded"] = map[string]any{"self": []any{emb}}
	}
	restJSON(c, http.StatusOK, out)
}
