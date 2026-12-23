package server

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The Language switcher blocks: a list on one line in a post, menu items in a Navigation block, and a
// submenu there when it is a dropdown.
func TestLanguageSwitcherBlocks(t *testing.T) {
	base, c, srv, create := frontLangTwo(t)
	ctx := context.Background()
	en := create("posts", "Our news", "publish", "en", 0)
	tr := create("posts", "Haberlerimiz", "publish", "tr", en)
	link := func(id int64) string {
		_, _, loc := get(t, c, base+"/?p="+itoa64(id))
		return loc
	}
	page := func(id int64, content string) string {
		t.Helper()
		if _, err := srv.store.Pool.Exec(ctx, `UPDATE posts SET content = $1 WHERE id = $2`, content, id); err != nil {
			t.Fatal(err)
		}
		srv.purgeAll(ctx)
		code, body, _ := get(t, c, link(id))
		if code != http.StatusOK {
			t.Fatalf("GET %s: %d", link(id), code)
		}
		// The page's own content: the theme's header may have a switcher of its own.
		_, main, _ := strings.Cut(body, "<main")
		main, _, _ = strings.Cut(main, "</main>")
		return main
	}

	// In a post: one list with a line layout; its style is printed once.
	list := `<!-- wp:polylang/language-switcher /-->`
	body := page(tr, list+list)
	if n := strings.Count(body, `<ul class="wp-block-polylang-language-switcher">`); n != 2 {
		t.Errorf("%d switcher lists, want 2", n)
	}
	if n := strings.Count(body, `<style>ul.wp-block-polylang-language-switcher{display:flex`); n != 1 {
		t.Errorf("the list style is printed %d times, want once", n)
	}
	for _, want := range []string{`English<`, `Türkçe<`, `hreflang="en-US"`, `hreflang="tr-TR"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the switcher misses %s", want)
		}
	}

	// In a menu: one item per language, leading to the translation of this post.
	nav := func(attrs string) string {
		return `<!-- wp:navigation {"overlayMenu":"never"} --><!-- wp:navigation-link {"label":"Start","url":"/","kind":"custom"} /-->` +
			`<!-- wp:polylang/navigation-language-switcher ` + attrs + `/--><!-- /wp:navigation -->`
	}
	menu := func(body string) string {
		t.Helper()
		_, after, ok := strings.Cut(body, `<nav`)
		if !ok {
			t.Fatal("no navigation")
		}
		inner, _, _ := strings.Cut(after, `</nav>`)
		return inner
	}
	got := menu(page(tr, nav("")))
	if strings.Contains(got, "<ul class=\"wp-block-polylang") || strings.Count(got, "wp-block-navigation-item__label") != 3 {
		t.Errorf("the languages are no menu items:\n%s", got)
	}
	if !strings.Contains(got, `href="`+link(en)+`"`) {
		t.Errorf("the English item does not lead to %s:\n%s", link(en), got)
	}
	if !strings.Contains(got, `lang="en-US"`) || !strings.Contains(got, `hreflang="en-US"`) {
		t.Errorf("the item does not name its language:\n%s", got)
	}

	// As a dropdown: the current language opens the others.
	got = menu(page(tr, nav(`{"dropdown":true} `)))
	head, sub, ok := strings.Cut(got, `wp-block-navigation__submenu-container`)
	if !ok || !strings.Contains(head, "Türkçe") || strings.Contains(head, "English") || !strings.Contains(sub, "English") {
		t.Errorf("no submenu under the current language:\n%s", got)
	}
	// Without the plugin both blocks disappear.
	golylangToggle(t, c, base, "deactivate")
	if body = page(tr, list+nav("")); strings.Contains(body, "Türkçe") || strings.Contains(body, "polylang-language-switcher") {
		t.Error("the switcher is shown while Multi Language is off")
	}
}

// Every text the editor script shows is handed over translated.
func TestLanguageSwitcherEditorTexts(t *testing.T) {
	for _, m := range regexp.MustCompile(`__\( '([^']+)' \)`).FindAllStringSubmatch(pllSwitcherBlockScript, -1) {
		if !slices.Contains(pllSwitcherBlockTexts, m[1]) {
			t.Errorf("%q is missing in pllSwitcherBlockTexts", m[1])
		}
	}
}
