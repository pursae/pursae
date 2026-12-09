package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"wpgo/internal/webbuilder"
)

// On the site, the toolbar shows Customize to users who can change the theme, as WordPress does:
// the link is .hide-if-no-customize, made visible by the customize-support body class script.
func TestFrontToolbarCustomize(t *testing.T) {
	ts, c, _ := testServerBuilderOff(t) // with the Web Builder on its site settings replace the Customizer
	installAndLogin(t, ts, c)
	installLibraryTheme(t, c, ts.URL, "byte-notes", true) // a block theme has the Site Editor instead
	_, body, _ := get(t, c, ts.URL+"/")
	for _, want := range []string{`id='wp-admin-bar-customize'`, `href='/wp-admin/customize'`, `' customize-support'`, "no-customize-support"} {
		if !strings.Contains(body, want) {
			t.Errorf("front toolbar lacks %q", want)
		}
	}
}

// With a block theme rendered from block templates the toolbar links the Site Editor at the page's
// template ("Edit Site", wp_admin_bar_edit_site_menu()) instead of the Customizer, and Appearance has no
// Widgets or Menus.
func TestFrontToolbarEditSite(t *testing.T) {
	ts, c, _ := restTemplatesSite(t)
	_, body, _ := get(t, c, ts.URL+"/")
	if !strings.Contains(body, `id='wp-admin-bar-site-editor'`) ||
		!strings.Contains(body, `href='/wp-admin/site-editor?postType=wp_template&amp;postId=twentytwentyfive%2F%2Fhome&amp;canvas=edit'>Edit Site</a>`) {
		t.Errorf("no Edit Site link at the home template")
	}
	for _, bad := range []string{`id='wp-admin-bar-customize'`, `id='wp-admin-bar-widgets'`, `id='wp-admin-bar-menus'`} {
		if strings.Contains(body, bad) {
			t.Errorf("block theme toolbar has %s", bad)
		}
	}
}

// The site's toolbar offers "Edit with Pursae Web Builder" on a page built with it (a builder
// document), not on other pages or listings, and nothing while the plugin is off. The old
// builder's node (Theme Builder) is gone.
func TestFrontToolbarWebBuilder(t *testing.T) {
	srv, base, c := wbfStart(t)
	built := wbfPage(t, srv, "page", "Toolbar Built", []string{}, "", "")
	_, body, _ := get(t, c, wbfURL(base, built))
	if !strings.Contains(body, "Edit with Pursae Web Builder") || !strings.Contains(body, "action=web-builder'") || !strings.Contains(body, "ab-icon dashicons-admin-customizer") {
		t.Error("a builder page's toolbar lacks Edit with Pursae Web Builder")
	}
	for _, u := range []string{base + "/sample-page/", base + "/?s=hello"} {
		if _, body, _ = get(t, c, u); strings.Contains(body, "web_builder_edit_page") || strings.Contains(body, "/wp-admin/theme-builder") {
			t.Errorf("%s: the toolbar offers the builder", u)
		}
	}
	if err := srv.settings.Set(context.Background(), map[string]any{webbuilder.PluginOption: false}); err != nil {
		t.Fatal(err)
	}
	wbfPurge(srv)
	if _, body, _ = get(t, c, wbfURL(base, built)); strings.Contains(body, "web_builder_edit_page") {
		t.Error("the toolbar shows Pursae Web Builder while it is off")
	}
}

// Pursae Modern was removed: a user who still has admin_theme "modern" stored gets WordPress
// Classic everywhere, on the site's toolbar and in the admin, and no request asks for its files.
func TestRemovedModernThemeFallsBackToClassic(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	if _, err := srv.store.Pool.Exec(context.Background(), `UPDATE users SET meta = meta || '{"admin_theme":"modern","admin_theme_mode":"dark"}'::jsonb WHERE login = 'admin'`); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/wp-admin/", "/wp-admin/plugins", "/wp-admin/profile", "/wp-admin/edit-tags?taxonomy=category"} {
		code, body, _ := get(t, c, ts.URL+path)
		if code != http.StatusOK {
			t.Fatalf("%s: %d", path, code)
		}
		// The removed theme's meta (admin_theme) must not switch anything on: no Pursae Modern body class or
		// stylesheet layer. The current theme is chosen with pursae_admin_theme, and the profile lists it.
		// (The admin bar's search, bell and light/dark buttons, pm-bar-*, are in both themes.)
		for _, bad := range []string{"admin-theme-pursae-modern", "/themes/pursae-modern/", "pm-brand-name", "pm-crumb", "pm-menu-foot", "pm-dash", "pm-plugin", "data-pm-sort"} {
			if strings.Contains(body, bad) {
				t.Errorf("%s still carries %q", path, bad)
			}
		}
	}
	if code, body, _ := get(t, anonClient(), ts.URL+"/wp-login"); code != http.StatusOK || strings.Contains(body, "pm-login") || strings.Contains(body, "/themes/pursae-modern/") {
		t.Errorf("log-in screen: %d, Pursae Modern markup left", code)
	}
}
