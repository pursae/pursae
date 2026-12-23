package server

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"wpgo/internal/webbuilder"
)

// wbscCode publishes post id as one code section: an imported design's markup and head.
func wbscCode(t *testing.T, srv *Server, id int64, markup, head, kit string) {
	t.Helper()
	doc, err := json.Marshal(map[string]any{"site": map[string]any{}, "sections": []any{map[string]any{"id": "c1", "kind": "code", "name": "Code",
		"content": map[string]any{"html": markup, "head": head, "kit": kit}, "items": []any{}, "style": map[string]any{}}}})
	if err != nil {
		t.Fatal(err)
	}
	wbtfPublish(t, srv, id, "", string(doc), "", nil)
	list, only := webbuilder.CodeSections(doc)
	html := webbuilder.FillCode(`<div class="wb-page" data-wb-root data-wb-post="`+itoa64(id)+`"><section data-wb-code="c1"></section></div>`, list, only)
	if !webbuilder.IsCodePage(html) {
		t.Fatalf("not a code page: %s", html)
	}
	if _, err := srv.store.Pool.Exec(t.Context(), `UPDATE web_builder_docs SET html = $2 WHERE post_id = $1`, id, html); err != nil {
		t.Fatal(err)
	}
	srv.wbTemplatesChanged(t.Context())
}

var wbscSiteRE = regexp.MustCompile(`id='web-builder-css' href='[^']*/wp-content/web-builder/site/([^']+)'`)

func wbscSiteCSS(body string) string {
	if m := wbscSiteRE.FindStringSubmatch(body); m != nil {
		return m[1]
	}
	return ""
}

// The builder's reset reaches the whole page only when the whole page is builder markup: beside a
// Theme Builder header, footer or popup a post, a form or an imported design keeps its own look.
func TestWBPartsStylesheet(t *testing.T) {
	srv, base, _ := wbtfStart(t)
	site, err := srv.wbSiteAssets()
	if err != nil || site.CSS == "" {
		t.Fatalf("site stylesheet: %v", err)
	}
	parts := srv.wbPartsCSS(site.CSS)
	if parts == site.CSS || !wbHashedName.MatchString(parts) {
		t.Fatalf("scoped name: %q", parts)
	}
	about := wbtfPost(t, srv, "page", "About Us", "<p>About body.</p>", 0)
	built := wbtfPage(t, srv, "page", "Built", `<section><h1>BUILT-MARK</h1></section>`, "", "")
	canvas := wbtfPage(t, srv, "page", "Canvas", `<section><h1>CANVAS-MARK</h1></section>`, "", `{"layout":"canvas"}`)
	code := wbtfPost(t, srv, "page", "Design", "x", 0)
	wbscCode(t, srv, code.ID, `<main><h1>DESIGN-MARK</h1></main>`, `<style>h1{color:red}</style>`, "")
	check := func(what, path, want string) {
		t.Helper()
		_, body := wbtfGet(t, base+path)
		if got := wbscSiteCSS(body); got != want {
			t.Errorf("%s: site stylesheet %q, want %q", what, got, want)
		}
	}
	check("no parts", "/about-us/", "")
	check("builder page, theme header", "/"+built.Slug+"/", parts)
	check("canvas", "/"+canvas.Slug+"/", site.CSS)
	check("design", "/design/", "")

	hdr := wbtfTemplate(t, srv, webbuilder.TemplateHeader, "Site header", []string{"include/general"}, wbtfHeader, "", "", nil)
	check("builder page, one part", "/"+built.Slug+"/", parts)
	wbtfTemplate(t, srv, webbuilder.TemplateFooter, "Site footer", []string{"include/general"}, wbtfFooter, "", "", nil)
	check("builder page", "/"+built.Slug+"/", site.CSS)
	for what, path := range map[string]string{"page": "/" + about.Slug + "/", "home": "/", "search": "/?s=about", "404": "/no-such-page/"} {
		check(what, path, parts)
	}
	check("design between parts", "/design/", parts)
	wbscCode(t, srv, hdr.ID, `<header>CODE-HEADER</header>`, "", "")
	check("builder page, design header", "/"+built.Slug+"/", parts)

	// A popup on an imported design and on another theme brings only its own styles.
	if _, err := srv.store.Pool.Exec(t.Context(), `UPDATE posts SET status = 'draft' WHERE type = $1`, webbuilder.TemplatePostType); err != nil {
		t.Fatal(err)
	}
	wbtfTemplate(t, srv, webbuilder.TemplatePopup, "Offer", []string{"include/general"}, `<h2>POPUP-MARK</h2>`, "", "", nil)
	check("popup on a design", "/design/", parts)
	check("popup on a page", "/"+about.Slug+"/", parts)
	if err := srv.switchTheme(t.Context(), "twentytwentyfive"); err != nil {
		t.Fatal(err)
	}
	check("other theme: popup on a page", "/"+about.Slug+"/", parts)
	check("other theme: popup on a design", "/design/", parts)
	check("other theme: popup on a builder page", "/"+built.Slug+"/", site.CSS)

	// The copy itself: served like the bundle's hashed files, with no rule for every heading.
	r := anonGet(t, base+webbuilder.SiteAssetsPath+parts)
	css := bodyOf(r)
	if r.StatusCode != http.StatusOK || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/css") || r.Header.Get("Cache-Control") != wbImmutable {
		t.Errorf("scoped file: %d %q %q", r.StatusCode, r.Header.Get("Content-Type"), r.Header.Get("Cache-Control"))
	}
	wbtfWant(t, "scoped file", css, "h1:where(.wb-page,", "@layer utilities{")
	if m := regexp.MustCompile(`[,{}](h1|button|input|\*|html|body|:root)[,{]`).FindString(css); m != "" {
		t.Errorf("a rule for the whole page is left: %q", m)
	}
	if r := anonGet(t, base+webbuilder.SiteAssetsPath+"wb-parts.00000000.css"); r.StatusCode != http.StatusNotFound {
		t.Errorf("another version's name: %d", r.StatusCode)
	}
}

// The theme's own content between builder parts: a readable column, separated post meta, a search
// form on one line.
func TestWBHelloContentStyles(t *testing.T) {
	b, err := os.ReadFile("../../web/themes/hello-pursae/assets/style.css")
	if err != nil {
		t.Fatal(err)
	}
	wbtfWant(t, "style.css", string(b), "Version: "+wbHelloVersion+"\n", `.entry-footer>span:not(:last-child):after{content:`, ".search-form{display:flex",
		".site-main:not(.wb-main-part){max-width:840px")
}
