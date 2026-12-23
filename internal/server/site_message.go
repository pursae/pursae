package server

import (
	"context"
	"html"
	"net/http"
	"strings"

	"wpgo/internal/i18n"
)

// siteMessage answers with a short page of its own, in the site's language, where the theme cannot or
// should not run: the firewall refuses a request before anything else, or an address is closed for legal
// reasons. text is one paragraph per element. Programs that do not ask for HTML get the text alone.
func (s *Server) siteMessage(w http.ResponseWriter, r *http.Request, status int, title string, text ...string) {
	ctx := r.Context()
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if !strings.Contains(r.Header.Get("Accept"), "text/html") {
		h.Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(status)
		var b strings.Builder
		b.WriteString(s.frontT(ctx, title) + "\n")
		for _, p := range text {
			b.WriteString(s.frontT(ctx, p) + "\n")
		}
		_, _ = w.Write([]byte(b.String()))
		return
	}
	locale := s.messageLocale(ctx)
	dir := ""
	if i18n.IsRTL(locale) {
		dir = ` dir="rtl"`
	}
	name := s.settings.String("blogname")
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="` + html.EscapeString(strings.ReplaceAll(locale, "_", "-")) + `"` + dir + `><head><meta charset="utf-8">` +
		`<meta name="viewport" content="width=device-width, initial-scale=1"><meta name="robots" content="noindex"><title>` + s.frontE(ctx, title))
	if name != "" {
		b.WriteString(" – " + html.EscapeString(name))
	}
	b.WriteString(`</title><style>:root{color-scheme:light dark}body{margin:0;min-height:100vh;display:grid;place-items:center;background:Canvas;color:CanvasText;` +
		`font:16px/1.6 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}main{max-width:34rem;padding:2rem}h1{font-size:1.6rem;line-height:1.25;margin:0 0 1rem}` +
		`p{margin:0 0 1rem}a{color:LinkText}</style></head><body><main><h1>` + s.frontE(ctx, title) + `</h1>`)
	for _, p := range text {
		b.WriteString(`<p>` + s.frontE(ctx, p) + `</p>`)
	}
	b.WriteString(`<p><a href="` + html.EscapeString(s.links(ctx).HomeURL("/")) + `">` + s.frontE(ctx, "Go to the home page") + `</a></p></main></body></html>`)
	h.Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(b.String()))
	}
}

// messageLocale is the visitor's language on a multilingual site, else the site's.
func (s *Server) messageLocale(ctx context.Context) string {
	if l := s.pllCurrent(ctx); l != nil && l.Locale != "" {
		return l.Locale
	}
	if l := s.siteLocale(); l != "" {
		return l
	}
	return "en_US"
}
