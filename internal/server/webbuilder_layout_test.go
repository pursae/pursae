package server

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// A site layout (TemplateLayout) fills the header and footer regions from one doc cut at its
// slot; it beats header / footer templates, a page's own choice still replaces one region, a page
// may take a region from another layout, and an empty region prints nothing (no theme default).
func TestWBThemeFrontLayout(t *testing.T) {
	srv, base, admin := wbtfStart(t)
	ctx := context.Background()
	slot := webbuilder.LayoutSlotMarkup
	wbtfTemplate(t, srv, webbuilder.TemplateHeader, "Old header", []string{"include/general"}, `<header>OLD-HEADER</header>`, "", "", nil)
	wbtfTemplate(t, srv, webbuilder.TemplateFooter, "Old footer", []string{"include/general"}, `<footer>OLD-FOOTER</footer>`, "", "", nil)
	alt := wbtfTemplate(t, srv, webbuilder.TemplateHeader, "Alt header", []string{}, `<header>ALT-HEADER</header>`, "", "", nil)

	// Header and footer templates alone, as before.
	wbtfPage(t, srv, "page", "Plain Page", `<section>PLAIN-MARK</section>`, "", `{"layout":"site"}`)
	_, body := wbtfGet(t, base+"/plain-page/")
	wbtfWant(t, "no layout", body, "PLAIN-MARK", "OLD-HEADER", "OLD-FOOTER")

	lay := wbtfTemplate(t, srv, webbuilder.TemplateLayout, "Main layout", []string{"include/general"},
		`<nav>LAYOUT-TOP</nav>`+slot+`<footer>LAYOUT-BOTTOM</footer>`, "", ".lay{color:red}", nil)
	other := wbtfTemplate(t, srv, webbuilder.TemplateLayout, "Other layout", []string{},
		`<nav>OTHER-TOP</nav>`+slot+`<footer>OTHER-BOTTOM</footer>`, "", "", nil)

	// The layout wins over the header and footer templates, its CSS printed once.
	_, body = wbtfGet(t, base+"/plain-page/")
	wbtfWant(t, "layout", body, "PLAIN-MARK", "LAYOUT-TOP", "LAYOUT-BOTTOM", `<div class="wb-part wb-part-header">`, `<div class="wb-part wb-part-footer">`)
	wbtfBad(t, "layout", body, "OLD-HEADER", "OLD-FOOTER", `id="site-header"`, `id="site-footer"`, "data-wb-layout-slot")
	if n := strings.Count(body, `id="wb-css-`+itoa64(lay.ID)+`"`); n != 1 {
		t.Errorf("layout CSS printed %d times", n)
	}
	// The top region ends before the page, the bottom one starts after it.
	if i, j, k := strings.Index(body, "LAYOUT-TOP"), strings.Index(body, "PLAIN-MARK"), strings.Index(body, "LAYOUT-BOTTOM"); !(i < j && j < k) {
		t.Errorf("regions out of order: %d %d %d", i, j, k)
	}

	// A page's own choice replaces one region; another layout's id takes that layout's region.
	wbtfPage(t, srv, "page", "Mixed Page", `<section>MIXED-MARK</section>`, "", `{"layout":"site","header":"`+itoa64(alt.ID)+`","footer":"`+itoa64(other.ID)+`"}`)
	_, body = wbtfGet(t, base+"/mixed-page/")
	wbtfWant(t, "mixed", body, "MIXED-MARK", "ALT-HEADER", "OTHER-BOTTOM")
	wbtfBad(t, "mixed", body, "LAYOUT-TOP", "LAYOUT-BOTTOM", "OTHER-TOP", "OLD-HEADER", "OLD-FOOTER")
	wbtfPage(t, srv, "page", "No Footer", `<section>NOFOOT-MARK</section>`, "", `{"layout":"site","footer":"none"}`)
	_, body = wbtfGet(t, base+"/no-footer/")
	wbtfWant(t, "footer none", body, "NOFOOT-MARK", "LAYOUT-TOP")
	wbtfBad(t, "footer none", body, "LAYOUT-BOTTOM", `id="site-footer"`, "wb-part-footer")

	// A layout without a bottom region: no footer at all, not Hello Pursae's default.
	top := wbtTemplate(t, srv, webbuilder.TemplateLayout, "Top only", []string{"include/general"}, 10, "")
	wbtfPublish(t, srv, top.ID, `<nav>TOPONLY-TOP</nav>`+slot, "", "", nil)
	srv.wbTemplatesChanged(ctx)
	_, body = wbtfGet(t, base+"/plain-page/")
	wbtfWant(t, "top only", body, "PLAIN-MARK", "TOPONLY-TOP")
	wbtfBad(t, "top only", body, "LAYOUT-TOP", "LAYOUT-BOTTOM", "OLD-FOOTER", `id="site-footer"`, "wb-part-footer")

	// The admin bar: one Edit Layout for both regions.
	_, abody, _ := get(t, admin, base+"/plain-page/")
	if n := strings.Count(abody, "wp-admin-bar-web_builder_edit_layout"); n != 1 {
		t.Errorf("Edit Layout %d times", n)
	}
	wbtfWant(t, "admin bar", abody, html.EscapeString(wbEditURL(top.ID)))
	wbtfBad(t, "admin bar", abody, "wp-admin-bar-web_builder_edit_header", "wp-admin-bar-web_builder_edit_footer")

	// Previewing a draft layout shows it on any page, even over a page's own "none".
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE posts SET status = 'draft' WHERE id = $1`, other.ID); err != nil {
		t.Fatal(err)
	}
	srv.wbTemplatesChanged(ctx)
	_, abody, _ = get(t, admin, base+"/no-footer/?"+webbuilder.PreviewQuery+"="+itoa64(other.ID))
	wbtfWant(t, "layout preview", abody, "NOFOOT-MARK", "OTHER-TOP", "OTHER-BOTTOM")
}

// The page settings' picker lists site layouts next to header and footer templates.
func TestWBPartChoicesLayouts(t *testing.T) {
	srv, _, _ := wbtfStart(t)
	lay := wbtfTemplate(t, srv, webbuilder.TemplateLayout, "Main layout", []string{"include/general"}, `<nav>T</nav>`+webbuilder.LayoutSlotMarkup, "", "", nil)
	hdr := wbtfTemplate(t, srv, webbuilder.TemplateHeader, "Head", nil, `<header>H</header>`, "", "", nil)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/", nil)
	got := map[int64]webbuilder.TemplateType{}
	for _, ch := range srv.wbPartChoices(c) {
		got[ch.ID] = ch.Type
	}
	if got[lay.ID] != webbuilder.TemplateLayout || got[hdr.ID] != webbuilder.TemplateHeader {
		t.Errorf("choices: %v", got)
	}
}

// "Make a site layout": the stock header and footer become one published site layout (their
// sections around a slot), the pair is disabled, and the front prints the layout's two regions.
func TestWBMakeLayout(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	ctx := context.Background()
	togglePlugin(t, c, base, "activate")
	if err := srv.settings.Set(ctx, map[string]any{wbStartOption: "done"}); err != nil {
		t.Fatal(err)
	}
	wb := srv.store.WebBuilder()
	live := func(typ webbuilder.TemplateType) []*store.WBTemplate {
		list, _ := wb.Templates(ctx, store.WBTemplateFilter{Type: typ, Statuses: []string{"publish"}})
		return list
	}
	hdr, ftr := live(webbuilder.TemplateHeader), live(webbuilder.TemplateFooter)
	if len(hdr) != 1 || len(ftr) != 1 {
		t.Fatalf("ready parts: %d headers, %d footers", len(hdr), len(ftr))
	}
	_, body, _ := get(t, c, base+wbThemeBuilderURL())
	m := regexp.MustCompile(`<a href="([^"]+)" class="button" id="web-builder-make-layout">`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no Make a site layout offer")
	}
	r, _, loc := get(t, c, base+html.UnescapeString(m[1]))
	if r != http.StatusFound || !strings.Contains(loc, "layout_made=") {
		t.Fatalf("make layout: %d %s", r, loc)
	}
	lays := live(webbuilder.TemplateLayout)
	if len(lays) != 1 {
		t.Fatalf("%d published layouts", len(lays))
	}
	if len(live(webbuilder.TemplateHeader)) != 0 || len(live(webbuilder.TemplateFooter)) != 0 {
		t.Error("the header and footer are still published")
	}
	if !slices.Equal(lays[0].Conditions, hdr[0].Conditions) {
		t.Errorf("layout conditions %v, header's %v", lays[0].Conditions, hdr[0].Conditions)
	}
	d, err := wb.Doc(ctx, lays[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(d.HTML, webbuilder.LayoutSlotMarkup) != 1 {
		t.Fatalf("layout snapshot has no slot: %.300s", d.HTML)
	}
	if head, foot, ok := webbuilder.SplitLayout(d.HTML); !ok || !strings.Contains(head, "<nav") || foot == "" {
		t.Errorf("layout regions: ok %v, head nav %v, foot %d bytes", ok, strings.Contains(head, "<nav"), len(foot))
	}
	// The offer is gone; a second run changes nothing.
	_, body, _ = get(t, c, base+wbThemeBuilderURL())
	if strings.Contains(body, "web-builder-make-layout") {
		t.Error("offer still shown")
	}
	if _, _, err := srv.wbLayoutPair(ctx); err == nil {
		t.Error("a pair is still offered")
	}
	// The front: the layout's two regions around the page, no theme defaults.
	if err := srv.switchTheme(ctx, wbHelloSlug); err != nil {
		t.Fatal(err)
	}
	_, front, _ := get(t, c, base+"/")
	for _, want := range []string{`<div class="wb-part wb-part-header">`, `<div class="wb-part wb-part-footer">`, "wp-admin-bar-web_builder_edit_layout"} {
		if !strings.Contains(front, want) {
			t.Errorf("front lacks %q", want)
		}
	}
	if strings.Contains(front, "data-wb-layout-slot") {
		t.Error("the slot marker reached the front")
	}
}

// A site layout's region settings (its slot's content) reach the front: sticky / overlay classes
// on the header region, the footer-at-the-bottom body class; a header template gets none.
func TestWBThemeFrontLayoutRegions(t *testing.T) {
	srv, base, _ := wbtfStart(t)
	slot := webbuilder.LayoutSlotMarkup
	wbtfPage(t, srv, "page", "Region Page", `<section>REGION-MARK</section>`, "", `{"layout":"site"}`)
	_, body := wbtfGet(t, base+"/region-page/")
	wbtfBad(t, "no layout", body, "wb-part-sticky", "wb-part-overlay", "wb-foot-bottom", `id="wb-regions"`)

	doc := `{"sections":[{"id":"s_n","kind":"nav","content":{}},{"id":"s_s","kind":"slot","content":{"sticky":"1","overlay":"1","stretch":"1"}},{"id":"s_f","kind":"footer","content":{}}],"site":{}}`
	wbtfTemplate(t, srv, webbuilder.TemplateLayout, "Regions", []string{"include/general"},
		`<nav>REG-TOP</nav>`+slot+`<footer>REG-BOTTOM</footer>`, doc, "", nil)
	_, body = wbtfGet(t, base+"/region-page/")
	wbtfWant(t, "regions", body, "REGION-MARK", "REG-TOP", "REG-BOTTOM",
		`<div class="wb-part wb-part-header wb-part-sticky wb-part-overlay">`, "wb-foot-bottom", `<style id="wb-regions">`)
	if !regexp.MustCompile(`<body class="[^"]*\bwb-foot-bottom\b`).MatchString(body) {
		t.Error("wb-foot-bottom is not a body class")
	}
}

// A footer made as a copy of the header shares its section ids: the joined doc still has unique ids.
func TestWBLayoutDocUniqueIDs(t *testing.T) {
	part := `{"site":{},"sections":[{"id":"s_same01","kind":"layout","content":{},"items":[{"id":"n_a","sub":{"id":"s_same02","kind":"text","content":{}}}]},{"id":"%s","kind":"text","content":{}}]}`
	out, err := wbLayoutDoc([]byte(strings.Replace(part, "%s", "s_head01", 1)), []byte(strings.Replace(part, "%s", "s_foot01", 1)))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, m := range regexp.MustCompile(`"(s_[a-z0-9]+)"`).FindAllStringSubmatch(string(out), -1) {
		seen[m[1]]++
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("%s used %d times", id, n)
		}
	}
	if len(seen) != 7 || seen["s_foot01"] != 1 { // 3 + slot + 3
		t.Errorf("ids: %v", seen)
	}
}

// A footer hidden on some views the header shows on (or drawn with its own site look) cannot become
// part of one site layout without changing the site: Make a site layout refuses and says why.
func TestWBMakeLayoutRefusesMismatch(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	ctx := context.Background()
	togglePlugin(t, c, base, "activate")
	if err := srv.settings.Set(ctx, map[string]any{wbStartOption: "done"}); err != nil {
		t.Fatal(err)
	}
	wb := srv.store.WebBuilder()
	ftr, _ := wb.Templates(ctx, store.WBTemplateFilter{Type: webbuilder.TemplateFooter, Statuses: []string{"publish"}})
	if len(ftr) != 1 {
		t.Fatalf("footers: %d", len(ftr))
	}
	if err := wb.SetTemplateConditions(ctx, ftr[0].ID, []string{"include/general", "exclude/singular/page"}, ftr[0].Priority); err != nil {
		t.Fatal(err)
	}
	srv.wbTemplatesChanged(ctx)
	_, body, _ := get(t, c, base+wbThemeBuilderURL())
	m := regexp.MustCompile(`<a href="([^"]+)" class="button" id="web-builder-make-layout">`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no Make a site layout offer")
	}
	r, _, loc := get(t, c, base+html.UnescapeString(m[1]))
	if r != http.StatusFound || !strings.Contains(loc, "layout-mismatch") {
		t.Fatalf("make layout with a mismatched footer: %d %s", r, loc)
	}
	if ls, _ := wb.Templates(ctx, store.WBTemplateFilter{Type: webbuilder.TemplateLayout, Statuses: []string{"publish"}}); len(ls) != 0 {
		t.Error("a layout was made")
	}
	if f, _ := wb.Templates(ctx, store.WBTemplateFilter{Type: webbuilder.TemplateFooter, Statuses: []string{"publish"}}); len(f) != 1 {
		t.Error("the footer was turned off")
	}
}
