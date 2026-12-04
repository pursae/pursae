package server

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
)

// TestThemeStringsFollowSiteLanguage: a theme's gettext strings ({{__ . "Skip to content"}}) are in
// the site language, as __() follows get_locale() in WordPress. Pursae Multi Language off, and on
// with that language as its default, give the same text; an English site keeps the msgid.
func TestThemeStringsFollowSiteLanguage(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	ctx := context.Background()
	jar, _ := cookiejar.New(nil)
	anon := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	// English site: the msgid itself (on a page of its own: a real
	// language change purges the page cache, settings.Set here does not).
	if _, body, _ := get(t, anon, base+"/english-check-missing/"); !strings.Contains(body, ">Skip to content</a>") || !strings.Contains(body, "Page not found") {
		t.Fatal("English site: the theme strings are not the msgids")
	}

	if err := srv.settings.Set(ctx, map[string]any{"WPLANG": "tr_TR"}); err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		if _, body, _ := get(t, anon, base+"/"); !strings.Contains(body, ">İçeriğe geç</a>") || strings.Contains(body, ">Skip to content</a>") {
			t.Errorf("%s: the home page's skip link is not Turkish", when)
		}
		code, body, _ := get(t, anon, base+"/no-such-page-anywhere/")
		if code != http.StatusNotFound || !strings.Contains(body, "Sayfa bulunamadı") || strings.Contains(body, ">Page not found<") {
			t.Errorf("%s: 404 page: %d, Turkish heading %v", when, code, strings.Contains(body, "Sayfa bulunamadı"))
		}
		if _, body, _ := get(t, anon, base+"/?s=zzzz-no-match"); !strings.Contains(body, "Üzgünüz, hiçbir şey bulunamadı.") {
			t.Errorf("%s: the empty search result is not Turkish", when)
		}
	}
	check("plugin off")

	golylangToggle(t, c, base, "activate")
	pllAddLanguage(t, c, base, "Türkçe", "tr_TR", "tr", "tr")
	check("Multi Language on, Turkish default")
}
