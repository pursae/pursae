package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// A redirect whose destination is the requested URL itself is skipped (no "too many redirects"):
// a slash fix "/about" → "/about/", "starts with /old" → "/old-new/", and a "redirect all 404s"
// target that is not found itself.
func TestSEOGoRedirectNeverLoops(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	seogoToggle(t, c, base, "activate")
	ctx := t.Context()
	for _, r := range []*seogoRedirectRow{
		{Source: "/hakkinda", Target: "/hakkinda/", MatchType: "exact"},
		{Source: "/eski", Target: "/eski-yeni/", MatchType: "start"},
	} {
		if err := srv.seogoAddRedirect(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"/hakkinda/", "/eski-yeni/"} {
		code, _, loc := get(t, c, base+p)
		if code == http.StatusMovedPermanently && strings.TrimSuffix(strings.TrimPrefix(loc, base), "/") == strings.TrimSuffix(p, "/") {
			t.Errorf("%s redirects to itself (%s)", p, loc)
		}
	}
	// The redirect still applies where it leads elsewhere.
	if code, _, loc := get(t, c, base+"/eski-sayfa/"); code != http.StatusMovedPermanently || !strings.HasSuffix(loc, "/eski-yeni/") {
		t.Errorf("start-match redirect: %d %s", code, loc)
	}
	o := srv.seogoOpts().clone()
	o.Redirect404 = "/kampanya-sayfasi/"
	_ = srv.seogoSave(ctx, o)
	if code, _, loc := get(t, c, base+"/yok-boyle-bir-sayfa/"); code != http.StatusMovedPermanently || loc != "/kampanya-sayfasi/" {
		t.Errorf("404 fallback: %d %s", code, loc)
	}
	if code, _, loc := get(t, c, base+"/kampanya-sayfasi/"); code != http.StatusNotFound {
		t.Errorf("the missing 404 fallback page: %d %s, want a plain 404", code, loc)
	}
}

// A redirect added for a page in the page cache applies at once.
func TestSEOGoRedirectPurgesCache(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	seogoToggle(t, c, base, "activate")
	ctx := t.Context()
	if err := srv.settings.Set(ctx, map[string]any{"wpgo_cache_enabled": true}); err != nil {
		t.Fatal(err)
	}
	srv.configureCache()
	if code, body := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/pages", `{"title":"Eski","slug":"eski-sayfa","status":"publish","content":"<p>x</p>"}`); code != http.StatusCreated {
		t.Fatalf("page: %d %s", code, body)
	}
	anonGet(t, base+"/eski-sayfa/")
	if r := anonGet(t, base+"/eski-sayfa/"); r.Header.Get("X-WPGo-Cache") != "hit" {
		t.Fatalf("page not cached: %q", r.Header.Get("X-WPGo-Cache"))
	}
	if err := srv.seogoAddRedirect(ctx, &seogoRedirectRow{Source: "/eski-sayfa/", Target: "/yeni-sayfa/"}); err != nil {
		t.Fatal(err)
	}
	if r := anonGet(t, base+"/eski-sayfa/"); r.StatusCode != http.StatusMovedPermanently {
		t.Errorf("after adding the redirect: %d (cache %q)", r.StatusCode, r.Header.Get("X-WPGo-Cache"))
	}
}

// The automatic slug-change redirect is not written again over a post that has taken the old address.
func TestSEOGoAutoRedirectKeepsNewPostAtOldAddress(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	seogoToggle(t, c, base, "activate")
	ctx := t.Context()
	create := func(body string) int64 {
		code, out := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/posts", body)
		if code != http.StatusCreated {
			t.Fatalf("create: %d %s", code, out)
		}
		var p struct {
			ID   int64  `json:"id"`
			Link string `json:"link"`
		}
		_ = json.Unmarshal([]byte(out), &p)
		return p.ID
	}
	a := create(`{"title":"Kampanya","slug":"kampanya","status":"publish","content":"<p>a</p>"}`)
	if code, out := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/posts/"+itoa64(a), `{"slug":"kampanya-2025"}`); code != http.StatusOK {
		t.Fatalf("rename: %d %s", code, out)
	}
	pa, _ := srv.store.GetPost(ctx, a)
	old := *pa
	old.Slug = "kampanya"
	oldPath := strings.TrimPrefix(srv.seogoPostLoc(ctx, srv.links(ctx), &old), base)
	if code, _, _ := get(t, c, base+oldPath); code != http.StatusMovedPermanently {
		t.Fatalf("the old address of A is not redirected: %d", code)
	}
	b := create(`{"title":"Yeni kampanya","slug":"kampanya","status":"publish","content":"<p>b</p>"}`)
	pb, _ := srv.store.GetPost(ctx, b)
	if pb.Slug != "kampanya" {
		t.Skipf("the new post got slug %q", pb.Slug)
	}
	bPath := strings.TrimPrefix(srv.seogoPostLoc(ctx, srv.links(ctx), pb), base)
	if code, _, _ := get(t, c, base+bPath); code != http.StatusOK {
		t.Fatalf("B at the old address: %d", code)
	}
	// A is saved again: the redirect must not come back over B.
	if code, out := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/posts/"+itoa64(a), `{"content":"<p>fixed</p>"}`); code != http.StatusOK {
		t.Fatalf("update A: %d %s", code, out)
	}
	if code, _, loc := get(t, c, base+bPath); code != http.StatusOK {
		t.Errorf("after A was saved again, B's address answers %d %s", code, loc)
	}
}

// A parent category whose posts sit only in a subcategory is not "empty": indexable and in the sitemaps.
func TestSEOGoParentCategoryIndexed(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	seogoToggle(t, c, base, "activate")
	ctx := context.Background()
	parent := &store.Term{Name: "Giyim", Slug: "giyim", Taxonomy: "category"}
	if err := srv.store.InsertTerm(ctx, parent); err != nil {
		t.Fatal(err)
	}
	child := &store.Term{Name: "Tisort", Slug: "tisort", Taxonomy: "category", ParentID: parent.ID}
	if err := srv.store.InsertTerm(ctx, child); err != nil {
		t.Fatal(err)
	}
	empty := &store.Term{Name: "Bos", Slug: "bos", Taxonomy: "category"}
	if err := srv.store.InsertTerm(ctx, empty); err != nil {
		t.Fatal(err)
	}
	code, out := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/posts", `{"title":"Shirt","status":"publish","content":"<p>x</p>","categories":[`+itoa64(child.ID)+`]}`)
	if code != http.StatusCreated {
		t.Fatalf("post: %d %s", code, out)
	}
	parentURL := srv.seogoTermLoc(ctx, parent)
	_, page, _ := get(t, c, parentURL)
	if strings.Contains(page, `content="noindex`) {
		t.Error("the parent category is noindex")
	}
	_, page, _ = get(t, c, srv.seogoTermLoc(ctx, empty))
	if !strings.Contains(page, `content="noindex`) {
		t.Error("a really empty category is indexable")
	}
	_, sm, _ := get(t, c, base+"/category-sitemap.xml")
	if locs, _ := seogoSitemapLocs(t, sm); !containsLoc(locs, parentURL) || containsLoc(locs, srv.seogoTermLoc(ctx, empty)) {
		t.Errorf("category sitemap: %v", locs)
	}
	// The core sitemap (wp-sitemap) keeps the parent too.
	terms, n, err := srv.store.QueryTerms(ctx, store.TermQuery{Taxonomy: "category", HideEmpty: true, Hierarchical: true, OrderBy: "id", PerPage: 50, Page: 1})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[int64]bool{}
	for _, t := range terms {
		ids[t.ID] = true
	}
	if !ids[parent.ID] || !ids[child.ID] || ids[empty.ID] || n != len(terms) {
		t.Errorf("hierarchical non-empty terms: %v (total %d)", ids, n)
	}
}
