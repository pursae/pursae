package server

import (
	"context"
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
		`createPreloadingMiddleware`, `"defaultTemplateTypes"`, `"__unstableIsBlockBasedTheme":true`, `href="/wp-admin/site-editor"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	// Appearance: Editor, no Customize / Widgets / Menus.
	_, dash, _ := get(t, c, ts.URL+"/wp-admin/")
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
