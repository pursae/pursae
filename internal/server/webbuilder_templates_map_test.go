package server

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"wpgo/internal/webbuilder"
)

// The Theme Builder opens on the site map: the front page first, the designs of one place side by
// side, and "Use this one" swaps which of them the site shows.
func TestWBTemplatesMap(t *testing.T) {
	srv, base, admin := wbrStart(t)
	ctx := context.Background()
	front := []string{"include/singular/front_page"}
	live := wbtaDesigned(t, srv, webbuilder.TemplateFrontPage, "Home A", front, "publish")
	alt := wbtaDesigned(t, srv, webbuilder.TemplateFrontPage, "Home B", front, "draft")
	other := wbtaDesigned(t, srv, webbuilder.TemplateSinglePage, "One page", []string{"include/singular/page/7"}, "publish")
	pages := wbtaDesigned(t, srv, webbuilder.TemplateSinglePage, "All pages", []string{"include/singular/page"}, "publish")

	card := func(body string, id int64) string {
		m := regexp.MustCompile(`(?s)<li class="wbm-card is-(\w+)" id="post-` + itoa64(id) + `".*?</li>\s*(?:<li class="wbm-|</ul>)`).FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("no card for %d", id)
		}
		return m[1]
	}
	_, body, _ := get(t, admin.c, base+wbtaScreen)
	order := []string{`data-place="front-page"`, "Home A", "Home B", "Add an alternative", "The other pages", `data-place="single-page"`, `data-place="error-404"`, "On every page", `data-place="header"`, `data-place="footer"`}
	at := 0
	for _, want := range order {
		i := strings.Index(body[at:], want)
		if i < 0 {
			t.Fatalf("map lacks %q after %q", want, body[max(0, at-40):at])
		}
		at += i
	}
	if strings.Contains(body, `id="posts-filter"`) {
		t.Error("the map also shows the table")
	}
	if a, b := card(body, live.ID), card(body, alt.ID); a != "live" || b != "off" {
		t.Errorf("states %s %s", a, b)
	}

	// Use the alternative: it goes live, the other one stays as a disabled alternative.
	code, _, loc := get(t, admin.c, base+wbtaLink(t, body, alt.ID, "use"))
	if code != http.StatusFound || !strings.Contains(loc, "used=1") {
		t.Fatalf("use: %d %s", code, loc)
	}
	if a, b := wbtaStatus(t, srv, live.ID), wbtaStatus(t, srv, alt.ID); a != "draft" || b != "publish" {
		t.Errorf("after use: %s %s", a, b)
	}
	// Designs with other conditions are not touched by a swap.
	_, body, _ = get(t, admin.c, base+wbtaScreen)
	if a, b := card(body, other.ID), card(body, pages.ID); a != "live" || b != "live" {
		t.Errorf("designs for other pages: %s %s", a, b)
	}

	// Two designs on for the same views: only the winner counts as on the site.
	if err := srv.wbSetTemplateStatus(ctx, live.ID, webbuilder.StatusPublish); err != nil {
		t.Fatal(err)
	}
	_, body, _ = get(t, admin.c, base+wbtaScreen)
	if a, b := card(body, live.ID), card(body, alt.ID); a != "live" || b != "covered" {
		t.Errorf("covered: %s %s", a, b)
	}
	if code, _, _ := get(t, admin.c, base+wbtaScreen+"&post="+itoa64(alt.ID)+"&action=use&_wpnonce=bad"); code != http.StatusForbidden {
		t.Errorf("use without a nonce: %d", code)
	}
}

// While a site-wide layout is on the site, a disabled header or footer offers no "Use this one":
// using it would say "on the site now" while visitors keep seeing the layout's top and bottom.
func TestWBTemplatesMapUnderLayout(t *testing.T) {
	srv, base, admin := wbrStart(t)
	wbtaDesigned(t, srv, webbuilder.TemplateLayout, "Layout", webbuilder.DefaultConditions[webbuilder.TemplateLayout], "publish")
	hdr := wbtaDesigned(t, srv, webbuilder.TemplateHeader, "Spare header", webbuilder.DefaultConditions[webbuilder.TemplateHeader], "draft")
	_, body, _ := get(t, admin.c, base+wbtaScreen)
	m := regexp.MustCompile(`(?s)<li class="wbm-card is-\w+" id="post-` + itoa64(hdr.ID) + `".*?</li>`).FindString(body)
	if m == "" {
		t.Fatalf("no card for the disabled header")
	}
	if strings.Contains(m, "action=use") {
		t.Errorf("a disabled header offers Use this one under a live site layout: %s", m)
	}
}
