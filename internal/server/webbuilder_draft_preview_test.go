package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// The preview of a page nobody published yet shows the page, drawn from the user's autosave, inside the site
// and with a notice; nothing is stored by looking at it. After a publish newer changes are previewed the
// same way, and visitors and other editors never get them.
func TestWebBuilderDraftPreview(t *testing.T) {
	srv, base, admin := wbfStart(t)
	ctx := context.Background()
	wb := srv.store.WebBuilder()
	p := &store.Post{Type: "page", Title: "Draft Preview", Slug: "draft-preview", Status: "draft", AuthorID: 1}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	save := func(headline string) {
		t.Helper()
		doc, _ := wbrFixture(t, "initial")
		wbrObj(wbrObj(doc["sections"].([]any)[1])["content"])["title"] = headline
		raw, _ := json.Marshal(doc)
		if err := wb.SaveDraft(ctx, &store.WebBuilderDraft{PostID: p.ID, UserID: 1, Doc: raw}); err != nil {
			t.Fatal(err)
		}
	}
	preview := base + "/?page_id=" + itoa64(p.ID) + "&preview=true"

	save("Never published headline")
	code, body, _ := get(t, admin, preview)
	if code != http.StatusOK || !strings.Contains(body, "Never published headline") || !strings.Contains(body, "wb-page") {
		t.Fatalf("preview of a page never published: %d\n%.1500s", code, body)
	}
	if !strings.Contains(body, "Visitors do not see them until you publish.") {
		t.Error("no notice that this is a draft")
	}
	if d, err := wb.Doc(ctx, p.ID); err == nil {
		t.Errorf("a preview stored a doc: rev %d", d.Rev)
	}
	if r := anonGet(t, preview); strings.Contains(bodyOf(r), "Never published headline") {
		t.Error("a visitor sees the draft")
	}

	// A second autosave is drawn anew.
	save("Second headline")
	if _, body, _ = get(t, admin, preview); !strings.Contains(body, "Second headline") || strings.Contains(body, "Never published headline") {
		t.Error("the preview shows the earlier autosave")
	}

	// Another editor without a draft of their own is told where the page is.
	other := hgSecondUser(t, srv, base, "othereditor", "editor")
	if _, body, _ = get(t, other, preview); strings.Contains(body, "Second headline") || !strings.Contains(body, "has not been published yet") ||
		!strings.Contains(body, "Open it in the editor") {
		t.Errorf("another editor's preview:\n%.1200s", body)
	}
}

// A published page with a newer autosave previews the autosave; visitors keep the published page.
func TestWebBuilderDraftPreviewPublished(t *testing.T) {
	srv, base, admin := wbfStart(t)
	ctx := context.Background()
	p := wbfPage(t, srv, "page", "Preview Changes", []string{}, "", "")
	doc, _ := wbrFixture(t, "initial")
	wbrObj(wbrObj(doc["sections"].([]any)[1])["content"])["title"] = "Changed headline"
	raw, _ := json.Marshal(doc)
	if err := srv.store.WebBuilder().SaveDraft(ctx, &store.WebBuilderDraft{PostID: p.ID, UserID: 1, Doc: raw, BaseRev: 1}); err != nil {
		t.Fatal(err)
	}
	_, body, _ := get(t, admin, wbfURL(base, p)+"?preview=true")
	if !strings.Contains(body, "Changed headline") || strings.Contains(body, wbfSnapshotMark) || !strings.Contains(body, "wb-preview-notice") {
		t.Errorf("preview:\n%.1500s", body)
	}
	for _, u := range []string{wbfURL(base, p), wbfURL(base, p) + "?preview=true"} {
		if b := bodyOf(anonGet(t, u)); !strings.Contains(b, wbfSnapshotMark) || strings.Contains(b, "Changed headline") {
			t.Errorf("a visitor at %s does not get the published page", u)
		}
	}
}
