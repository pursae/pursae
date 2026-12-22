package server

import (
	"html"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/webbuilder"
)

// Web Builder › Theme Library: the ready-made themes of the Pursae Manager, importable from the admin
// as well as from the editor. The gallery is the editor's own (builder/host/theme-library.ts): the
// browser draws and publishes each imported template (contract §4), so the screen loads the editor
// bundle in "library mode". The bundle's stylesheet is a full-page reset, so it never touches the
// admin page: the admin screen holds an iframe and the iframe is a bare document of its own.

const wbLibraryPageSlug = "web-builder-library"

// wbLibraryURL is Web Builder › Theme Library (site-relative).
func wbLibraryURL() string { return "/wp-admin/themes?page=" + wbLibraryPageSlug }

// wbLibraryPage runs the Theme Library screen when the Themes request asks for it
// (themes?page=web-builder-library; themesScreen calls it).
func (s *Server) wbLibraryPage(c *gin.Context) bool {
	if c.Query("page") != wbLibraryPageSlug {
		return false
	}
	u := currentUser(c)
	if !s.wbOn() || u == nil || !u.Can(webbuilder.TemplateCap, nil) {
		s.wbTBDeny(c)
		return true
	}
	if c.Query("media") != "" {
		s.wbThemePreviewMedia(c)
		return true
	}
	if c.Query("frame") == "1" {
		s.wbLibraryFrame(c)
		return true
	}
	s.adminPage(c, "themes?page="+wbLibraryPageSlug, "Theme Library", "appearance_page_"+wbLibraryPageSlug,
		"admin/web-builder-library", map[string]any{"FrameURL": wbLibraryURL() + "&frame=1"})
	return true
}

// wbLibraryBoot is the small window.__WEB_BUILDER__ of the library frame: no document, only what the
// REST client and the renderer check need.
type wbLibraryBoot struct {
	APIVersion      int                  `json:"apiVersion"`
	RendererVersion int                  `json:"rendererVersion"`
	REST            webbuilder.BootREST  `json:"rest"`
	Links           webbuilder.BootLinks `json:"links"`
	Locale          string               `json:"locale"`
	// Blank is the gallery's first card, "Start from a blank design" (webbuilder_start.go wbStartBlank),
	// with its texts in the user's language (the bundle's own catalog is English and Turkish only).
	Blank *wbLibraryBlank `json:"blank,omitempty"`
}

// wbLibraryBlank is the library frame's "Start from a blank design" card.
type wbLibraryBlank struct {
	URL    string `json:"url"`
	Title  string `json:"title"`
	Text   string `json:"text"`
	Button string `json:"button"`
}

// wbLibraryFrame writes the bare document the admin screen embeds.
func (s *Server) wbLibraryFrame(c *gin.Context) {
	s.wbBundleFrame(c, "__WEB_BUILDER_LIBRARY__", "Theme Library")
}

// wbBundleFrame writes a bare document that loads the editor bundle in a screen mode: the page sets
// window.<flag> and ./editor-entry loads that screen instead of the editor (Theme Library,
// regenerate).
func (s *Server) wbBundleFrame(c *gin.Context, flag, title string) {
	c.Header("Cache-Control", "no-cache, no-store, must-revalidate, max-age=0")
	m, err := s.wbManifest()
	if err == nil {
		var prefix string
		var entry webbuilder.ManifestEntry
		if prefix, entry, err = wbEditorBundle(m); err == nil {
			lb := s.links(c)
			boot := wbLibraryBoot{
				APIVersion: webbuilder.APIVersion, RendererVersion: webbuilder.RendererVersion,
				REST:   webbuilder.BootREST{Root: lb.HomeURL("/wp-json/"), Namespace: webbuilder.RESTNamespace, Nonce: s.nonce(c, "wp_rest")},
				Links:  webbuilder.BootLinks{Site: strings.TrimRight(lb.HomeURL("/"), "/")},
				Locale: s.userLocale(c),
			}
			if flag == "__WEB_BUILDER_LIBRARY__" {
				boot.Blank = &wbLibraryBlank{URL: s.wbStartBlankURL(c), Title: s.__(c, "Start from a blank design"),
					Text: s.__(c, "An empty page without a theme. Build it yourself, block by block."), Button: s.__(c, "Start blank")}
			}
			lang := strings.ReplaceAll(boot.Locale, "_", "-")
			c.Data(http.StatusOK, "text/html; charset=UTF-8", []byte(wbLibraryHTML(lang, s.links(c).HomeURL(prefix), entry, wbScriptJSON(boot), flag, title)))
			return
		}
	}
	c.String(http.StatusInternalServerError, "Pursae Web Builder is not built: "+err.Error())
}

// wbLibraryHTML is the library frame document. Links leave the frame (<base target="_top">).
func wbLibraryHTML(lang, base string, entry webbuilder.ManifestEntry, boot, flag, title string) string {
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"" + html.EscapeString(lang) + "\" dir=\"ltr\">\n<head>\n")
	b.WriteString("<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString("<meta name=\"robots\" content=\"noindex, nofollow\">\n<base target=\"_top\">\n<title>" + html.EscapeString(title) + "</title>\n")
	for _, css := range entry.CSS {
		b.WriteString("<link rel=\"stylesheet\" href=\"" + html.EscapeString(base+css) + "\">\n")
	}
	if flag == "__WEB_BUILDER_LIBRARY__" {
		b.WriteString("<style>" + wbLibraryFrameCSS + "</style>\n")
		b.WriteString("<script" + cspNonceAttr() + ">" + wbLibraryFrameJS + "</script>\n")
	}
	b.WriteString("</head>\n<body>\n<div id=\"root\"></div>\n<noscript>Pursae Web Builder needs JavaScript.</noscript>\n")
	b.WriteString("<script" + cspNonceAttr() + ">window." + flag + " = true; window." + webbuilder.BootGlobal + " = " + boot + ";</script>\n")
	b.WriteString("<script" + cspNonceAttr() + " type=\"module\" src=\"" + html.EscapeString(base+entry.JS) + "\"></script>\n")
	b.WriteString("</body>\n</html>\n")
	return b.String()
}

// wbLibraryFrameCSS fits the library frame into the admin page around it. The admin screen already has
// the title and the description, so the gallery's own list header is left out (a chosen theme keeps
// its header: it carries the theme's name). Under Pursae Modern in light mode the gallery takes the
// page's light surface: the editor bundle draws with Tailwind colour variables, remapped here.
const wbLibraryFrameCSS = `[role=region]>header:has(>p){display:none}
html.pm-light{color-scheme:light;--color-ink-950:#f6f6f6;--color-ink-900:#fff;--color-ink-850:#fff;--color-ink-800:#f4f4f4;
--color-ink-700:#e3e3e3;--color-ink-600:#d4d4d4;--color-ink-500:#6b6b6b;--color-ink-400:#5c5c5c;--color-ink-300:#454545;
--color-ink-200:#2a2a2a;--color-ink-100:#151515}
html.pm-light body{background:#fff}
html.pm-light :is(.border-white\/10,.border-white\/15){border-color:#e3e3e3}
html.pm-light .hover\:bg-white\/5:hover{background:#f4f4f4}
html.pm-light .hover\:text-white:hover{color:#151515}
html.pm-light .text-emerald-300{color:#157a3c}html.pm-light .text-amber-200{color:#7a5200}html.pm-light .text-red-300{color:#b3261e}`

// wbLibraryFrameJS follows the admin page's colour scheme (Pursae Modern's content-dark class) live.
const wbLibraryFrameJS = `(function(){try{var p=parent.document,h=p.documentElement;if(!p.body||!p.body.classList.contains("admin-theme-pursae-modern"))return;
function sync(){document.documentElement.classList.toggle("pm-light",!h.classList.contains("pm-content-dark"))}sync();
new MutationObserver(sync).observe(h,{attributes:true,attributeFilter:["class"]})}catch(e){}})();`
