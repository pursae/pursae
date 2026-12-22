package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// wbpPublish publishes html as template tp's design (a republish when it has one).
func wbpPublish(t *testing.T, srv *Server, tp *store.WBTemplate, html string) {
	t.Helper()
	ctx := context.Background()
	wb := srv.store.WebBuilder()
	rev, _ := wb.DocRev(ctx, tp.ID)
	d := &store.WebBuilderDoc{PostID: tp.ID, Page: []byte(`{"title":"Home"}`), Fonts: []byte(`[]`), Features: []string{}, Renderer: webbuilder.RendererVersion,
		Doc: []byte(`{"sections":[]}`), HTML: html}
	if err := wb.PublishDoc(ctx, d, rev); err != nil {
		t.Fatal(err)
	}
	srv.wbTemplatesChanged(ctx)
}

// The default front page: shown while the home page has no design (admin and visitor versions),
// gone once a design is published, back when an empty canvas is published.
func TestWBPlaceholder(t *testing.T) {
	srv, base, admin := wbrStart(t)
	ctx := context.Background()
	if err := srv.settings.Set(ctx, map[string]any{"wpgo_cache_enabled": true, "blogname": "Placeholder Site"}); err != nil {
		t.Fatal(err)
	}
	srv.configureCache()
	srv.wbSwitchToHello(ctx) // as activation does
	srv.purgeAll(ctx)

	resp := anonGet(t, base+"/")
	body := bodyOf(resp)
	for _, want := range []string{"This site is getting ready", "We are building something new here. Please check back soon.", "Placeholder Site",
		`<meta name="robots" content="noindex">`, `href="https://pursae.com/">Pursae</a>`} {
		if !strings.Contains(body, want) {
			t.Errorf("visitor page lacks %q", want)
		}
	}
	if strings.Contains(body, "Set up my site") || strings.Contains(body, "web-builder-start") {
		t.Error("the visitor sees the admin steps")
	}
	if resp.Header.Get("X-Robots-Tag") != "noindex" || strings.Contains(resp.Header.Get("Cache-Control"), "no-store") {
		t.Errorf("visitor headers: robots %q cache %q", resp.Header.Get("X-Robots-Tag"), resp.Header.Get("Cache-Control"))
	}
	if strings.Contains(body, "<script") || strings.Contains(body, "http://") || strings.Contains(body, `src="https://`) {
		t.Error("the page loads or runs something")
	}
	if h := anonGet(t, base+"/").Header.Get("X-WPGo-Cache"); h != "hit" {
		t.Errorf("visitor page not cached: %q", h)
	}

	code, body, _ := get(t, admin.c, base+"/")
	if code != http.StatusOK || !strings.Contains(body, "Pursae Web Builder is installed") || !strings.Contains(body, `href="`+wbStartURL()+`"`) ||
		!strings.Contains(body, "Go to the dashboard") || strings.Contains(body, "This site is getting ready") {
		t.Fatalf("admin page: %d %.300s", code, body)
	}
	req, _ := http.NewRequest(http.MethodGet, base+"/", nil)
	if r, err := admin.c.Do(req); err == nil {
		if !strings.Contains(r.Header.Get("Cache-Control"), "no-store") {
			t.Errorf("admin version cacheable: %q", r.Header.Get("Cache-Control"))
		}
		r.Body.Close()
	}
	// A subscriber is a visitor here.
	sub := wbrUser(t, srv, base, "wbpsub", "subscriber")
	if _, b, _ := get(t, sub.c, base+"/"); !strings.Contains(b, "This site is getting ready") {
		t.Error("a subscriber does not see the visitor page")
	}

	// A published front page design replaces it.
	tp, err := srv.store.WebBuilder().CreateTemplate(ctx, store.NewWBTemplate{Type: webbuilder.TemplateFrontPage, Title: "Home", AuthorID: 1})
	if err != nil {
		t.Fatal(err)
	}
	wbpPublish(t, srv, tp, `<div class="wb-page"><section id="s1"><h1>Welcome to my bakery</h1></section></div>`)
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE posts SET status = 'publish' WHERE id = $1`, tp.ID); err != nil {
		t.Fatal(err)
	}
	srv.wbTemplatesChanged(ctx)
	if b := bodyOf(anonGet(t, base+"/")); strings.Contains(b, "This site is getting ready") || !strings.Contains(b, "Welcome to my bakery") {
		t.Errorf("a designed home page still shows the placeholder: %.300s", b)
	}
	// An empty canvas brings it back.
	wbpPublish(t, srv, tp, `<div class="wb-page"><section id="s1"><div class="sf">&nbsp;</div></section></div>`)
	if b := bodyOf(anonGet(t, base+"/")); !strings.Contains(b, "This site is getting ready") {
		t.Error("an empty published canvas does not bring the placeholder back")
	}
	// A picture alone is a design.
	wbpPublish(t, srv, tp, `<div class="wb-page"><img src="/wp-content/uploads/a.png" alt=""></div>`)
	if b := bodyOf(anonGet(t, base+"/")); strings.Contains(b, "This site is getting ready") {
		t.Error("a design with only a picture counts as empty")
	}
}

// A site that already writes posts keeps them on its home page when Web Builder is turned on.
func TestWBPlaceholderBlog(t *testing.T) {
	srv, base, _ := wbrStart(t)
	ctx := context.Background()
	srv.wbSwitchToHello(ctx)
	srv.purgeAll(ctx)
	if b := bodyOf(anonGet(t, base+"/")); !strings.Contains(b, "This site is getting ready") {
		t.Fatal("a fresh site shows no placeholder")
	}
	wbrPost(t, srv, "post", "My Draft", "draft", 1)
	srv.purgeAll(ctx)
	if b := bodyOf(anonGet(t, base+"/")); !strings.Contains(b, "This site is getting ready") {
		t.Error("a draft counts as a post")
	}
	when := time.Now().Add(-time.Hour)
	p := &store.Post{Type: "post", Title: "Our first harvest", Slug: "our-first-harvest", Status: "publish", AuthorID: 1, Content: "<p>Olives</p>", PublishedAt: &when}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	srv.purgeAll(ctx)
	if b := bodyOf(anonGet(t, base+"/")); strings.Contains(b, "This site is getting ready") || !strings.Contains(b, "Our first harvest") {
		t.Errorf("the blog's home page is hidden: %.300s", b)
	}
}

// With Pursae Web Builder off the front page is the theme's, as before.
func TestWBPlaceholderBuilderOff(t *testing.T) {
	ts, c, _ := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	for _, cl := range []*http.Client{c, nil} {
		var body string
		if cl == nil {
			body = bodyOf(anonGet(t, ts.URL+"/"))
		} else {
			_, body, _ = get(t, cl, ts.URL+"/")
		}
		if strings.Contains(body, "wb-placeholder") || strings.Contains(body, "This site is getting ready") {
			t.Error("the placeholder shows with Web Builder off")
		}
	}
}

func TestWBEmptyHTML(t *testing.T) {
	for h, want := range map[string]bool{
		"":                                      true,
		`<div class="wb-page"></div>`:           true,
		"<section> &nbsp; <!-- x --></section>": true,
		"<style>.a{color:red}</style><div></div>": true,
		"<p>Hi</p>":                     false,
		`<svg viewBox="0 0 1 1"></svg>`: false,
		`<form><input></form>`:          false,
	} {
		if got := wbEmptyHTML(h); got != want {
			t.Errorf("wbEmptyHTML(%q) = %v", h, got)
		}
	}
}

// wbpFirstPost is the first published post's page (followed past its ?p= redirect): the theme's own
// markup on a site whose "/" is still the default front page.
func wbpFirstPost(t *testing.T, srv *Server, c *http.Client, base string) string {
	t.Helper()
	var id int64
	_ = srv.store.Pool.QueryRow(context.Background(), `SELECT id FROM posts WHERE type = 'post' AND status = 'publish' ORDER BY id LIMIT 1`).Scan(&id)
	u := base + "/?p=" + itoa64(id)
	for range 3 {
		code, body, loc := get(t, c, u)
		if code < 300 || code >= 400 {
			return body
		}
		if strings.HasPrefix(loc, "/") {
			loc = base + loc
		}
		u = loc
	}
	t.Fatalf("too many redirects for post %d", id)
	return ""
}

// wbpTrashReadyParts trashes the header and footer Web Builder activation published.
func wbpTrashReadyParts(t *testing.T, srv *Server) {
	t.Helper()
	ctx := context.Background()
	for _, typ := range []webbuilder.TemplateType{webbuilder.TemplateHeader, webbuilder.TemplateFooter} {
		list, _ := srv.store.WebBuilder().Templates(ctx, store.WBTemplateFilter{Type: typ})
		for _, tp := range list {
			if err := srv.store.TrashPost(ctx, tp.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	srv.wbTemplatesChanged(ctx)
}
