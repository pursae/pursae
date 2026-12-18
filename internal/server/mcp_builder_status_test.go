package server

import (
	"context"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// What an agent's small Web Builder edit must leave alone: a private page stays private, a page
// written in another editor keeps its content, the user's unpublished editor draft is not replaced
// without asking, a page is never published empty, and a design imported as a draft does not put
// its header and footer on the live site.
func TestMCPWebBuilderKeepsWhatItShould(t *testing.T) {
	ts, c, srv := newTestServer(t, true)
	installAndLogin(t, ts, c)
	_, call := mcpTestAgent(t, ts.URL, c, "Careful agent", nil)
	ctx := context.Background()

	page := mcpStructured(t, "web_builder_build_page", call("web_builder_build_page", map[string]any{"title": "Members",
		"sections": []any{map[string]any{"kind": "hero", "content": map[string]any{"title": "Members only", "body": "Hello."}}}}))
	id := int64(page["post_id"].(float64))
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE posts SET status = 'private' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	// 1. No status given: the private page stays private.
	res := mcpStructured(t, "web_builder_edit_page", call("web_builder_edit_page", map[string]any{"post_id": id, "page": map[string]any{"description": "Typo fixed"}}))
	if res["status"] != "private" {
		t.Fatalf("private page now %v", res["status"])
	}
	if p, _ := srv.store.GetPost(ctx, id); p.Status != "private" {
		t.Fatalf("post status %s", p.Status)
	}

	// 2. An unpublished editor draft is not replaced without from_draft.
	if r := call("web_builder_edit_page", map[string]any{"post_id": id, "status": "draft", "ops": []any{map[string]any{"op": "add",
		"section": map[string]any{"kind": "text", "content": map[string]any{"title": "Draft only"}}}}}); r["isError"] == true {
		t.Fatalf("draft save: %s", mcpText(r))
	}
	r := call("web_builder_edit_page", map[string]any{"post_id": id, "page": map[string]any{"description": "Again"}})
	if r["isError"] != true || !strings.Contains(mcpText(r), "from_draft") {
		t.Fatalf("draft overwritten without asking: %s", mcpText(r))
	}
	if r := call("web_builder_build_page", map[string]any{"post_id": id, "mode": "append", "sections": []any{map[string]any{"kind": "text"}}}); r["isError"] != true {
		t.Fatalf("build_page replaced the draft without asking: %s", mcpText(r))
	}
	res = mcpStructured(t, "web_builder_edit_page", call("web_builder_edit_page", map[string]any{"post_id": id, "from_draft": true, "page": map[string]any{"description": "Again"}}))
	if outline, _ := res["sections"].([]any); len(outline) != 2 {
		t.Fatalf("from_draft did not start from the draft: %v", res["sections"])
	}
	if _, err := srv.store.WebBuilder().Draft(ctx, id, 1); err == nil {
		t.Error("the published draft is still there")
	}

	// 3. A page is never published without sections.
	got := mcpStructured(t, "web_builder_get_page", call("web_builder_get_page", map[string]any{"post_id": id}))
	var ops []any
	for _, s := range got["sections"].([]any) {
		ops = append(ops, map[string]any{"op": "remove", "section_id": s.(map[string]any)["id"]})
	}
	if r := call("web_builder_edit_page", map[string]any{"post_id": id, "ops": ops}); r["isError"] != true {
		t.Fatalf("a page was emptied: %s", mcpText(r))
	}

	// 4. A page written in another editor: append and page-only edits refuse instead of emptying it.
	old := &store.Post{Type: "page", Title: "Old about", Slug: "old-about", Status: "publish", AuthorID: 1,
		Content: "<!-- wp:paragraph --><p>Our story since 1990.</p><!-- /wp:paragraph -->", Meta: map[string]any{}}
	if err := srv.store.InsertPost(ctx, old); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		tool string
		args map[string]any
	}{
		{"web_builder_edit_page", map[string]any{"post_id": old.ID, "page": map[string]any{"description": "New"}}},
		{"web_builder_build_page", map[string]any{"post_id": old.ID, "mode": "append", "sections": []any{map[string]any{"kind": "cta"}}}},
	} {
		if r := call(x.tool, x.args); r["isError"] != true || !strings.Contains(mcpText(r), "another editor") {
			t.Errorf("%s on a block-editor page: %s", x.tool, mcpText(r))
		}
	}
	if p, _ := srv.store.GetPost(ctx, old.ID); !strings.Contains(p.Content, "Our story since 1990.") {
		t.Errorf("the old content is gone: %q", p.Content)
	}

	// 5. A code import saved as a draft keeps its header and footer off the live site.
	imp := mcpStructured(t, "web_builder_import_html", call("web_builder_import_html", map[string]any{"html": codeTestPage, "method": "code",
		"templates": true, "status": "draft", "title": "Draft design"}))
	hdr, _ := imp["header_template"].(map[string]any)
	if hdr == nil || hdr["live"] != false {
		t.Fatalf("draft import templates: %v", imp)
	}
	if p, _ := srv.store.GetPost(ctx, int64(hdr["id"].(float64))); p == nil || p.Status != "draft" {
		t.Fatalf("draft import published its header template: %+v", p)
	}
	if home := fetchPage(t, ts.URL+"/"); strings.Contains(home, `<header class="ln">`) {
		t.Error("the draft design's header is on the live home page")
	}
}
