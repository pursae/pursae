package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// restTemplatesSite is a site on Twenty Twenty-Five rendered from its block templates, with the admin
// logged in.
func restTemplatesSite(t *testing.T) (*httptest.Server, *http.Client, *Server) {
	t.Helper()
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	if err := srv.switchTheme(ctx, "twentytwentyfive"); err != nil {
		t.Fatal(err)
	}
	if err := srv.settings.Set(ctx, map[string]any{blockTemplatesOption: true}); err != nil {
		t.Fatal(err)
	}
	return ts, c, srv
}

func decodeJSON[T any](t *testing.T, body string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	return v
}

func TestRESTTemplatesListAndGet(t *testing.T) {
	ts, c, _ := restTemplatesSite(t)
	code, body := restGet(t, c, ts.URL, "/wp-json/wp/v2/templates?context=edit")
	if code != http.StatusOK {
		t.Fatalf("templates: %d %s", code, body)
	}
	list := decodeJSON[[]map[string]any](t, body)
	bySlug := map[string]map[string]any{}
	for _, it := range list {
		bySlug[it["slug"].(string)] = it
	}
	for _, slug := range []string{"index", "home", "single", "page", "archive", "404", "search", "page-no-title"} {
		if bySlug[slug] == nil {
			t.Errorf("templates list misses %s", slug)
		}
	}
	idx := bySlug["index"]
	if idx["id"] != "twentytwentyfive//index" || idx["source"] != "theme" || idx["type"] != "wp_template" || idx["is_custom"] != false ||
		idx["has_theme_file"] != true || idx["wp_id"] != float64(0) || idx["origin"] != nil || idx["modified"] != nil || idx["status"] != "publish" {
		t.Errorf("index: %v", idx)
	}
	if title := idx["title"].(map[string]any); title["raw"] != "Index" {
		t.Errorf("index title: %v", title)
	}
	if !strings.HasPrefix(idx["description"].(string), "Used as a fallback template") {
		t.Errorf("index description: %v", idx["description"])
	}
	content := idx["content"].(map[string]any)
	raw := content["raw"].(string)
	if content["block_version"] != float64(1) || strings.Contains(raw, "wp:pattern") || !strings.Contains(raw, `"theme":"twentytwentyfive"`) {
		t.Errorf("index content not resolved: %.400s", raw)
	}
	if pnt := bySlug["page-no-title"]; pnt["title"].(map[string]any)["raw"] != "Page No Title" || pnt["is_custom"] != true {
		t.Errorf("page-no-title: %v", pnt)
	}
	if bySlug["index"]["author_text"] != "Twenty Twenty-Five" || bySlug["index"]["original_source"] != "theme" {
		t.Errorf("author_text/original_source: %v %v", idx["author_text"], idx["original_source"])
	}

	code, body = restGet(t, c, ts.URL, "/wp-json/wp/v2/template-parts?area=header")
	if code != http.StatusOK {
		t.Fatalf("template-parts: %d %s", code, body)
	}
	parts := decodeJSON[[]map[string]any](t, body)
	if len(parts) != 3 {
		t.Errorf("header parts: %d", len(parts))
	}
	for _, p := range parts {
		if p["area"] != "header" || p["type"] != "wp_template_part" {
			t.Errorf("part: %v", p)
		}
		if _, ok := p["is_custom"]; ok {
			t.Error("parts have no is_custom")
		}
	}
	code, body = restGet(t, c, ts.URL, "/wp-json/wp/v2/template-parts/twentytwentyfive//footer")
	if code != http.StatusOK || decodeJSON[map[string]any](t, body)["title"].(map[string]any)["raw"] != "Footer" {
		t.Errorf("footer part: %d %s", code, body)
	}
	if code, _ := restGet(t, c, ts.URL, "/wp-json/wp/v2/templates/twentytwentyfive//nope"); code != http.StatusNotFound {
		t.Errorf("missing template: %d", code)
	}
	if code, _ := restGet(t, c, ts.URL, "/wp-json/wp/v2/templates/othertheme//index"); code != http.StatusNotFound {
		t.Errorf("inactive theme template: %d", code)
	}
	// post_type=page: page templates usable for pages (the custom page-no-title), not the defaults.
	_, body = restGet(t, c, ts.URL, "/wp-json/wp/v2/templates?post_type=page")
	if l := decodeJSON[[]map[string]any](t, body); len(l) != 1 || l[0]["slug"] != "page-no-title" {
		t.Errorf("post_type=page: %s", body)
	}
}

func TestRESTTemplatesEditRevertDelete(t *testing.T) {
	ts, c, srv := restTemplatesSite(t)
	anon := &http.Client{CheckRedirect: c.CheckRedirect}
	marker := "Edited in the Site Editor"
	newContent := `<!-- wp:template-part {"slug":"header"} /--><!-- wp:group {"tagName":"main"} --><main class="wp-block-group"><!-- wp:paragraph --><p>` + marker + `</p><!-- /wp:paragraph --></main><!-- /wp:group -->`
	body, _ := json.Marshal(map[string]any{"id": "twentytwentyfive//home", "content": newContent})
	code, out := restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/templates/twentytwentyfive//home", string(body))
	if code != http.StatusOK {
		t.Fatalf("save: %d %s", code, out)
	}
	saved := decodeJSON[map[string]any](t, out)
	if saved["source"] != "custom" || saved["origin"] != "theme" || saved["wp_id"] == float64(0) || saved["has_theme_file"] != true ||
		saved["title"].(map[string]any)["raw"] != "Blog Home" || saved["original_source"] != "theme" {
		t.Fatalf("saved: %v", saved)
	}
	wpID := int64(saved["wp_id"].(float64))
	p, err := srv.store.GetPost(context.Background(), wpID)
	if err != nil || p.Type != "wp_template" || p.Slug != "home" || p.Meta["theme"] != "twentytwentyfive" {
		t.Fatalf("post: %+v %v", p, err)
	}
	if _, page, _ := get(t, anon, ts.URL+"/"); !strings.Contains(page, marker) {
		t.Fatalf("front page does not render the edited template")
	}
	// The collection lists the user's copy instead of the file.
	_, list := restGet(t, c, ts.URL, "/wp-json/wp/v2/templates")
	n := 0
	for _, it := range decodeJSON[[]map[string]any](t, list) {
		if it["slug"] == "home" {
			n++
			if it["source"] != "custom" {
				t.Errorf("listed home: %v", it["source"])
			}
		}
	}
	if n != 1 {
		t.Errorf("home listed %d times", n)
	}
	// A second save updates the same post and keeps a revision.
	body, _ = json.Marshal(map[string]any{"content": strings.Replace(newContent, marker, marker+" twice", 1)})
	if code, out = restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/templates/twentytwentyfive//home", string(body)); code != http.StatusOK ||
		int64(decodeJSON[map[string]any](t, out)["wp_id"].(float64)) != wpID {
		t.Fatalf("second save: %d %s", code, out)
	}
	code, out = restGet(t, c, ts.URL, "/wp-json/wp/v2/templates/twentytwentyfive//home/revisions")
	if revs := decodeJSON[[]map[string]any](t, out); code != http.StatusOK || len(revs) == 0 || revs[0]["parent"] != float64(wpID) {
		t.Errorf("revisions: %d %s", code, out)
	}
	if code, out = restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/templates/twentytwentyfive//home/autosaves", `{"content":"<!-- wp:paragraph --><p>auto</p><!-- /wp:paragraph -->"}`); code != http.StatusOK ||
		decodeJSON[map[string]any](t, out)["parent"] != float64(wpID) {
		t.Errorf("autosave: %d %s", code, out)
	}
	// Theme file templates cannot be deleted; revisions of one are refused.
	if code, _ = restSend(t, c, ts.URL, http.MethodDelete, "/wp-json/wp/v2/templates/twentytwentyfive//index", ""); code != http.StatusBadRequest {
		t.Errorf("delete theme template: %d", code)
	}
	if code, _ = restGet(t, c, ts.URL, "/wp-json/wp/v2/templates/twentytwentyfive//index/revisions"); code != http.StatusBadRequest {
		t.Errorf("theme template revisions: %d", code)
	}
	// Revert (what the Site Editor's "Reset" sends): the user's copy goes, the theme file is back.
	code, out = restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/templates/twentytwentyfive//home", `{"source":"theme"}`)
	if code != http.StatusOK || decodeJSON[map[string]any](t, out)["source"] != "theme" {
		t.Fatalf("revert: %d %s", code, out)
	}
	if _, err := srv.store.GetPost(context.Background(), wpID); err == nil {
		t.Error("reverted template post still exists")
	}
	if _, page, _ := get(t, anon, ts.URL+"/"); strings.Contains(page, marker) {
		t.Error("front page still renders the reverted template")
	}

	// A custom template: created, trashed, then deleted for good.
	code, out = restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/templates", `{"slug":"wp-custom-template-landing","title":"Landing","content":"<!-- wp:paragraph --><p>x</p><!-- /wp:paragraph -->"}`)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, out)
	}
	created := decodeJSON[map[string]any](t, out)
	if created["id"] != "twentytwentyfive//wp-custom-template-landing" || created["is_custom"] != true || created["has_theme_file"] != false || created["original_source"] != "user" {
		t.Errorf("created: %v", created)
	}
	for _, bad := range []string{`{"slug":"../evil"}`, `{"slug":"a/b"}`, `{"slug":"ok","theme":"twentytwentyfour"}`} {
		if code, out = restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/templates", bad); code != http.StatusBadRequest {
			t.Errorf("create %s: %d %s", bad, code, out)
		}
	}
	if code, out = restSend(t, c, ts.URL, http.MethodDelete, "/wp-json/wp/v2/templates/twentytwentyfive//wp-custom-template-landing", ""); code != http.StatusOK ||
		decodeJSON[map[string]any](t, out)["status"] != "trash" {
		t.Errorf("trash: %d %s", code, out)
	}
	if code, _ = restSend(t, c, ts.URL, http.MethodDelete, "/wp-json/wp/v2/templates/twentytwentyfive//wp-custom-template-landing", ""); code != http.StatusGone {
		t.Errorf("trash twice: %d", code)
	}
	if code, out = restSend(t, c, ts.URL, http.MethodDelete, "/wp-json/wp/v2/templates/twentytwentyfive//wp-custom-template-landing?force=true", ""); code != http.StatusOK ||
		decodeJSON[map[string]any](t, out)["deleted"] != true {
		t.Errorf("force delete: %d %s", code, out)
	}

	// Template parts: editing the header creates a part post with its area.
	code, out = restSend(t, c, ts.URL, http.MethodPut, "/wp-json/wp/v2/template-parts/twentytwentyfive//header", `{"content":"<!-- wp:paragraph --><p>Custom header</p><!-- /wp:paragraph -->"}`)
	if part := decodeJSON[map[string]any](t, out); code != http.StatusOK || part["area"] != "header" || part["source"] != "custom" {
		t.Fatalf("part save: %d %s", code, out)
	}
	if _, page, _ := get(t, anon, ts.URL+"/"); !strings.Contains(page, "Custom header") {
		t.Error("front page does not render the edited header")
	}
}

func TestRESTTemplatesPermissionsAndKses(t *testing.T) {
	ts, c, srv := restTemplatesSite(t)
	ctx := context.Background()
	sub := hgSecondUser(t, srv, ts.URL, "tplsub", "subscriber")
	for _, path := range []string{"/wp-json/wp/v2/templates", "/wp-json/wp/v2/templates/twentytwentyfive//index", "/wp-json/wp/v2/template-parts", "/wp-json/wp/v2/templates/lookup?slug=front-page"} {
		if code, _ := restGet(t, sub, ts.URL, path); code != http.StatusForbidden {
			t.Errorf("subscriber GET %s: %d", path, code)
		}
	}
	anon := &http.Client{CheckRedirect: c.CheckRedirect}
	if code, _, _ := get(t, anon, ts.URL+"/wp-json/wp/v2/templates"); code != http.StatusUnauthorized {
		t.Errorf("anonymous list: %d", code)
	}
	// An author reads templates (the post editor shows the template) but cannot change them.
	author := hgSecondUser(t, srv, ts.URL, "tplauthor", "author")
	if code, _ := restGet(t, author, ts.URL, "/wp-json/wp/v2/templates/twentytwentyfive//single"); code != http.StatusOK {
		t.Errorf("author read: %d", code)
	}
	if code, _ := restSend(t, author, ts.URL, http.MethodPost, "/wp-json/wp/v2/templates/twentytwentyfive//single", `{"content":"x"}`); code != http.StatusForbidden {
		t.Errorf("author write: %d", code)
	}

	// An administrator without unfiltered_html: content goes through kses.
	limited := hgSecondUser(t, srv, ts.URL, "tpllimited", "administrator")
	var id int64
	_ = srv.store.Pool.QueryRow(ctx, `SELECT id FROM users WHERE login = 'tpllimited'`).Scan(&id)
	if err := srv.store.SetUserCapExceptions(ctx, id, map[string]string{"unfiltered_html": "deny"}); err != nil {
		t.Fatal(err)
	}
	evil := `<!-- wp:html --><script>alert(1)</script><p onclick="x()">kept</p><!-- /wp:html -->`
	body, _ := json.Marshal(map[string]any{"content": evil, "title": "<script>t</script>Single"})
	code, out := restSend(t, limited, ts.URL, http.MethodPost, "/wp-json/wp/v2/templates/twentytwentyfive//single", string(body))
	if code != http.StatusOK {
		t.Fatalf("limited save: %d %s", code, out)
	}
	got := decodeJSON[map[string]any](t, out)
	raw := got["content"].(map[string]any)["raw"].(string)
	if strings.Contains(raw, "<script") || strings.Contains(raw, "onclick") || !strings.Contains(raw, "kept") || !strings.Contains(raw, "<!-- wp:html -->") {
		t.Errorf("kses content: %s", raw)
	}
	if title := got["title"].(map[string]any)["raw"].(string); strings.Contains(title, "<script") {
		t.Errorf("kses title: %s", title)
	}
	// The full administrator keeps the markup.
	if code, out = restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/templates/twentytwentyfive//single", string(body)); code != http.StatusOK ||
		!strings.Contains(decodeJSON[map[string]any](t, out)["content"].(map[string]any)["raw"].(string), "<script>") {
		t.Errorf("unfiltered save: %d %s", code, out)
	}
}

func TestRESTTemplatesLookup(t *testing.T) {
	ts, c, _ := restTemplatesSite(t)
	for slug, want := range map[string]string{
		"front-page":          "home", // front-page → home
		"page-about":          "page",
		"single-post-hello":   "single",
		"category-news":       "archive",
		"taxonomy-genre-rock": "archive",
		"author-admin":        "archive",
		"no-such-thing":       "index",
		"attachment":          "single",
	} {
		code, out := restGet(t, c, ts.URL, "/wp-json/wp/v2/templates/lookup?slug="+slug)
		if code != http.StatusOK {
			t.Errorf("%s: %d %s", slug, code, out)
			continue
		}
		if got := decodeJSON[map[string]any](t, out)["slug"]; got != want {
			t.Errorf("lookup %s: %v, want %s", slug, got, want)
		}
	}
	_, out := restGet(t, c, ts.URL, "/wp-json/wp/v2/templates/lookup?slug=wp-custom-template-x&is_custom=true")
	if got := decodeJSON[map[string]any](t, out)["slug"]; got != "page" {
		t.Errorf("custom lookup: %v", got)
	}
	if got := getTemplateHierarchy("single-post-hello", false, ""); strings.Join(got, ",") != "single-post-hello,single-post,single,singular,index" {
		t.Errorf("hierarchy: %v", got)
	}
	if got := getTemplateHierarchy("taxonomy-product_cat-shoes", false, "taxonomy-product_cat"); strings.Join(got, ",") != "taxonomy-product_cat-shoes,taxonomy-product_cat,taxonomy,archive,index" {
		t.Errorf("hierarchy with prefix: %v", got)
	}
	if sanitizeTemplateID("twentytwentyfive/index") != "twentytwentyfive//index" || sanitizeTemplateID("a//b") != "a//b" {
		t.Error("sanitizeTemplateID")
	}
}
