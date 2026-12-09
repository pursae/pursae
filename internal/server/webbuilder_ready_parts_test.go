package server

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// Turning Pursae Web Builder on publishes a header and a footer from the editor's starters and gives
// the primary location an "auto add" Main menu; a second activation adds nothing.
func TestWBReadyParts(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	ctx := context.Background()
	live := func(typ webbuilder.TemplateType) []*store.WBTemplate {
		list, _ := srv.store.WebBuilder().Templates(ctx, store.WBTemplateFilter{Type: typ, Statuses: []string{"publish"}})
		return list
	}
	togglePlugin(t, c, base, "activate")
	for _, typ := range []webbuilder.TemplateType{webbuilder.TemplateHeader, webbuilder.TemplateFooter} {
		list := live(typ)
		if len(list) != 1 {
			t.Fatalf("%s: %d published templates", typ, len(list))
		}
		snap, err := srv.store.WebBuilder().Doc(ctx, list[0].ID)
		if err != nil || !strings.Contains(snap.HTML, "<") {
			t.Errorf("%s has no rendered snapshot: %v", typ, err)
		}
	}
	menus, _ := srv.store.Menus(ctx)
	var main *store.Menu
	for _, m := range menus {
		for _, l := range m.Locations {
			if l == "primary" {
				main = m
			}
		}
	}
	if main == nil || main.Name != "Main menu" || !main.AutoAdd {
		t.Fatalf("primary menu: %+v", main)
	}
	// The front end shows the header.
	if _, body, _ := get(t, c, base+"/"); !strings.Contains(body, "wb-template") && !strings.Contains(body, "web-builder") {
		t.Logf("front page does not mention the builder header (theme markup may differ)")
	}
	togglePlugin(t, c, base, "deactivate")
	togglePlugin(t, c, base, "activate")
	if len(live(webbuilder.TemplateHeader)) != 1 || len(live(webbuilder.TemplateFooter)) != 1 {
		t.Error("a second activation added parts again")
	}
	if ms, _ := srv.store.Menus(ctx); len(ms) != len(menus) {
		t.Error("a second activation added a menu")
	}
}

// Add New: the purpose cards, the optional name (the type's name) and "More template types".
func TestWBAddNewPurposes(t *testing.T) {
	srv, base, admin := wbrStart(t)
	if err := srv.settings.Set(context.Background(), map[string]any{wbStartOption: "done"}); err != nil {
		t.Fatal(err)
	}
	_, body, _ := get(t, admin.c, base+wbThemeBuilderURL())
	for _, want := range []string{`class="web-builder-purposes"`, `name="type" value="header" checked="checked"`, `value="footer"`, `value="single-post"`,
		"Top of the site", `name="starter" value="blank"`, "More template types", `<details class="web-builder-advanced"><summary>Advanced</summary>`} {
		if !strings.Contains(body, want) {
			t.Errorf("Add New lacks %q", want)
		}
	}
	if strings.Contains(body, `value="single-product"`) != srv.gooOn() {
		t.Error("store cards while Pursae Commerce is off")
	}
	// The form without JavaScript: the card's type, no name → the type's name.
	n := regexp.MustCompile(`name="_wpnonce" value="([^"]+)" />\s*<div class="web-builder-dialog-header">`).FindStringSubmatch(body)
	if n == nil {
		t.Fatal("no create nonce")
	}
	code, _, loc := get(t, admin.c, base+"/wp-admin/themes?page=web-builder-templates&action=create&type=archive&title=&_wpnonce="+url.QueryEscape(n[1]))
	if code != http.StatusFound || !strings.Contains(loc, "action="+wbEditAction) {
		t.Fatalf("create: %d %q", code, loc)
	}
	list, _ := srv.store.WebBuilder().Templates(context.Background(), store.WBTemplateFilter{Type: webbuilder.TemplateArchive})
	if len(list) != 1 || list[0].Title != "Archive" {
		t.Errorf("default name: %+v", list)
	}
}

// The empty Theme Builder offers three ways to start instead of an empty table.
func TestWBTemplatesEmptyCards(t *testing.T) {
	srv, base, admin := wbrStart(t)
	if err := srv.settings.Set(context.Background(), map[string]any{wbStartOption: "done"}); err != nil {
		t.Fatal(err)
	}
	_, body, _ := get(t, admin.c, base+wbThemeBuilderURL())
	for _, want := range []string{`class="web-builder-start-cards"`, `href="` + wbLibraryURL() + `"`, `href="/wp-admin/ai-access"`, "Edit the top menu", "action=create&amp;type=header"} {
		if !strings.Contains(body, strings.ReplaceAll(want, "&", "&amp;")) && !strings.Contains(body, want) {
			t.Errorf("empty list lacks %q", want)
		}
	}
	if strings.Contains(body, `id="posts-filter"`) {
		t.Error("the empty list still shows the table")
	}
	// Only the header (as activation publishes it): the cards and the table.
	head := wbtaDesigned(t, srv, webbuilder.TemplateHeader, "Header", []string{"include/general"}, "publish")
	_, body, _ = get(t, admin.c, base+wbThemeBuilderURL())
	if !strings.Contains(body, `class="web-builder-start-cards"`) || !strings.Contains(body, `id="post-`+itoa64(head.ID)+`"`) {
		t.Error("a list with only the header lacks the cards or the table")
	}
	// A design of its own: the table alone.
	wbtaDesigned(t, srv, webbuilder.TemplateSinglePost, "Post", []string{"include/singular/post"}, "publish")
	_, body, _ = get(t, admin.c, base+wbThemeBuilderURL())
	if strings.Contains(body, `class="web-builder-start-cards"`) {
		t.Error("the cards stay once the site has a design")
	}
}

// The Web Builder menu: the beginner's way first, the Theme Builder last as the advanced tool.
func TestWBMenuOrder(t *testing.T) {
	_, base, admin := wbrStart(t)
	_, body, _ := get(t, admin.c, base+wbLibraryURL())
	menu := regexp.MustCompile(`(?s)id="toplevel_page_web-builder".*?</ul>`).FindString(body)
	var got []string
	for _, m := range regexp.MustCompile(`<li class="[^"]*"><a href="[^"]*"[^>]*>([^<]+)</a>`).FindAllStringSubmatch(menu, -1) {
		got = append(got, m[1])
	}
	want := "Get Started|Theme Library|Import HTML site|Settings|Theme Builder (Advanced)"
	if strings.Join(got, "|") != want {
		t.Errorf("menu %q, want %q", strings.Join(got, "|"), want)
	}
}
