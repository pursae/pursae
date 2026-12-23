package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"wpgo/internal/store"
)

func TestWBOwnLinks(t *testing.T) {
	home, _ := url.Parse("https://site.test/")
	src := `<a href="/contact/">a</a><a href="https://site.test/about/?x=1#top">b</a><a href="https://other.test/z/">c</a><a href="#s">d</a>
		<a href="mailto:a@b.test">e</a><a href="/wp-admin/x">f</a><a href="/wp-content/uploads/a.pdf">g</a><area href="/map/"><link href="/css/">`
	if got, want := wbOwnLinks(src, home), []string{"/contact/", "/about/?x=1", "/map/"}; !slices.Equal(got, want) {
		t.Errorf("links %q, want %q", got, want)
	}
}

// A theme imported without some of its pages keeps the buttons that go to them: the import's answer names
// each with the way to the editor. A page that exists is not named, and asking does not count as a visit.
func TestWBThemeImportNamesDeadLinks(t *testing.T) {
	srv, ts, admin := wbrStart(t)
	srv.themeLibrary = os.DirFS(themeLibraryDir)
	ctx := context.Background()
	if err := srv.settings.Set(ctx, map[string]any{"permalink_structure": "/%postname%/"}); err != nil {
		t.Fatal(err)
	}
	seogoToggle(t, admin.c, ts, "activate")
	base := "/web-builder/v2/themes/kite-and-crayon"
	run := func() []any {
		t.Helper()
		code, v, _ := admin.do(http.MethodPost, base+"/import", map[string]any{"mode": "replace", "parts": map[string]any{"templates": []string{"front-page"}, "pages": []string{}}}, nil)
		if code != http.StatusOK {
			t.Fatalf("import: %d %v", code, v)
		}
		var ids []int64
		for _, x := range wbrObj(v)["templates"].([]any) {
			id := int64(wbrObj(x)["id"].(float64))
			ids = append(ids, id)
			d, err := srv.store.WebBuilder().Doc(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			body := map[string]any{"baseRev": d.Rev, "status": "publish", "doc": json.RawMessage(d.Doc), "serverRender": true,
				"page": map[string]any{"title": wbrObj(x)["title"], "slug": "", "description": "", "indexable": true}}
			if code, v, _ := admin.do(http.MethodPost, wbrDocPath(id, "/publish"), body, nil); code != http.StatusOK {
				t.Fatalf("publish: %d %v", code, v)
			}
		}
		code, v, _ = admin.do(http.MethodPost, base+"/finish", map[string]any{"mode": "replace", "templates": ids, "pages": []int64{}, "menus": false}, nil)
		if code != http.StatusOK {
			t.Fatalf("finish: %d %v", code, v)
		}
		return wbrObj(v)["broken"].([]any)
	}
	broken := run()
	if len(broken) != 1 {
		t.Fatalf("broken: %v", broken)
	}
	links := func(b []any) []string {
		var out []string
		for _, l := range wbrObj(b[0])["links"].([]any) {
			out = append(out, l.(string))
		}
		return out
	}
	if got := links(broken); !slices.Contains(got, "/about/") || !slices.Contains(got, "/shop/") || slices.Contains(got, "/") {
		t.Errorf("dead links %q", got)
	}
	if edit, _ := wbrObj(broken[0])["edit"].(string); !strings.Contains(edit, "action=web-builder") {
		t.Errorf("edit link %q", edit)
	}
	var n int
	if err := srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM seogo_404`).Scan(&n); err != nil || n != 0 {
		t.Errorf("the check was counted as %d missing addresses: %v", n, err)
	}

	// With the page there, its link is fine.
	p := &store.Post{Type: "page", Title: "About", Slug: "about", Status: "publish", AuthorID: 1, Content: "<p>x</p>"}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	if got := links(run()); slices.Contains(got, "/about/") || !slices.Contains(got, "/shop/") {
		t.Errorf("dead links once About exists: %q", got)
	}
}
