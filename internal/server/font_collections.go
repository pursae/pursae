package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/themejson"
	"wpgo/internal/wp"
)

// Font collections (WP_Font_Collection, WP_REST_Font_Collections_Controller): the catalogues the Fonts
// modal's Install Fonts tab lists. WordPress registers one, Google Fonts, whose font families are a
// JSON file on s.w.org (_wp_register_default_font_collections()). The file is fetched on demand only
// (a request for the collection's data), sanitized like sanitize_and_validate_data() and kept for a day
// (WordPress' site transient); a failed fetch is not kept. Installing one of its fonts works as in
// WordPress: the browser downloads the face files from the URLs in the collection and uploads them to
// /wp/v2/font-families/{id}/font-faces, so the site serves its own copies.

const (
	fontCollectionTTL      = 24 * time.Hour
	fontCollectionTimeout  = 30 * time.Second
	fontCollectionMaxBytes = 32 << 20
)

type fontCollection struct {
	Slug, Name, Description string
	URL                     string // the font families JSON
	Categories              []map[string]any
}

var fontCollections = []fontCollection{{
	Slug: "google-fonts", Name: "Google Fonts", Description: "Install from Google Fonts. Fonts are copied to and served from your site.",
	URL: "https://s.w.org/images/fonts/wp-7.1/collections/google-fonts-with-preview.json",
	Categories: []map[string]any{{"name": "Sans Serif", "slug": "sans-serif"}, {"name": "Display", "slug": "display"},
		{"name": "Serif", "slug": "serif"}, {"name": "Handwriting", "slug": "handwriting"}, {"name": "Monospace", "slug": "monospace"}},
}}

// fontCollectionFetch downloads a collection's JSON (wp_safe_remote_get()). Tests replace it; the
// default only fetches https:// URLs on s.w.org, follows no redirects and caps the body.
var fontCollectionFetch = func(ctx context.Context, raw string) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || !strings.EqualFold(u.Hostname(), "s.w.org") || (u.Port() != "" && u.Port() != "443") {
		return nil, errors.New("font collection URL not allowed")
	}
	ctx, cancel := context.WithTimeout(ctx, fontCollectionTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: fontCollectionTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, fontCollectionMaxBytes+1))
	if err == nil && len(b) > fontCollectionMaxBytes {
		err = errors.New("font collection too large")
	}
	return b, err
}

type fontCollectionEntry struct {
	families []any
	expires  time.Time
}

var fontCollectionCache = struct {
	sync.Mutex
	m map[string]fontCollectionEntry
}{m: map[string]fontCollectionEntry{}}

// fontCollectionFamilies returns the collection's sanitized font_families (load_from_url()).
func fontCollectionFamilies(ctx context.Context, fc fontCollection) ([]any, error) {
	fontCollectionCache.Lock()
	e, ok := fontCollectionCache.m[fc.URL]
	fontCollectionCache.Unlock()
	if ok && time.Now().Before(e.expires) {
		return e.families, nil
	}
	reqErr := fmt.Errorf(`Error fetching the font collection data from "%s".`, fc.URL)
	body, err := fontCollectionFetch(ctx, fc.URL)
	if err != nil {
		return nil, reqErr
	}
	var data map[string]any
	if json.Unmarshal(body, &data) != nil || len(data) == 0 {
		return nil, errors.New("Error decoding the font collection data from the HTTP response JSON.")
	}
	families, _ := sanitizeFromSchema(data["font_families"], fontCollectionFamiliesSchema).([]any)
	if len(families) == 0 {
		return nil, fmt.Errorf(`Font collection "%s" has missing or empty property: "font_families".`, fc.Slug)
	}
	fontCollectionCache.Lock()
	fontCollectionCache.m[fc.URL] = fontCollectionEntry{families: families, expires: time.Now().Add(fontCollectionTTL)}
	fontCollectionCache.Unlock()
	return families, nil
}

// sanitizeFromSchema is WP_Font_Utils::sanitize_from_schema(): a schema is a sanitizer
// (func(any) any), an object schema (map[string]any) or a list schema ([]any{item schema}). Keys not
// in the schema, values of the wrong shape and empty results are dropped.
func sanitizeFromSchema(v any, schema any) any {
	switch sc := schema.(type) {
	case faceSchema:
		return sanitizeFace(v, sc)
	case func(any) any:
		if _, isMap := v.(map[string]any); isMap {
			return nil
		}
		if _, isList := v.([]any); isList {
			return nil
		}
		return sc(v)
	case []any:
		list, ok := v.([]any)
		if !ok {
			return nil
		}
		out := make([]any, 0, len(list))
		for _, it := range list {
			if r := sanitizeFromSchema(it, sc[0]); !themejson.IsEmpty(r) {
				out = append(out, r)
			}
		}
		return out
	case map[string]any:
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		out := map[string]any{}
		for k, val := range m {
			sub, known := sc[k]
			if !known {
				continue
			}
			if r := sanitizeFromSchema(val, sub); !isEmptyValue(r) {
				out[k] = r
			}
		}
		return out
	}
	return nil
}

func isEmptyValue(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == "" || t == "0"
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}

func schemaText(v any) any {
	s, ok := v.(string)
	if !ok {
		if f, isNum := v.(float64); isNum {
			s = fmt.Sprint(f)
		} else {
			return nil
		}
	}
	return sanitizeTextField(s)
}

func schemaURL(v any) any {
	s, _ := v.(string)
	return wp.CleanURL(s)
}

var fontCollectionFamiliesSchema = func() any {
	face := map[string]any{"preview": func(v any) any { return schemaURL(v) }}
	for _, k := range []string{"fontFamily", "fontStyle", "fontWeight", "fontDisplay", "fontStretch", "ascentOverride", "descentOverride",
		"fontVariant", "fontFeatureSettings", "fontVariationSettings", "lineGapOverride", "sizeAdjust", "unicodeRange"} {
		face[k] = func(v any) any { return schemaText(v) }
	}
	face["src"] = func(v any) any { return schemaText(v) }
	family := map[string]any{
		"name":       func(v any) any { return schemaText(v) },
		"slug":       func(v any) any { s, _ := v.(string); return themejson.KebabCase(wp.SanitizeTitle(s)) },
		"fontFamily": func(v any) any { s, _ := v.(string); return sanitizeFontFamily(s) },
		"preview":    func(v any) any { return schemaURL(v) },
		"fontFace":   []any{faceSchema{face}},
	}
	return []any{map[string]any{
		"font_family_settings": family,
		"categories":           []any{func(v any) any { s, _ := v.(string); return wp.SanitizeTitle(s) }},
	}}
}()

// faceSchema is a font face's schema: its src may be a string or a list of strings (the schema's
// callback does array_map( 'sanitize_text_field' ) on lists).
type faceSchema struct{ m map[string]any }

func sanitizeFace(v any, fs faceSchema) any {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	var srcList []any
	if l, isList := m["src"].([]any); isList {
		for _, it := range l {
			if s := schemaText(it); !isEmptyValue(s) {
				srcList = append(srcList, s)
			}
		}
	}
	out, _ := sanitizeFromSchema(m, fs.m).(map[string]any)
	if srcList != nil && out != nil {
		out["src"] = srcList
	}
	return out
}

func (api *restAPI) fontCollectionObject(c *gin.Context, fc fontCollection) (map[string]any, error) {
	families, err := fontCollectionFamilies(c.Request.Context(), fc)
	if err != nil {
		return nil, err
	}
	base := api.s.links(c).Home + "/wp-json/wp/v2/font-collections"
	cats := make([]any, len(fc.Categories))
	for i, ct := range fc.Categories {
		cats[i] = ct
	}
	return map[string]any{"slug": fc.Slug, "name": fc.Name, "description": fc.Description, "font_families": families, "categories": cats,
		"_links": map[string]any{"self": restSelfLink(base + "/" + fc.Slug), "collection": restSelfLink(base)}}, nil
}

func (api *restAPI) fontCollectionsList(c *gin.Context, r *restRequest) {
	if !api.fontCanAccess(c, "rest_cannot_read", "Sorry, you are not allowed to access font collections.") {
		return
	}
	page, perPage := 1, 10
	if v, ok := r.Int(c, "page"); ok && v > 0 {
		page = int(v)
	}
	if v, ok := r.Int(c, "per_page"); ok && v > 0 && v <= 100 {
		perPage = int(v)
	}
	total := len(fontCollections)
	maxPages := (total + perPage - 1) / perPage
	if page > maxPages && total > 0 {
		restErr(c, http.StatusBadRequest, "rest_post_invalid_page_number", "The page number requested is larger than the number of pages available.")
		return
	}
	out := []any{}
	for i := (page - 1) * perPage; i < total && i < page*perPage; i++ {
		item, err := api.fontCollectionObject(c, fontCollections[i])
		if err != nil {
			continue // a collection that fails to load is skipped
		}
		out = append(out, item)
	}
	paginate(c, total, perPage, page)
	restJSON(c, http.StatusOK, out)
}

func (api *restAPI) fontCollectionGet(c *gin.Context, r *restRequest) {
	if !api.fontCanAccess(c, "rest_cannot_read", "Sorry, you are not allowed to access font collections.") {
		return
	}
	for _, fc := range fontCollections {
		if fc.Slug != r.Params["slug"] {
			continue
		}
		item, err := api.fontCollectionObject(c, fc)
		if err != nil {
			code := "font_collection_request_error"
			if strings.HasPrefix(err.Error(), "Error decoding") {
				code = "font_collection_decode_error"
			} else if strings.HasPrefix(err.Error(), "Font collection") {
				code = "font_collection_missing_property"
			}
			restErr(c, http.StatusInternalServerError, code, err.Error())
			return
		}
		restJSON(c, http.StatusOK, item)
		return
	}
	restErr(c, http.StatusNotFound, "rest_font_collection_not_found", "Font collection not found.")
}
