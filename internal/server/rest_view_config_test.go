package server

import (
	"net/http"
	"testing"
)

// TestRESTViewConfig: /wp/v2/view-config answers what wp_get_entity_view_config() returns with core's
// callbacks, behind the entity's capability.
func TestRESTViewConfig(t *testing.T) {
	ts, c, _ := restTemplatesSite(t)
	get := func(q string) (int, map[string]any) {
		code, body := restGet(t, c, ts.URL, "/wp-json/wp/v2/view-config?"+q)
		if code != http.StatusOK {
			return code, nil
		}
		return code, decodeJSON[map[string]any](t, body)
	}
	titles := func(v map[string]any) []string {
		var out []string
		for _, it := range v["view_list"].([]any) {
			out = append(out, it.(map[string]any)["title"].(string))
		}
		return out
	}
	_, page := get("kind=postType&name=page")
	if page["version"] != float64(1) || page["kind"] != "postType" || page["name"] != "page" {
		t.Fatalf("page: %v", page)
	}
	if dv := page["default_view"].(map[string]any); dv["type"] != "list" || dv["showLevels"] != true || dv["mediaField"] != "featured_media" {
		t.Errorf("page default_view: %v", dv)
	}
	if got := titles(page); len(got) != 7 || got[0] != "All Pages" || got[1] != "Published" || got[6] != "Trash" {
		t.Errorf("page views: %v", got)
	}
	if form := page["form"].(map[string]any); len(form["fields"].([]any)) != 12 {
		t.Errorf("page form: %v", form)
	}
	_, parts := get("kind=postType&name=wp_template_part&_fields=view_list")
	if got := titles(parts); len(got) < 4 || got[0] != "All template parts" || got[1] != "Header" || got[2] != "Footer" {
		t.Errorf("template part views: %v", got)
	}
	if _, ok := parts["form"]; ok {
		t.Errorf("_fields ignored: %v", parts)
	}
	_, tpl := get("kind=postType&name=wp_template")
	if got := titles(tpl); len(got) != 2 || got[0] != "All templates" || got[1] != "Twenty Twenty-Five" {
		t.Errorf("template views (theme author): %v", got)
	}
	_, pat := get("kind=postType&name=wp_block")
	if got := titles(pat); len(got) < 3 || got[0] != "All patterns" || got[1] != "My patterns" {
		t.Errorf("pattern views: %v", got)
	}
	_, post := get("kind=postType&name=post")
	if got := titles(post); len(got) != 1 || got[0] != "All Posts" {
		t.Errorf("post views: %v", got)
	}
	if dl := post["default_layouts"].(map[string]any); dl["table"] == nil {
		t.Errorf("post default_layouts: %v", dl)
	}
	if code, _ := get("kind=postType&name=nope"); code != http.StatusNotFound {
		t.Errorf("unknown post type: %d", code)
	}
	if code, _ := get("kind=postType"); code != http.StatusBadRequest {
		t.Errorf("missing name: %d", code)
	}
	resp, err := http.Get(ts.URL + "/wp-json/wp/v2/view-config?kind=postType&name=page")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", resp.StatusCode)
	}
}
