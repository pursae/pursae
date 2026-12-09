package server

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"wpgo/web"
)

// Connect AI and the plugin setup screen follow the WordPress admin in the Classic theme (their own
// *-classic.css) and keep the Pursae Modern design in Pursae Modern (connect-ai.css, the setup
// template's inline styles); each theme loads only its own, and only Classic loads classic-content.css.
func TestClassicScreenStylesPerTheme(t *testing.T) {
	if _, err := fs.Stat(web.FS(""), "admin/assets/css/wpgo/form-columns-classic.css"); err != nil {
		t.Errorf("form-columns-classic.css: %v", err)
	}
	for tmpl, files := range classicScreenStyles {
		for _, f := range files {
			if _, err := fs.Stat(web.FS(""), "admin/assets/css/"+strings.TrimPrefix(f, "/wp-admin/assets/css/")); err != nil {
				t.Errorf("%s: %s is not in web/admin/assets/css: %v", tmpl, f, err)
			}
		}
	}
	base, c, srv := gooSite(t)
	ctx := context.Background()
	u, err := srv.store.UserByLoginOrEmail(ctx, "admin")
	if err != nil || u == nil {
		t.Fatalf("admin user: %v", err)
	}
	get(t, c, pluginRowLink(t, c, base, "activate", bmgrSlug))
	get(t, c, pluginRowLink(t, c, base, "activate", seogoSlug))
	get(t, c, pluginRowLink(t, c, base, "activate", golylangSlug))
	get(t, c, pluginRowLink(t, c, base, "activate", acfgoSlug))
	type want struct{ page, classic, modern string }
	cases := []want{
		{"/wp-admin/ai-access", "/wp-admin/assets/css/wpgo/connect-ai-classic.css", "/wp-admin/assets/css/wpgo/connect-ai.css"},
		{pluginSetupURL(bmgrSlug, true), "/wp-admin/assets/css/wpgo/plugin-setup-classic.css", ".psg{max-width:980px}"},
	}
	for _, theme := range []string{"classic", "pursae-modern"} {
		if err := srv.forumSetUserMeta(ctx, u.ID, map[string]any{"pursae_admin_theme": theme}); err != nil {
			t.Fatal(err)
		}
		// The Classic content layer (notices, surfaces, narrow screens) is Classic's only.
		_, dash, _ := get(t, c, base+"/wp-admin/")
		if got := strings.Contains(dash, "/wp-admin/assets/css/classic-content.css"); got != (theme == "classic") {
			t.Errorf("%s: classic-content.css loaded = %v", theme, got)
		}
		// Settings in columns: Classic's only, and only on the screens in classicFormColumns.
		for _, page := range []string{"/wp-admin/profile", "/wp-admin/admin?page=backup-manager"} {
			_, body, _ := get(t, c, base+page)
			if got := strings.Contains(body, "/wp-admin/assets/css/wpgo/form-columns-classic.css"); got != (theme == "classic") {
				t.Errorf("%s %s: form-columns-classic.css loaded = %v", theme, page, got)
			}
		}
		// Tools: the card grid and the title icons are Classic's only.
		_, tools, _ := get(t, c, base+"/wp-admin/tools")
		for _, want := range []string{"/wp-admin/assets/css/wpgo/tools-classic.css", `<span class="dashicons dashicons-migrate" aria-hidden="true">`} {
			if got := strings.Contains(tools, want); got != (theme == "classic") {
				t.Errorf("%s /wp-admin/tools: %s = %v", theme, want, got)
			}
		}
		// Updates: the status box and cards are Classic's only (Modern renders admin/update-core-modern).
		_, upd, _ := get(t, c, base+"/wp-admin/update-core")
		for _, want := range []string{"/wp-admin/assets/css/wpgo/update-core-classic.css", `<div class="upd-status`, `<div class="upd-card upd-card--plugins">`} {
			if got := strings.Contains(upd, want); got != (theme == "classic") {
				t.Errorf("%s /wp-admin/update-core: %s = %v", theme, want, got)
			}
		}
		// Pursae SEO (wizard, tools, roles), the Multi Language list, Pursae Custom Fields and the
		// theme/plugin build guides: their Classic styles load in Classic only.
		for page, css := range map[string]string{
			"/wp-admin/seogo?page=wizard": "/wp-admin/assets/css/wpgo/seogo-classic.css",
			"/wp-admin/admin?page=mlang":  "/wp-admin/assets/css/wpgo/plugin-screens-classic.css",
			"/wp-admin/acf-field-groups":  "/wp-admin/assets/css/wpgo/acfgo-classic.css",
			"/wp-admin/theme-build":       "/wp-admin/assets/css/wpgo/plugin-build-classic.css",
			"/wp-admin/plugin-build":      "/wp-admin/assets/css/wpgo/plugin-build-classic.css",
		} {
			code, body, _ := get(t, c, base+page)
			if code != 200 {
				t.Fatalf("%s %s: %d", theme, page, code)
			}
			if got := strings.Contains(body, css); got != (theme == "classic") {
				t.Errorf("%s %s: %s loaded = %v", theme, page, css, got)
			}
		}
		if strings.Contains(dash, "form-columns-classic.css") {
			t.Errorf("%s: the dashboard loads form-columns-classic.css", theme)
		}
		for _, w := range cases {
			code, body, _ := get(t, c, base+w.page)
			if code != 200 {
				t.Fatalf("%s %s: %d", theme, w.page, code)
			}
			has, hasNot := w.classic, w.modern
			if theme != "classic" {
				has, hasNot = w.modern, w.classic
			}
			if !strings.Contains(body, has) {
				t.Errorf("%s %s: no %s", theme, w.page, has)
			}
			if strings.Contains(body, hasNot+`?`) || strings.Contains(body, hasNot+`"`) || (strings.HasPrefix(hasNot, ".") && strings.Contains(body, hasNot)) {
				t.Errorf("%s %s: loads the other theme's %s", theme, w.page, hasNot)
			}
		}
	}
}
