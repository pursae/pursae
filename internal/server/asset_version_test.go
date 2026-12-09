package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"wpgo/web"
)

func testContentHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:5])
}

// versionAssets puts ?ver=<content hash> on local stylesheets and scripts, replaces a release-number version,
// and leaves other URLs alone.
func TestVersionAssets(t *testing.T) {
	brand := []byte(".px-hero{background:#1B1C20}")
	s := &Server{
		web: fstest.MapFS{
			"admin/assets/css/wpgo/pursae-brand.css": {Data: brand},
			"admin/assets/js/pursae-about.js":        {Data: []byte("1")},
		},
		staticRoots: []staticRoot{{"/wp-admin/assets", "admin/assets"}},
	}
	h, js := testContentHash(brand), testContentHash([]byte("1"))
	in := `<link rel="stylesheet" href="/wp-admin/assets/css/wpgo/pursae-brand.css">` +
		`<link rel="stylesheet" href='/wp-admin/assets/css/wpgo/pursae-brand.css?ver=0.7.5'>` +
		`<script src="/wp-admin/assets/js/pursae-about.js?ver=0.7.5" defer></script>` +
		`<link rel="stylesheet" href="/wp-admin/assets/css/missing.css">` +
		`<link rel="stylesheet" href="/wp-admin/assets/css/wpgo/pursae-brand.css?foo=1">` +
		`<link rel="stylesheet" href="https://cdn.example/x.css">` +
		`<a href="/wp-admin/assets/css/wpgo/pursae-brand.css">css</a>`
	want := `<link rel="stylesheet" href="/wp-admin/assets/css/wpgo/pursae-brand.css?ver=` + h + `">` +
		`<link rel="stylesheet" href='/wp-admin/assets/css/wpgo/pursae-brand.css?ver=` + h + `'>` +
		`<script src="/wp-admin/assets/js/pursae-about.js?ver=` + js + `" defer></script>` +
		`<link rel="stylesheet" href="/wp-admin/assets/css/missing.css">` +
		`<link rel="stylesheet" href="/wp-admin/assets/css/wpgo/pursae-brand.css?foo=1">` +
		`<link rel="stylesheet" href="https://cdn.example/x.css">` +
		`<a href="/wp-admin/assets/css/wpgo/pursae-brand.css">css</a>`
	if got := string(s.versionAssets([]byte(in))); got != want {
		t.Fatalf("versionAssets:\n got %s\nwant %s", got, want)
	}

	// A changed file is a new URL (the point: caches never hand out the old stylesheet under the new page).
	// Files read from disk are hashed on every page, so an edit shows without a restart.
	dev := &Server{web: s.web, staticRoots: s.staticRoots}
	dev.cfg.WebDir = "web"
	ref := []byte(`<link rel="stylesheet" href="/wp-admin/assets/css/wpgo/pursae-brand.css">`)
	if got := string(dev.versionAssets(ref)); !strings.Contains(got, "?ver="+h) {
		t.Fatalf("dev: %s", got)
	}
	s.web.(fstest.MapFS)["admin/assets/css/wpgo/pursae-brand.css"].Data = []byte(".px-hero{background:#fff}")
	got := string(dev.versionAssets([]byte(`<link rel="stylesheet" href="/wp-admin/assets/css/wpgo/pursae-brand.css">`)))
	if strings.Contains(got, h) || !strings.Contains(got, "?ver="+testContentHash([]byte(".px-hero{background:#fff}"))) {
		t.Fatalf("changed file kept its version: %s", got)
	}
}

var localStylesheetRe = regexp.MustCompile(`<link rel="stylesheet"[^>]*? href="(/wp-[^"?]+\.css)(\?[^"]*)?"`)

// The Dashboard welcome panel (both admin themes) and Pursae Modern's About load the brand stylesheet (the dark hero)
// under a URL that changes with its content, and every local stylesheet on those pages is versioned the
// same way: after 0.7.5 a CDN kept the unversioned pre-0.7.0 pursae-brand.css and the hero came up white.
func TestAdminStylesheetsContentVersioned(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	u, err := srv.store.UserByLoginOrEmail(ctx, "admin")
	if err != nil || u == nil {
		t.Fatalf("admin user: %v", err)
	}
	brand, err := fs.ReadFile(web.FS(""), "admin/assets/css/wpgo/pursae-brand.css")
	if err != nil {
		t.Fatal(err)
	}
	brandURL := "/wp-admin/assets/css/wpgo/pursae-brand.css?ver=" + testContentHash(brand)
	for _, theme := range []string{"classic", "pursae-modern"} {
		if err := srv.forumSetUserMeta(ctx, u.ID, map[string]any{"pursae_admin_theme": theme}); err != nil {
			t.Fatal(err)
		}
		for _, page := range []string{"/wp-admin/", "/wp-admin/about"} {
			_, body, _ := get(t, c, base+page)
			// Classic's About is a plain WordPress page (about-classic.css); the rest show the brand hero.
			if !(theme == "classic" && page == "/wp-admin/about") && !strings.Contains(body, `href="`+brandURL+`"`) {
				t.Errorf("%s %s: no %s", theme, page, brandURL)
			}
			for _, m := range localStylesheetRe.FindAllStringSubmatch(body, -1) {
				b, err := fs.ReadFile(srv.web, srv.assetWebPath(t, m[1]))
				if err != nil {
					continue // not an embedded file (a plugin's own route)
				}
				if m[2] != "?ver="+testContentHash(b) {
					t.Errorf("%s %s: %s%s is not versioned by its content", theme, page, m[1], m[2])
				}
			}
		}
	}
	// The versioned URL serves the current file: the dark hero.
	code, css, _ := get(t, c, base+brandURL)
	if code != 200 || !strings.Contains(css, "#1B1C20") {
		t.Fatalf("%s: %d, dark hero missing", brandURL, code)
	}
	// Pursae Modern has no stale copy of its own: the brand screens load the shared file above.
	if _, err := fs.Stat(web.FS(""), "admin/assets/themes/pursae-modern/css/wpgo/pursae-brand.css"); err == nil {
		t.Error("Pursae Modern ships its own pursae-brand.css again; the brand screens load the shared one")
	}
}

// assetWebPath maps a URL path to its file in the web filesystem, as assetHash does.
func (s *Server) assetWebPath(t *testing.T, urlPath string) string {
	t.Helper()
	var root staticRoot
	for _, r := range s.staticRoots {
		if strings.HasPrefix(urlPath, r.prefix+"/") && len(r.prefix) > len(root.prefix) {
			root = r
		}
	}
	return root.dir + strings.TrimPrefix(urlPath, root.prefix)
}
