package server

import (
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Installed Plugins lists a built-in plugin only while it is active; the others wait under Add Plugin ›
// Pursae, and "Add Plugin (N)" counts them. REST (and so MCP) still lists every built-in.
func TestPursaePluginsMoveBetweenAddAndInstalled(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	base := ts.URL

	n := srv.pursaeAddable()
	if n == 0 || n >= len(srv.nativePluginRows()) {
		t.Fatalf("pursaeAddable = %d of %d built-ins on a fresh install", n, len(srv.nativePluginRows()))
	}
	label := func(n int) string {
		return `Add Plugin <span class="count wpgo-add-plugin-count">(` + strconv.Itoa(n) + `)</span>`
	}
	row := func(body, slug string) bool { return strings.Contains(body, `data-slug="`+slug+`"`) }
	card := func(body, slug string) bool { return strings.Contains(body, `plugin-card plugin-card-`+slug+` `) }

	_, body, _ := get(t, c, base+"/wp-admin/plugins")
	if !row(body, "classic-editor") || !row(body, "wpgo-cache") {
		t.Error("an active built-in is missing from Installed Plugins")
	}
	if row(body, maintSlug) || strings.Contains(body, "Pursae Maintenance") {
		t.Error("an inactive built-in is listed under Installed Plugins")
	}
	if !strings.Contains(body, `Inactive <span class="count">(0)</span>`) || !strings.Contains(body, `All <span class="count">(2)</span>`) {
		t.Error("the counts include inactive built-ins")
	}
	if strings.Count(body, label(n)) != 2 { // the menu entry and the button next to the heading
		t.Errorf("want %q in the menu and the heading", label(n))
	}
	if _, b, _ := get(t, c, base+"/wp-admin/plugins?plugin_status=inactive"); row(b, maintSlug) {
		t.Error("an inactive built-in is listed under Inactive")
	}

	// Add Plugin opens on the Pursae tab: the inactive built-ins, by Pursae, with Activate.
	_, body, _ = get(t, c, base+"/wp-admin/plugin-install")
	if !strings.Contains(body, `class="current" aria-current="page">Pursae <span class="count">(`+strconv.Itoa(n)+`)</span>`) {
		t.Error("Add Plugin does not open on the Pursae tab with its count")
	}
	if !card(body, maintSlug) || card(body, "classic-editor") {
		t.Error("the Pursae tab should list the inactive built-ins only")
	}
	if strings.Contains(body, "Built in") || strings.Contains(body, "Native") {
		t.Error("the Pursae tab still calls them built-in / native")
	}
	if _, b, _ := get(t, c, base+"/wp-admin/plugin-install?tab=native"); !card(b, maintSlug) {
		t.Error("the old tab=native link does not lead to the Pursae tab")
	}
	m := regexp.MustCompile(`href="(/wp-admin/plugins\?action=activate&amp;plugin=maintenance[^"]*)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no Activate link for Pursae Maintenance under Add Plugin › Pursae")
	}
	if code, _, loc := get(t, c, base+html.UnescapeString(m[1])); code != http.StatusFound || !activationOK(loc) {
		t.Fatalf("activate: %d %s", code, loc)
	}

	// Activated: it moves to Installed Plugins and the count drops.
	_, body, _ = get(t, c, base+"/wp-admin/plugins")
	if !row(body, maintSlug) || !strings.Contains(body, label(n-1)) {
		t.Fatal("an activated Pursae plugin did not move to Installed Plugins")
	}
	if _, b, _ := get(t, c, base+"/wp-admin/plugin-install"); card(b, maintSlug) {
		t.Error("an active Pursae plugin is still offered under Add Plugin")
	}

	// Deactivated: back to Add Plugin.
	d := regexp.MustCompile(`href="(/wp-admin/plugins\?action=deactivate&amp;plugin=maintenance[^"]*)"`).FindStringSubmatch(body)
	if d == nil {
		t.Fatal("no Deactivate link for Pursae Maintenance")
	}
	if code, _, loc := get(t, c, base+html.UnescapeString(d[1])); code != http.StatusFound || !strings.Contains(loc, "deactivate=true") {
		t.Fatalf("deactivate: %d %s", code, loc)
	}
	_, body, _ = get(t, c, base+"/wp-admin/plugins")
	if row(body, maintSlug) || !strings.Contains(body, label(n)) {
		t.Error("a deactivated Pursae plugin is still under Installed Plugins")
	}
	if _, b, _ := get(t, c, base+"/wp-admin/plugin-install"); !card(b, maintSlug) {
		t.Error("a deactivated Pursae plugin is not back under Add Plugin")
	}

	// The REST list (and MCP list_plugins, which reads the same inventory) keeps every built-in.
	code, js := restGet(t, c, base, "/wp-json/pursae/v1/plugins")
	if code != http.StatusOK || !strings.Contains(js, `"slug":"`+maintSlug+`"`) || !strings.Contains(js, `"slug":"classic-editor"`) {
		t.Errorf("REST plugin list: %d %.200s", code, js)
	}
}
