package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// TestBlockOnlyThemes activates Twenty Twenty-Four and Twenty Twenty-Three (block themes with no
// Go-template port) and checks the home page and a single post render from their block templates,
// with the theme's head: font faces, stylesheet and the Go port's global styles.
func TestBlockOnlyThemes(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	anon := &http.Client{CheckRedirect: c.CheckRedirect}
	var admin int64
	_ = srv.store.Pool.QueryRow(ctx, `SELECT id FROM users ORDER BY id LIMIT 1`).Scan(&admin)
	p := mustInsertPost(t, srv, &store.Post{Type: "post", AuthorID: admin, Title: "Block theme note",
		Content: "<!-- wp:paragraph -->\n<p>Rendered from block templates.</p>\n<!-- /wp:paragraph -->", CommentStatus: "open"})
	for _, slug := range []string{"twentytwentyfour", "twentytwentythree"} {
		t.Run(slug, func(t *testing.T) {
			if err := srv.switchTheme(ctx, slug); err != nil {
				t.Fatal(err)
			}
			if !srv.useBlockTemplates(srv.activeTheme()) {
				t.Fatal("not rendered through block templates")
			}
			for _, u := range []string{"/", srv.links(ctx).Permalink(p)} {
				u = strings.TrimPrefix(u, srv.links(ctx).HomeURL("/"))
				code, body, _ := get(t, anon, ts.URL+"/"+strings.TrimPrefix(u, "/"))
				if code != http.StatusOK {
					t.Fatalf("%s: %d %s", u, code, body)
				}
				for _, want := range []string{
					`class="wp-site-blocks"`, `<header class="wp-block-template-part">`, `<footer class="wp-block-template-part">`,
					"<style id='global-styles-inline-css'>\n:root{--wp--preset--", "<style class='wp-fonts-local'>",
					"/wp-content/themes/" + slug + "/fonts/",
					"id='" + slug + "-style-css' href='/wp-content/themes/" + slug + "/style.css",
					"Block theme note",
					"<style id='wp-block-library-inline-css'>", "<style id='wp-block-styles-inline-css'>",
					`id="wpgo-navigation-js" defer></script>`, // the header's overlay menu (withNavigationScript)
				} {
					if !strings.Contains(body, want) {
						t.Errorf("%s: missing %q", u, want)
					}
				}
				for _, bad := range []string{"Template error", "{{theme_uri}}", blockSupportsMarker, "wp-block-library-css"} {
					if strings.Contains(body, bad) {
						t.Errorf("%s: unexpected %q", u, bad)
					}
				}
				if u != "/" && !strings.Contains(body, "Rendered from block templates.") {
					t.Errorf("%s: post content missing", u)
				}
			}
			code, _, _ := get(t, anon, ts.URL+"/wp-content/themes/"+slug+"/screenshot.png")
			if code != http.StatusOK {
				t.Errorf("screenshot: %d", code)
			}
		})
	}
}
