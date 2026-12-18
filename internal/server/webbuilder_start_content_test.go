package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// A page written in the WordPress editor opens in the builder with its own content (block comments
// removed) as startContent, so the editor starts from it instead of an empty page (#312); a page
// with a builder doc or without content sends none.
func TestWBStartContent(t *testing.T) {
	ts, c, srv := newTestServer(t, true)
	installAndLogin(t, ts, c)
	ctx := context.Background()

	written := &store.Post{Type: "page", Title: "Written", Slug: "written", Status: "publish", AuthorID: 1,
		Content: "<!-- wp:heading -->\n<h2>Hello</h2>\n<!-- /wp:heading -->\n<!-- wp:paragraph --><p>From the old editor</p><!-- /wp:paragraph -->"}
	if err := srv.store.InsertPost(ctx, written); err != nil {
		t.Fatal(err)
	}
	empty := wbTestPost(t, srv, "page", "Empty", "publish", 1)
	comments := &store.Post{Type: "page", Title: "Only comments", Slug: "only-comments", Status: "publish", AuthorID: 1, Content: "<!-- wp:paragraph -->\n<!-- /wp:paragraph -->"}
	if err := srv.store.InsertPost(ctx, comments); err != nil {
		t.Fatal(err)
	}

	start := func(id int64) any {
		t.Helper()
		code, body, _ := wbOpen(t, c, ts.URL, id)
		if code != http.StatusOK {
			t.Fatalf("editor %d: %d", id, code)
		}
		boot, _ := wbBootOf(t, body)
		doc, _ := boot["document"].(map[string]any)
		return doc["startContent"]
	}
	if got := start(written.ID); got != "<h2>Hello</h2>\n\n<p>From the old editor</p>" {
		t.Errorf("startContent %q", got)
	}
	if got := start(empty.ID); got != nil {
		t.Errorf("empty page startContent %q, want none", got)
	}
	if got := start(comments.ID); got != nil {
		t.Errorf("comment-only page startContent %q, want none", got)
	}
}

// A block the server draws keeps showing: the builder starts from its HTML, not from a dropped comment.
func TestWBStartContentDynamicBlock(t *testing.T) {
	srv, base, admin := wbrStart(t)
	p := &store.Post{Type: "page", Title: "News", Slug: "news", Status: "publish", AuthorID: 1,
		Content: "<!-- wp:paragraph --><p>Before</p><!-- /wp:paragraph -->\n<!-- wp:latest-posts {\"postsToShow\":3} /-->\n<!-- wp:more /-->"}
	if err := srv.store.InsertPost(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	_, body, _ := wbOpen(t, admin.c, base, p.ID)
	boot, _ := wbBootOf(t, body)
	got, _ := wbrObj(boot["document"])["startContent"].(string)
	if !strings.Contains(got, "<p>Before</p>") || !strings.Contains(got, "wp-block-latest-posts") || !strings.Contains(got, "Hello world!") || strings.Contains(got, "<!-- wp:") {
		t.Errorf("startContent %q", got)
	}

	// A Query Loop is drawn whole: its inner blocks alone would show the page's own title.
	loop := &store.Post{Type: "page", Title: "Loop Page", Slug: "loop-page", Status: "publish", AuthorID: 1,
		Content: `<!-- wp:query {"queryId":1,"query":{"perPage":3,"postType":"post","inherit":false}} --><div class="wp-block-query"><!-- wp:post-template --><!-- wp:post-title /--><!-- /wp:post-template --></div><!-- /wp:query -->`}
	if err := srv.store.InsertPost(context.Background(), loop); err != nil {
		t.Fatal(err)
	}
	_, body, _ = wbOpen(t, admin.c, base, loop.ID)
	boot, _ = wbBootOf(t, body)
	got, _ = wbrObj(boot["document"])["startContent"].(string)
	if !strings.Contains(got, "Hello world!") || strings.Contains(got, "Loop Page") {
		t.Errorf("query loop startContent %q", got)
	}
}

// Content only a code section holds (a picture here) is never dropped by a user who may not store code
// sections, and the text a first publish replaces stays in the revisions.
func TestWBStartContentNotLost(t *testing.T) {
	srv, base, admin := wbrStart(t)
	ctx := context.Background()
	author := wbrUser(t, srv, base, "startau", "author")
	u, _ := srv.store.UserByLoginOrEmail(ctx, "startau")
	const content = `<p>My trip</p><img src="/wp-content/uploads/a.png" alt="Sea">`
	p := &store.Post{Type: "post", Title: "Trip", Slug: "trip", Status: "publish", AuthorID: u.ID, Content: content}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	if code, body, _ := wbOpen(t, author.c, base, p.ID); code != http.StatusForbidden || !strings.Contains(body, "action=edit") {
		t.Errorf("author opens it: %d %.200s", code, body)
	}
	doc := map[string]any{"site": map[string]any{"brand": "#0a7", "fontPair": "modern", "corners": "soft"}, "sections": []any{
		map[string]any{"id": "s_start1", "kind": "code", "name": "Page content", "hidden": false, "items": []any{}, "content": map[string]any{"html": content},
			"style": map[string]any{"palette": "light", "align": "left", "padding": 0, "titleSize": 40, "hideOn": []any{}}}}}
	_, render := wbrFixture(t, "initial")
	page := map[string]any{"title": "Trip", "slug": "trip", "description": "", "indexable": true}
	pub := wbrPublishBody(doc, render, 0, "publish", page)
	pub["serverRender"] = true
	code, v, _ := author.do(http.MethodPost, wbrDocPath(p.ID, "/publish"), pub, nil)
	if code != http.StatusUnprocessableEntity || wbrObj(v)["code"] != "wb_start_content" {
		t.Errorf("author publish: %d %v", code, v)
	}
	code, v, _ = author.do(http.MethodPut, wbrDocPath(p.ID, "/autosave"), map[string]any{"baseRev": 0, "doc": doc, "page": page}, nil)
	if code != http.StatusUnprocessableEntity {
		t.Errorf("author autosave: %d %v", code, v)
	}
	if got, _ := srv.store.GetPost(ctx, p.ID); got.Content != content {
		t.Fatalf("content changed: %q", got.Content)
	}

	if code, v, _ := admin.do(http.MethodPost, wbrDocPath(p.ID, "/publish"), pub, nil); code != http.StatusOK {
		t.Fatalf("admin publish: %d %v", code, v)
	}
	if row, err := srv.store.WebBuilder().Doc(ctx, p.ID); err != nil || !strings.Contains(row.HTML, "a.png") {
		t.Errorf("admin snapshot lacks the content: %v", err)
	}
	var kept int
	if err := srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM post_revisions WHERE post_id = $1 AND content = $2`, p.ID, content).Scan(&kept); err != nil || kept != 1 {
		t.Errorf("original revisions: %d %v", kept, err)
	}
	// Later, the author edits the page: its stored code section is kept, so nothing is refused or lost.
	_, _, _ = author.do(http.MethodPost, wbrDocPath(p.ID, "/lock"), map[string]any{"take": true}, nil)
	_, v, _ = author.do(http.MethodGet, wbrDocPath(p.ID, ""), nil, nil)
	pub = wbrPublishBody(wbrObj(wbrObj(v)["doc"]), render, 1, "publish", page)
	pub["serverRender"] = true
	if code, v, _ := author.do(http.MethodPost, wbrDocPath(p.ID, "/publish"), pub, nil); code != http.StatusOK {
		t.Errorf("author after admin: %d %v", code, v)
	}
	if row, err := srv.store.WebBuilder().Doc(ctx, p.ID); err != nil || !strings.Contains(row.HTML, "a.png") {
		t.Errorf("the author's publish lost the stored content: %v", err)
	}
}
