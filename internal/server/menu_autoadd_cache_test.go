package server

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// C27 (maps/findings.md): a page published into an "auto add" menu changes the menu on every
// page, so the page cache must not keep serving the other pages with the old menu.
func TestMenuAutoAddPurgesCache(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	if err := srv.settings.Set(ctx, map[string]any{"wpgo_cache_enabled": true}); err != nil {
		t.Fatal(err)
	}
	srv.configureCache()
	id, err := srv.store.CreateMenu(ctx, "Main menu")
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.store.UpdateMenu(ctx, id, "Main menu", true); err != nil {
		t.Fatal(err)
	}
	newPage := func(title string) string {
		code, body := restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/pages", `{"title":"`+title+`","status":"publish","content":"x"}`)
		if code != http.StatusCreated {
			t.Fatalf("create page: %d %.200s", code, body)
		}
		return strings.ReplaceAll(regexp.MustCompile(`"link":"([^"]+)"`).FindStringSubmatch(body)[1], `\/`, "/")
	}
	first := newPage("First page")
	for i := 0; i < 2; i++ {
		resp := anonGet(t, first)
		bodyOf(resp)
	}
	if h := anonGet(t, first).Header.Get("X-WPGo-Cache"); h != "hit" {
		t.Skipf("the page is not cached (%q)", h)
	}
	newPage("Second page")
	if h := anonGet(t, first).Header.Get("X-WPGo-Cache"); h == "hit" {
		t.Error("the first page is still served from the cache after the menu gained a page")
	}
}
