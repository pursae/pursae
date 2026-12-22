package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
)

// Conditional visibility: post.match compares a custom field of the post with data-wb-match.
func TestWBConditionalVisibility(t *testing.T) {
	srv, base, admin := wbtfStart(t)
	ctx := context.Background()
	acfgoActivate(t, admin, base)
	acfgoSaveGroupForm(t, admin, base, 0, acfgoTestGroup())
	p := &store.Post{Type: "post", Title: "W", Status: "publish", AuthorID: 1, Meta: map[string]any{
		"subtitle": "With Garden", "_subtitle": "field_subtitle", "price": "120", "_price": "field_price",
		"featured": "0", "_featured": "field_featured", "secret": "x"}}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	r := &wbSlotResolver{env: &wbSlotEnv{s: srv, ctx: ctx, v: &siteView{}}, post: &wbSlotPost{p: p}}
	for match, want := range map[string]bool{
		"subtitle|set": true, "subtitle|empty": false, "subtitle|is:with garden": true, "subtitle|has:pool": false,
		"price|gt:100": true, "price|lt:100": false, "featured|set": false, "featured|is:0": true,
		"secret|set": false, "secret|empty": true, "subtitle|run:x": false,
	} {
		f, m, _ := strings.Cut(match, "|")
		out := wbExec(t, `<div data-wb-if="post.match" data-wb-field="`+f+`" data-wb-match="`+m+`">shown</div>`, r)
		if got := strings.Contains(out, "shown"); got != want {
			t.Errorf("%s: shown = %v", match, got)
		}
	}
}

// A public custom taxonomy has archives at /<slug>/<term>/, with paging, and a page keeps its address.
func TestCustomTaxonomyArchives(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base, ctx := ts.URL, context.Background()
	adminID := installFrontSite(t, base, c, srv)
	anon := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	acfgoActivate(t, c, base)
	if err := srv.settings.Set(ctx, map[string]any{"permalink_structure": "/%postname%/", "posts_per_page": 1}); err != nil {
		t.Fatal(err)
	}
	for _, d := range []map[string]any{
		{"title": "Genres", "taxonomy": "genre", "public": true, "hierarchical": true, "object_type": []any{"post"},
			"rewrite": map[string]any{"slug": "music"}, "labels": map[string]any{"name": "Genres", "singular_name": "Genre"}},
		{"title": "Moods", "taxonomy": "mood", "public": false, "object_type": []any{"post"}, "labels": map[string]any{"name": "Moods"}},
	} {
		if err := srv.acfgoSaveObject(ctx, acfgoTaxType, d); err != nil {
			t.Fatal(err)
		}
	}
	term := func(tax, slug string) *store.Term {
		x := &store.Term{Taxonomy: tax, Name: strings.ToUpper(slug), Slug: slug}
		if err := srv.store.InsertTerm(ctx, x); err != nil {
			t.Fatal(err)
		}
		return x
	}
	jazz, taken, sad := term("genre", "jazz"), term("genre", "taken"), term("mood", "sad")
	for _, title := range []string{"Kind of Blue", "Blue Train"} {
		p := mustInsertPost(t, srv, &store.Post{Type: "post", Title: title, Slug: strings.ReplaceAll(strings.ToLower(title), " ", "-"), AuthorID: adminID})
		if err := srv.store.SetPostTerms(ctx, p.ID, "genre", []int64{jazz.ID}); err != nil {
			t.Fatal(err)
		}
	}
	music := mustInsertPost(t, srv, &store.Post{Type: "page", Title: "Music", Slug: "music", AuthorID: adminID})
	mustInsertPost(t, srv, &store.Post{Type: "page", Title: "Own page", Slug: "taken", ParentID: music.ID, AuthorID: adminID})
	_ = taken

	lb := srv.links(ctx)
	if got := lb.TermLink(jazz); got != base+"/music/jazz/" {
		t.Fatalf("term link = %s", got)
	}
	if got := lb.TermLink(sad); !strings.Contains(got, "?taxonomy=mood") {
		t.Errorf("a private taxonomy got %s", got)
	}
	for path, want := range map[string]string{"/music/jazz/": "JAZZ", "/music/jazz/page/2/": "JAZZ", "/music/taken/": "Own page"} {
		if code, body, _ := get(t, anon, base+path); code != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("%s: %d", path, code)
		}
	}
	for _, path := range []string{"/music/nope/", "/mood/sad/"} {
		if code, _, _ := get(t, anon, base+path); code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, code)
		}
	}
	if f := wbFactsOf(&siteQuery{Kind: "taxonomy", Term: jazz}); f.Taxonomy != "genre" || f.TermID != jazz.ID {
		t.Errorf("display condition facts = %+v", f)
	}

	// Breadcrumbs widget: home, then the term, which is the current page.
	r := &wbSlotResolver{env: &wbSlotEnv{s: srv, ctx: ctx, v: &siteView{Q: &siteQuery{Kind: "taxonomy", Term: jazz}}}}
	r.env.c, _ = gin.CreateTestContext(httptest.NewRecorder())
	r.env.c.Request = httptest.NewRequest(http.MethodGet, "/music/jazz/", nil)
	out := wbExec(t, `<nav data-wb-slot="site.breadcrumbs" data-wb-sep="&gt;"></nav>`, r)
	if !strings.Contains(out, `<span aria-current="page">JAZZ</span>`) || !strings.Contains(out, `<span aria-hidden="true">&gt;</span>`) {
		t.Errorf("breadcrumbs = %s", out)
	}
}
