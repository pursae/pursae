package server

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestSiteEditorScreen(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installFrontSite(t, ts.URL, c, srv)
	ctx := context.Background()
	// Without block templates the theme has no Editor: Appearance › Themes.
	if code, _, loc := get(t, c, ts.URL+"/wp-admin/site-editor"); code != http.StatusFound || !strings.HasSuffix(loc, "/wp-admin/themes") {
		t.Fatalf("site editor without block templates: %d %s", code, loc)
	}
	if err := srv.settings.Set(ctx, map[string]any{blockTemplatesOption: true}); err != nil {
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
