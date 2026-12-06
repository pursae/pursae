package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"wpgo/internal/blocks"
	"wpgo/internal/store"
)

func TestRESTNavigationCRUD(t *testing.T) {
	ts, c, _ := restTemplatesSite(t)
	code, body := restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/navigation",
		`{"title":"Main","status":"publish","content":"<!-- wp:navigation-link {\"label\":\"Docs\",\"url\":\"https://example.test/docs\",\"kind\":\"custom\"} /-->"}`)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	item := decodeJSON[map[string]any](t, body)
	id := int64(item["id"].(float64))
	if item["type"] != "wp_navigation" || item["status"] != "publish" {
		t.Fatalf("created item: %v", item)
	}
	if _, ok := item["author"]; ok {
		t.Errorf("wp_navigation items have no author field: %v", item)
	}
	if !strings.Contains(item["content"].(map[string]any)["raw"].(string), "wp:navigation-link") {
		t.Errorf("content.raw: %v", item["content"])
	}
	path := "/wp-json/wp/v2/navigation/" + strconv.FormatInt(id, 10)
	if code, body = restSend(t, c, ts.URL, http.MethodPost, path, `{"title":"Main menu"}`); code != http.StatusOK || !strings.Contains(body, `"raw":"Main menu"`) {
		t.Fatalf("update: %d %s", code, body)
	}
	if code, body = restGet(t, c, ts.URL, "/wp-json/wp/v2/navigation?context=edit"); code != http.StatusOK || !strings.Contains(body, `"id":`+strconv.FormatInt(id, 10)) {
		t.Fatalf("list: %d %s", code, body)
	}
	if code, body = restGet(t, c, ts.URL, path+"/revisions"); code != http.StatusOK {
		t.Fatalf("revisions: %d %s", code, body)
	}
	if code, body = restSend(t, c, ts.URL, http.MethodPost, path+"/autosaves", `{"title":"Draft title"}`); code >= 300 {
		t.Fatalf("autosave: %d %s", code, body)
	}
	// Published menus are public, like any WP_REST_Posts_Controller item.
	anon := asNewClient()
	if code, body, _ = get(t, anon, ts.URL+path); code != http.StatusOK {
		t.Fatalf("anonymous read: %d %s", code, body)
	}
	if code, _, _ = get(t, anon, ts.URL+path+"?context=edit"); code == http.StatusOK {
		t.Fatal("anonymous edit context answered")
	}
	if code, body = restSend(t, c, ts.URL, http.MethodDelete, path+"?force=true", ""); code != http.StatusOK || !strings.Contains(body, `"deleted":true`) {
		t.Fatalf("delete: %d %s", code, body)
	}
}

func TestRESTNavigationNeedsEditThemeOptions(t *testing.T) {
	ts, c, srv := restTemplatesSite(t)
	code, body := restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/navigation", `{"title":"Main","status":"draft","content":"<!-- wp:page-list /-->"}`)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	path := "/wp-json/wp/v2/navigation/" + strconv.FormatInt(int64(decodeJSON[map[string]any](t, body)["id"].(float64)), 10)
	// An editor may edit everyone's posts but not the site's navigation (edit_theme_options).
	ed := hgSecondUser(t, srv, ts.URL, "naveditor", "editor")
	if code, body = restSend(t, ed, ts.URL, http.MethodPost, "/wp-json/wp/v2/navigation", `{"title":"X"}`); code != http.StatusForbidden {
		t.Fatalf("editor create: %d %s", code, body)
	}
	if code, body = restSend(t, ed, ts.URL, http.MethodPost, path, `{"title":"X"}`); code != http.StatusForbidden {
		t.Fatalf("editor update: %d %s", code, body)
	}
	if code, body = restSend(t, ed, ts.URL, http.MethodDelete, path+"?force=true", ""); code != http.StatusForbidden {
		t.Fatalf("editor delete: %d %s", code, body)
	}
	if code, body = restGet(t, ed, ts.URL, path); code == http.StatusOK {
		t.Fatalf("editor read a draft menu: %d %s", code, body)
	}
	if code, body = restGet(t, ed, ts.URL, "/wp-json/wp/v2/navigation?status=draft"); code != http.StatusBadRequest {
		t.Fatalf("editor draft list: %d %s", code, body)
	}
	if code, body = restGet(t, ed, ts.URL, "/wp-json/wp-block-editor/v1/navigation-fallback"); code != http.StatusForbidden {
		t.Fatalf("editor fallback: %d %s", code, body)
	}
	if code, _, _ = get(t, asNewClient(), ts.URL+"/wp-json/wp-block-editor/v1/navigation-fallback"); code != http.StatusUnauthorized {
		t.Fatalf("anonymous fallback: %d", code)
	}
}

func TestRESTNavigationFallback(t *testing.T) {
	ts, c, srv := restTemplatesSite(t)
	code, body := restGet(t, c, ts.URL, "/wp-json/wp-block-editor/v1/navigation-fallback?_embed")
	if code != http.StatusOK {
		t.Fatalf("fallback: %d %s", code, body)
	}
	fb := decodeJSON[map[string]any](t, body)
	id := fb["id"].(float64)
	self := fb["_embedded"].(map[string]any)["self"].([]any)[0].(map[string]any)
	if self["id"].(float64) != id || self["status"] != "publish" || self["content"].(map[string]any)["raw"] != "<!-- wp:page-list /-->" ||
		self["title"].(map[string]any)["raw"] != "Navigation" {
		t.Fatalf("embedded fallback: %v", self)
	}
	// The second call returns the same menu instead of creating another.
	_, body = restGet(t, c, ts.URL, "/wp-json/wp-block-editor/v1/navigation-fallback")
	if again := decodeJSON[map[string]any](t, body)["id"].(float64); again != id {
		t.Fatalf("second fallback %v, first %v", again, id)
	}
	ps, _, _ := srv.store.QueryPosts(context.Background(), store.PostQuery{Types: []string{"wp_navigation"}, Statuses: []string{"publish", "draft"}, PerPage: 10, Page: 1})
	if len(ps) != 1 {
		t.Fatalf("%d navigation posts after two fallback calls", len(ps))
	}
}

func TestRESTNavigationFallbackFromClassicMenu(t *testing.T) {
	ts, c, srv := restTemplatesSite(t)
	ctx := context.Background()
	mid, err := srv.store.CreateMenu(ctx, "Primary menu")
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.store.AddMenuItem(ctx, &store.EditItem{MenuID: mid, Kind: "custom", Object: "custom", URL: "https://example.test/a", Label: "Alpha", Status: "publish", Order: 1}); err != nil {
		t.Fatal(err)
	}
	code, body := restGet(t, c, ts.URL, "/wp-json/wp-block-editor/v1/navigation-fallback?_embed")
	if code != http.StatusOK {
		t.Fatalf("fallback: %d %s", code, body)
	}
	self := decodeJSON[map[string]any](t, body)["_embedded"].(map[string]any)["self"].([]any)[0].(map[string]any)
	raw, _ := self["content"].(map[string]any)["raw"].(string)
	if !strings.Contains(raw, `<!-- wp:navigation-link {"kind":"custom","label":"Alpha","opensInNewTab":false,"type":"custom","url":"https://example.test/a"} /-->`) ||
		self["title"].(map[string]any)["raw"] != "Primary menu" {
		t.Fatalf("converted classic menu: %v", self)
	}
}

func TestRESTNavigationFallbackClassicMenuSpecialChars(t *testing.T) {
	ts, c, srv := restTemplatesSite(t)
	ctx := context.Background()
	mid, err := srv.store.CreateMenu(ctx, "Special menu")
	if err != nil {
		t.Fatal(err)
	}
	items := []*store.EditItem{
		{MenuID: mid, Kind: "custom", Object: "custom", URL: `https://example.test/q?a=1&b=2`, Label: `Say "Hi"`, Classes: `cls "x"`, Status: "publish", Order: 1},
		{MenuID: mid, Kind: "custom", Object: "custom", URL: `https://example.test/a--b`, Label: `a --> <b>x</b>`, Classes: `c-->d`, Status: "publish", Order: 2},
		{MenuID: mid, Kind: "custom", Object: "custom", URL: `https://example.test/dir\`, Label: `dir\`, Classes: `path\"cls`, Status: "publish", Order: 3},
	}
	for _, it := range items {
		if err := srv.store.AddMenuItem(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	code, body := restGet(t, c, ts.URL, "/wp-json/wp-block-editor/v1/navigation-fallback?_embed")
	if code != http.StatusOK {
		t.Fatalf("fallback: %d %s", code, body)
	}
	self := decodeJSON[map[string]any](t, body)["_embedded"].(map[string]any)["self"].([]any)[0].(map[string]any)
	raw, _ := self["content"].(map[string]any)["raw"].(string)
	parsed := blocks.Parse(raw)
	if len(parsed) != len(items) {
		t.Fatalf("parsed %d blocks, want %d; raw=%s", len(parsed), len(items), raw)
	}
	for i, it := range items {
		b := parsed[i]
		if b.Name() != "core/navigation-link" {
			t.Fatalf("block %d name = %q, raw=%s", i, b.Name(), raw)
		}
		if strings.Contains(b.RawAttrs, "--") {
			t.Errorf("block %d RawAttrs contains unescaped --: %s", i, b.RawAttrs)
		}
		if b.Attrs["label"] != it.Label {
			t.Errorf("block %d label = %q, want %q (raw=%s)", i, b.Attrs["label"], it.Label, raw)
		}
		if b.Attrs["className"] != it.Classes {
			t.Errorf("block %d className = %q, want %q (raw=%s)", i, b.Attrs["className"], it.Classes, raw)
		}
		if b.Attrs["url"] != it.URL {
			t.Errorf("block %d url = %q, want %q (raw=%s)", i, b.Attrs["url"], it.URL, raw)
		}
	}
}

func TestNavigationBlockRendersRefPost(t *testing.T) {
	ts, c, _ := restTemplatesSite(t)
	code, body := restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/navigation",
		`{"title":"Footer links","status":"publish","content":"<!-- wp:navigation-link {\"label\":\"Zeta link\",\"url\":\"https://example.test/zeta\",\"kind\":\"custom\"} /-->"}`)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	navID := strconv.FormatInt(int64(decodeJSON[map[string]any](t, body)["id"].(float64)), 10)
	code, body = restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/pages",
		`{"title":"Nav page","status":"publish","content":"<!-- wp:navigation {\"ref\":`+navID+`} /-->"}`)
	if code != http.StatusCreated {
		t.Fatalf("page: %d %s", code, body)
	}
	rendered := decodeJSON[map[string]any](t, body)["content"].(map[string]any)["rendered"].(string)
	if !strings.Contains(rendered, `href="https://example.test/zeta"`) || !strings.Contains(rendered, "Zeta link") ||
		!strings.Contains(rendered, `aria-label="Footer links"`) {
		t.Fatalf("navigation with ref: %s", rendered)
	}
	// With no ref and no inner blocks the most recently published menu is the fallback.
	code, body = restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/pages",
		`{"title":"Fallback page","status":"publish","content":"<!-- wp:navigation /-->"}`)
	if code != http.StatusCreated {
		t.Fatalf("page: %d %s", code, body)
	}
	if rendered = decodeJSON[map[string]any](t, body)["content"].(map[string]any)["rendered"].(string); !strings.Contains(rendered, "Zeta link") {
		t.Fatalf("navigation fallback: %s", rendered)
	}
}
