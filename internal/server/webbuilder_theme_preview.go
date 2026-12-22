package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/webbuilder"
)

// The theme library's preview (docs/developer/web-builder-theme-library.md, "Preview"): a theme's
// parts as documents, drawn by the browser with the editor's renderer before anything is imported.
// Nothing is written; the demo images are read from the theme package by an admin URL.

type wbThemePreviewPart struct {
	Key   string          `json:"key"`
	Type  string          `json:"type"` // a template type, or "page"
	Label string          `json:"label"`
	Doc   json.RawMessage `json:"doc"`
}

type wbThemePreviewResponse struct {
	Parts []wbThemePreviewPart `json:"parts"`
}

// wbRESTThemePreview is GET themes/{slug}/preview.
func (s *Server) wbRESTThemePreview(c *gin.Context, r *restRequest) {
	if wbThemeUser(c, false) == nil {
		return
	}
	lt, pack, fsys := s.wbThemeFind(c, r.Params["slug"])
	if lt == nil {
		return
	}
	urls := map[string]string{}
	if d := wbThemeDemo(fsys, lt, lt.Manifest); d != nil {
		for _, m := range d.Media {
			urls[m.ID] = s.links(c).HomeURL(wbLibraryURL() + "&media=" + url.QueryEscape(lt.Manifest.Slug+"/"+m.ID))
		}
	}
	resp := wbThemePreviewResponse{Parts: []wbThemePreviewPart{}}
	add := func(key, typ, label string, doc json.RawMessage) {
		// Never as an HTML section: the preview is drawn inside the admin page.
		res, err := webbuilder.ParseDoc(wbThemeTokens(doc, urls), webbuilder.DocOptions{UnfilteredHTML: false, PathPrefix: "/doc"})
		if err != nil || !res.Valid() {
			return
		}
		resp.Parts = append(resp.Parts, wbThemePreviewPart{Key: key, Type: typ, Label: label, Doc: res.JSON})
	}
	for _, t := range pack.Templates {
		add(t.Key, t.Type, webbuilder.TemplateTypeLabels[webbuilder.TemplateType(t.Type)], t.Doc)
	}
	for _, p := range pack.Pages {
		add(p.Key, "page", p.Title, p.Doc)
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, resp)
}

// wbThemePreviewMedia answers the Theme Library page's ?media=<slug>/<id>: one demo image of a
// library theme. Only files the theme's demo lists, and only raster images.
func (s *Server) wbThemePreviewMedia(c *gin.Context) {
	slug, id, _ := strings.Cut(c.Query("media"), "/")
	b, name := s.wbThemeMediaFile(c, slug, id)
	ctype := map[string]string{".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".webp": "image/webp", ".avif": "image/avif", ".gif": "image/gif"}[strings.ToLower(path.Ext(name))]
	if b == nil || ctype == "" {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "private, max-age=3600")
	c.Data(http.StatusOK, ctype, b)
}

func (s *Server) wbThemeMediaFile(ctx context.Context, slug, id string) ([]byte, string) {
	themes, err := s.wbThemeLibrary(ctx)
	if err != nil {
		return nil, ""
	}
	i := slices.IndexFunc(themes, func(lt libraryTheme) bool { return lt.Manifest.Slug == slug })
	if i < 0 {
		return nil, ""
	}
	lt := &themes[i]
	fsys, dir, err := s.libraryFiles(ctx, lt)
	if err != nil {
		return nil, ""
	}
	d := wbThemeDemo(fsys, lt, lt.Manifest)
	if d == nil {
		return nil, ""
	}
	for _, m := range d.Media {
		if m.ID == id {
			b, err := fs.ReadFile(fsys, path.Join(dir, m.File))
			if err != nil {
				return nil, ""
			}
			return b, m.File
		}
	}
	return nil, ""
}

// wbThemeImportedVersion is the newest version the site's parts of a theme were imported from;
// "" for parts imported before versions were kept.
func (s *Server) wbThemeImportedVersion(ctx context.Context, slug string) string {
	rows, err := s.store.Pool.Query(ctx, `SELECT DISTINCT coalesce(meta->>$3, '') FROM posts WHERE meta->>$1 = $2 AND status NOT IN ('trash','auto-draft')
		AND type IN ('`+webbuilder.TemplatePostType+`','page')`, wbThemeMetaSlug, slug, wbThemeMetaVersion)
	if err != nil {
		return ""
	}
	defer rows.Close()
	newest := ""
	for rows.Next() {
		var v string
		if rows.Scan(&v) == nil && v != "" && (newest == "" || versionLess(newest, v)) {
			newest = v
		}
	}
	return newest
}
