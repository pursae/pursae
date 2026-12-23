package server

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// categories and tags replace the terms of a post, so a value that cannot be read must not count as an
// empty list. IDs sent as text ("3") are IDs, as in WordPress.
func TestRESTPostTermsNeverSilentlyDropped(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	ctx := context.Background()
	rest := newRESTClient(t, c, ts.URL)
	term := func(tax, name string) int64 {
		tm := &store.Term{Taxonomy: tax, Name: name}
		if err := srv.store.InsertTerm(ctx, tm); err != nil {
			t.Fatal(err)
		}
		return tm.ID
	}
	news, sport, tag := term("category", "News"), term("category", "Sport"), term("post_tag", "Blue")
	def := int64(srv.settings.Int("default_category"))
	terms := func(id int64, tax string) []int64 {
		t.Helper()
		m, err := srv.store.TermsForPosts(ctx, []int64{id}, tax)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, x := range m[id] {
			out = append(out, x.ID)
		}
		slices.Sort(out)
		return out
	}
	code, obj, _, _ := rest.do("POST", "/wp/v2/posts", map[string]any{"title": "Terms", "status": "publish",
		"categories": []any{itoa64(news)}, "tags": itoa64(tag)})
	if code != http.StatusCreated {
		t.Fatalf("create with string IDs: %d %v", code, obj)
	}
	id := int64(obj["id"].(float64))
	path := "/wp/v2/posts/" + itoa64(id)
	if got := terms(id, "category"); !slices.Equal(got, []int64{news}) {
		t.Errorf("categories [\"%d\"] stored %v", news, got)
	}
	if got := terms(id, "post_tag"); !slices.Equal(got, []int64{tag}) {
		t.Errorf("tags \"%d\" stored %v", tag, got)
	}

	for _, bad := range []any{[]any{"zz"}, []any{news, "zz"}, "news", []any{1.5}, map[string]any{"id": news}, []any{999999}, []any{map[string]any{"id": news}}} {
		code, obj, _, _ := rest.do("POST", path, map[string]any{"title": "Changed", "categories": bad, "tags": bad})
		if code != http.StatusBadRequest || obj["code"] != "rest_invalid_param" {
			t.Errorf("categories %v: %d %v, want 400 rest_invalid_param", bad, code, obj["code"])
		}
		params, _ := obj["data"].(map[string]any)["params"].(map[string]any)
		if params["categories"] == nil || params["tags"] == nil {
			t.Errorf("categories %v: params %v", bad, params)
		}
	}
	if p, _ := srv.store.GetPost(ctx, id); p.Title != "Terms" || !slices.Equal(terms(id, "category"), []int64{news}) || !slices.Equal(terms(id, "post_tag"), []int64{tag}) {
		t.Errorf("a refused write changed the post: %q %v %v", p.Title, terms(id, "category"), terms(id, "post_tag"))
	}

	want := func(label string, body map[string]any, cats, tags []int64) {
		t.Helper()
		if code, obj, _, _ := rest.do("POST", path, body); code != http.StatusOK {
			t.Fatalf("%s: %d %v", label, code, obj)
		}
		slices.Sort(cats)
		if got := terms(id, "category"); !slices.Equal(got, cats) {
			t.Errorf("%s: categories %v, want %v", label, got, cats)
		}
		if got := terms(id, "post_tag"); !slices.Equal(got, tags) {
			t.Errorf("%s: tags %v, want %v", label, got, tags)
		}
	}
	want("mixed", map[string]any{"categories": []any{news, itoa64(sport)}}, []int64{news, sport}, []int64{tag})
	want("one ID gone", map[string]any{"categories": []any{sport, 999999}}, []int64{sport}, []int64{tag})
	want("not sent", map[string]any{"title": "Terms 2"}, []int64{sport}, []int64{tag})
	want("null", map[string]any{"categories": nil, "tags": nil}, []int64{sport}, []int64{tag})
	want("empty lists", map[string]any{"categories": []any{}, "tags": []any{}}, []int64{def}, nil)

	// The same through the MCP tools, which AI clients often call with IDs as text.
	tool := mcpTestClient(t, rest, map[string]any{"name": "AI", "full_access": true})
	if text, isErr := tool("update_post", map[string]any{"id": id, "categories": []any{itoa64(news)}, "tags": []any{itoa64(tag)}}); isErr {
		t.Fatalf("update_post: %s", text)
	}
	if !slices.Equal(terms(id, "category"), []int64{news}) || !slices.Equal(terms(id, "post_tag"), []int64{tag}) {
		t.Errorf("update_post with string IDs: %v %v", terms(id, "category"), terms(id, "post_tag"))
	}
	if text, isErr := tool("update_post", map[string]any{"id": id, "categories": []any{"News"}}); !isErr || !strings.Contains(text, "categories") {
		t.Errorf("update_post with a name for an ID: %v %s", isErr, text)
	}

	// Pattern categories of synced patterns go through the same reader.
	pat := term("wp_pattern_category", "Heroes")
	_, block, _, _ := rest.do("POST", "/wp/v2/blocks", map[string]any{"title": "Hero", "status": "publish", "wp_pattern_category": []any{itoa64(pat)}})
	bid := int64(block["id"].(float64))
	if code, _, _, _ := rest.do("POST", "/wp/v2/blocks/"+itoa64(bid), map[string]any{"wp_pattern_category": []any{"zz"}}); code != http.StatusBadRequest {
		t.Errorf("a bad pattern category: %d", code)
	}
	if got := terms(bid, "wp_pattern_category"); !slices.Equal(got, []int64{pat}) {
		t.Errorf("pattern categories %v, want [%d]", got, pat)
	}
}

// wp/v2/search: each type has its own handler, and an unknown one is an error rather than posts.
func TestRESTSearchTypes(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	ctx := context.Background()
	rest := newRESTClient(t, c, ts.URL)
	anon := &restClient{t: t, c: &http.Client{}, base: ts.URL}
	if _, obj, _, _ := rest.do("POST", "/wp/v2/posts", map[string]any{"title": "Image of the day", "status": "publish", "format": "image"}); obj["id"] == nil {
		t.Fatal(obj)
	}
	rest.do("POST", "/wp/v2/posts", map[string]any{"title": "Quote draft", "status": "draft", "format": "quote"})
	for _, tm := range []*store.Term{{Taxonomy: "category", Name: "Zoo news"}, {Taxonomy: "post_tag", Name: "Zoo"}, {Taxonomy: "wp_pattern_category", Name: "Zoo patterns"}} {
		if err := srv.store.InsertTerm(ctx, tm); err != nil {
			t.Fatal(err)
		}
	}
	names := func(path string) string {
		t.Helper()
		code, obj, list, _ := anon.do("GET", "/wp/v2/search?"+path, nil)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %v", path, code, obj)
		}
		var out []string
		for _, v := range list {
			m := v.(map[string]any)
			out = append(out, strAny(m["type"])+":"+strAny(m["title"]))
		}
		return strings.Join(out, "|")
	}
	for path, want := range map[string]string{
		"type=post-format&search=ima":                 "post-format:Image",
		"type=post-format":                            "post-format:Image", // no archive for a format without a published post
		"type=post-format&search=quote":               "",
		"type=post&search=image":                      "post:Image of the day",
		"type=term&search=zoo":                        "post_tag:Zoo|category:Zoo news",
		"type=term&search=zoo&per_page=1&page=2":      "category:Zoo news",
		"type=term&search=zoo&subtype=category":       "category:Zoo news",
		"type=term&search=zoo&subtype=any":            "post_tag:Zoo|category:Zoo news",
		"type=term&search=zoo&subtype=tag":            "post_tag:Zoo",
		"type=term&search=zoo&subtype=tag,category":   "post_tag:Zoo|category:Zoo news",
		"type=post-format&search=image&page=2":        "",
		"type=post-format&search=image&_fields=title": ":Image",
	} {
		if got := names(path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
	if _, _, list, hdr := anon.do("GET", "/wp/v2/search?type=term&search=zoo&per_page=1", nil); len(list) != 1 || hdr.Get("X-WP-Total") != "2" || hdr.Get("X-WP-TotalPages") != "2" {
		t.Errorf("term paging: %d items, total %q of %q pages", len(list), hdr.Get("X-WP-Total"), hdr.Get("X-WP-TotalPages"))
	}
	if _, _, list, _ := anon.do("GET", "/wp/v2/search?type=post-format&search=image", nil); len(list) != 1 || strAny(list[0].(map[string]any)["url"]) != ts.URL+"/type/image/" {
		t.Errorf("post-format link: %v", list)
	}
	for _, q := range []string{"type=nonsense", "type=media", "type=term&subtype=nonsense", "type=term&subtype=wp_pattern_category"} {
		if code, obj, _, _ := anon.do("GET", "/wp/v2/search?search=image&"+q, nil); code != http.StatusBadRequest || obj["code"] != "rest_invalid_param" {
			t.Errorf("%s: %d %v, want 400 rest_invalid_param", q, code, obj["code"])
		}
	}
}
