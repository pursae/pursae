package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// With Pursae Multi Language on, cached pages keep their media:<id> tags: changing an image's alt
// text drops the page that shows it (it used to stay until its lifetime ran out).
func TestGolylangCachedPageFollowsMedia(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	ctx := context.Background()
	if err := srv.settings.Set(ctx, map[string]any{golylangSetting: true, "wpgo_cache_enabled": true}); err != nil {
		t.Fatal(err)
	}
	srv.configureCache()
	if !srv.golylangOn() || !srv.pageCacheOn() {
		t.Skip("Multi Language or the page cache could not be switched on")
	}
	a := &store.Attachment{UploaderID: 1, Slug: "hero", FilePath: "2026/12/hero.png", Mime: "image/png", Title: "Hero"}
	if err := srv.store.InsertAttachment(ctx, a); err != nil {
		t.Fatal(err)
	}
	code, out := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/posts",
		`{"title":"With image","status":"publish","content":"<p>x</p>","featured_media":`+itoa64(a.ID)+`}`)
	if code != http.StatusCreated {
		t.Fatalf("post: %d %s", code, out)
	}
	var p struct {
		Link string `json:"link"`
	}
	_ = json.Unmarshal([]byte(out), &p)
	anonGet(t, p.Link)
	if r := anonGet(t, p.Link); r.Header.Get("X-WPGo-Cache") != "hit" {
		t.Skipf("the post page is not cached: %q", r.Header.Get("X-WPGo-Cache"))
	}
	if code, out := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/media/"+itoa64(a.ID), `{"alt_text":"Brand new alt"}`); code != http.StatusOK {
		t.Fatalf("media update: %d %s", code, out)
	}
	r := anonGet(t, p.Link)
	if r.Header.Get("X-WPGo-Cache") == "hit" {
		t.Errorf("the page with the changed image still comes from the cache")
	}
	if b := bodyOf(r); strings.Contains(b, "hero.png") && !strings.Contains(b, "Brand new alt") {
		t.Errorf("the page shows the old alt text")
	}
}
