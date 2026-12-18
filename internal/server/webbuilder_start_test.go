package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

var wbsNonceRE = regexp.MustCompile(`name="_wpnonce" value="([^"]+)"`)

func wbsNonce(t *testing.T, body string) string {
	t.Helper()
	m := wbsNonceRE.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no nonce on Get Started: %.400s", body)
	}
	return m[1]
}

// Web Builder › Get Started: a new builder site lands on it from Theme Builder; the AI answer
// creates an Application Password shown once in a ready message; the screen's poll and
// "Open in the editor" follow what was built.
func TestWBStartFlow(t *testing.T) {
	srv, base, admin := wbrStart(t)
	ctx := context.Background()
	start := base + wbStartURL()

	// Theme Builder on a site without templates sends the first visit to Get Started.
	if code, _, _ := get(t, admin.c, base+wbThemeBuilderURL()+"&from=start"); code != http.StatusOK {
		t.Errorf("the wizard's Theme Builder link redirects back: %d", code)
	}
	if code, _, loc := get(t, admin.c, base+wbThemeBuilderURL()); code != http.StatusFound || loc != wbStartURL() {
		t.Fatalf("Theme Builder before Get Started: %d %q", code, loc)
	}
	code, body, _ := get(t, admin.c, start)
	if code != http.StatusOK {
		t.Fatalf("Get Started: %d", code)
	}
	for _, want := range []string{"build your website", "Build it with AI", "design it myself", `href="` + wbStartURL() + `&amp;step=self"`, "login-mascot.js", "web-builder-start.js"} {
		if !strings.Contains(body, want) {
			t.Errorf("Get Started lacks %q", want)
		}
	}
	if i, j := strings.Index(body, `<div class="wrap wbs`), strings.Index(body, "web-builder-start.js"); i < 0 || j < i {
		t.Error("Get Started markup")
	} else if part := body[i:j]; strings.Contains(part, ` style="`) || strings.Contains(part, " onclick=") {
		t.Error("inline style or handler attribute (admin CSP)")
	}
	nonce := wbsNonce(t, body)

	// The gallery step embeds the Theme Library frame and counts as answered.
	if _, b, _ := get(t, admin.c, start+"&step=self"); !strings.Contains(b, `src="`+strings.ReplaceAll(wbLibraryURL()+"&frame=1", "&", "&amp;")+`"`) {
		t.Error("the design step has no library frame")
	}
	if !srv.wbStartDone() {
		t.Error("choosing the gallery did not mark Get Started as answered")
	}

	// The AI answer: one Application Password, shown in the message and never in a URL.
	before, _ := srv.appPasswords(ctx, 1)
	code, body, loc := post(t, admin.c, start+"&step=ai", url.Values{"_wpnonce": {nonce}, "do": {"connect"}})
	if code != http.StatusOK || loc != "" {
		t.Fatalf("connect: %d %q", code, loc)
	}
	after, _ := srv.appPasswords(ctx, 1)
	if len(after) != len(before)+1 || after[len(after)-1].Name != "AI site builder" {
		t.Fatalf("app passwords %d → %d", len(before), len(after))
	}
	for _, want := range []string{"Your AI key is ready.", "Application Password: ", "build it with Pursae Web Builder", "My website:", "claude mcp add", wbStartPrompts[0]} {
		if !strings.Contains(body, want) {
			t.Errorf("AI step lacks %q", want)
		}
	}
	baseline := regexp.MustCompile(`data-baseline="([^"]*)"`).FindStringSubmatch(body)
	if baseline == nil {
		t.Fatal("no baseline for the poll")
	}

	// The poll reports a new signature once something is built.
	status := func() string {
		t.Helper()
		_, b, _ := get(t, admin.c, start+"&status=1")
		var v struct{ Signature string }
		if err := json.Unmarshal([]byte(b), &v); err != nil {
			t.Fatalf("status: %v %s", err, b)
		}
		return v.Signature
	}
	if got := status(); got != baseline[1] {
		t.Errorf("signature %q before anything was built, page said %q", got, baseline[1])
	}

	// Open in the editor: Theme Builder while nothing is built, then the header.
	if _, _, loc := get(t, admin.c, start+"&open=editor"); loc != wbThemeBuilderURL() {
		t.Errorf("editor target with nothing built: %q", loc)
	}
	head := wbtaDesigned(t, srv, webbuilder.TemplateHeader, "Header", []string{"include/general"}, "publish")
	if status() == baseline[1] {
		t.Error("the signature did not change after a template was published")
	}
	if _, _, loc := get(t, admin.c, start+"&open=editor"); loc != wbEditURL(head.ID) {
		t.Errorf("editor target with a header: %q, want %q", loc, wbEditURL(head.ID))
	}

	// Answered: Theme Builder opens again, activation no longer redirects here.
	if code, _, _ := get(t, admin.c, base+wbThemeBuilderURL()); code != http.StatusOK {
		t.Errorf("Theme Builder after Get Started: %d", code)
	}

	// A user without edit_theme_options never sees it; a bad nonce creates nothing.
	ed := wbrUser(t, srv, base, "wbs-editor", "editor")
	if code, _, _ := get(t, ed.c, start); code != http.StatusForbidden {
		t.Errorf("editor: %d", code)
	}
	if code, _, _ := post(t, admin.c, start, url.Values{"_wpnonce": {"nope"}, "do": {"connect"}}); code == http.StatusOK {
		t.Error("connect without a valid nonce")
	}
	if n, _ := srv.appPasswords(ctx, 1); len(n) != len(after) {
		t.Error("a password was created without a valid nonce")
	}
}

func TestWBStartSkip(t *testing.T) {
	srv, base, admin := wbrStart(t)
	_, body, _ := get(t, admin.c, base+wbStartURL())
	code, _, loc := post(t, admin.c, base+wbStartURL(), url.Values{"_wpnonce": {wbsNonce(t, body)}, "do": {"skip"}})
	if code != http.StatusSeeOther || loc != wbThemeBuilderURL() || !srv.wbStartDone() {
		t.Fatalf("skip: %d %q done=%v", code, loc, srv.wbStartDone())
	}
	if code, _, _ := get(t, admin.c, base+wbThemeBuilderURL()); code != http.StatusOK {
		t.Errorf("Theme Builder after skipping: %d", code)
	}
	// POST /wp-admin/themes is only Get Started's.
	if code, _, _ := post(t, admin.c, base+"/wp-admin/themes", url.Values{}); code != http.StatusNotFound {
		t.Errorf("POST themes: %d", code)
	}
}

// Without a Manager (or with one that lists no builder themes) the Web Builder's library still
// offers the embedded builder themes, and one of them imports.
func TestWBThemeLibraryEmbedded(t *testing.T) {
	srv, _, admin := wbrStart(t)
	srv.themeLibrary = nil
	if srv.hubBase() != "" {
		t.Skip("the test server talks to a Manager")
	}
	code, v, _ := admin.do(http.MethodGet, "/web-builder/v2/themes", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("list: %d %v", code, v)
	}
	o := wbrObj(v)
	themes, _ := o["themes"].([]any)
	if len(themes) < 3 || o["source"] != "" {
		t.Fatalf("embedded themes: %d, source %q", len(themes), o["source"])
	}
	slugs := map[string]bool{}
	for _, th := range themes {
		slugs[wbrObj(th)["slug"].(string)] = true
		if wbrObj(th)["error"] != nil && wbrObj(th)["error"] != "" {
			t.Errorf("%s: %v", wbrObj(th)["slug"], wbrObj(th)["error"])
		}
	}
	for _, want := range []string{"fernwood", "good-boy-supply", "kite-and-crayon"} {
		if !slugs[want] {
			t.Errorf("%s is not offered", want)
		}
	}
	if code, v, _ := admin.do(http.MethodPost, "/web-builder/v2/themes/kite-and-crayon/import", map[string]any{"mode": "replace"}, nil); code != http.StatusOK {
		t.Fatalf("import: %d %v", code, v)
	}
	if lt := builtinWBTheme("fernwood"); lt == nil || lt.Manifest.WebBuilder == "" {
		t.Error("builtinWBTheme(fernwood)")
	}
}

// The editor's boot config lists the site parts for users who build templates.
func TestWBSiteParts(t *testing.T) {
	srv, base, admin := wbrStart(t)
	head := wbtaDesigned(t, srv, webbuilder.TemplateHeader, "Header", []string{"include/general"}, "publish")
	foot := wbtaDesigned(t, srv, webbuilder.TemplateFooter, "Footer", []string{"include/general"}, "draft")
	_, body, _ := get(t, admin.c, base+wbEditURL(head.ID))
	m := regexp.MustCompile(`"parts":(\[.*?\])`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no parts in the boot config")
	}
	var parts []webbuilder.SitePart
	if err := json.Unmarshal([]byte(m[1]), &parts); err != nil {
		t.Fatalf("parts: %v %s", err, m[1])
	}
	by := map[webbuilder.TemplateType]webbuilder.SitePart{}
	for _, p := range parts {
		by[p.Type] = p
	}
	if p := by[webbuilder.TemplateHeader]; p.Status != webbuilder.SitePartReady || p.ID != head.ID || !strings.HasSuffix(p.Edit, wbEditURL(head.ID)) {
		t.Errorf("header %+v", p)
	}
	if p := by[webbuilder.TemplateFooter]; p.Status != webbuilder.SitePartDraft || p.ID != foot.ID {
		t.Errorf("footer %+v", p)
	}
	p := by[webbuilder.TemplateSinglePost]
	if p.Status != webbuilder.SitePartMissing || p.Edit != "" || !strings.Contains(p.Create, "action=create") || !strings.Contains(p.Create, "type=single-post") || !strings.Contains(p.Create, "_wpnonce=") {
		t.Errorf("single post %+v", p)
	}
	if _, ok := by[webbuilder.TemplateSingleProduct]; ok != srv.gooOn() {
		t.Error("store parts while Pursae Commerce is off")
	}
	// The create link works: it makes the template and opens it in the editor.
	u, _ := url.Parse(p.Create)
	if code, _, loc := get(t, admin.c, base+u.RequestURI()); code != http.StatusFound || !strings.Contains(loc, "action="+wbEditAction) {
		t.Errorf("create link: %d %q", code, loc)
	}

	// A live site-wide site layout stands for the header and the footer: one ready entry instead.
	lay := wbtaDesigned(t, srv, webbuilder.TemplateLayout, "Site layout", []string{"include/general"}, "publish")
	gc, _ := wbtCtx(srv, nil, "/")
	got := srv.wbSiteParts(gc)
	var types []webbuilder.TemplateType
	for _, p := range got {
		types = append(types, p.Type)
		if p.Type == webbuilder.TemplateLayout && (p.Status != webbuilder.SitePartReady || p.ID != lay.ID || !strings.HasSuffix(p.Edit, wbEditURL(lay.ID))) {
			t.Errorf("layout %+v", p)
		}
	}
	if !slices.Contains(types, webbuilder.TemplateLayout) || slices.Contains(types, webbuilder.TemplateHeader) || slices.Contains(types, webbuilder.TemplateFooter) {
		t.Errorf("parts with a site layout: %v", types)
	}
}

// AI Access lists the user's Application Passwords (the AI keys included) and revokes one.
func TestAIAccessAppPasswords(t *testing.T) {
	srv, base, admin := wbrStart(t)
	ctx := context.Background()
	if _, _, err := srv.createAppPassword(ctx, 1, "AI site builder", "", appScopeFullAccess); err != nil {
		t.Fatal(err)
	}
	_, body, _ := get(t, admin.c, base+"/wp-admin/ai-access")
	list, _ := srv.appPasswords(ctx, 1)
	if len(list) == 0 || !strings.Contains(body, `id="ai-app-passwords"`) || !strings.Contains(body, `value="`+list[0].UUID+`"`) || !strings.Contains(body, "AI site builder") {
		t.Fatalf("AI Access lacks the password table")
	}
	code, _, loc := post(t, admin.c, base+"/wp-admin/ai-access", url.Values{"_wpnonce": {wbsNonce(t, body)}, "do": {"revoke-password"}, "password": {list[0].UUID}})
	if code != http.StatusSeeOther || !strings.Contains(loc, "done=revoke-password") {
		t.Fatalf("revoke: %d %q", code, loc)
	}
	if after, _ := srv.appPasswords(ctx, 1); len(after) != len(list)-1 {
		t.Errorf("passwords %d → %d", len(list), len(after))
	}
}

// "Start from a blank design": the library frame's first card creates an empty front-page draft
// and opens it in the builder; without the Get Started nonce nothing is created.
func TestWBStartBlank(t *testing.T) {
	srv, base, admin := wbrStart(t)
	ctx := context.Background()
	_, frame, _ := get(t, admin.c, base+wbLibraryURL()+"&frame=1")
	m := regexp.MustCompile(`"blank":\{"url":"([^"]+)","title":"Start from a blank design"`).FindStringSubmatch(frame)
	if m == nil {
		t.Fatalf("no blank card in the library boot: %.300s", frame)
	}
	blank := strings.ReplaceAll(m[1], `&`, "&")
	count := func() int {
		list, _ := srv.store.WebBuilder().Templates(ctx, store.WBTemplateFilter{Type: webbuilder.TemplateFrontPage})
		return len(list)
	}
	before := count()
	if code, _, _ := get(t, admin.c, base+wbStartURL()+"&open=blank&_wpnonce=nope"); code == http.StatusFound || count() != before {
		t.Fatalf("blank start without a valid nonce: %d", code)
	}
	code, _, loc := get(t, admin.c, base+blank)
	if code != http.StatusFound || !strings.Contains(loc, "action="+wbEditAction) || count() != before+1 || !srv.wbStartDone() {
		t.Fatalf("blank start: %d %q, templates %d → %d, done=%v", code, loc, before, count(), srv.wbStartDone())
	}
	list, _ := srv.store.WebBuilder().Templates(ctx, store.WBTemplateFilter{Type: webbuilder.TemplateFrontPage})
	var got *store.WBTemplate
	for _, x := range list {
		if got == nil || x.ID > got.ID {
			got = x
		}
	}
	if got.Status != "draft" || got.Title != "Home page" {
		t.Errorf("blank template %+v", got)
	}

	// Starting again opens the same untouched draft; once it has work in it, a new one is made.
	if _, _, again := get(t, admin.c, base+blank); again != loc || count() != before+1 {
		t.Errorf("second blank start: %q, want %q; templates %d", again, loc, count())
	}
	if err := srv.store.WebBuilder().SaveDraft(ctx, &store.WebBuilderDraft{PostID: got.ID, UserID: got.AuthorID, Doc: []byte(`{"sections":[]}`), Page: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if _, _, next := get(t, admin.c, base+blank); next == loc || count() != before+2 {
		t.Errorf("blank start over a draft with work: %q; templates %d", next, count())
	}
}
