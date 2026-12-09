package server

import (
	"context"
	"net/http"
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
