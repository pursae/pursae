package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// A Navigation block shows the menu chosen for the page's language (Languages › Settings › Navigation
// menus), whether it names its menu or takes the latest one.
func TestNavigationMenuPerLanguage(t *testing.T) {
	base, c, srv, create := frontLangTwo(t)
	ctx := context.Background()
	menu := func(title, label, status string) int64 {
		t.Helper()
		p := &store.Post{Type: "wp_navigation", AuthorID: 1, Slug: strings.ToLower(label), Title: title, Status: status, Meta: map[string]any{},
			Content: `<!-- wp:navigation-link {"label":"` + label + `","url":"/x/","kind":"custom"} /-->`}
		if err := srv.store.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	trMenu := menu("Menü", "Turkishitem", "publish")
	draft := menu("Draft <menu>", "Draftitem", "draft")
	main := menu("Main <b>menu</b>", "Mainitem", "publish") // the latest: what a block without a menu shows
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE posts SET published_at = now() + interval '-1 hour' WHERE id = $1`, trMenu); err != nil {
		t.Fatal(err)
	}
	en := create("posts", "Menu page", "publish", "en", 0)
	tr := create("posts", "Menü sayfası", "publish", "tr", en)
	labels := func(id int64, attrs string) string {
		t.Helper()
		if _, err := srv.store.Pool.Exec(ctx, `UPDATE posts SET content = $1 WHERE id = $2`, `<!-- wp:navigation `+attrs+`/-->`, id); err != nil {
			t.Fatal(err)
		}
		srv.purgeAll(ctx)
		_, _, loc := get(t, c, base+"/?p="+itoa64(id))
		_, body, _ := get(t, c, loc)
		_, body, _ = strings.Cut(body, "<main")
		body, _, _ = strings.Cut(body, "</main>")
		var out []string
		for _, l := range []string{"Mainitem", "Turkishitem", "Draftitem"} {
			if strings.Contains(body, ">"+l+"<") {
				out = append(out, l)
			}
		}
		return strings.Join(out, ",")
	}
	ref := `{"ref":` + itoa64(main) + `} `
	check := func(step string, id int64, attrs, want string) {
		t.Helper()
		if got := labels(id, attrs); got != want {
			t.Errorf("%s: the menu shows %q, want %q", step, got, want)
		}
	}
	check("nothing chosen", tr, ref, "Mainitem")

	settings := base + "/wp-admin/admin?page=mlang_settings&module=navigation"
	_, page, _ := get(t, c, settings)
	field := "nav[" + itoa64(main) + "][tr]"
	if !strings.Contains(page, `name="`+field+`"`) || !strings.Contains(page, "Main &lt;b&gt;menu") || strings.Contains(page, "Draft &lt;menu") {
		t.Errorf("the settings do not list the published menus by name")
	}
	if strings.Contains(page, "nav["+itoa64(main)+"][en]") {
		t.Error("the default language has a choice")
	}
	save := func(id int64) {
		t.Helper()
		code, _, _ := post(t, c, base+"/wp-admin/admin?page=mlang_settings", url.Values{"module": {"navigation"},
			"_wpnonce": {formNonce(t, page)}, field: {itoa64(id)}})
		if code != http.StatusFound {
			t.Fatalf("save: %d", code)
		}
	}
	save(trMenu)
	if _, page, _ := get(t, c, settings); !strings.Contains(page, `<option value="`+itoa64(trMenu)+`" translate="no" selected="selected">`) {
		t.Error("the saved menu is not selected")
	}
	check("chosen, Turkish page", tr, ref, "Turkishitem")
	check("chosen, English page", en, ref, "Mainitem")
	check("chosen, block without a menu", tr, "", "Turkishitem")
	check("English, block without a menu", en, "", "Mainitem")

	if _, err := srv.store.Pool.Exec(ctx, `UPDATE posts SET status = 'draft' WHERE id = $1`, trMenu); err != nil {
		t.Fatal(err)
	}
	check("the chosen menu is a draft", tr, ref, "Mainitem")

	save(draft) // not a published menu: refused
	if got := srv.pllOpts().NavBlocks; len(got) != 0 {
		t.Errorf("a draft was accepted: %v", got)
	}
}
