package server

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"wpgo/internal/webbuilder"
)

// The header and footer of an imported design reach the site's other pages with CSS that matches
// only their own markup; on the design's pages the CSS loads as it is.
func TestWBDesignScope(t *testing.T) {
	srv, base, c := wbtfStart(t)
	admin := newWBRClient(t, c, base)
	wbsKit(t, admin, "acme", map[string]string{"css/site.css": `@import "more.css";html{font-size:62.5%}body{color:#fff;background:#111}header{position:sticky}.grid{display:grid;gap:2rem;background:url(../a.png)}`, "css/more.css": `h1{color:red}`})
	link := `<link rel="stylesheet" href="/wp-content/uploads/web-builder/kits/acme/css/site.css">`
	hdr := wbtfTemplate(t, srv, webbuilder.TemplateHeader, "Design header", []string{"include/general"}, "", "", "", nil)
	ftr := wbtfTemplate(t, srv, webbuilder.TemplateFooter, "Design footer", []string{"include/general"}, "", "", "", nil)
	wbscCode(t, srv, hdr.ID, `<header class="grid">D-HEADER</header>`, link+`<style>nav a{color:blue}</style>`, "acme")
	wbscCode(t, srv, ftr.ID, `<footer>D-FOOTER</footer>`, link, "acme")
	wbtfPage(t, srv, "page", "Built", `<section><h1>BUILT-MARK</h1></section>`, "", "")
	own := wbtfPost(t, srv, "page", "Own", "x", 0)
	wbscCode(t, srv, own.ID, `<main><h1>OWN-MARK</h1></main>`, link, "acme")
	other := wbtfPost(t, srv, "page", "Other", "x", 0)
	wbscCode(t, srv, other.ID, `<main><h1>OTHER-MARK</h1></main>`, `<style>h1{color:green}</style>`, "")
	about := wbtfPost(t, srv, "page", "About Us", "<p>About body.</p>", 0)

	h, f := "p"+itoa64(hdr.ID), "p"+itoa64(ftr.ID)
	sheet := regexp.MustCompile(`href="(/wp-content/uploads/web-builder/kits/acme/css/site\.css[^"]*)"`)
	scoped := ""
	for what, p := range map[string]string{"builder page": "/built/", "post": "/" + about.Slug + "/", "search": "/?s=about", "404": "/no-such-page/", "another design": "/other/"} {
		_, body := wbtfGet(t, base+p)
		wbtfWant(t, what, body, `<div data-wb-design="`+h+` acme"><header class="grid">D-HEADER</header></div>`, `<div data-wb-design="`+f+` acme"><footer>D-FOOTER</footer></div>`,
			`nav a:where(:is([data-wb-design~="`+h+`"],`)
		m := sheet.FindAllStringSubmatch(body, -1)
		if len(m) != 1 || !strings.HasSuffix(m[0][1], "&amp;wb-scope=1") {
			t.Errorf("%s: design stylesheets %v", what, m)
		} else {
			scoped = strings.ReplaceAll(m[0][1], "&amp;", "&")
		}
	}
	_, body := wbtfGet(t, base+"/other/")
	wbtfWant(t, "another design", body, `<style>h1:where(:not(.wb-part,.wb-part *,.wb-popup,.wb-popup *,[data-wb-design],[data-wb-design] *)){color:green;}</style>`)
	_, body = wbtfGet(t, base+"/own/")
	if m := sheet.FindAllStringSubmatch(body, -1); len(m) != 1 || strings.Contains(m[0][1], "wb-scope") || strings.Contains(body, "data-wb-design") {
		t.Errorf("the design's own page: %v", m)
	}

	// The design's page between a header and a footer of the builder: its rules pass them by.
	if _, err := srv.store.Pool.Exec(t.Context(), `UPDATE posts SET status = 'draft' WHERE id = $1 OR id = $2`, hdr.ID, ftr.ID); err != nil {
		t.Fatal(err)
	}
	wbtfTemplate(t, srv, webbuilder.TemplateHeader, "Built header", []string{"include/general"}, wbtfHeader, "", "", nil)
	_, body = wbtfGet(t, base+"/own/")
	m := sheet.FindStringSubmatch(body)
	if m == nil || !strings.HasSuffix(m[1], "wb-scope=page") {
		t.Fatalf("the design's page under a builder header: %v", m)
	}
	page := bodyOf(anonGet(t, base+strings.ReplaceAll(m[1], "&amp;", "&")))
	wbtfWant(t, "page scope", page, "html{font-size:62.5%;}body{color:#fff;background:#111;}header:where(:not(.wb-part,", `@import "more.css?wb-scope=page";`)

	r := anonGet(t, base+scoped)
	css := bodyOf(r)
	if r.StatusCode != http.StatusOK || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/css") || !strings.Contains(r.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("scoped file: %d %v", r.StatusCode, r.Header)
	}
	const g = `:where(:is([data-wb-design~="acme"],[data-wb-design~="acme"] *):not(#content.site-main,#content.site-main *))`
	wbtfWant(t, "scoped file", css, `@import "more.css?wb-scope=1";`, "header"+g+"{position:sticky;}", ".grid"+g+"{", "url(../a.png)", "--wb-code-rem:calc(62.5*.01rem)")
	if regexp.MustCompile(`(^|[;}])(html|body|header|\.grid)[{,]`).MatchString(css) {
		t.Errorf("a rule for the whole page is left: %s", css)
	}
	if raw := bodyOf(anonGet(t, base+strings.TrimSuffix(scoped, "&wb-scope=1"))); !strings.HasPrefix(raw, `@import "more.css";html{`) {
		t.Errorf("the file itself changed: %s", raw)
	}
	for _, bad := range []string{"/wp-content/uploads/web-builder/kits/acme/css/nope.css?wb-scope=1", "/wp-content/uploads/web-builder/kits/acme/..%2f..%2f..%2fx.css?wb-scope=1"} {
		if r := anonGet(t, base+bad); r.StatusCode == http.StatusOK {
			t.Errorf("%s: %d", bad, r.StatusCode)
		}
	}
}

// Header and footer that share the design's outer wrapper: the page stays inside it, in one named
// element that no rule of the design reaches through to the page's own content.
func TestWBDesignScopeShell(t *testing.T) {
	srv := &Server{}
	h := &wbDesignPart{key: "p1", head: `<style>.app{color:red}</style>`, html: `<div class="app"><header>H</header>`, info: &webbuilder.CodeDocInfo{BodyAttrs: `class="dark" data-x="1"`}}
	f := &wbDesignPart{key: "p2", head: `<style>.app{color:red}</style>`, html: `<footer>F</footer></div>`}
	srv.wbScopeDesigns("", false, true, h, f)
	if want := `<div data-wb-design="p1 p2" data-wb-design-shell class="dark"><div class="app"><header>H</header>`; h.html != want {
		t.Errorf("header %s", h.html)
	}
	if !strings.Contains(h.head, "line-height:normal") {
		t.Errorf("no text reset: %s", h.head)
	}
	for head, want := range map[string]bool{`<script src="https://cdn.tailwindcss.com"></script>`: true, `<link href="//cdn.example.com/b.css" rel="stylesheet">`: true,
		`<link rel="preconnect" href="https://fonts.googleapis.com"><script src="/wp-content/uploads/x.js"></script>`: false} {
		if wbOutsideCSS(head) != want {
			t.Errorf("outside CSS in %s: %v", head, !want)
		}
	}
	if f.html != `<footer>F</footer></div></div>` {
		t.Errorf("footer %s", f.html)
	}
	// The page itself is made of the design's markup in the same wrapper: nothing changes.
	h = &wbDesignPart{key: "p1", head: `<style>a{}</style>`, html: "<header>"}
	srv.wbScopeDesigns(`<style>b{}</style>`, true, true, h, nil)
	if h.names != "" || h.html != "<header>" || h.head != `<style>a{}</style>` {
		t.Errorf("one design: %+v", h)
	}
}
