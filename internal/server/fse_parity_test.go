package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	nethtml "golang.org/x/net/html"

	"wpgo/internal/db/dbtest"
	"wpgo/internal/fseref"
	"wpgo/internal/store"
)

// The block template pages of the default block themes (Twenty Twenty-Five, Twenty Twenty-Four, Twenty
// Twenty-Three) rendered by Pursae against WordPress' own output
// (internal/fseref template cases): the site of each fixture is set up, the page requested, and the
// <div class="wp-site-blocks"> (with its skip link) compared 1:1 after normalization.

func TestBlockTemplatePagesMatchWordPress(t *testing.T) {
	cases, err := fseref.CasesOf(fseref.KindTemplate)
	if err != nil {
		t.Fatal(err)
	}
	ts, c, srv := testServerBuilderOff(t)
	installFrontSite(t, ts.URL, c, srv)
	anon := &http.Client{CheckRedirect: c.CheckRedirect}
	for _, fc := range cases {
		t.Run(fc.Name, func(t *testing.T) {
			setupFixtureSite(t, srv, fc)
			path := fixturePath(fc)
			_, body, _ := getPage(t, anon, ts.URL+path)
			// The fixture site's URL is http://example.test (WordPress' reference run).
			got := strings.ReplaceAll(siteBlocksHTML(t, body), ts.URL, "http://example.test")
			got = strings.ReplaceAll(got, pursaeFooterLink, wpFooterLink) // the footer credit names Pursae (theme_patterns.go)
			// The page's global styles (theme + user Styles + the rendered blocks' styles) are WordPress'.
			if m := globalStylesRe.FindStringSubmatch(body); m == nil {
				t.Errorf("no global-styles inline style")
			} else {
				fseref.CompareCSS(t, fc.Name+" global-styles", fc.Style("global-styles"), m[1])
			}
			if got == "" {
				t.Fatalf("%s: no wp-site-blocks in the page:\n%.2000s", path, body)
			}
			if dir := os.Getenv("PURSAE_FSE_DIFF_DIR"); dir != "" { // normalized copies to diff by hand
				w, _ := fseref.NormalizeHTML(fc.WantHTML)
				g, _ := fseref.NormalizeHTML(got)
				_ = os.WriteFile(filepath.Join(dir, fc.Name+".want.html"), []byte(w), 0o644)
				_ = os.WriteFile(filepath.Join(dir, fc.Name+".got.html"), []byte(g), 0o644)
			}
			// PURSAE_FSE_PARITY=report logs the differences instead of failing (while porting).
			if os.Getenv("PURSAE_FSE_PARITY") == "report" {
				w, _ := fseref.NormalizeHTML(fc.WantHTML)
				g, _ := fseref.NormalizeHTML(got)
				if d := fseref.Diff(w, g, 40); d != "" {
					t.Logf("%s differs from WordPress (- WordPress, + Pursae):\n%s", fc.Name, d)
				}
				return
			}
			fseref.CompareHTML(t, fc.Name, fc.WantHTML, got)
		})
	}
}

var globalStylesRe = regexp.MustCompile(`(?s)<style id='global-styles-inline-css'>\n(.*?)\n</style>`)

// fixturePath is the URL of a fixture's request.
func fixturePath(fc *fseref.Case) string {
	q := fc.Fixture.Request.Query
	switch {
	case q["p"] != "":
		for _, p := range fc.Fixture.Posts {
			if itoa64(p.ID) == q["p"] {
				return "/" + p.PostName + "/"
			}
		}
		return "/?p=" + q["p"]
	case q["page_id"] != "":
		for _, p := range fc.Fixture.Posts {
			if itoa64(p.ID) == q["page_id"] {
				return "/" + p.PostName + "/"
			}
		}
		return "/?page_id=" + q["page_id"]
	}
	if fc.Fixture.Request.Path != "" {
		return fc.Fixture.Request.Path
	}
	return "/"
}

// setupFixtureSite makes the site the fixture describes: its options, its theme (Twenty Twenty-Five
// unless it names another) with block templates, its posts with their ids, and its user templates.
func setupFixtureSite(t *testing.T, srv *Server, fc *fseref.Case) {
	t.Helper()
	ctx := context.Background()
	theme := fc.Fixture.Theme
	if theme == "" {
		theme = "twentytwentyfive"
	}
	if srv.activeTheme() == nil || srv.activeTheme().Slug != theme {
		if err := srv.switchTheme(ctx, theme); err != nil {
			t.Fatal(err)
		}
	}
	opts := map[string]any{
		"blogname": "Site", "blogdescription": "", "permalink_structure": "/%postname%/", "show_on_front": "posts",
		"posts_per_page": "10", "date_format": "F j, Y", "time_format": "g:i a", "timezone_string": "UTC", "gmt_offset": "0",
		"template": theme, "stylesheet": theme, blockTemplatesOption: true,
		// The page cache's image optimization (loading/fetchpriority on every <img>, cache/optimize.go)
		// is Pursae's own pass over the finished page, not WordPress' render: off here.
		"wpgo_opt_lazy": false,
	}
	for k, v := range fc.Fixture.Options {
		opts[k] = v
	}
	if err := srv.settings.Set(ctx, opts); err != nil {
		t.Fatal(err)
	}
	srv.configureCache()
	pool := srv.store.Pool
	for _, q := range []string{`DELETE FROM post_terms`, `DELETE FROM post_revisions`, `DELETE FROM comments`, `DELETE FROM posts`} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if dbtest.SQLite() {
		_, _ = pool.Exec(ctx, `DELETE FROM sqlite_sequence WHERE name = 'posts'`)
	} else {
		_, _ = pool.Exec(ctx, `SELECT setval(pg_get_serial_sequence('posts', 'id'), 1, false)`)
	}
	next := int64(1)
	for _, fp := range fc.Fixture.Posts {
		for next < fp.ID { // ids the fixture skips: placeholders, deleted afterwards
			p := &store.Post{Type: "post", Status: "trash", Title: "gap"}
			mustInsertPost(t, srv, p)
			next = p.ID + 1
		}
		date := fp.PostDate
		if date == "" {
			date = "2026-12-05 10:00:00"
		}
		at, err := time.Parse("2006-01-02 15:04:05", date)
		if err != nil {
			t.Fatal(err)
		}
		typ := fp.PostType
		if typ == "" {
			typ = "post"
		}
		p := &store.Post{Type: typ, Title: fp.PostTitle, Slug: fp.PostName, Content: fp.PostContent, Excerpt: fp.PostExcerpt,
			Status: "publish", AuthorID: 1, PublishedAt: &at, CommentStatus: "closed", PingStatus: "closed"}
		mustInsertPost(t, srv, p)
		if p.ID != fp.ID {
			t.Fatalf("post %q got id %d, want %d", fp.PostTitle, p.ID, fp.ID)
		}
		next = p.ID + 1
	}
	_, _ = pool.Exec(ctx, `DELETE FROM posts WHERE status = 'trash' AND title = 'gap'`)
	_, _ = pool.Exec(ctx, `DELETE FROM posts WHERE type = 'wp_global_styles'`)
	if len(fc.Fixture.UserStyles) > 0 { // the Site Editor's Styles, saved as the theme's user global styles
		p, err := srv.userGlobalStylesPost(ctx, theme, true)
		if err != nil {
			t.Fatal(err)
		}
		p.Content = `{"version":3,"isGlobalStylesUserThemeJSON":true,` + strings.TrimPrefix(strings.TrimSpace(string(fc.Fixture.UserStyles)), "{")
		if err := srv.store.UpdatePost(ctx, p, 1); err != nil {
			t.Fatal(err)
		}
	}
	srv.globalStylesChanged(theme)
	for slug, content := range fc.Fixture.Templates {
		typ := wpTemplateType
		if strings.HasPrefix(slug, "parts/") {
			typ, slug = wpTemplatePartType, strings.TrimPrefix(slug, "parts/")
		}
		mustInsertPost(t, srv, &store.Post{Type: typ, Slug: slug, Title: slug, Content: content, Status: "publish",
			Meta: map[string]any{"theme": theme}})
	}
	srv.purgeTags("home", "widgets", "feed")
}

// siteBlocksHTML cuts the skip link and <div class="wp-site-blocks">…</div> out of a page.
func siteBlocksHTML(t *testing.T, page string) string {
	t.Helper()
	start := strings.Index(page, `<a class="skip-link`)
	div := strings.Index(page, `<div class="wp-site-blocks">`)
	if div < 0 {
		return ""
	}
	if start < 0 || start > div {
		start = div
	}
	z := nethtml.NewTokenizer(strings.NewReader(page[div:]))
	depth := 0
	offset := div
	for {
		tt := z.Next()
		raw := z.Raw()
		offset += len(raw)
		switch tt {
		case nethtml.ErrorToken:
			if errors.Is(z.Err(), io.EOF) {
				return page[start:]
			}
			return ""
		case nethtml.StartTagToken:
			if name, _ := z.TagName(); string(name) == "div" {
				depth++
			}
		case nethtml.EndTagToken:
			if name, _ := z.TagName(); string(name) == "div" {
				depth--
				if depth == 0 {
					return page[start:offset]
				}
			}
		}
	}
}

// The upstream asset URLs of a bundled theme (…/assets/images/…, as WordPress' patterns write them)
// reach the same files as the theme root.
func TestBundledThemeAssetsPath(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installFrontSite(t, ts.URL, c, srv)
	for _, u := range []string{"/wp-content/themes/twentytwentyfive/assets/images/404-image.webp", "/wp-content/themes/twentytwentyfive/images/404-image.webp"} {
		if code, _, _ := get(t, c, ts.URL+u); code != http.StatusOK {
			t.Errorf("%s: %d", u, code)
		}
	}
	if code, _, _ := get(t, c, ts.URL+"/wp-content/themes/twentytwentyfive/assets/../style.css"); code == http.StatusOK {
		t.Errorf("path traversal served")
	}
}
