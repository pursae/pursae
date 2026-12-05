package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"wpgo/internal/media"
	"wpgo/internal/store"
	"wpgo/internal/themejson"
	"wpgo/internal/wp"
)

// The Font Library (wp-includes/fonts, WP_REST_Font_Families_Controller, WP_REST_Font_Faces_Controller):
// installed font families are wp_font_family posts (title = name, slug = slug, content = the other
// font_family_settings as JSON), their faces wp_font_face children (title = WP_Font_Utils::
// get_font_face_slug(), content = font_face_settings). Font files the editor uploads (the Upload tab,
// and the Install Fonts tab, which downloads a collection's files in the browser and posts them) are
// stored in uploads/fonts/ (wp_get_font_dir()'s uploads fallback; served at /wp-content/uploads/fonts/)
// and the face's _wp_font_face_file meta lists them, so deleting the face deletes its files.
// Activating a font saves it into the user's global styles (settings.typography.fontFamilies.custom),
// whose faces font_faces_print.go prints like wp_print_font_faces().

const (
	fontFamilyType   = "wp_font_family"
	fontFaceType     = "wp_font_face"
	fontFaceFileMeta = "_wp_font_face_file"
	fontsSubdir      = "fonts" // under the uploads dir
	// fontThemeJSONVersion is the controllers' LATEST_THEME_JSON_VERSION_SUPPORTED.
	fontThemeJSONVersion = 3
)

// fontAllowedTypes is WP_Font_Utils::get_allowed_font_mime_types() (PHP 8.1.12+ values).
var fontAllowedTypes = map[string]string{"otf": "application/vnd.ms-opentype", "ttf": "font/sfnt", "woff": "font/woff", "woff2": "font/woff2"}

func (s *Server) fontsDir() string { return filepath.Join(s.cfg.UploadsDir, fontsSubdir) }

func (api *restAPI) registerFontLibrary() {
	fam := `/wp/v2/font-families`
	api.register("wp/v2", fam, map[string]restHandler{http.MethodGet: api.fontFamiliesList, http.MethodPost: api.fontFamilyCreate}, nil)
	api.register("wp/v2", fam+`/(?P<id>[\d]+)`, map[string]restHandler{
		http.MethodGet: api.fontFamilyGet, http.MethodPost: api.fontFamilyUpdate, http.MethodPut: api.fontFamilyUpdate,
		http.MethodPatch: api.fontFamilyUpdate, http.MethodDelete: api.fontFamilyDelete,
	}, nil)
	api.register("wp/v2", fam+`/(?P<font_family_id>[\d]+)/font-faces`, map[string]restHandler{http.MethodGet: api.fontFacesList, http.MethodPost: api.fontFaceCreate}, nil)
	api.register("wp/v2", fam+`/(?P<font_family_id>[\d]+)/font-faces/(?P<id>[\d]+)`, map[string]restHandler{http.MethodGet: api.fontFaceGet, http.MethodDelete: api.fontFaceDelete}, nil)
	api.register("wp/v2", `/wp/v2/font-collections`, map[string]restHandler{http.MethodGet: api.fontCollectionsList}, nil)
	api.register("wp/v2", `/wp/v2/font-collections/(?P<slug>[\/\w-]+)`, map[string]restHandler{http.MethodGet: api.fontCollectionGet}, nil)
}

// Sanitizers (WP_Font_Utils and the formatting functions the schemas name) -------------------------

var (
	pctOctetsRe  = regexp.MustCompile(`%[a-fA-F0-9]{2}`)
	spaceRunRe   = regexp.MustCompile(`[\r\n\t ]+`)
	fontQuotesRe = regexp.MustCompile(`^(?:generic\([a-zA-Z\-]+\)|[a-zA-Z\-]+)$`)
	commaSpaceRe = regexp.MustCompile(`,\s+`)
)

// sanitizeTextField is sanitize_text_field(): valid UTF-8, no tags, no line breaks, tabs or runs of
// spaces, no percent-encoded octets, trimmed.
func sanitizeTextField(v string) string {
	if !utf8.ValidString(v) {
		return ""
	}
	if strings.Contains(v, "<") {
		v = wp.StripTags(v)
	}
	v = spaceRunRe.ReplaceAllString(v, " ")
	for pctOctetsRe.MatchString(v) {
		v = pctOctetsRe.ReplaceAllString(v, "")
	}
	return strings.TrimSpace(v)
}

// sanitizeFontFamily is WP_Font_Utils::sanitize_font_family(): every name that is not a bare keyword
// or generic() gets double quotes.
func sanitizeFontFamily(v string) string {
	if v == "" {
		return ""
	}
	out := sanitizeTextField(v)
	quote := func(item string) string {
		item = strings.TrimSpace(item)
		if item != "" && !fontQuotesRe.MatchString(item) {
			return `"` + strings.Trim(item, `"'`) + `"`
		}
		return item
	}
	if !strings.Contains(out, ",") {
		return quote(out)
	}
	var items []string
	for _, it := range strings.Split(out, ",") {
		if q := quote(it); q != "" {
			items = append(items, q)
		}
	}
	return strings.Join(items, ", ")
}

var fontStretchKeywords = strings.NewReplacer("ultra-condensed", "50%", "extra-condensed", "62.5%", "semi-condensed", "87.5%", "condensed", "75%",
	"normal", "100%", "semi-expanded", "112.5%", "ultra-expanded", "200%", "extra-expanded", "150%", "expanded", "125%")

// fontFaceSlug is WP_Font_Utils::get_font_face_slug(): what makes a face unique (family, style,
// weight, stretch, unicode range), normalized.
func fontFaceSlug(settings *themejson.Obj) string {
	get := func(k, def string) string {
		if v, ok := settings.Get(k); ok && v != nil {
			return themejson.ToString(v)
		}
		return def
	}
	weight := strings.NewReplacer("normal", "400", "bold", "700").Replace(strings.ToLower(get("fontWeight", "400")))
	elems := []string{strings.ToLower(get("fontFamily", "")), strings.ToLower(get("fontStyle", "normal")), weight,
		fontStretchKeywords.Replace(strings.ToLower(get("fontStretch", "100%"))), strings.ToUpper(get("unicodeRange", "U+0-10FFFF"))}
	for i, e := range elems {
		e = strings.TrimSpace(strings.NewReplacer(`"`, "", "'", "", ";", "").Replace(e))
		elems[i] = commaSpaceRe.ReplaceAllString(e, ",")
	}
	return sanitizeTextField(strings.Join(elems, ";"))
}

// fontHTTPURL is wp_http_validate_url() reduced to its form checks: an absolute http(s) URL with a host
// and no credentials.
func fontHTTPURL(v string) bool {
	u, err := url.Parse(v)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil && !strings.ContainsAny(v, " \t\r\n")
}

// Settings validation (rest_validate_value_from_schema() for the two settings schemas) -------------

type fontProp struct {
	kind     string // string, weight (string or integer), src (string or list of strings)
	enum     []string
	uri      bool
	sanitize func(string) string
}

var fontFamilyProps = map[string]fontProp{
	"name": {kind: "string", sanitize: sanitizeTextField}, "slug": {kind: "string", sanitize: wp.SanitizeTitle},
	"fontFamily": {kind: "string", sanitize: sanitizeFontFamily}, "preview": {kind: "string", uri: true, sanitize: func(v string) string { return wp.CleanURL(v) }},
}

var fontFaceProps = func() map[string]fontProp {
	m := map[string]fontProp{
		"fontFamily":  {kind: "string", sanitize: sanitizeFontFamily},
		"fontWeight":  {kind: "weight", sanitize: sanitizeTextField},
		"fontDisplay": {kind: "string", enum: []string{"auto", "block", "fallback", "swap", "optional"}, sanitize: sanitizeTextField},
		"src":         {kind: "src", sanitize: fontSanitizeSrc},
		"preview":     {kind: "string", uri: true, sanitize: func(v string) string { return wp.CleanURL(v) }},
	}
	for _, k := range []string{"fontStyle", "fontStretch", "ascentOverride", "descentOverride", "fontVariant", "fontFeatureSettings",
		"fontVariationSettings", "lineGapOverride", "sizeAdjust", "unicodeRange"} {
		m[k] = fontProp{kind: "string", sanitize: sanitizeTextField}
	}
	return m
}()

// fontSanitizeSrc is the font faces controller's sanitize_src(): URLs get sanitize_url(), file
// references stay as they are.
func fontSanitizeSrc(v string) string {
	v = strings.TrimLeft(v, " \t\n\r\x00\x0B")
	if fontHTTPURL(v) {
		return wp.CleanURL(v)
	}
	return v
}

// fontSettingsParam reads a settings parameter (a JSON string: the editor posts multipart/form-data),
// validates it against the schema and returns it decoded; on failure it has answered. required lists
// the keys that must be present (none on a family update) and cannot be empty.
func fontSettingsParam(c *gin.Context, r *restRequest, param string, props map[string]fontProp, required []string, emptyLabel string, mustExist bool) *themejson.Obj {
	invalid := func(msg string) {
		restErr(c, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): "+param, map[string]any{"params": map[string]string{param: msg}})
	}
	v, ok := r.get(c, param)
	if !ok {
		if mustExist {
			restErr(c, http.StatusBadRequest, "rest_missing_callback_param", "Missing parameter(s): "+param, map[string]any{"params": []string{param}})
			return nil
		}
		return themejson.NewObj()
	}
	str, isStr := v.(string)
	if !isStr {
		invalid(param + " is not of type string.")
		return nil
	}
	settings, err := themejson.DecodeObj([]byte(str))
	if err != nil || settings == nil {
		invalid(param + " parameter must be a valid JSON string.")
		return nil
	}
	for _, k := range settings.Keys() {
		p, known := props[k]
		if !known {
			invalid(k + " is not a valid property of Object.")
			return nil
		}
		val := settings.Value(k)
		label := param + "[" + k + "]"
		switch p.kind {
		case "string":
			sv, ok := val.(string)
			if !ok {
				invalid(label + " is not of type string.")
				return nil
			}
			if len(p.enum) > 0 && !slices.Contains(p.enum, sv) {
				invalid(label + " is not one of " + strings.Join(p.enum, ", ") + ".")
				return nil
			}
			if p.uri && sv != "" && wp.CleanURL(sv) == "" {
				invalid(label + " is not a valid URL.")
				return nil
			}
		case "weight":
			switch t := val.(type) {
			case string:
			case json.Number:
				if _, err := t.Int64(); err != nil {
					invalid(label + " is not of type string,integer.")
					return nil
				}
			default:
				invalid(label + " is not of type string,integer.")
				return nil
			}
		case "src":
			switch t := val.(type) {
			case string:
			case []any:
				for _, it := range t {
					if _, ok := it.(string); !ok {
						invalid(label + " is invalid (no matching schema).")
						return nil
					}
				}
			default:
				invalid(label + " is invalid (no matching schema).")
				return nil
			}
		}
	}
	for _, k := range required {
		if !settings.Has(k) {
			invalid(k + " is a required property of " + param + ".")
			return nil
		}
	}
	for _, k := range required {
		if themejson.IsEmpty(settings.Value(k)) {
			invalid(emptyLabel + "[ " + k + " ] cannot be empty.")
			return nil
		}
	}
	return settings
}

// fontSanitizeSettings applies the schema's sanitize callbacks (sanitize_font_family_settings(),
// sanitize_font_face_settings()).
func fontSanitizeSettings(settings *themejson.Obj, props map[string]fontProp) {
	for _, k := range settings.Keys() {
		p := props[k]
		switch t := settings.Value(k).(type) {
		case string:
			settings.Set(k, p.sanitize(t))
		case json.Number:
			settings.Set(k, p.sanitize(t.String()))
		case []any:
			out := make([]any, len(t))
			for i, it := range t {
				out[i] = p.sanitize(themejson.ToString(it))
			}
			settings.Set(k, out)
		}
	}
}

// Shared post helpers -----------------------------------------------------------------------------

func (api *restAPI) fontCanAccess(c *gin.Context, code, msg string) bool {
	if canEditThemeOptions(c) {
		return true
	}
	forbidden(c, code, msg)
	return false
}

func (api *restAPI) fontPost(c *gin.Context, id int64, typ string) *store.Post {
	p, err := api.s.store.GetPost(c.Request.Context(), id)
	if err != nil || p == nil || p.Type != typ {
		restErr(c, http.StatusNotFound, "rest_post_invalid_id", "Invalid post ID.")
		return nil
	}
	return p
}

// fontListParams reads the collection parameters the font controllers keep (page, per_page, include,
// exclude, order, orderby id|include, slug for families).
func fontListParams(c *gin.Context, q *store.PostQuery) bool {
	q.Page, q.PerPage, q.OrderBy, q.Order = 1, 10, "id", "DESC"
	if v := c.Query("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			restErr(c, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): page", map[string]any{"params": map[string]string{"page": "page must be greater than or equal to 1"}})
			return false
		}
		q.Page = min(n, store.MaxPage)
	}
	if v := c.Query("per_page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			restErr(c, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): per_page", map[string]any{"params": map[string]string{"per_page": "per_page must be between 1 (inclusive) and 100 (inclusive)"}})
			return false
		}
		q.PerPage = n
	}
	if strings.EqualFold(c.Query("order"), "asc") {
		q.Order = "ASC"
	}
	q.IDs = restIDList(c, "include")
	q.ExcludeID = restIDList(c, "exclude")
	return true
}

// restListParam is a list parameter sent as name=a,b, name[]=a&name[]=b or name=a&name=b.
func restListParam(c *gin.Context, name string) []string {
	var out []string
	for _, v := range append(c.QueryArray(name), c.QueryArray(name+"[]")...) {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func restIDList(c *gin.Context, name string) []int64 {
	var ids []int64
	for _, v := range restListParam(c, name) {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			ids = append(ids, n)
		}
	}
	return ids
}

func restSelfLink(href string) []map[string]any { return []map[string]any{{"href": href}} }

// Font families -----------------------------------------------------------------------------------

// fontFamilySettings is get_settings_from_post() of the families controller.
func fontFamilySettings(p *store.Post) *themejson.Obj {
	o := themejson.NewObj()
	stored, _ := themejson.DecodeObj([]byte(p.Content))
	str := func(k string) string {
		if stored == nil {
			return ""
		}
		v, _ := stored.Value(k).(string)
		return v
	}
	o.Set("name", p.Title)
	o.Set("slug", p.Slug)
	o.Set("fontFamily", str("fontFamily"))
	o.Set("preview", str("preview"))
	return o
}

func (api *restAPI) fontFaceIDs(c *gin.Context, familyID int64) []*store.Post {
	parent := familyID
	faces, _, err := api.s.store.QueryPosts(c.Request.Context(), store.PostQuery{Types: []string{fontFaceType}, ParentID: &parent,
		OrderBy: "id", Order: "ASC", PerPage: 99, Page: 1, NoTotal: true})
	if err != nil {
		return nil
	}
	return faces
}

func (api *restAPI) fontFamilyObject(c *gin.Context, p *store.Post, embed bool) map[string]any {
	base := api.s.links(c).Home + "/wp-json/wp/v2/font-families"
	faces := api.fontFaceIDs(c, p.ID)
	ids := make([]int64, 0, len(faces))
	links := map[string]any{"self": restSelfLink(base + "/" + itoa64(p.ID)), "collection": restSelfLink(base)}
	var faceLinks, embedded []any
	for _, f := range faces {
		ids = append(ids, f.ID)
		faceLinks = append(faceLinks, map[string]any{"embeddable": true, "href": base + "/" + itoa64(p.ID) + "/font-faces/" + itoa64(f.ID)})
		if embed {
			embedded = append(embedded, api.fontFaceObject(c, f))
		}
	}
	if len(faceLinks) > 0 {
		links["font_faces"] = faceLinks
	}
	out := map[string]any{"id": p.ID, "theme_json_version": fontThemeJSONVersion, "font_faces": ids, "font_family_settings": fontFamilySettings(p), "_links": links}
	if len(embedded) > 0 {
		out["_embedded"] = map[string]any{"font_faces": embedded}
	}
	return out
}

func restWantsEmbed(c *gin.Context) bool { _, ok := c.GetQuery("_embed"); return ok }

func (api *restAPI) fontFamiliesList(c *gin.Context, r *restRequest) {
	if !api.fontCanAccess(c, "rest_cannot_read", "Sorry, you are not allowed to access font families.") {
		return
	}
	q := store.PostQuery{Types: []string{fontFamilyType}, Statuses: []string{"publish"}}
	if !fontListParams(c, &q) {
		return
	}
	q.Slugs = restListParam(c, "slug")
	posts, total, err := api.s.store.QueryPosts(c.Request.Context(), q)
	if err != nil {
		restErr(c, http.StatusInternalServerError, "rest_query_error", err.Error())
		return
	}
	out := make([]any, 0, len(posts))
	for _, p := range posts {
		out = append(out, api.fontFamilyObject(c, p, restWantsEmbed(c)))
	}
	paginate(c, total, q.PerPage, q.Page)
	restJSON(c, http.StatusOK, out)
}

func (api *restAPI) fontFamilyGet(c *gin.Context, r *restRequest) {
	if !api.fontCanAccess(c, "rest_cannot_read", "Sorry, you are not allowed to access this font family.") {
		return
	}
	if p := api.fontPost(c, r.ID(), fontFamilyType); p != nil {
		restJSON(c, http.StatusOK, api.fontFamilyObject(c, p, restWantsEmbed(c)))
	}
}

// fontFamilyStore writes settings into p (prepare_item_for_database()): name is the title, slug the
// post name, the rest the content.
func fontFamilyStore(p *store.Post, settings *themejson.Obj) {
	p.Title, _ = settings.Value("name").(string)
	slug, _ := settings.Value("slug").(string)
	p.Slug = wp.SanitizeTitle(slug)
	rest := settings.Clone()
	rest.Delete("name")
	rest.Delete("slug")
	b, _ := json.Marshal(rest)
	p.Content = string(b)
}

func (api *restAPI) fontFamilyCreate(c *gin.Context, r *restRequest) {
	if !api.fontCanAccess(c, "rest_cannot_create", "Sorry, you are not allowed to create posts as this user.") {
		return
	}
	settings := fontSettingsParam(c, r, "font_family_settings", fontFamilyProps, []string{"name", "slug", "fontFamily"}, "font_family_settings", true)
	if settings == nil {
		return
	}
	fontSanitizeSettings(settings, fontFamilyProps)
	ctx := c.Request.Context()
	slug, _ := settings.Value("slug").(string)
	if dup, _, _ := api.s.store.QueryPosts(ctx, store.PostQuery{Types: []string{fontFamilyType}, Slugs: []string{slug}, PerPage: 1, Page: 1, NoTotal: true}); len(dup) > 0 {
		restErr(c, http.StatusBadRequest, "rest_duplicate_font_family", `A font family with slug "`+slug+`" already exists.`)
		return
	}
	p := &store.Post{Type: fontFamilyType, Status: "publish", AuthorID: restCurrent(c).ID, CommentStatus: "closed", PingStatus: "closed", Meta: map[string]any{}}
	fontFamilyStore(p, settings)
	if err := api.s.store.InsertPost(ctx, p); err != nil {
		restErr(c, http.StatusInternalServerError, "rest_query_error", err.Error())
		return
	}
	c.Header("Location", api.s.links(c).Home+"/wp-json/wp/v2/font-families/"+itoa64(p.ID))
	restJSON(c, http.StatusCreated, api.fontFamilyObject(c, p, false))
}

func (api *restAPI) fontFamilyUpdate(c *gin.Context, r *restRequest) {
	if !api.fontCanAccess(c, "rest_cannot_edit", "Sorry, you are not allowed to edit this post.") {
		return
	}
	p := api.fontPost(c, r.ID(), fontFamilyType)
	if p == nil {
		return
	}
	settings := fontSettingsParam(c, r, "font_family_settings", fontFamilyProps, nil, "font_family_settings", true)
	if settings == nil {
		return
	}
	if settings.Has("slug") {
		restErr(c, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): font_family_settings",
			map[string]any{"params": map[string]string{"font_family_settings": "font_family_settings[slug] cannot be updated."}})
		return
	}
	for _, k := range []string{"name", "fontFamily"} { // required keys may be left out, not emptied
		if settings.Has(k) && themejson.IsEmpty(settings.Value(k)) {
			restErr(c, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): font_family_settings",
				map[string]any{"params": map[string]string{"font_family_settings": "font_family_settings[ " + k + " ] cannot be empty."}})
			return
		}
	}
	fontSanitizeSettings(settings, fontFamilyProps)
	merged := fontFamilySettings(p)
	for _, k := range settings.Keys() {
		merged.Set(k, settings.Value(k))
	}
	fontFamilyStore(p, merged)
	if err := api.s.store.UpdatePost(c.Request.Context(), p, restCurrent(c).ID); err != nil {
		restErr(c, http.StatusInternalServerError, "rest_query_error", err.Error())
		return
	}
	restJSON(c, http.StatusOK, api.fontFamilyObject(c, p, false))
}

func restForce(c *gin.Context, r *restRequest) bool {
	v, _ := r.Bool(c, "force")
	return v
}

func (api *restAPI) fontFamilyDelete(c *gin.Context, r *restRequest) {
	if !api.fontCanAccess(c, "rest_cannot_delete", "Sorry, you are not allowed to delete this post.") {
		return
	}
	p := api.fontPost(c, r.ID(), fontFamilyType)
	if p == nil {
		return
	}
	if !restForce(c, r) {
		restErr(c, http.StatusNotImplemented, "rest_trash_not_supported", `Font faces do not support trashing. Set "force=true" to delete.`)
		return
	}
	previous := api.fontFamilyObject(c, p, false)
	for _, f := range api.fontFaceIDs(c, p.ID) { // _wp_after_delete_font_family()
		if err := api.s.deleteFontFace(c, f); err != nil {
			restErr(c, http.StatusInternalServerError, "rest_cannot_delete", "The post cannot be deleted.")
			return
		}
	}
	if err := api.s.store.DeletePost(c.Request.Context(), p.ID); err != nil {
		restErr(c, http.StatusInternalServerError, "rest_cannot_delete", "The post cannot be deleted.")
		return
	}
	restJSON(c, http.StatusOK, map[string]any{"deleted": true, "previous": previous})
}

// Font faces --------------------------------------------------------------------------------------

func (api *restAPI) fontParentFamily(c *gin.Context, r *restRequest) *store.Post {
	id, _ := strconv.ParseInt(r.Params["font_family_id"], 10, 64)
	var p *store.Post
	if id > 0 {
		p, _ = api.s.store.GetPost(c.Request.Context(), id)
	}
	if p == nil || p.Type != fontFamilyType {
		restErr(c, http.StatusNotFound, "rest_post_invalid_parent", "Invalid post parent ID.")
		return nil
	}
	return p
}

// fontFaceSettings is get_settings_from_post() of the faces controller: only the schema's keys.
func fontFaceSettings(p *store.Post) *themejson.Obj {
	stored, err := themejson.DecodeObj([]byte(p.Content))
	out := themejson.NewObj()
	if err != nil || stored == nil {
		out.Set("fontFamily", "")
		out.Set("src", []any{})
		return out
	}
	for _, k := range stored.Keys() {
		if _, ok := fontFaceProps[k]; ok {
			out.Set(k, stored.Value(k))
		}
	}
	return out
}

func (api *restAPI) fontFaceObject(c *gin.Context, p *store.Post) map[string]any {
	base := api.s.links(c).Home + "/wp-json/wp/v2/font-families/" + itoa64(p.ParentID)
	return map[string]any{"id": p.ID, "theme_json_version": fontThemeJSONVersion, "parent": p.ParentID, "font_face_settings": fontFaceSettings(p),
		"_links": map[string]any{"self": restSelfLink(base + "/font-faces/" + itoa64(p.ID)), "collection": restSelfLink(base + "/font-faces"), "parent": restSelfLink(base)}}
}

func (api *restAPI) fontFacesList(c *gin.Context, r *restRequest) {
	if !api.fontCanAccess(c, "rest_cannot_read", "Sorry, you are not allowed to access font faces.") {
		return
	}
	fam := api.fontParentFamily(c, r)
	if fam == nil {
		return
	}
	q := store.PostQuery{Types: []string{fontFaceType}, Statuses: []string{"publish"}, ParentID: &fam.ID}
	if !fontListParams(c, &q) {
		return
	}
	posts, total, err := api.s.store.QueryPosts(c.Request.Context(), q)
	if err != nil {
		restErr(c, http.StatusInternalServerError, "rest_query_error", err.Error())
		return
	}
	out := make([]any, 0, len(posts))
	for _, p := range posts {
		out = append(out, api.fontFaceObject(c, p))
	}
	paginate(c, total, q.PerPage, q.Page)
	restJSON(c, http.StatusOK, out)
}

// fontFaceOf loads the face of the route and checks it belongs to the route's family.
func (api *restAPI) fontFaceOf(c *gin.Context, r *restRequest) *store.Post {
	p := api.fontPost(c, r.ID(), fontFaceType)
	if p == nil {
		return nil
	}
	fam := api.fontParentFamily(c, r)
	if fam == nil {
		return nil
	}
	if fam.ID != p.ParentID {
		restErr(c, http.StatusNotFound, "rest_font_face_parent_id_mismatch", `The font face does not belong to the specified font family with id of "`+itoa64(fam.ID)+`".`)
		return nil
	}
	return p
}

func (api *restAPI) fontFaceGet(c *gin.Context, r *restRequest) {
	if !api.fontCanAccess(c, "rest_cannot_read", "Sorry, you are not allowed to access this font face.") {
		return
	}
	if p := api.fontFaceOf(c, r); p != nil {
		restJSON(c, http.StatusOK, api.fontFaceObject(c, p))
	}
}

func (api *restAPI) fontFaceDelete(c *gin.Context, r *restRequest) {
	if !api.fontCanAccess(c, "rest_cannot_delete", "Sorry, you are not allowed to delete this post.") {
		return
	}
	p := api.fontFaceOf(c, r)
	if p == nil {
		return
	}
	if !restForce(c, r) {
		restErr(c, http.StatusNotImplemented, "rest_trash_not_supported", `Font faces do not support trashing. Set "force=true" to delete.`)
		return
	}
	previous := api.fontFaceObject(c, p)
	if err := api.s.deleteFontFace(c, p); err != nil {
		restErr(c, http.StatusInternalServerError, "rest_cannot_delete", "The post cannot be deleted.")
		return
	}
	restJSON(c, http.StatusOK, map[string]any{"deleted": true, "previous": previous})
}

// fontFaceFiles is the face's _wp_font_face_file meta: file names relative to the fonts dir.
func fontFaceFiles(p *store.Post) []string {
	var out []string
	switch v := p.Meta[fontFaceFileMeta].(type) {
	case string:
		out = append(out, v)
	case []any:
		for _, it := range v {
			if s, ok := it.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// deleteFontFace deletes a face and its files (_wp_before_delete_font_face()). Only plain names inside
// the fonts dir are removed, whatever the meta holds.
func (s *Server) deleteFontFace(c *gin.Context, p *store.Post) error {
	if err := s.store.DeletePost(c.Request.Context(), p.ID); err != nil {
		return err
	}
	for _, f := range fontFaceFiles(p) {
		s.removeFontFile(f)
	}
	return nil
}

func (s *Server) removeFontFile(name string) {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return
	}
	_ = os.Remove(filepath.Join(s.fontsDir(), name))
}

func (api *restAPI) fontFaceCreate(c *gin.Context, r *restRequest) {
	if !api.fontCanAccess(c, "rest_cannot_create", "Sorry, you are not allowed to create posts as this user.") {
		return
	}
	fam := api.fontParentFamily(c, r)
	if fam == nil {
		return
	}
	settings := fontSettingsParam(c, r, "font_face_settings", fontFaceProps, []string{"fontFamily", "src"}, "font_face_setting", true)
	if settings == nil {
		return
	}
	invalid := func(msg string) {
		restErr(c, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): font_face_settings", map[string]any{"params": map[string]string{"font_face_settings": msg}})
	}
	files := map[string]*multipart.FileHeader{}
	if form, err := c.MultipartForm(); err == nil && form != nil {
		for k, fhs := range form.File {
			if len(fhs) > 0 {
				files[k] = fhs[0]
			}
		}
	}
	var srcs []string
	switch t := settings.Value("src").(type) {
	case string:
		srcs = []string{t}
	case []any:
		for _, it := range t {
			srcs = append(srcs, it.(string))
		}
	}
	for _, src := range srcs {
		src = strings.TrimLeft(src, " \t\n\r\x00\x0B")
		if src == "" {
			invalid("font_face_settings[src] values must be non-empty strings.")
			return
		}
		if _, isFile := files[src]; !isFile && !fontHTTPURL(src) {
			invalid(`font_face_settings[src] value "` + src + `" must be a valid URL or file reference.`)
			return
		}
	}
	for k := range files {
		if !slices.Contains(srcs, k) {
			invalid("File " + k + " must be used in font_face_settings[src].")
			return
		}
	}
	fontSanitizeSettings(settings, fontFaceProps)
	ctx := c.Request.Context()
	title := fontFaceSlug(settings)
	all, _, _ := api.s.store.QueryPosts(ctx, store.PostQuery{Types: []string{fontFaceType}, NoContent: true})
	for _, f := range all {
		if f.Title == title {
			restErr(c, http.StatusBadRequest, "rest_duplicate_font_face", "A font face matching those settings already exists.")
			return
		}
	}
	var processed []any
	var stored []string
	cleanup := func() {
		for _, f := range stored {
			api.s.removeFontFile(f)
		}
	}
	for _, src := range srcs {
		fh, isFile := files[src]
		if !isFile {
			processed = append(processed, src)
			continue
		}
		name, status, code, err := api.s.storeFontFile(fh)
		if err != nil {
			cleanup()
			restErr(c, status, code, err.Error())
			return
		}
		stored = append(stored, name)
		processed = append(processed, api.s.links(c).HomeURL("/wp-content/uploads/"+fontsSubdir+"/"+name))
	}
	if len(processed) == 1 {
		settings.Set("src", processed[0])
	} else {
		settings.Set("src", processed)
	}
	b, _ := json.Marshal(settings)
	p := &store.Post{Type: fontFaceType, ParentID: fam.ID, Status: "publish", Title: title, Slug: wp.SanitizeTitle(title), Content: string(b),
		AuthorID: restCurrent(c).ID, CommentStatus: "closed", PingStatus: "closed", Meta: map[string]any{}}
	if len(stored) > 0 {
		list := make([]any, len(stored))
		for i, f := range stored {
			list[i] = f
		}
		p.Meta[fontFaceFileMeta] = list
	}
	if err := api.s.store.InsertPost(ctx, p); err != nil {
		cleanup()
		restErr(c, http.StatusInternalServerError, "rest_query_error", err.Error())
		return
	}
	c.Header("Location", api.s.links(c).Home+"/wp-json/wp/v2/font-families/"+itoa64(fam.ID)+"/font-faces/"+itoa64(p.ID))
	restJSON(c, http.StatusCreated, api.fontFaceObject(c, p))
}

var errFontType = errors.New("Sorry, you are not allowed to upload this file type.")

// fontMagicOK checks a font file's signature against its extension (wp_check_filetype_and_ext()'s
// content check): WOFF2 "wOF2", WOFF "wOFF", TrueType / OpenType an sfnt version tag.
func fontMagicOK(ext string, head []byte) bool {
	if len(head) < 4 {
		return false
	}
	sig := string(head[:4])
	switch ext {
	case "woff2":
		return sig == "wOF2"
	case "woff":
		return sig == "wOFF"
	case "ttf", "otf":
		return sig == "\x00\x01\x00\x00" || sig == "OTTO" || sig == "true"
	}
	return false
}

// storeFontFile is handle_font_file_upload(): only woff2, woff, ttf and otf files whose content is
// that format, saved under a sanitized, unique name in the fonts dir. It returns the file name.
func (s *Server) storeFontFile(fh *multipart.FileHeader) (string, int, string, error) {
	name := media.SanitizeFileName(fh.Filename)
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	if _, ok := fontAllowedTypes[ext]; !ok || strings.TrimSuffix(name, filepath.Ext(name)) == "" {
		return "", http.StatusBadRequest, "rest_font_upload_invalid_file_type", errFontType
	}
	if fh.Size == 0 {
		return "", http.StatusInternalServerError, "rest_font_upload_unknown_error", errors.New("File is empty. Please upload something more substantial.")
	}
	if fh.Size > maxUploadBytes {
		return "", http.StatusInternalServerError, "rest_font_upload_unknown_error", errors.New("The uploaded file exceeds the maximum upload size for this site.")
	}
	f, err := fh.Open()
	if err != nil {
		return "", http.StatusInternalServerError, "rest_font_upload_unknown_error", errors.New("File upload failed.")
	}
	defer f.Close()
	head := make([]byte, 4)
	n, _ := io.ReadFull(f, head)
	if !fontMagicOK(ext, head[:n]) {
		return "", http.StatusBadRequest, "rest_font_upload_invalid_file_type", errFontType
	}
	dir := s.fontsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", http.StatusInternalServerError, "rest_font_upload_unknown_error", errors.New("Unable to create directory.")
	}
	base := strings.TrimSuffix(name, filepath.Ext(name))
	var out *os.File
	for i := 0; ; i++ {
		cand := name
		if i > 0 {
			cand = base + "-" + strconv.Itoa(i) + "." + ext
		}
		out, err = os.OpenFile(filepath.Join(dir, cand), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			name = cand
			break
		}
		if !errors.Is(err, fs.ErrExist) || i > 1000 {
			return "", http.StatusInternalServerError, "rest_font_upload_unknown_error", errors.New("The uploaded file could not be moved.")
		}
	}
	_, err = io.Copy(out, io.MultiReader(bytes.NewReader(head[:n]), io.LimitReader(f, maxUploadBytes)))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		s.removeFontFile(name)
		return "", http.StatusInternalServerError, "rest_font_upload_unknown_error", errors.New("The uploaded file could not be moved.")
	}
	return name, 0, "", nil
}
