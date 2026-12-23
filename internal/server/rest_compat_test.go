package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"wpgo/internal/store"
)

// A protected post opens with ?password=, as in WordPress; a wrong one is a 403 and is counted.
func TestRESTPostPassword(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	rest := newRESTClient(t, c, ts.URL)
	anon := &restClient{t: t, c: &http.Client{}, base: ts.URL}
	_, obj, _, _ := rest.do("POST", "/wp/v2/posts", map[string]any{"title": "Locked", "content": "<p>Inside text</p>", "status": "publish", "password": "s3cret & more"})
	path := "/wp/v2/posts/" + itoa64(int64(obj["id"].(float64)))
	content := func(o map[string]any) string {
		m, _ := o["content"].(map[string]any)
		return strAny(m["rendered"])
	}
	if code, o, _, _ := anon.do("GET", path, nil); code != http.StatusOK || content(o) != "" {
		t.Errorf("without a password: %d %q", code, content(o))
	}
	code, o, _, _ := anon.do("GET", path+"?password="+url.QueryEscape("s3cret & more"), nil)
	if ex, _ := o["excerpt"].(map[string]any); code != http.StatusOK || !strings.Contains(content(o), "Inside text") || !strings.Contains(strAny(ex["rendered"]), "Inside text") {
		t.Errorf("right password: %d %v", code, o)
	}
	if m, _ := o["content"].(map[string]any); m["protected"] != true {
		t.Error("the post no longer says that it is protected")
	}
	if code, o, _, _ := anon.do("GET", path+"?password=s3cret", nil); code != http.StatusForbidden || o["code"] != "rest_post_incorrect_password" {
		t.Errorf("wrong password: %d %v", code, o["code"])
	}
	for range 25 {
		anon.do("GET", path+"?password=guess", nil)
	}
	if code, _, _, _ := anon.do("GET", path+"?password="+url.QueryEscape("s3cret & more"), nil); code != http.StatusForbidden {
		t.Errorf("after 26 wrong passwords from one address the next is still checked: %d", code)
	}
	srv.restPostPassThrottle().fails = map[string][]time.Time{}
	if _, _, list, _ := anon.do("GET", "/wp/v2/posts?password="+url.QueryEscape("s3cret & more"), nil); len(list) == 0 || content(list[0].(map[string]any)) != "" {
		t.Error("a list opens protected posts")
	}
}

func TestRESTPagingLikeWordPress(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	rest := newRESTClient(t, c, ts.URL)
	for _, n := range []string{"One", "Two", "Three"} {
		rest.do("POST", "/wp/v2/posts", map[string]any{"title": n, "status": "publish"})
	}
	_ = srv
	_, _, _, hdr := rest.do("GET", "/wp/v2/posts?per_page=2", nil)
	if l := hdr.Get("Link"); !strings.Contains(l, "<"+ts.URL+"/wp-json/wp/v2/posts?") || !strings.Contains(l, `rel="next"`) {
		t.Errorf("Link: %s", l)
	}
	for _, p := range []string{"/wp/v2/posts?per_page=2&page=9", "/wp/v2/pages?page=99"} {
		if code, o, _, _ := rest.do("GET", p, nil); code != http.StatusBadRequest || o["code"] != "rest_post_invalid_page_number" {
			t.Errorf("%s: %d %v", p, code, o["code"])
		}
	}
	for _, p := range []string{"/wp/v2/media?page=2", "/wp/v2/posts?search=nothing-has-this&page=2", "/wp/v2/tags?page=9", "/wp/v2/comments?page=9"} {
		if code, _, list, _ := rest.do("GET", p, nil); code != http.StatusOK || len(list) != 0 {
			t.Errorf("%s: %d %v, want an empty list", p, code, list)
		}
	}
}

func TestRESTBatchRequireAllValidate(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	rest := newRESTClient(t, c, ts.URL)
	tag := func(name string) map[string]any {
		return map[string]any{"method": "POST", "path": "/wp/v2/tags", "body": map[string]any{"name": name}}
	}
	tags := func() int {
		_, n, _ := srv.store.QueryTerms(context.Background(), store.TermQuery{Taxonomy: "post_tag", PerPage: 100, Page: 1})
		return n
	}
	before := tags()
	for label, bad := range map[string]map[string]any{
		"missing name":     {"path": "/wp/v2/tags", "body": map[string]any{"description": "x"}},
		"unknown route":    {"path": "/wp/v2/nothing"},
		"wrong method":     {"method": "DELETE", "path": "/wp/v2/tags"},
		"a batch":          {"path": "/batch/v1"},
		"categories text":  {"path": "/wp/v2/posts", "body": map[string]any{"title": "x", "categories": []any{"zz"}}},
		"body not object":  {"path": "/wp/v2/tags", "body": []any{1}},
		"a read (GET)":     {"method": "GET", "path": "/wp/v2/tags"},
		"user without all": {"path": "/wp/v2/users", "body": map[string]any{"username": "x"}},
	} {
		code, o, _, _ := rest.do("POST", "/batch/v1", map[string]any{"validation": "require-all-validate", "requests": []any{tag("Kept out"), bad}})
		list, _ := o["responses"].([]any)
		if code != http.StatusMultiStatus || o["failed"] != "validation" || len(list) != 2 || list[0] != nil || list[1] == nil {
			t.Errorf("%s: %d %v", label, code, o)
		}
		if n := tags(); n != before {
			t.Fatalf("%s: a tag was created (%d, had %d)", label, n, before)
		}
	}
	if code, o, _, _ := rest.do("POST", "/batch/v1", map[string]any{"validation": "require-all-validate", "requests": []any{tag("A"), tag("B")}}); code != http.StatusMultiStatus || o["failed"] != nil || tags() != before+2 {
		t.Errorf("valid batch: %d %v", code, o)
	}
	if _, o, _, _ := rest.do("POST", "/batch/v1", map[string]any{"requests": []any{tag("C"), map[string]any{"path": "/wp/v2/tags"}}}); o["failed"] != nil || tags() != before+3 {
		t.Errorf("normal validation runs what it can: %v", o)
	}
	if code, _, _, _ := rest.do("POST", "/batch/v1", map[string]any{"validation": "maybe", "requests": []any{tag("D")}}); code != http.StatusBadRequest {
		t.Errorf("unknown validation: %d", code)
	}
	if _, o, _, _ := rest.do("OPTIONS", "/batch/v1", nil); !strings.Contains(jsonText(o), "require-all-validate") {
		t.Errorf("OPTIONS /batch/v1 does not describe it: %v", o)
	}
}

func jsonText(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestRESTEmbedAndAvatars(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	ctx := context.Background()
	rest := newRESTClient(t, c, ts.URL)
	anon := &restClient{t: t, c: &http.Client{}, base: ts.URL}
	_, post, _, _ := rest.do("POST", "/wp/v2/posts", map[string]any{"title": "Talk", "content": "Body", "status": "publish"})
	pid := int64(post["id"].(float64))
	_, cm, _, _ := rest.do("POST", "/wp/v2/comments", map[string]any{"post": pid, "content": "First"})
	_, reply, _, _ := rest.do("POST", "/wp/v2/comments", map[string]any{"post": pid, "content": "Second", "parent": cm["id"]})
	code, o, _, _ := anon.do("GET", "/wp/v2/comments/"+itoa64(int64(reply["id"].(float64)))+"?_embed", nil)
	emb, _ := o["_embedded"].(map[string]any)
	if code != http.StatusOK || emb["author"] == nil || emb["up"] == nil || emb["in-reply-to"] == nil {
		t.Fatalf("comment _embedded: %d %v", code, emb)
	}
	up := emb["up"].([]any)[0].(map[string]any)
	if up["title"] == nil || up["content"] != nil {
		t.Errorf("embedded post: %v", up)
	}
	if strings.Contains(jsonText(emb), "@") {
		t.Errorf("an e-mail address in _embedded: %s", jsonText(emb))
	}
	if _, _, list, _ := anon.do("GET", "/wp/v2/comments?_embed", nil); len(list) < 2 || list[0].(map[string]any)["_embedded"] == nil {
		t.Errorf("comment list without _embedded")
	}
	av, _ := o["author_avatar_urls"].(map[string]any)
	if !strings.HasPrefix(strAny(av["96"]), ts.URL+"/") {
		t.Errorf("avatar %v", av["96"])
	}
	// Someone without published posts is not shown to visitors, embedded or not.
	uid, err := srv.store.CreateUser(ctx, store.NewUser{Login: "quiet", Email: "quiet@example.test", PasswordHash: "x", Role: "subscriber"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := srv.insertAttachmentFile(ctx, "note.txt", strings.NewReader("hello"), uid, 0)
	if err != nil {
		t.Fatal(err)
	}
	mp := "/wp/v2/media/" + itoa64(a.ID)
	if _, o, _, _ := anon.do("GET", mp+"?_embed", nil); o["id"] == nil || o["_embedded"] != nil {
		t.Errorf("visitor sees the uploader: %v", o["_embedded"])
	}
	if _, o, _, _ := rest.do("GET", mp+"?_embed", nil); o["_embedded"] == nil {
		t.Error("media without _embedded.author for an administrator")
	}
}

func TestRESTClientErrorsAre400(t *testing.T) {
	ts, c, _ := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	rest := newRESTClient(t, c, ts.URL)
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, _ := json.Marshal(map[string]any{"username": "race", "email": "race@example.test", "password": "A-long-Passw0rd-here"})
			req, _ := http.NewRequest("POST", ts.URL+"/wp-json/wp/v2/users", bytes.NewReader(b))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-WP-Nonce", rest.nonce)
			resp, err := c.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
			mu.Lock()
			codes[resp.StatusCode]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if codes[http.StatusCreated] != 1 || codes[http.StatusBadRequest] != 5 {
		t.Errorf("six identical users at once: %v, want one 201 and five 400", codes)
	}
	for ct, want := range map[string]string{"image/png": "rest_upload_no_content_disposition", "": "rest_upload_no_content_disposition"} {
		req, _ := http.NewRequest("POST", ts.URL+"/wp-json/wp/v2/media", strings.NewReader("abc"))
		req.Header.Set("Content-Type", ct)
		req.Header.Set("X-WP-Nonce", rest.nonce)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var o map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&o)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || o["code"] != want {
			t.Errorf("upload without a name (%q): %d %v", ct, resp.StatusCode, o["code"])
		}
	}
}

func TestMCPNamesIgnoredFields(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	rest := newRESTClient(t, c, ts.URL)
	tool := mcpTestClient(t, rest, map[string]any{"name": "AI", "full_access": true})
	for _, tc := range []struct {
		tool string
		args map[string]any
		want string // "" = nothing ignored
	}{
		{"update_settings", map[string]any{"titel": "New", "title": "Site"}, "titel"},
		{"update_settings", map[string]any{"title": "Site 2", "posts_per_page": 7}, ""},
		{"create_post", map[string]any{"title": "A", "contnet": "text"}, "contnet"},
		{"create_post", map[string]any{"title": "A", "content": "text", "sticky": true, "format": "image", "comment_status": "closed", "password": "x", "tags": []any{}}, ""},
		{"create_page", map[string]any{"title": "P", "menu_order": 3, "parent": 0}, ""},
		{"list_posts", map[string]any{"categry": 3, "per_page": 2}, "categry"},
		{"list_posts", map[string]any{"categories": "1", "orderby": "title", "_fields": "id"}, ""},
		{"list_users", map[string]any{"roles": "editor", "role": "x"}, "role"},
		{"cache_update_settings", map[string]any{"wpgo_cache_ttl_typo": 5}, "wpgo_cache_ttl_typo"},
		{"update_options", map[string]any{"group": "smtp", "settings": map[string]any{"hots": "mail.example.test"}}, "settings.hots"},
	} {
		text, isErr := tool(tc.tool, tc.args)
		if isErr {
			t.Errorf("%s %v: %s", tc.tool, tc.args, text)
			continue
		}
		if noted := strings.Contains(text, "Ignored, not a field of this tool: "+tc.want+"."); noted != (tc.want != "") || (tc.want == "" && strings.Contains(text, "Ignored, not a field")) {
			t.Errorf("%s %v: want ignored %q in %.300s", tc.tool, tc.args, tc.want, text)
		}
	}
	if srv.settings.String("blogname") != "Site 2" {
		t.Errorf("the known field was not saved: %q", srv.settings.String("blogname"))
	}
}

// ?tools= on the endpoint picks groups of tools; it never adds one the credential may not use.
func TestMCPToolGroups(t *testing.T) {
	ts, c, _ := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	rest := newRESTClient(t, c, ts.URL)
	list := func(pass, q string) map[string]bool {
		t.Helper()
		req, _ := http.NewRequest("POST", ts.URL+"/wp-json/pursae/v1/mcp"+q, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.SetBasicAuth("admin", pass)
		req.Header.Set("Content-Type", "application/json")
		resp, err := (&http.Client{}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			Result struct {
				Tools []struct{ Name string }
			}
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		m := map[string]bool{}
		for _, x := range out.Result.Tools {
			m[x.Name] = true
		}
		return m
	}
	pass := func(body map[string]any) string {
		_, ap, _, _ := rest.do("POST", "/wp/v2/users/me/application-passwords", body)
		return strAny(ap["password"])
	}
	full, content := pass(map[string]any{"name": "Full", "full_access": true}), pass(map[string]any{"name": "Content", "scopes": []string{"content"}})
	all, some := list(full, ""), list(full, "?tools=content,media")
	if !all["update_settings"] || !some["create_post"] || !some["list_media"] || some["update_settings"] || some["list_plugins"] || !some["site_info"] || len(some) >= len(all) {
		t.Errorf("groups: %d of %d tools", len(some), len(all))
	}
	if m := list(content, "?tools=content,plugins"); m["list_plugins"] || !m["create_post"] {
		t.Error("?tools= went past the credential's scopes")
	}
}
