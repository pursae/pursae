package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
	"wpgo/internal/themejson"
)

// Global styles (WP_REST_Global_Styles_Controller, WP_REST_Global_Styles_Revisions_Controller): the
// theme's theme.json and style variations, and the user's styles (a wp_global_styles post per theme,
// what the Site Editor's Styles save) that internal/themejson merges on top of the theme.

const wpGlobalStylesType = "wp_global_styles"

// userGlobalStylesSlug is the post name WordPress gives a theme's user global styles.
func userGlobalStylesSlug(theme string) string { return "wp-global-styles-" + url.PathEscape(theme) }

// userGlobalStylesPost returns the theme's user global styles post, created (empty) when create is set
// (WP_Theme_JSON_Resolver::get_user_data_from_wp_global_styles( $theme, $create_post )).
func (s *Server) userGlobalStylesPost(ctx context.Context, theme string, create bool) (*store.Post, error) {
	p, err := s.store.PostBySlug(ctx, wpGlobalStylesType, userGlobalStylesSlug(theme))
	if err == nil && p != nil {
		return p, nil
	}
	if !create {
		return nil, err
	}
	content := `{"version": 3, "isGlobalStylesUserThemeJSON": true }`
	if seed := s.themeModUserStyles(s.themeFor(theme)); seed != nil { // the Customizer's choice becomes the user's styles
		seed.Set("isGlobalStylesUserThemeJSON", true)
		if b, err := json.Marshal(seed); err == nil {
			content = string(b)
		}
	}
	p = &store.Post{Type: wpGlobalStylesType, Slug: userGlobalStylesSlug(theme), Title: "Custom Styles", Status: "publish",
		Content: content, Meta: map[string]any{"theme": theme}, CommentStatus: "closed", PingStatus: "closed"}
	if err := s.store.InsertPost(ctx, p); err != nil {
		return nil, err
	}
	userStylesCache.Delete(userStylesKey{s, theme}) // the post now stands for the theme's user styles
	return p, nil
}

// userGlobalStylesData decodes a user global styles post (only content marked isGlobalStylesUserThemeJSON
// counts, like get_user_data()).
func userGlobalStylesData(p *store.Post) *themejson.Obj {
	if p == nil {
		return nil
	}
	o, err := themejson.DecodeObj([]byte(p.Content))
	if err != nil || o.Value("isGlobalStylesUserThemeJSON") != true {
		return nil
	}
	o.Delete("isGlobalStylesUserThemeJSON")
	return o
}

// themeVariations is the theme's style variations (generated variations.json).
func (s *Server) themeVariations(t *Theme) []any {
	b, err := fs.ReadFile(s.web, "themes/"+t.Slug+"/theme-json/variations.json")
	if err != nil {
		return []any{}
	}
	v, err := themejson.Decode(b)
	if l, ok := v.([]any); err == nil && ok {
		return l
	}
	return []any{}
}

func (api *restAPI) registerGlobalStyles() {
	g := func(h restHandler) map[string]restHandler { return map[string]restHandler{http.MethodGet: h} }
	api.register("wp/v2", `/wp/v2/global-styles/themes/(?P<stylesheet>[\w-]+)`, g(api.globalStylesTheme), nil)
	api.register("wp/v2", `/wp/v2/global-styles/themes/(?P<stylesheet>[\w-]+)/variations`, g(api.globalStylesVariations), nil)
	api.register("wp/v2", `/wp/v2/global-styles/(?P<id>[\d]+)`, map[string]restHandler{
		http.MethodGet: api.globalStylesGet, http.MethodPost: api.globalStylesSave, http.MethodPut: api.globalStylesSave, http.MethodPatch: api.globalStylesSave,
	}, nil)
	api.register("wp/v2", `/wp/v2/global-styles/(?P<parent>[\d]+)/revisions`, g(api.globalStylesRevisions), nil)
}

// canReadGlobalStyles: the theme's global styles are readable by users who can edit posts (the
// editors), edit_theme_options for the user's styles (WP_REST_Global_Styles_Controller permissions).
func canEditThemeOptions(c *gin.Context) bool { return restCurrent(c).Can("edit_theme_options", nil) }

func (api *restAPI) activeThemeFor(c *gin.Context, slug string) *Theme {
	t := api.s.activeTheme()
	if t == nil || t.Slug != slug {
		restErr(c, http.StatusNotFound, "rest_theme_not_found", "Theme not found.")
		return nil
	}
	return t
}

// globalStylesTheme is GET /wp/v2/global-styles/themes/{stylesheet}: the theme origin (no user styles).
func (api *restAPI) globalStylesTheme(c *gin.Context, r *restRequest) {
	if !restCurrent(c).Can("edit_posts", nil) && !canEditThemeOptions(c) {
		restErr(c, http.StatusForbidden, "rest_cannot_manage_global_styles", "Sorry, you are not allowed to access the global styles on this site.")
		return
	}
	t := api.activeThemeFor(c, r.Params["stylesheet"])
	if t == nil {
		return
	}
	d := api.s.themeBaseTree(t)
	out := map[string]any{"settings": themejson.NewObj(), "styles": themejson.NewObj()}
	if d != nil {
		if st := d.tree.Settings(); st != nil {
			out["settings"] = st
		}
		if sty := d.tree.Raw().Obj("styles"); sty != nil {
			out["styles"] = sty
		}
	}
	home := api.s.links(c).Home
	out["_links"] = map[string]any{"self": []map[string]string{{"href": home + "/wp-json/wp/v2/global-styles/themes/" + t.Slug}}}
	restJSON(c, http.StatusOK, out)
}

// globalStylesVariations is GET /wp/v2/global-styles/themes/{stylesheet}/variations.
func (api *restAPI) globalStylesVariations(c *gin.Context, r *restRequest) {
	if !restCurrent(c).Can("edit_posts", nil) && !canEditThemeOptions(c) {
		restErr(c, http.StatusForbidden, "rest_cannot_manage_global_styles", "Sorry, you are not allowed to access the global styles on this site.")
		return
	}
	t := api.activeThemeFor(c, r.Params["stylesheet"])
	if t == nil {
		return
	}
	restJSON(c, http.StatusOK, api.s.themeVariations(t))
}

func (api *restAPI) globalStylesPost(c *gin.Context, id int64) *store.Post {
	p, err := api.s.store.GetPost(c.Request.Context(), id)
	if err != nil || p == nil || p.Type != wpGlobalStylesType {
		restErr(c, http.StatusNotFound, "rest_global_styles_not_found", "No global styles config exists with that ID.")
		return nil
	}
	return p
}

// globalStylesObject is a user global styles item as the REST API returns it.
func (api *restAPI) globalStylesObject(c *gin.Context, p *store.Post) map[string]any {
	data := userGlobalStylesData(p)
	settings, styles := themejson.NewObj(), themejson.NewObj()
	if data != nil {
		if o := data.Obj("settings"); o != nil {
			settings = o
		}
		if o := data.Obj("styles"); o != nil {
			styles = o
		}
	}
	home := api.s.links(c).Home
	self := home + "/wp-json/wp/v2/global-styles/" + itoa64(p.ID)
	return map[string]any{
		"id": p.ID, "title": map[string]any{"raw": p.Title, "rendered": p.Title}, "settings": settings, "styles": styles,
		"_links": map[string]any{"self": []map[string]string{{"href": self}}, "version-history": []map[string]any{{"href": self + "/revisions"}}},
	}
}

// globalStylesGet is GET /wp/v2/global-styles/{id}.
func (api *restAPI) globalStylesGet(c *gin.Context, r *restRequest) {
	if !canEditThemeOptions(c) {
		restErr(c, http.StatusForbidden, "rest_cannot_view", "Sorry, you are not allowed to view this global style.")
		return
	}
	if p := api.globalStylesPost(c, r.ID()); p != nil {
		restJSON(c, http.StatusOK, api.globalStylesObject(c, p))
	}
}

// globalStylesSave is POST /wp/v2/global-styles/{id}: the user's settings and styles. A user without
// unfiltered_html gets remove_insecure_properties() (WordPress' kses filter on global styles); every
// save drops style values that break out of their declaration (themejson.RemoveInsecureProperties'
// hardening, applied here for everyone).
func (api *restAPI) globalStylesSave(c *gin.Context, r *restRequest) {
	u := restCurrent(c)
	if !u.Can("edit_theme_options", nil) {
		restErr(c, http.StatusForbidden, "rest_cannot_edit", "Sorry, you are not allowed to edit this global style.")
		return
	}
	p := api.globalStylesPost(c, r.ID())
	if p == nil {
		return
	}
	ctx := c.Request.Context()
	body, err := themejson.DecodeObj(r.RawBody)
	if err != nil {
		body = themejson.NewObj()
	}
	config := userGlobalStylesData(p)
	if config == nil {
		config = themejson.NewObj()
	}
	for _, k := range []string{"settings", "styles"} {
		if v, ok := body.Get(k); ok {
			if o := themejson.AsObj(v); o != nil {
				config.Set(k, o)
			} else {
				config.Delete(k)
			}
		}
	}
	theme, _ := p.Meta["theme"].(string)
	t := api.s.themeFor(theme)
	if t == nil {
		t = api.s.activeTheme()
	}
	content, ok := api.s.cleanUserGlobalStyles(u, config, t)
	if !ok {
		restErr(c, http.StatusInternalServerError, "rest_global_styles", "The theme has no theme.json.")
		return
	}
	p.Content = content
	if title, ok := r.Str(c, "title"); ok && title != "" {
		p.Title = title
	}
	if err := api.s.store.UpdatePost(ctx, p, u.ID); err != nil {
		restErr(c, http.StatusInternalServerError, "rest_global_styles", err.Error())
		return
	}
	api.s.globalStylesChanged(t.Slug)
	restJSON(c, http.StatusOK, api.globalStylesObject(c, p))
}

// cleanUserGlobalStyles is the stored content of user global styles config (settings and styles) for
// theme t, as u saves it: remove_insecure_properties() without unfiltered_html (WordPress' kses filter
// on global styles), and for everyone the hardening that drops style values breaking out of their
// declaration. ok is false when t has no theme.json.
func (s *Server) cleanUserGlobalStyles(u *store.User, config *themejson.Obj, t *Theme) (string, bool) {
	d := s.themeBaseTree(t)
	if d == nil {
		return "", false
	}
	config.Set("version", 3)
	if !u.Can("unfiltered_html", nil) {
		config = themejson.RemoveInsecureProperties(config, "custom", d.blocks, u.Can("edit_css", nil))
	} else {
		config = themejson.HardenUserStyles(config)
	}
	saved := themejson.NewObj()
	saved.Set("version", 3)
	saved.Set("isGlobalStylesUserThemeJSON", true)
	for _, k := range []string{"settings", "styles"} {
		if v, ok := config.Get(k); ok {
			saved.Set(k, v)
		}
	}
	raw, _ := json.Marshal(saved)
	return string(raw), true
}

// globalStylesRevisions is GET /wp/v2/global-styles/{parent}/revisions.
func (api *restAPI) globalStylesRevisions(c *gin.Context, r *restRequest) {
	if !canEditThemeOptions(c) {
		restErr(c, http.StatusForbidden, "rest_cannot_view", "Sorry, you are not allowed to view revisions for this global style.")
		return
	}
	parent, _ := strconv.ParseInt(r.Params["parent"], 10, 64)
	p := api.globalStylesPost(c, parent)
	if p == nil {
		return
	}
	revs, err := api.s.store.ListRevisions(c.Request.Context(), p.ID, false)
	if err != nil {
		restErr(c, http.StatusInternalServerError, "rest_global_styles", err.Error())
		return
	}
	out := []any{}
	for _, rv := range revs {
		data := userGlobalStylesData(&store.Post{Content: rv.Content})
		settings, styles := themejson.NewObj(), themejson.NewObj()
		if data != nil {
			if o := data.Obj("settings"); o != nil {
				settings = o
			}
			if o := data.Obj("styles"); o != nil {
				styles = o
			}
		}
		out = append(out, map[string]any{"id": rv.ID, "parent": p.ID, "author": rv.AuthorID,
			"date": rv.CreatedAt.In(api.s.loc()).Format("2006-01-02T15:04:05"), "date_gmt": rv.CreatedAt.UTC().Format("2006-01-02T15:04:05"),
			"settings": settings, "styles": styles})
	}
	restJSON(c, http.StatusOK, out)
}

// themeModUserStyles carries a theme's Customizer choices over to its block templates as user global
// styles, until the user saves styles of their own: Twenty Twenty-Five's Color scheme is the color
// style variation (styles/colors/<scheme>.json) of the same name, which WordPress users pick in Styles.
// nil when there is nothing to carry over.
func (s *Server) themeModUserStyles(t *Theme) *themejson.Obj {
	if t == nil || t.Slug != "twentytwentyfive" {
		return nil
	}
	sc := tt5Scheme(s.themeMods(t.Slug))
	if sc == "" {
		return nil
	}
	label := ""
	for _, x := range tt5Schemes {
		if x[0] == sc {
			label = x[1]
		}
	}
	for _, v := range s.themeVariations(t) {
		o := themejson.AsObj(v)
		if o == nil || o.Value("title") != label {
			continue
		}
		settings, styles := o.Obj("settings"), o.Obj("styles")
		if (settings != nil && settings.Has("typography")) || (styles != nil && styles.Has("typography")) {
			continue // the full style variation of the same name (styles/<n>-<scheme>.json)
		}
		out := themejson.NewObj()
		out.Set("version", 3)
		if settings != nil {
			out.Set("settings", settings.Clone())
		}
		if styles != nil {
			out.Set("styles", styles.Clone())
		}
		return out
	}
	return nil
}
