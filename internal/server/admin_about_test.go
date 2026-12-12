package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAboutEcosystem checks the end of About Pursae in both admin themes (Classic: pages/misc.html,
// Pursae Modern: pages/about-modern.html): the Pursae Hosting card's beta offer, in English and in
// Turkish from web/languages/wpgo-tr_TR.json as one sentence, the GPL note, and that neither page has a
// team section or team photos any more.
func TestAboutEcosystem(t *testing.T) {
	ts, c, srv := newTestServer(t, false)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	u, err := srv.store.UserByLoginOrEmail(ctx, "admin")
	if err != nil || u == nil {
		t.Fatalf("admin user: %v", err)
	}
	if code, _, _ := get(t, c, ts.URL+"/wp-admin/assets/images/team/bora-480.webp"); code == http.StatusOK {
		t.Error("the team photos are still served")
	}
	if err := os.MkdirAll(srv.lang.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srv.lang.Dir, "admin-tr_TR.mo"), i18nMO(map[string]string{"": "Plural-Forms: nplurals=2; plural=(n > 1);\n"}), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []struct{ slug, marker string }{{"classic", "pursae-about-classic"}, {"pursae-modern", "pm-about"}} {
		if err := srv.forumSetUserMeta(ctx, u.ID, map[string]any{"pursae_admin_theme": theme.slug}); err != nil {
			t.Fatal(err)
		}
		for _, lang := range []struct{ locale, hosting, foot string }{
			{"", "Managed Pursae sites with SSL. Join the beta: the first 6 months are free.", "Pursae builds on WordPress by the WordPress contributors"},
			{"tr_TR", "SSL ile yönetilen Pursae siteleri. Beta testine katılın: ilk 6 ay ücretsiz.", "Üçüncü taraf atıfları NOTICE dosyasında listelenmiştir."},
		} {
			if err := srv.settings.Set(ctx, map[string]any{"WPLANG": lang.locale}); err != nil {
				t.Fatal(err)
			}
			srv.lang.Reset()
			code, body, _ := get(t, c, ts.URL+"/wp-admin/about")
			if code != http.StatusOK {
				t.Fatalf("%s %s about: %d", theme.slug, lang.locale, code)
			}
			if !strings.Contains(body, theme.marker) {
				t.Fatalf("%s: not that theme's About page", theme.slug)
			}
			for _, want := range []string{`href="https://mypursae.com/"`, ">" + lang.hosting + "<", lang.foot} {
				if !strings.Contains(body, want) {
					t.Errorf("%s %s about page lacks %q", theme.slug, lang.locale, want)
				}
			}
			for _, gone := range []string{"Our team", "Ekibimiz", "pursae-team", "images/team/", "Could it be you?", "three months", "$5 a month", "üç ay"} {
				if strings.Contains(body, gone) {
					t.Errorf("%s %s about page still has %q", theme.slug, lang.locale, gone)
				}
			}
		}
	}
}
