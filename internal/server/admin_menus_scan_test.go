package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"wpgo/internal/store"
)

// A menu of 100 items (about 1200 form fields, more than ParseMultipartForm's part limit) saves
// from the Menus screen's multipart form.
func TestNavMenusSaveManyItems(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	ctx := context.Background()
	menu, err := srv.store.CreateMenu(ctx, "Mega")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for i := 0; i < 100; i++ {
		it := &store.EditItem{MenuID: menu, Kind: "custom", Object: "custom", URL: "https://example.org/", Label: fmt.Sprintf("L%d", i), Status: "publish", Order: i + 1}
		if err := srv.store.AddMenuItem(ctx, it); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, itoa64(it.ID))
	}
	_, body, _ := get(t, c, base+"/wp-admin/nav-menus?menu="+itoa64(menu))
	nonce := regexp.MustCompile(`name="update-nav-menu-nonce" value="([^"]+)"`).FindStringSubmatch(body)
	if nonce == nil {
		t.Fatal("no update-nav-menu-nonce")
	}
	form := url.Values{"action": {"update"}, "menu": {itoa64(menu)}, "menu-name": {"Mega"}, "update-nav-menu-nonce": {nonce[1]}}
	for i, id := range ids {
		for _, f := range []string{"menu-item-object-id", "menu-item-object", "menu-item-parent-id", "menu-item-type", "menu-item-attr-title",
			"menu-item-target", "menu-item-classes", "menu-item-xfn", "menu-item-description"} {
			form.Set(f+"["+id+"]", "")
		}
		form.Set("menu-item-db-id["+id+"]", id)
		form.Set("menu-item-position["+id+"]", fmt.Sprint(i+1))
		form.Set("menu-item-title["+id+"]", fmt.Sprintf("New %d", i))
		form.Set("menu-item-url["+id+"]", "https://example.org/")
	}
	if code, out := postMultipart(t, c, base+"/wp-admin/nav-menus", form); code != http.StatusOK && code != http.StatusFound {
		t.Fatalf("save: %d %.300s", code, out)
	}
	items, _ := srv.store.MenuItems(ctx, menu)
	if len(items) != 100 || items[99].Label != "New 99" {
		t.Fatalf("items after save: %d, last %q", len(items), items[len(items)-1].Label)
	}
}

// "Automatically add new top-level pages" adds a page when it is published, not when an already
// published page is edited; a deleted category leaves the menu.
func TestMenuAutoAddOnPublishOnlyAndDeletedTerm(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	menu, err := srv.store.CreateMenu(ctx, "Main")
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.store.UpdateMenu(ctx, menu, "Main", true); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour)
	old := &store.Post{Type: "page", Status: "publish", Title: "Privacy", Slug: "privacy-x", AuthorID: 1, PublishedAt: &at}
	if err := srv.store.InsertPost(ctx, old); err != nil {
		t.Fatal(err)
	}
	if code, body := restSend(t, c, ts.URL, http.MethodPost, fmt.Sprintf("/wp-json/wp/v2/pages/%d", old.ID), `{"content":"edited"}`); code != http.StatusOK {
		t.Fatalf("edit: %d %s", code, body)
	}
	count := func() int {
		var n int
		_ = srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM menu_items WHERE menu_id = $1`, menu).Scan(&n)
		return n
	}
	if n := count(); n != 0 {
		t.Fatalf("editing a published page added it to the menu (%d items)", n)
	}
	if code, body := restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/pages", `{"title":"Fresh","status":"publish"}`); code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	if n := count(); n != 1 {
		t.Fatalf("publishing a new page: %d menu items, want 1", n)
	}

	// A category in the menu, then deleted: its item is not drawn.
	cat := &store.Term{Taxonomy: "category", Name: "Gone", Slug: "gone"}
	if err := srv.store.InsertTerm(ctx, cat); err != nil {
		t.Fatal(err)
	}
	if err := srv.store.AddMenuItem(ctx, &store.EditItem{MenuID: menu, Kind: "taxonomy", Object: "category", TargetID: cat.ID, Label: "MY", Status: "publish", Order: 5}); err != nil {
		t.Fatal(err)
	}
	if err := srv.store.DeleteTerm(ctx, cat, 0); err != nil {
		t.Fatal(err)
	}
	items, _ := srv.store.MenuTree(ctx, menu)
	for _, it := range srv.resolveMenu(ctx, items, srv.links(ctx), &siteQuery{}) {
		if it.Kind == "taxonomy" {
			t.Fatalf("deleted category still in the menu: %+v", it)
		}
	}
}

// The Menus screen lists every category under View All, not only the 50 most used, and the
// Search tab finds categories.
func TestNavMenusAllCategoriesAndSearch(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	ctx := context.Background()
	for i := 0; i < 60; i++ {
		if err := srv.store.InsertTerm(ctx, &store.Term{Taxonomy: "category", Name: fmt.Sprintf("Cat %02d", i), Slug: fmt.Sprintf("cat-%02d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := srv.store.CreateMenu(ctx, "Main"); err != nil {
		t.Fatal(err)
	}
	_, body, _ := get(t, c, base+"/wp-admin/nav-menus")
	if !strings.Contains(body, "Cat 59") || !strings.Contains(body, `id="quick-search-taxonomy-category"`) {
		t.Fatal("View All lacks categories past 50, or no category search")
	}
	_, out, _ := get(t, c, base+"/wp-admin/admin-ajax?action=menu-quick-search&type=quick-search-taxonomy-category&q=Cat+42&response-format=markup")
	if !strings.Contains(out, "Cat 42") {
		t.Fatalf("category search: %s", out)
	}
}
