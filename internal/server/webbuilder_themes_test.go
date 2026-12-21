package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"wpgo/internal/store"

	"wpgo/internal/webbuilder"
)

// Tests of the theme library of Pursae Web Builder (webbuilder_themes.go). The unit test reads the
// packages in library/themes; the integration test needs PURSAE_TEST_ADMIN_DB / PURSAE_TEST_DB.

func TestWBThemePacksOfTheLibrary(t *testing.T) {
	entries, err := os.ReadDir(themeLibraryDir)
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{themeLibrary: os.DirFS(themeLibraryDir)}
	n := 0
	for _, lt := range dirLibraryThemes(srv.themeLibrary) {
		if lt.Manifest.WebBuilder == "" {
			continue
		}
		n++
		pack, _, err := srv.wbThemePackOf(context.Background(), &lt)
		if err != nil || pack == nil {
			t.Errorf("%s: %v", lt.Manifest.Slug, err)
			continue
		}
		types := map[string]bool{}
		for _, tp := range pack.Templates {
			types[tp.Type] = true
			res, perr := webbuilder.ParseDoc(wbThemeTokens(tp.Doc, map[string]string{"hero": "/x.jpg", "about": "/y.jpg"}), webbuilder.DocOptions{UnfilteredHTML: true})
			if perr != nil || !res.Valid() {
				t.Errorf("%s/%s: %v %v", lt.Manifest.Slug, tp.Key, perr, res.Errors)
			}
		}
		for _, want := range []string{"layout", "front-page", "single-post", "single-page", "archive", "search-results", "error-404"} {
			if !types[want] {
				t.Errorf("%s has no %s template", lt.Manifest.Slug, want)
			}
		}
	}
	if n < 3 || len(entries) < n {
		t.Errorf("%d library themes carry builder parts, want at least the toy shop, pet store and plant shop", n)
	}
}

func TestWBThemePackValidation(t *testing.T) {
	good := wbPackTemplate{Key: "header", Type: "header", Conditions: []string{"include/general"}, Doc: []byte(`{"sections":[]}`)}
	cases := map[string]wbThemePack{
		"format":    {Format: "x", Version: 1, Templates: []wbPackTemplate{good}},
		"none":      {Format: wbThemeFormat, Version: 1},
		"type":      {Format: wbThemeFormat, Version: 1, Templates: []wbPackTemplate{{Key: "a", Type: "nope", Conditions: []string{"include/general"}, Doc: good.Doc}}},
		"single":    {Format: wbThemeFormat, Version: 1, Templates: []wbPackTemplate{{Key: "a", Type: "single", Conditions: []string{"include/general"}, Doc: good.Doc}}},
		"dup key":   {Format: wbThemeFormat, Version: 1, Templates: []wbPackTemplate{good, good}},
		"condition": {Format: wbThemeFormat, Version: 1, Templates: []wbPackTemplate{{Key: "a", Type: "header", Conditions: []string{"include/bogus"}, Doc: good.Doc}}},
		"no rule":   {Format: wbThemeFormat, Version: 1, Templates: []wbPackTemplate{{Key: "a", Type: "header", Doc: good.Doc}}},
	}
	for name, p := range cases {
		if err := p.validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ok := wbThemePack{Format: wbThemeFormat, Version: 1, Templates: []wbPackTemplate{good}}
	if err := ok.validate(); err != nil {
		t.Errorf("good pack: %v", err)
	}
}

func TestWBThemeImportEndToEnd(t *testing.T) {
	srv, ts, admin := wbrStart(t)
	srv.themeLibrary = os.DirFS(themeLibraryDir)
	ctx := context.Background()

	code, v, _ := admin.do(http.MethodGet, "/web-builder/v2/themes", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("list: %d %v", code, v)
	}
	themes, _ := wbrObj(v)["themes"].([]any)
	if len(themes) < 3 {
		t.Fatalf("themes %v", v)
	}
	if wbrObj(v)["storeOn"] != srv.gooOn() {
		t.Errorf("storeOn %v, Commerce on: %v", wbrObj(v)["storeOn"], srv.gooOn())
	}
	card := wbrObj(themes[0])
	if len(card["templates"].([]any)) < 7 || card["imported"] != false {
		t.Errorf("card %v", card)
	}

	// A site with its own header: it is replaced (disabled), never deleted.
	old := wbtTemplate(t, srv, webbuilder.TemplateHeader, "My header", []string{"include/general"}, 0, "publish")
	slug := "kite-and-crayon"
	base := "/web-builder/v2/themes/" + slug

	if code, _, _ := admin.do(http.MethodPost, base+"/import", map[string]any{"mode": "nope"}, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("bad mode: %d", code)
	}
	if code, _, _ := admin.do(http.MethodPost, "/web-builder/v2/themes/no-such-theme/import", map[string]any{}, nil); code != http.StatusNotFound {
		t.Errorf("unknown theme: %d", code)
	}

	importIt := func(mode string) (map[string]any, []int64, []int64) {
		code, v, _ := admin.do(http.MethodPost, base+"/import", map[string]any{"mode": mode}, nil)
		if code != http.StatusOK {
			t.Fatalf("import %s: %d %v", mode, code, v)
		}
		o := wbrObj(v)
		var tpl, pg []int64
		for _, x := range o["templates"].([]any) {
			tpl = append(tpl, int64(wbrObj(x)["id"].(float64)))
		}
		for _, x := range o["pages"].([]any) {
			pg = append(pg, int64(wbrObj(x)["id"].(float64)))
		}
		return o, tpl, pg
	}
	publish := func(ids []int64, o map[string]any, key string) {
		doc, render := wbrFixture(t, "initial")
		for i, x := range o[key].([]any) {
			rev := int(wbrObj(x)["rev"].(float64))
			page := map[string]any{"title": wbrObj(x)["title"], "slug": "x" + itoa64(ids[i]), "indexable": true}
			if code, v, _ := admin.do(http.MethodPost, wbrDocPath(ids[i], "/publish"), wbrPublishBody(doc, render, rev, "publish", page), nil); code != http.StatusOK {
				t.Fatalf("publish %d: %d %v", ids[i], code, v)
			}
		}
	}

	o, tpl, pg := importIt("replace")
	if len(tpl) != 7 || len(pg) != 2 || o["media"].(float64) < 10 {
		t.Fatalf("import: %d templates, %d pages, %v images", len(tpl), len(pg), o["media"])
	}
	// Nothing of the theme is live before the editor published it, and the old header still is.
	if p, _ := srv.store.GetPost(ctx, tpl[0]); p.Status != "draft" {
		t.Errorf("imported template is %s", p.Status)
	}
	if p, _ := srv.store.GetPost(ctx, old.ID); p.Status != "publish" {
		t.Errorf("old header is %s before finish", p.Status)
	}
	publish(tpl, o, "templates")
	publish(pg, o, "pages")
	code, v, _ = admin.do(http.MethodPost, base+"/finish", map[string]any{"mode": "replace", "templates": tpl, "pages": pg}, nil)
	if code != http.StatusOK {
		t.Fatalf("finish: %d %v", code, v)
	}
	if d, _ := wbrObj(v)["disabled"].([]any); len(d) != 1 || d[0] != "My header" {
		t.Errorf("disabled %v", v)
	}
	if wbrObj(v)["menus"].(float64) < 1 {
		t.Errorf("menus %v", v)
	}
	// Commerce is off: the demo's shop links (kite-and-crayon has /shop/, /my-account/ and product
	// categories) are left out of the menus instead of leading to "page not found".
	if !srv.gooOn() {
		var urls []string
		rows, err := srv.store.Pool.Query(ctx, `SELECT url FROM menu_items WHERE url <> ''`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var u string
			_ = rows.Scan(&u)
			urls = append(urls, u)
		}
		rows.Close()
		for _, u := range urls {
			if wbThemeStoreLink(u) {
				t.Errorf("store link %q in a menu while Commerce is off (all: %v)", u, urls)
			}
		}
	}
	if p, _ := srv.store.GetPost(ctx, old.ID); p.Status != "draft" {
		t.Errorf("old header is %s after finish", p.Status)
	}
	// The theme's site layout draws both regions: no ready header or footer is added beside it.
	for _, typ := range []webbuilder.TemplateType{webbuilder.TemplateHeader, webbuilder.TemplateFooter} {
		if list, _ := srv.store.WebBuilder().Templates(ctx, store.WBTemplateFilter{Type: typ, Statuses: []string{"publish"}}); len(list) != 0 {
			t.Errorf("a live %s beside the theme's layout: %v", typ, list[0].Title)
		}
	}
	// Foreign ids are ignored: only the theme's own posts count.
	other := wbtTemplate(t, srv, webbuilder.TemplateFooter, "Own footer", []string{"include/general"}, 0, "publish")
	if code, v, _ := admin.do(http.MethodPost, base+"/finish", map[string]any{"mode": "replace", "templates": []int64{other.ID}}, nil); code != http.StatusOK || len(wbrObj(v)["disabled"].([]any)) != 0 {
		t.Errorf("foreign finish: %d %v", code, v)
	}
	if p, _ := srv.store.GetPost(ctx, other.ID); p.Status != "publish" {
		t.Errorf("a foreign template was touched: %s", p.Status)
	}

	liveHTML := map[int64]string{}
	for _, id := range append(append([]int64{}, tpl...), pg...) {
		row, err := srv.store.WebBuilder().Doc(ctx, id)
		if err != nil || row.HTML == "" {
			t.Fatalf("published part %d has no snapshot: %v", id, err)
		}
		liveHTML[id] = row.HTML
	}
	// Idempotent: the same posts come back, no new images, no copies.
	o2, tpl2, pg2 := importIt("replace")
	if len(tpl2) != len(tpl) || tpl2[0] != tpl[0] || pg2[0] != pg[0] || o2["media"].(float64) != 0 {
		t.Errorf("second import: %v %v media %v (first %v %v)", tpl2, pg2, o2["media"], tpl, pg)
	}
	// Until the editor publishes the re-imported designs the live templates and pages keep their
	// snapshots (a stopped import must not blank the site's header), and nothing reads as drift.
	for id, html := range liveHTML {
		row, err := srv.store.WebBuilder().Doc(ctx, id)
		if err != nil || row.HTML != html {
			t.Errorf("re-import blanked or changed the live snapshot of %d: %v", id, err)
		}
		if drifted, _ := srv.wbDetectDrift(ctx, id); drifted {
			t.Errorf("re-imported %d reads as edited outside the builder", id)
		}
	}
	if idx := srv.wbTemplateIndex(ctx); idx.entry(tpl[0]) == nil || !idx.entry(tpl[0]).HasHTML {
		t.Errorf("the re-imported live header left the template index")
	}
	// A fresh import's drafts do not read as drift either (content_hash is the post's content).
	_, fresh, _ := importIt("keep")
	if drifted, _ := srv.wbDetectDrift(ctx, fresh[0]); drifted {
		t.Errorf("a freshly imported template reads as edited outside the builder")
	}
	// Keep: drafts of their own, the live templates stay.
	_, kept, _ := importIt("keep")
	if kept[0] == tpl[0] {
		t.Error("keep reused a live template")
	}
	if p, _ := srv.store.GetPost(ctx, tpl[0]); p.Status != "publish" {
		t.Errorf("a live template changed in keep mode: %s", p.Status)
	}

	// Capabilities: an editor may not list or import.
	editor := wbrUser(t, srv, ts, "themeeditor", "editor")
	if code, _, _ := editor.do(http.MethodGet, "/web-builder/v2/themes", nil, nil); code != http.StatusForbidden {
		t.Errorf("editor list: %d", code)
	}
	if code, _, _ := editor.do(http.MethodPost, base+"/import", map[string]any{}, nil); code != http.StatusForbidden {
		t.Errorf("editor import: %d", code)
	}
	if code, _, _ := admin.do(http.MethodGet, "/web-builder/v2/themes", nil, map[string]string{"X-WB-Api": "0"}); code != http.StatusConflict {
		t.Errorf("handshake: %d", code)
	}
}

func TestWBThemeStoreLink(t *testing.T) {
	for u, want := range map[string]bool{
		"/shop/": true, "/shop": true, "/product-category/toys/": true, "/my-account/": true, "/cart/": true,
		"https://example.test/checkout/": true, "/product/mug/": true,
		"/about/": false, "/shopping-guide/": false, "/products-we-love/": false, "#contact": false, "https://example.test/": false,
	} {
		if got := wbThemeStoreLink(u); got != want {
			t.Errorf("wbThemeStoreLink(%q) = %v, want %v", u, got, want)
		}
	}
}

// Importing a theme again does not overwrite a page the owner edited since: the page is reported
// under "kept" and its live content stays. Pages left as the theme made them are imported again.
func TestWBThemeReimportKeepsEditedPages(t *testing.T) {
	srv, _, admin := wbrStart(t)
	srv.themeLibrary = os.DirFS(themeLibraryDir)
	ctx := context.Background()
	base := "/web-builder/v2/themes/kite-and-crayon"
	importIt := func() map[string]any {
		code, v, _ := admin.do(http.MethodPost, base+"/import", map[string]any{"mode": "replace"}, nil)
		if code != http.StatusOK {
			t.Fatalf("import: %d %v", code, v)
		}
		return wbrObj(v)
	}
	ids := func(o map[string]any, key string) []int64 {
		var out []int64
		for _, x := range asList(o[key]) {
			out = append(out, int64(wbrObj(x)["id"].(float64)))
		}
		return out
	}
	o := importIt()
	tpl, pg := ids(o, "templates"), ids(o, "pages")
	if len(pg) < 2 {
		t.Fatalf("pages: %v", o["pages"])
	}
	doc, render := wbrFixture(t, "initial")
	for i, x := range asList(o["pages"]) {
		rev := int(wbrObj(x)["rev"].(float64))
		page := map[string]any{"title": wbrObj(x)["title"], "slug": "p" + itoa64(pg[i]), "indexable": true}
		if code, v, _ := admin.do(http.MethodPost, wbrDocPath(pg[i], "/publish"), wbrPublishBody(doc, render, rev, "publish", page), nil); code != http.StatusOK {
			t.Fatalf("publish %d: %d %v", pg[i], code, v)
		}
	}
	if code, v, _ := admin.do(http.MethodPost, base+"/finish", map[string]any{"mode": "replace", "templates": tpl, "pages": pg}, nil); code != http.StatusOK {
		t.Fatalf("finish: %d %v", code, v)
	}
	// The owner edits the first page after the import.
	row, err := srv.store.WebBuilder().Doc(ctx, pg[0])
	if err != nil {
		t.Fatal(err)
	}
	edited := map[string]any{"title": "Our own words", "slug": "p" + itoa64(pg[0]), "indexable": true}
	if code, v, _ := admin.do(http.MethodPost, wbrDocPath(pg[0], "/publish"), wbrPublishBody(doc, render, row.Rev, "publish", edited), nil); code != http.StatusOK {
		t.Fatalf("edit: %d %v", code, v)
	}
	before, _ := srv.store.WebBuilder().Doc(ctx, pg[0])
	o2 := importIt()
	kept := ids(o2, "kept")
	if len(kept) != 1 || kept[0] != pg[0] {
		t.Fatalf("kept %v, want [%d] (pages %v)", o2["kept"], pg[0], o2["pages"])
	}
	for _, id := range ids(o2, "pages") {
		if id == pg[0] {
			t.Error("the edited page was imported again")
		}
	}
	after, _ := srv.store.WebBuilder().Doc(ctx, pg[0])
	if after.Rev != before.Rev || string(after.Page) != string(before.Page) {
		t.Errorf("the edited page changed: rev %d → %d", before.Rev, after.Rev)
	}
	if p, _ := srv.store.GetPost(ctx, pg[0]); p.Title != "Our own words" {
		t.Errorf("title %q", p.Title)
	}
	// Finishing without the kept page still finds it, so the theme's menus link to it.
	code, v, _ := admin.do(http.MethodPost, base+"/finish", map[string]any{"mode": "replace", "templates": tpl, "pages": []int64{}}, nil)
	if code != http.StatusOK {
		t.Fatalf("second finish: %d %v", code, v)
	}
	if got := fmt.Sprint(wbrObj(v)["pages"]); !strings.Contains(got, "/p"+itoa64(pg[0])) {
		t.Errorf("second finish: pages %s, want the kept page p%d among them", got, pg[0])
	}
}
