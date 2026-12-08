package server

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"wpgo/internal/webbuilder"
)

func TestSiteEditorScreen(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installFrontSite(t, ts.URL, c, srv)
	ctx := context.Background()
	// A classic theme has no Editor: Appearance › Themes.
	installLibraryTheme(t, c, ts.URL, "byte-notes", true)
	if code, _, loc := get(t, c, ts.URL+"/wp-admin/site-editor"); code != http.StatusFound || !strings.HasSuffix(loc, "/wp-admin/themes") {
		t.Fatalf("site editor with a classic theme: %d %s", code, loc)
	}
	if err := srv.switchTheme(ctx, "twentytwentyfive"); err != nil {
		t.Fatal(err)
	}
	// Old query forms redirect to ?p=.
	code, _, loc := get(t, c, ts.URL+"/wp-admin/site-editor?postType=wp_template")
	if code != http.StatusFound || !strings.Contains(loc, "p=%2Ftemplate") {
		t.Errorf("redirect: %d %s", code, loc)
	}
	code, body, _ := get(t, c, ts.URL+"/wp-admin/site-editor?p=%2F")
	if code != http.StatusOK {
		t.Fatalf("site editor: %d", code)
	}
	for _, want := range []string{`id="site-editor"`, `wp.editSite.initializeEditor( "site-editor"`, `edit-site/style.min.css`,
		`createPreloadingMiddleware`, `"defaultTemplateTypes"`, `"__unstableIsBlockBasedTheme":true`, `href="/wp-admin/site-editor"`,
		// the canvas iframe's assets: block library CSS, the theme's font faces, its editor style
		`"__unstableResolvedAssets":{"scripts":"","styles":"`, `block-library/style.min.css`, `wp-fonts-local`, `Manrope-VariableFont_wght.woff2`,
		`"defaultEditorStyles"`, `text-underline-offset`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	// Appearance: Editor, no Customize / Widgets / Menus.
	_, dash, _ := get(t, c, ts.URL+"/wp-admin/")
	// The welcome panel offers the Site Editor, not the Customizer.
	if !strings.Contains(dash, `<a href="/wp-admin/site-editor">Open the Site Editor</a>`) || strings.Contains(dash, "Open the Customizer") {
		t.Errorf("welcome panel does not link the Site Editor")
	}
	if i := strings.Index(dash, `id="menu-appearance"`); i >= 0 {
		dash = dash[i:]
		if j := strings.Index(dash, "</ul>"); j >= 0 {
			dash = dash[:j]
		}
	}
	if !strings.Contains(dash, `href="/wp-admin/site-editor"`) {
		t.Errorf("Appearance has no Editor: %s", dash)
	}
	for _, bad := range []string{`href="/wp-admin/customize"`, `href="/wp-admin/widgets"`, `href="/wp-admin/nav-menus"`} {
		if strings.Contains(dash, bad) {
			t.Errorf("block theme menu has %s", bad)
		}
	}
	// Appearance › Themes: the active block theme's Customize opens the Site Editor.
	if _, themes, _ := get(t, c, ts.URL+"/wp-admin/themes"); !strings.Contains(themes, `"customize":"/wp-admin/site-editor"`) {
		t.Errorf("themes screen: Customize does not open the Site Editor")
	}
	// A subscriber may not open it.
	anon := &http.Client{CheckRedirect: c.CheckRedirect}
	if code, _, _ := get(t, anon, ts.URL+"/wp-admin/site-editor?"+url.Values{"p": {"/"}}.Encode()); code == http.StatusOK {
		t.Errorf("anonymous got the site editor")
	}
}

// TestSiteEditorREST covers what @wordpress/edit-site and core-data read besides the templates
// routes: the active theme's block theme fields, the Site Editor post types, and the Allow header of a
// single item GET (core-data stores it as the record's canUser() permissions; the template part block
// draws nothing when "read" is missing).
func TestSiteEditorREST(t *testing.T) {
	ts, c, srv := restTemplatesSite(t)
	code, body := restGet(t, c, ts.URL, "/wp-json/wp/v2/themes?context=edit&status=active")
	if code != http.StatusOK {
		t.Fatalf("themes: %d %s", code, body)
	}
	themes := decodeJSON[[]map[string]any](t, body)
	if len(themes) != 1 || themes[0]["is_block_theme"] != true {
		t.Fatalf("active theme: %s", body)
	}
	if areas, _ := themes[0]["default_template_part_areas"].([]any); len(areas) == 0 {
		t.Errorf("default_template_part_areas: %v", themes[0]["default_template_part_areas"])
	}
	if links, _ := themes[0]["_links"].(map[string]any); links["wp:user-global-styles"] == nil {
		t.Errorf("no wp:user-global-styles link: %v", themes[0]["_links"])
	}
	code, body = restGet(t, c, ts.URL, "/wp-json/wp/v2/types/wp_template?context=edit")
	if tp := decodeJSON[map[string]any](t, body); code != http.StatusOK || tp["rest_base"] != "templates" || tp["slug"] != "wp_template" {
		t.Errorf("types/wp_template: %d %s", code, body)
	}
	code, body = restGet(t, c, ts.URL, "/wp-json/wp/v2/types?context=view")
	for _, slug := range []string{"wp_template", "wp_template_part", "wp_navigation", "wp_global_styles"} {
		if !strings.Contains(body, `"`+slug+`"`) {
			t.Errorf("types (%d) misses %s", code, slug)
		}
	}
	// The Site Logo block saves site_logo; WordPress keeps it equal to the theme's custom_logo mod.
	if code, out := restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/settings", `{"site_logo":42}`); code != http.StatusOK || !strings.Contains(out, `"site_logo":42`) {
		t.Errorf("settings site_logo: %d %s", code, out)
	}
	if got := modInt(srv.themeMods("twentytwentyfive"), "custom_logo", 0); got != 42 {
		t.Errorf("custom_logo mod = %d, want 42", got)
	}
	_ = srv.settings.Set(context.Background(), map[string]any{"theme_mods_twentytwentyfive": map[string]any{"custom_logo": 7}})
	if _, out := restGet(t, c, ts.URL, "/wp-json/wp/v2/settings"); !strings.Contains(out, `"site_logo":7`) {
		t.Errorf("settings show the Customizer's logo: %s", out)
	}
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/wp-json/wp/v2/template-parts/twentytwentyfive//header?context=edit", nil)
	req.Header.Set("X-WP-Nonce", restNonce(t, srv, c, ts.URL))
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if allow := resp.Header.Get("Allow"); resp.StatusCode != http.StatusOK || !strings.Contains(allow, "GET") || !strings.Contains(allow, "POST") {
		t.Errorf("template part GET: %d Allow=%q", resp.StatusCode, allow)
	}
}

// Twenty Twenty-Five's Customizer Color scheme carries over to its block templates: the color style
// variation of the same name stands in for the user's global styles, and seeds them when the Site
// Editor first creates them.
func TestTT5ColorSchemeBecomesUserStyles(t *testing.T) {
	ts, c, srv := restTemplatesSite(t)
	ctx := context.Background()
	if err := srv.settings.Set(ctx, map[string]any{"theme_mods_twentytwentyfive": map[string]any{"color_scheme": "evening"}}); err != nil {
		t.Fatal(err)
	}
	anon := &http.Client{CheckRedirect: c.CheckRedirect}
	_, body, _ := get(t, anon, ts.URL+"/")
	if !strings.Contains(body, "--wp--preset--color--base: #1B1B1B") {
		t.Errorf("front page lacks the Evening palette")
	}
	if strings.Contains(body, "twentytwentyfive-color-scheme-inline-css") || strings.Contains(body, "/style.min.css") {
		t.Errorf("block templates print the Go port's stylesheets")
	}
	for _, want := range []string{"<style id='wp-block-library-inline-css'>", "id='twentytwentyfive-style-css' href='/wp-content/themes/twentytwentyfive/style.css", "<style class='wp-fonts-local'>"} {
		if !strings.Contains(body, want) {
			t.Errorf("block template head misses %q", want)
		}
	}
	if p, _ := srv.userGlobalStylesPost(ctx, "twentytwentyfive", false); p != nil {
		t.Fatal("user global styles created by a front page view")
	}
	if code, _, _ := get(t, c, ts.URL+"/wp-admin/site-editor?p=%2F"); code != http.StatusOK {
		t.Fatalf("site editor: %d", code)
	}
	p, err := srv.userGlobalStylesPost(ctx, "twentytwentyfive", false)
	if err != nil || p == nil || !strings.Contains(p.Content, "#1B1B1B") || !strings.Contains(p.Content, `"isGlobalStylesUserThemeJSON":true`) {
		t.Fatalf("user global styles not seeded: %v %v", p, err)
	}
	// Saved styles of the user's own win over the theme mod.
	code, out := restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/global-styles/"+itoa64(p.ID), `{"settings":{},"styles":{}}`)
	if code != http.StatusOK {
		t.Fatalf("save: %d %s", code, out)
	}
	_, body, _ = get(t, anon, ts.URL+"/")
	if strings.Contains(body, "--wp--preset--color--base: #1B1B1B") {
		t.Errorf("the Evening palette outlives the user's styles")
	}
}

// A block theme keeps its Site Editor while Pursae Web Builder is active (#317): its block templates
// still render the site, so the screen, Appearance › Editor, Customize and the toolbar's Edit Site stay.
// A classic theme with the builder on still goes to the builder's Theme Builder.
func TestSiteEditorStaysWithWebBuilder(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	if err := srv.switchTheme(ctx, "twentytwentyfour"); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := get(t, c, ts.URL+"/wp-admin/site-editor?p=%2F"); code != http.StatusOK {
		t.Fatalf("site editor without the builder: %d", code)
	}
	if err := srv.settings.Set(ctx, map[string]any{webbuilder.PluginOption: true}); err != nil {
		t.Fatal(err)
	}
	if code, _, loc := get(t, c, ts.URL+"/wp-admin/site-editor?p=%2F"); code != http.StatusOK {
		t.Errorf("site editor with the builder: %d %s", code, loc)
	}
	if _, dash, _ := get(t, c, ts.URL+"/wp-admin/"); !strings.Contains(dash, `href="/wp-admin/site-editor"`) {
		t.Errorf("the admin does not link the Site Editor while the builder is on")
	}
	if got := srv.customizeURL(); got != "/wp-admin/site-editor" {
		t.Errorf("customize with a block theme and the builder: %q", got)
	}
	if _, front, _ := get(t, c, ts.URL+"/"); !strings.Contains(front, "wp-admin-bar-site-editor") {
		t.Errorf("the toolbar does not link the Site Editor while the builder is on")
	}
	// A classic theme has no Site Editor: the builder's Theme Builder takes Customize.
	installLibraryTheme(t, c, ts.URL, "byte-notes", true)
	if code, _, loc := get(t, c, ts.URL+"/wp-admin/site-editor"); code != http.StatusFound || !strings.Contains(loc, "page="+webbuilder.ThemeBuilderPage) {
		t.Errorf("site editor with a classic theme and the builder: %d %s", code, loc)
	}
}
