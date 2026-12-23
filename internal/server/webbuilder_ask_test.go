package server

import (
	"bytes"
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"wpgo/internal/cache"
	"wpgo/internal/config"
	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// Every built-in plugin can be turned on and off from the command line, and Pursae Web Builder then
// has its header and footer, as after a click on the Plugins screen. The empty header that 0.8.9 left
// behind from the command line is used, not kept as the owner's choice.
func TestCLINativePlugins(t *testing.T) {
	ts, client, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, client)
	ctx := context.Background()
	cfg := srv.cfg
	cfg.DatabaseURL = config.Env("TEST_DB")
	run := func(args ...string) (int, string) {
		t.Helper()
		var out, errb bytes.Buffer
		code := CLI(ctx, cfg, "pursae", args, strings.NewReader(""), &out, &errb)
		return code, out.String() + errb.String()
	}
	left, err := srv.store.WebBuilder().CreateTemplate(ctx, store.NewWBTemplate{Type: webbuilder.TemplateHeader, Title: "Header",
		Starter: webbuilder.DefaultStarters[webbuilder.TemplateHeader], AuthorID: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range srv.pluginInventory(ctx) {
		if !r.Native || r.Active {
			continue
		}
		if code, out := run("plugin", "activate", r.Slug); code != 0 {
			t.Errorf("activate %s: %d %s", r.Slug, code, out)
		}
	}
	if err := srv.settings.Load(ctx); err != nil {
		t.Fatal(err)
	}
	for _, r := range srv.pluginInventory(ctx) {
		if r.Native && !r.Active {
			t.Errorf("%s is still off", r.Slug)
		}
	}
	for _, typ := range []webbuilder.TemplateType{webbuilder.TemplateHeader, webbuilder.TemplateFooter} {
		list, err := srv.store.WebBuilder().Templates(ctx, store.WBTemplateFilter{Type: typ})
		if err != nil || len(list) != 1 || list[0].Status != "publish" {
			t.Fatalf("%s after the activation: %+v %v", typ, list, err)
		}
		if typ == webbuilder.TemplateHeader && list[0].ID != left.ID {
			t.Errorf("the unpublished header %d was not used: %d", left.ID, list[0].ID)
		}
		if d, err := srv.store.WebBuilder().Doc(ctx, list[0].ID); err != nil || d == nil || d.HTML == "" {
			t.Errorf("%s has no design: %v", typ, err)
		}
	}
	for _, r := range srv.pluginInventory(ctx) {
		if !r.Native {
			continue
		}
		if code, out := run("plugin", "deactivate", r.Slug); code != 0 {
			t.Errorf("deactivate %s: %d %s", r.Slug, code, out)
		}
	}
	// Off and on again: a header the owner disabled is their choice.
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE posts SET status = 'draft' WHERE id = $1`, left.ID); err != nil {
		t.Fatal(err)
	}
	if code, out := run("plugin", "activate", webbuilder.PluginSlug); code != 0 {
		t.Fatalf("activate again: %s", out)
	}
	if list, _ := srv.store.WebBuilder().Templates(ctx, store.WBTemplateFilter{Type: webbuilder.TemplateHeader}); len(list) != 1 || list[0].Status != "draft" {
		t.Errorf("a disabled header came back: %+v", list)
	}
}

// Turning the builder on or off asks first, because visitors see both at once.
func TestWebBuilderAsk(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	ctx := context.Background()
	theme := srv.settings.String("stylesheet")
	link := func(body, label string) string {
		t.Helper()
		m := regexp.MustCompile(`href="([^"]+)"[^>]*>` + regexp.QuoteMeta(label) + `</a>`).FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("no link %q in %s", label, regexp.MustCompile(`(?s)id="web-builder-ask".*?</form>|id="web-builder-ask".*`).FindString(body))
		}
		return strings.ReplaceAll(m[1], "&amp;", "&")
	}
	_, body, _ := get(t, c, base+"/wp-admin/plugin-install")
	if !strings.Contains(body, "/wp-admin/plugins?confirm=web-builder") {
		t.Fatal("the plugin's Activate link does not ask first")
	}
	_, body, _ = get(t, c, base+"/wp-admin/plugins?confirm=web-builder")
	name := srv.installedTheme(theme).Name
	wbtfWant(t, "question", body, "Turn Pursae Web Builder on?", `<strong translate="no">`+name+`</strong> to <strong translate="no">Hello Pursae</strong>`)
	if srv.wbOn() {
		t.Fatal("the question turned the plugin on")
	}
	get(t, c, base+link(body, "Turn it on, keep my theme"))
	if !srv.wbOn() || srv.settings.String("stylesheet") != theme {
		t.Fatalf("keep my theme: on %v, theme %s", srv.wbOn(), srv.settings.String("stylesheet"))
	}

	// Nothing built yet: turning it off needs no question. With a page it does.
	_, body, _ = get(t, c, base+"/wp-admin/plugins")
	if strings.Contains(body, "confirm=web-builder") {
		t.Error("turning off asks without any built page")
	}
	p := wbtfPage(t, srv, "page", "Built", `<h1>BUILT-MARK</h1>`, "", "")
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE posts SET content = $2 WHERE id = $1`, p.ID, "<h2>Contact</h2>\n"+webbuilder.FallbackForm+"\n"); err != nil {
		t.Fatal(err)
	}
	_, body, _ = get(t, c, base+"/wp-admin/plugins")
	if !strings.Contains(body, "/wp-admin/plugins?confirm=web-builder") {
		t.Error("turning off does not ask")
	}
	_, body, _ = get(t, c, base+"/wp-admin/plugins?confirm=web-builder")
	wbtfWant(t, "question", body, "Turn Pursae Web Builder off?", "1 published page was made with it.")
	get(t, c, base+link(body, "Turn it off"))
	if srv.wbOn() {
		t.Fatal("still on")
	}
	if _, body := wbtfGet(t, base+"/built/"); !strings.Contains(body, "The form on this page is not available at the moment.") {
		t.Error("nothing stands where the form was")
	}

	_, body, _ = get(t, c, base+"/wp-admin/plugins?confirm=web-builder")
	get(t, c, base+link(body, "Turn it on and switch the theme"))
	if !srv.wbOn() || srv.settings.String("stylesheet") != wbHelloSlug {
		t.Fatalf("switch: on %v, theme %s", srv.wbOn(), srv.settings.String("stylesheet"))
	}
}

// A template changed by another process (the command line) shows at once: its purge of the whole
// cache also drops this server's template index.
func TestWBTemplateIndexRemotePurge(t *testing.T) {
	srv, base, _ := wbtfStart(t)
	h := wbtfTemplate(t, srv, webbuilder.TemplateHeader, "Site header", []string{"include/general"}, wbtfHeader, "", "", nil)
	if _, body := wbtfGet(t, base+"/"); !strings.Contains(body, "wb-part-header") {
		t.Fatal("no header")
	}
	if _, err := srv.store.Pool.Exec(t.Context(), `UPDATE posts SET status = 'draft' WHERE id = $1`, h.ID); err != nil {
		t.Fatal(err)
	}
	srv.applyRemotePurge(cachePurgePayload("other", cache.Purge{All: true}))
	if code, body := wbtfGet(t, base+"/"); code != http.StatusOK || strings.Contains(body, "wb-part-header") {
		t.Error("the disabled header is still shown")
	}
}
