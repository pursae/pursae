package server

import (
	"context"
	"html"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"wpgo/internal/i18n"
)

// ownScreenRe are the admin screens that exist only in Pursae: no WordPress.org language pack knows
// their sentences, so each of them has to be in web/languages/wpgo-<locale>.json.
var ownScreenRe = regexp.MustCompile(`^/wp-admin/(admin\?page=|goocommerce|gooike|pixelgo|gocdn|headlessgo|seogo|forum|analytics|` +
	`plugin-setup|plugin-build|theme-build|ai-access|gontact|media-optimization|web-builder|themes\?page=web-builder|options-general\?page=)`)

// TestOwnScreensInTurkish visits Pursae's own admin screens with every built-in plugin and every shop
// module on, and fails on a sentence without a Turkish translation: new text in the admin needs its
// line in web/languages/wpgo-tr_TR.json. Short texts are not looked at, and neither is what
// WordPress' and WooCommerce's packs translate (a test has none installed; foreignSentences lists it):
// TestAdminUntranslated shows those against the real packs.
func TestOwnScreensInTurkish(t *testing.T) {
	base, c, srv := gooSite(t)
	_, body, _ := get(t, c, base+"/wp-admin/plugin-install?tab=pursae")
	for _, m := range regexp.MustCompile(`href="(/wp-admin/plugins\?action=activate&amp;plugin=[^"]*)"`).FindAllStringSubmatch(body, -1) {
		get(t, c, base+html.UnescapeString(m[1]))
	}
	for _, e := range gooExtensionList() {
		if err := srv.gooSetExtension(context.Background(), e.Key, true); err != nil {
			t.Fatal(e.Key, err)
		}
	}
	gooTRSetup(t, srv)

	misses := map[string]string{}
	screen := ""
	i18n.MissHook = func(s string) {
		if _, ok := misses[s]; !ok {
			misses[s] = screen
		}
	}
	defer func() { i18n.MissHook = nil }()
	skip := regexp.MustCompile(`action=(delete|trash|activate|deactivate|clone|duplicate|export|download|preview)|_wpnonce|export|download|\.(css|js|png|svg)|range=|compare=|orderby=|action=logout`)
	href := regexp.MustCompile(`href="(/wp-admin/[^"#]*)"`)
	seen, queue := map[string]bool{}, []string{"/wp-admin/", "/wp-admin/tools", "/wp-admin/options-general", "/wp-admin/plugins"}
	core := len(queue) // the first ones are WordPress' own screens: what they miss is in the packs
	for i := 0; i < len(queue) && len(seen) < 700; i++ {
		if seen[queue[i]] {
			continue
		}
		seen[queue[i]] = true
		if screen = ""; i >= core {
			screen = strings.TrimPrefix(queue[i], "/wp-admin/")
		}
		code, page, _ := get(t, c, base+queue[i])
		if code >= http.StatusInternalServerError {
			t.Errorf("%s: %d", queue[i], code)
		}
		for _, m := range href.FindAllStringSubmatch(page, -1) {
			if u := html.UnescapeString(m[1]); ownScreenRe.MatchString(u) && !skip.MatchString(u) && !seen[u] {
				queue = append(queue, u)
			}
		}
	}
	if len(seen) < 150 {
		t.Errorf("only %d screens visited", len(seen))
	}
	// Put together from translated parts, a country or a currency in a list, a list of brand names, or
	// text of the site itself.
	done := regexp.MustCompile(`[çğıöşüÇĞİÖŞÜ]| — |^Claude, ChatGPT|https?://127\.0\.0\.1`)
	var left []string
	for s, where := range misses {
		s = strings.TrimPrefix(s, "> ") // the last step of a trail
		// A sentence with markup in it is reported by its parts.
		if where != "" && len(strings.Fields(s)) >= 6 && !strings.ContainsAny(s, "<{‹") && !done.MatchString(s) && !foreignSentences[s] {
			left = append(left, where+": "+s)
		}
	}
	sort.Strings(left)
	for _, s := range left {
		t.Errorf("no Turkish translation (web/languages/wpgo-tr_TR.json): %s", s)
	}
	t.Logf("%d screens", len(seen))
}

// foreignSentences are sentences of these screens that WordPress.org's packs translate (WooCommerce,
// Contact Form 7, WP Mail SMTP, Yoast SEO, …). A sentence of Pursae's own never belongs in this file.
var foreignSentences = func() map[string]bool {
	raw, err := os.ReadFile("testdata/i18n_pack_sentences.txt")
	if err != nil {
		panic(err)
	}
	m := map[string]bool{}
	for l := range strings.Lines(string(raw)) {
		m[strings.TrimSpace(l)] = true
	}
	return m
}()
