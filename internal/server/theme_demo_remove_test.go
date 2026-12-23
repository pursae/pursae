package server

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// Remove Demo Content keeps what was changed after the import, with everything it needs, and puts the rest
// in the trash; settings that were changed since stay as they are.
func TestRemoveDemoKeepsChangedContent(t *testing.T) {
	t.Run("with fingerprints", func(t *testing.T) { testRemoveDemoKeeps(t, false, false) })
	// Imports made before fingerprints were stored, finished and broken off.
	t.Run("import of 0.8.9", func(t *testing.T) { testRemoveDemoKeeps(t, true, false) })
	t.Run("unfinished import of 0.8.9", func(t *testing.T) { testRemoveDemoKeeps(t, true, true) })
}

func testRemoveDemoKeeps(t *testing.T, old, unfinished bool) {
	srv, _, _, th := demoFixture(t)
	ctx := context.Background()
	if err := srv.settings.Set(ctx, map[string]any{"blogname": "Before", "blogdescription": "Old line"}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.importThemeDemo(ctx, 1, th); err != nil {
		t.Fatal(err)
	}
	key := th.Slug
	id := func(typ, ref string) int64 {
		t.Helper()
		v := srv.demoItemID(ctx, "posts", typ, key, ref)
		if v == 0 {
			t.Fatalf("%s %s was not imported", typ, ref)
		}
		return v
	}
	about := id("page", "about")
	home := int64(srv.settings.Int("page_on_front"))
	if home == 0 {
		t.Fatal("the fixture sets no front page")
	}
	var all, media []int64
	all, _ = srv.demoIDs(ctx, `SELECT id FROM posts WHERE meta->>'_wpgo_demo' = $1`, key)
	media, _ = srv.demoIDs(ctx, `SELECT id FROM media WHERE meta->>'_wpgo_demo' = $1 ORDER BY id`, key)
	if old {
		rec := srv.demoRecord(key)
		rec.Sums, rec.Set, rec.SetMods = nil, nil, nil
		if unfinished {
			rec.Complete, rec.ImportedAt = false, ""
		}
		if err := srv.saveDemoRecord(ctx, key, rec); err != nil {
			t.Fatal(err)
		}
	}

	// The owner rewrites the About page with a demo picture and gives the site its name.
	pic, err := srv.store.GetAttachment(ctx, media[0])
	if err != nil {
		t.Fatal(err)
	}
	p := mustPost(t, srv, about)
	p.Content = `<p>We bake since 1987.</p><img src="/uploads/` + pic.FilePath + `">`
	if err := srv.store.UpdatePost(ctx, p, 1); err != nil {
		t.Fatal(err)
	}
	if err := srv.settings.Set(ctx, map[string]any{"blogname": "Corner Bakery"}); err != nil {
		t.Fatal(err)
	}

	res, err := srv.removeDemo(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Kept) != 1 || res.Kept[0].ID != about || res.Trashed != len(all)-1 {
		t.Fatalf("kept %+v, %d of %d in the trash", res.Kept, res.Trashed, len(all))
	}
	if got := mustPost(t, srv, about); got.Status != "publish" || !strings.Contains(got.Content, "1987") || got.Meta[demoMetaKey] != nil {
		t.Errorf("the changed page: %s %v", got.Status, got.Meta)
	}
	for _, o := range all {
		if o != about {
			if got := mustPost(t, srv, o); got.Status != "trash" || got.Meta[demoMetaKey] != nil {
				t.Errorf("%q is %s, marks %v", got.Title, got.Status, got.Meta[demoMetaKey])
			}
		}
	}
	if _, err := srv.store.GetAttachment(ctx, media[0]); err != nil {
		t.Error("the picture on the changed page was deleted")
	}
	for _, m := range media[1:] {
		if _, err := srv.store.GetAttachment(ctx, m); err == nil {
			t.Errorf("demo image %d is still there", m)
		}
	}
	if srv.settings.String("blogname") != "Corner Bakery" {
		t.Errorf("site title went back to %q", srv.settings.String("blogname"))
	}
	if srv.settings.String("show_on_front") != "posts" || srv.settings.Int("page_on_front") != 0 {
		t.Errorf("front page: %s %d", srv.settings.String("show_on_front"), srv.settings.Int("page_on_front"))
	}

	// The demo can come again; it does not take the owner's page over.
	if _, err := srv.importThemeDemo(ctx, 1, th); err != nil {
		t.Fatal(err)
	}
	if again := id("page", "about"); again == about {
		t.Error("a second import took the owner's page")
	}
	// A front page the owner changed stays the front page.
	home = int64(srv.settings.Int("page_on_front"))
	h := mustPost(t, srv, home)
	h.Title = "Welcome to the bakery"
	if err := srv.store.UpdatePost(ctx, h, 1); err != nil {
		t.Fatal(err)
	}
	if err := srv.removeThemeDemo(ctx, key); err != nil {
		t.Fatal(err)
	}
	if int64(srv.settings.Int("page_on_front")) != home || srv.settings.String("show_on_front") != "page" {
		t.Errorf("the changed home page is no longer the front page: %d", srv.settings.Int("page_on_front"))
	}
	if srv.settings.String("blogname") != "Corner Bakery" {
		t.Errorf("site title after the second round: %q", srv.settings.String("blogname"))
	}
}

// demoFixture is an installed site with the fixture theme of the test library active.
func demoFixture(t *testing.T) (*Server, *http.Client, string, *Theme) {
	t.Helper()
	t.Setenv("PURSAE_THEMES_DIR", t.TempDir())
	ts, c, srv := testServerBuilderOff(t)
	srv.themeLibrary = os.DirFS(libraryCopy(t))
	t.Cleanup(func() { unregisterTheme("wpgo-fixture") })
	installAndLogin(t, ts, c)
	ctx := context.Background()
	u, err := srv.store.UserByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.installNativeTheme(ctx, u, "wpgo-fixture", nil); err != nil {
		t.Fatal(err)
	}
	if err := srv.switchTheme(ctx, "wpgo-fixture"); err != nil {
		t.Fatal(err)
	}
	return srv, c, ts.URL, themeBySlug("wpgo-fixture")
}

// On a site with content of its own the title, tagline and front page stay unless their boxes are ticked.
func TestImportDemoAsksBeforeChangingTheSite(t *testing.T) {
	srv, c, base, th := demoFixture(t)
	ctx := context.Background()
	if srv.siteHasOwnContent(ctx) {
		t.Fatal("a new site counts as one with content")
	}
	if err := srv.settings.Set(ctx, map[string]any{"blogname": "Corner Bakery"}); err != nil {
		t.Fatal(err)
	}
	if err := srv.store.InsertPost(ctx, &store.Post{Type: "page", AuthorID: 1, Title: "Our bread", Status: "publish", CommentStatus: "closed", PingStatus: "closed",
		Format: "standard", Meta: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	_, body, _ := get(t, c, base+"/wp-admin/themes")
	m := regexp.MustCompile(`"wpgoDemoImport":"([^"]+)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no import link")
	}
	link := base + strings.ReplaceAll(m[1], `\u0026`, "&")
	_, body, _ = get(t, c, link)
	if strings.Contains(body, `name="demo_title" value="1" checked`) || strings.Contains(body, `name="demo_front" value="1" checked`) || !strings.Contains(body, "Your site already has content") {
		t.Error("the confirm screen ticks the boxes on a site with content")
	}
	if code, _, _ := post(t, c, strings.Replace(link, "_wpnonce=", "_wpnonce=x", 1), url.Values{}); code != http.StatusForbidden {
		t.Errorf("bad nonce: %d", code)
	}
	if code, _, loc := post(t, c, link, url.Values{}); code != http.StatusFound || !strings.Contains(loc, "demo=imported") {
		t.Fatalf("import: %d %s", code, loc)
	}
	if srv.settings.String("blogname") != "Corner Bakery" || srv.settings.String("show_on_front") != "posts" {
		t.Errorf("changed without asking: %q %s", srv.settings.String("blogname"), srv.settings.String("show_on_front"))
	}
	if srv.demoItemID(ctx, "posts", "page", th.Slug, "about") == 0 {
		t.Error("the demo pages did not come")
	}

	// The notice after the removal names what stayed.
	about := mustPost(t, srv, srv.demoItemID(ctx, "posts", "page", th.Slug, "about"))
	about.Title = "Who <we> are"
	if err := srv.store.UpdatePost(ctx, about, 1); err != nil {
		t.Fatal(err)
	}
	_, body, _ = get(t, c, base+"/wp-admin/themes")
	m = regexp.MustCompile(`"wpgoDemoRemove":"([^"]+)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no remove link")
	}
	_, _, loc := get(t, c, base+strings.ReplaceAll(m[1], `\u0026`, "&"))
	_, body, _ = get(t, c, base+loc)
	for _, want := range []string{"were moved to the Trash", "These stayed because you had changed them", "Who &lt;we&gt; are"} {
		if !strings.Contains(body, want) {
			t.Errorf("the notice lacks %q (%s)", want, loc)
		}
	}
	if srv.settings.String("blogname") != "Corner Bakery" {
		t.Errorf("removal changed the title to %q", srv.settings.String("blogname"))
	}
}
